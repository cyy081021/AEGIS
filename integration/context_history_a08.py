"""Measure real authorized history reads with local fixtures and test-only probes."""

import argparse
from collections import defaultdict
from contextlib import contextmanager
import json
import math
import os
from pathlib import Path
import platform
import statistics
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, run
from agent_local_model import local_server
from context_core_a_resources import private_database
from context_history_a08_probe import PROFILE_ENV, build_probe
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import sha, write_contract
from core_c2_quality import append, create
from core_c31 import freeze, manifest, project
from core_r1_faults import Service
from http_fixture import Client, must
from migration_core_c1 import save
from research_acceptance import environment
from runtime_v030 import raw


DEPTHS = (2, 16, 48, 96, 128)
PROBE_CONTEXT = 16384
DOCUMENT = b"Inventory rule: retain eleven bins.\n"
ORIGINAL = (DOCUMENT * (131072 // len(DOCUMENT) + 1))[:131072]
QUESTION = "Read the recorded inventory rule."
CAPACITY = ("calls", "rows", "hit", "read", "exec_ms", "read_ms")


def deterministic_reply(payload):
    count = 2 if payload["messages"][-1]["content"] == QUESTION else 1
    result = {"status": "complete", "summary": "The fixture records eleven bins.", "citations": [count]}
    return json.dumps({"model": payload["model"], "choices": [{
        "finish_reason": "stop", "message": {"content": json.dumps(result)}
    }]}).encode()


def pg_snapshot(sql):
    return json.loads(sql("""SELECT coalesce(jsonb_object_agg(s.queryid,s), '{}'::jsonb)
      FROM (SELECT queryid,query,calls,rows,shared_blks_hit AS hit,shared_blks_read AS read,
              total_exec_time AS exec_ms,shared_blk_read_time AS read_ms
       FROM pg_stat_statements WHERE dbid=(SELECT oid FROM pg_database WHERE datname=current_database())
        AND queryid IS NOT NULL AND query NOT ILIKE '%pg_stat_statements%') AS s"""))


def classify(query):
    if "u.seq,u.content,a.content" in query:
        return "history_prefix_rows"
    if "i.user_data,i.effective_messages,i.source_count" in query:
        return "selected_ledger_refetch"
    if "a.id,a.project_id,a.material_id,a.name,v.filename" in query:
        return "artifact_version_read"
    return "other"


def pg_delta(before, after, block_size):
    groups = defaultdict(lambda: dict.fromkeys(CAPACITY, 0))
    for key, row in after.items():
        group = groups[classify(row["query"])]
        prev = before.get(key, {})
        for name in CAPACITY:
            group[name] += row[name] - prev.get(name, 0)
    total = {name: sum(group[name] for group in groups.values()) for name in CAPACITY}
    total["logical_page_bytes"] = (total["hit"] + total["read"]) * block_size
    total["postgres_read_page_bytes"] = total["read"] * block_size
    return {"totals": total, "query_groups": groups}


@contextmanager
def trace_file(path):
    path.touch(exist_ok=False)
    try:
        yield
    finally:
        path.unlink()


def trace(path):
    events = [json.loads(line) for line in path.read_text().splitlines()]
    phases = defaultdict(lambda: {"count": 0, "ns": 0, "bytes": 0})
    for e in events:
        p = phases[e["phase"]]
        p["count"] += 1
        p["ns"] += e["ns"]
        p["bytes"] += e["bytes"]
    return dict(phases), events


def history_fixture(api, p, man, snaps, pattern, depths):
    first = create(api, p, man, snaps[0], f"source-{pattern}", "Record this fixed rule.")
    completion(api, p, first, {"succeeded"})
    cid = first["id"]
    summary_route = f"{p}/conversations/{cid}/history-summaries"
    snapshots = {}
    compact = None
    for turn in range(1, depths[-1] + 1):
        if turn > 1:
            context = snaps[(turn - 1) % len(snaps)] if pattern == "alternating" else snaps[0]
            opts = {"history_summary_version": compact["version"]} if compact else {}
            sent = append(api, p, cid, context, f"source-{pattern}-{turn}", "Record this fixed rule.", **opts)
            completion(api, p, sent, {"succeeded"})
        # Regular checkpoints keep real fixture setup within the native 256
        # effective-message envelope. The authorized prefix can use 256
        # separately persisted user/assistant messages.
        if turn in depths or turn % 16 == 0:
            summary = must(api, "editor", "POST", summary_route,
                           {"request_key": f"summary-{turn}", "through_seq": turn * 2}, 201)
            if turn % 16 == 0:
                compact = summary
            if turn in depths:
                snapshots[turn] = summary
    return cid, first["invocation_id"], snapshots


def pair(api, p, man, current, source_id, summary, key):
    dest = create(api, p, man, current, key, "Open the current task.")
    completion(api, p, dest, {"succeeded"})
    address = f"{p}/conversations/{dest['id']}"
    grant = must(api, "editor", "POST", address + "/history-grants", {
        "request_key": key, "source_conversation_id": source_id,
        "summary_version": summary["version"], "summary_sha256": summary["sha256"],
    }, 201)
    return address, grant


def sample_handoff(api, address, grant, inv, sql, block_size, profile):
    before = pg_snapshot(sql)
    with trace_file(profile):
        tick = time.perf_counter_ns()
        body = raw(api, "editor", "GET", f"{address}/history-grants/{grant['id']}/handoff?invocation_id={inv}&citation=1")
        elapsed = time.perf_counter_ns() - tick
        phases, events = trace(profile)
    after = pg_snapshot(sql)
    item = json.loads(body)["source"]
    assert item["content"].encode() == DOCUMENT and item["version"] == 1
    return {"elapsed_ns": elapsed, "http_response_bytes": len(body), "phases": phases, "events": events,
            "postgres": pg_delta(before, after, block_size)}


def sample_catalog(api, address, grant, sql, block_size, profile):
    before = pg_snapshot(sql)
    with trace_file(profile):
        tick = time.perf_counter_ns()
        body = raw(api, "editor", "GET", f"{address}/history-grants/{grant['id']}/catalog?limit=2")
        elapsed = time.perf_counter_ns() - tick
        phases, events = trace(profile)
    after = pg_snapshot(sql)
    page = json.loads(body)
    assert page["contract"] == "context-history-catalog@1" and len(page["items"]) == 2
    assert all("content" not in item.get("source", {}) for item in page["items"])
    return {"elapsed_ns": elapsed, "http_response_bytes": len(body), "phases": phases, "events": events,
            "postgres": pg_delta(before, after, block_size)}


def sample_selection(api, p, address, grant, inv, current, sql, block_size, profile, calls, gate):
    revision = must(api, "editor", "GET", address)["revision"]
    body = {"request_key": "measured-selection", "revision": revision, "context_snapshot_id": current["id"],
            "content": QUESTION, "history_grant_id": grant["id"], "history_sources": {
                "contract": "history-source-selection@1",
                "sources": [{"invocation_id": inv, "citation": 1, "version": 1, "original_sha256": sha(ORIGINAL)}],
            }}
    gate["entered"].clear()
    gate["release"].clear()
    gate["mode"] = "pause_fixture"
    before = pg_snapshot(sql)
    count = len(calls)
    try:
        with trace_file(profile):
            tick = time.perf_counter_ns()
            turn = must(api, "editor", "POST", address + "/messages", body, 202)
            accepted = time.perf_counter_ns() - tick
            assert gate["entered"].wait(25), "selection did not reach the deterministic receiver"
            delivered = time.perf_counter_ns() - tick
            phases, events = trace(profile)
        after = pg_snapshot(sql)
    finally:
        gate["release"].set()
        gate["mode"] = "fixture"
    ledger = completion(api, p, turn, {"succeeded"})
    assert len(calls) == count + 1
    wire = calls[-1]["request_utf8"]
    assert ledger["wire_request_sha256"] == sha(wire.encode())
    assert json.loads(wire)["messages"] == ledger["effective_messages"]
    delivered_source = json.loads(ledger["effective_messages"][-2]["content"])
    assert delivered_source["content"].encode() == DOCUMENT
    assert delivered_source["historical_origin"]["invocation_id"] == inv and delivered_source["citation_index"] == 2
    return {"accepted_ns": accepted, "elapsed_ns": delivered, "phases": phases, "events": events,
            "postgres": pg_delta(before, after, block_size), "input_tokens": ledger["capacity"]["input_tokens"],
            "effective_message_bytes": len(ledger["effective_messages_utf8"].encode()),
            "wire_body_bytes": len(wire.encode()), "input_sha256": ledger["input_sha256"],
            "wire_request_sha256": ledger["wire_request_sha256"],
            "selected_body_sha256": sha(DOCUMENT), "selected_citation": 2}


def aggregates(samples):
    def percentile(values, ratio):
        values = sorted(values)
        return values[math.ceil(len(values) * ratio) - 1]

    def counts(values):
        return {"p50": statistics.median(values), "p95": percentile(values, .95), "min": min(values), "max": max(values)}

    fields = ("sql_calls", "rows", "logical_page_bytes", "postgres_read_page_bytes", "exec_ms")
    pg_fields = dict(zip(fields, ("calls", "rows", "logical_page_bytes", "postgres_read_page_bytes", "exec_ms")))
    phases = sorted({key for row in samples for key in row["phases"]})
    return {"samples": len(samples), "elapsed_ns": counts([r["elapsed_ns"] for r in samples]),
            "postgres": {key: counts([r["postgres"]["totals"][field] for r in samples]) for key, field in pg_fields.items()},
            "phases": {key: {field: counts([r["phases"].get(key, {}).get(field, 0) for r in samples])
                             for field in ("count", "ns", "bytes")} for key in phases}}


def exercise(api, sql, profile, calls, gate, args, report):
    p = project(api, "A08 synthetic fixed inventory history")
    material = must(api, "editor", "POST", p + "/materials", {"name": "Current objective", "body": "Inventory task."}, 201)["id"]
    man = manifest(api, p, "a08-volume", "document-review")
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    current = freeze(typed, p, [pin("material", material, "current-goal", b"Inventory task.")])
    artifact = json.loads(raw(api, "editor", "POST",
                              f"{p}/artifact-streams?material_id={material}&name=inventory&filename=inventory.txt", ORIGINAL))
    raw(api, "editor", "POST", f"{p}/artifacts/{artifact['id']}/streams?expected_revision=1&filename=inventory.txt", ORIGINAL)
    snaps = [
        freeze(typed, p, [pin("artifact", artifact["id"], "manual", ORIGINAL, version=version, span=(0, len(DOCUMENT)))])
        for version in (1, 2)
    ]
    block_size = int(sql("SELECT current_setting('block_size')"))
    report["postgres_block_size"] = block_size
    for pattern in ("repeated", "alternating"):
        print(f"Seeding {pattern} history of {args.depths[-1]} completed turns", flush=True)
        source, inv, summaries = history_fixture(api, p, man, snaps, pattern, args.depths)
        for depth, summary in summaries.items():
            archive_bytes = int(sql("SELECT coalesce(sum(octet_length(effective_messages)),0) FROM coreb_invocations "
                                    f"WHERE conversation_id={int(source)} AND user_seq<={2 * depth}"))
            handoff, selection, catalog = [], [], []
            for n in range(args.repeats + 1):
                address, grant = pair(api, p, man, current, source, summary, f"a08-{pattern}-{depth}-{n}")
                a = sample_handoff(api, address, grant, inv, sql, block_size, profile)
                b = sample_selection(api, p, address, grant, inv, current, sql, block_size, profile, calls, gate)
                assert a["phases"]["grant_resolve"]["count"] == 1 and b["phases"]["grant_resolve"]["count"] == 2
                assert b["phases"]["work_view"]["count"] == 1
                if args.catalog:
                    page = sample_catalog(api, address, grant, sql, block_size, profile)
                    if n:
                        catalog.append(page)
                if n:
                    handoff.append(a)
                    selection.append(b)
            group = {"pattern": pattern, "turns": depth, "messages": 2 * depth,
                                     "archive_effective_message_bytes": archive_bytes,
                                     "recorded_summary_bytes": summary["summary_bytes"],
                                     "handoff": {"samples": handoff, "stats": aggregates(handoff)},
                                     "selection": {"samples": selection, "stats": aggregates(selection)}}
            if catalog:
                group["catalog"] = {"samples": catalog, "stats": aggregates(catalog)}
            report["groups"].append(group)
            print(f"Measured {pattern}: {depth} turns", flush=True)
    assert all(call["mode"] in ("fixture", "pause_fixture") for call in calls)
    report["deterministic_receiver_calls_including_setup"] = len(calls)
    report["model_generations"] = 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", required=True, type=Path)
    parser.add_argument("--model", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--depths", default=DEPTHS, type=int, nargs="+")
    parser.add_argument("--repeats", default=5, type=int)
    parser.add_argument("--catalog", action="store_true", help="Also sample the first two metadata entries")
    args = parser.parse_args()
    if args.out.exists() or args.repeats < 1 or not 1 <= min(args.depths) <= max(args.depths) <= 128 or list(args.depths) != sorted(set(args.depths)):
        parser.error("use a new output, positive repeats, and ascending unique depths between 1 and 128")
    args.out.parent.mkdir(parents=True, exist_ok=True)
    report = {"fixture": "synthetic inventory", "base_revision": run(["git", "rev-parse", "HEAD"], cwd=ROOT).stdout.strip(),
              "host": platform.platform(), "logical_cpu_count": os.cpu_count(),
              "go": run(["go", "version"]).stdout.strip(), "blob_original_bytes": len(ORIGINAL),
              "selected_text_bytes": len(DOCUMENT), "model_window": PROBE_CONTEXT,
              "clock": "monotonic perf_counter_ns and Go time.Since",
              "sampling": "one unreported warm-up, then serial samples; operating system caches left warm",
              "postgres_units": "isolated pg_stat_statements deltas; shared page bytes are logical accesses, per-row wire traffic unmeasured",
              "phase_units": "inclusive nested wall times; blob_verify and blob_delivery count actual pass bytes",
              "groups": [], "status": "running"}
    try:
        with TemporaryDirectory(prefix="aegis-a08-", dir="/tmp") as folder:
            tmp = Path(folder)
            pg = tmp / "pg"
            pg.mkdir()
            binary = build_probe(tmp)
            with private_database(pg) as (dsn, sql, _, _, _):
                report["postgres_version"] = sql("SHOW server_version")
                binary, env, tokens = environment(tmp, dsn, binary)
                sql("CREATE EXTENSION pg_stat_statements")
                env = {k: v for k, v in env.items() if not k.startswith("AEGIS_") or k in {
                    "AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES", "AEGIS_WORKERS"}}
                blobs = tmp / "blobs"
                blobs.mkdir(mode=0o700)
                profile = tmp / "phase.jsonl"
                with local_server(args.server.resolve(), args.model.resolve(), PROBE_CONTEXT) as native:
                    with recording_relay(native, deterministic_reply) as (endpoint, calls, gate, _):
                        gate["mode"] = "fixture"
                        capacity = write_contract(tmp / "capacity.json", endpoint, args.server, args.model,
                                                  reserve=700, context_window=PROBE_CONTEXT)
                        env.update(AEGIS_BLOB_DIR=str(blobs), AEGIS_MODEL_ENDPOINT=endpoint,
                                   AEGIS_MODEL_ID="aegis-synthetic", AEGIS_MODEL_CAPACITY_FILE=str(capacity),
                                   **{PROFILE_ENV: str(profile)})
                        app = Service(binary, env)
                        try:
                            exercise(Client(app.start(), tokens), sql, profile, calls, gate, args, report)
                        finally:
                            app.kill()
        report["status"] = "passed"
    except Exception as failure:
        report.update(status="failed", failure=repr(failure))
        raise
    finally:
        save(args.out, report)


if __name__ == "__main__":
    main()
