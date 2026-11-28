"""Exercise confirmed progressive reading over the real Go service and PostgreSQL."""

import argparse
from contextlib import contextmanager
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from agent_local_model import local_server
from agent_v040 import permission
from context_core_a_resources import private_database
from context_history_a08 import pg_delta, pg_snapshot, trace, trace_file
from context_history_a08_probe import PROFILE_ENV, build_probe
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import sha, write_contract
from core_c31 import freeze, manifest
from core_r1_faults import Service
from document_feedback import begin, envelope
from http_fixture import Client, must
from migration_core_c1 import save
from research_acceptance import environment, prepare
from runtime_v030 import raw


MODE = "confirmed-ranges@1"
WINDOW = 4096
TASK = "Identify the recorded inventory quantity and applicable room."
LOCATOR_TASK = "Request the locator-only candidate."
CAPACITY_TASK = "Request the long inventory appendix."
LEGACY_TASK = "Test the existing whole bounded read."
PREFIX = b"Excluded heading.\n"
PREVIEW = "库存简报：有两个要求。\n".encode()
FIRST = "要求一：保留 11 个货架。\n".encode()
SECOND = "要求二：仅限北库。\n".encode()
SUFFIX = b"Excluded final note.\n"
ORIGINAL = PREFIX + PREVIEW + FIRST + SECOND + SUFFIX
NEW_VERSION = b"New version. This version is not authorised for body reading."
BOUNDS = (len(PREFIX), len(ORIGINAL) - len(SUFFIX))
FIRST_RANGE = (len(PREFIX + PREVIEW), len(PREFIX + PREVIEW + FIRST))
SECOND_RANGE = (FIRST_RANGE[1], BOUNDS[1])
LARGE = b"x " * 4050


def fixture(payload):
    projection = json.loads(payload["messages"][-1]["content"])
    goal = projection["goal"]
    receipt = projection.get("tool_result")
    if goal == LOCATOR_TASK:
        return envelope({"action": "read", "handles": ["h2"]})
    if goal == CAPACITY_TASK or not receipt:
        return envelope({"action": "read", "handles": ["h1"]})
    if goal == TASK and "read" in projection["available_actions"]:
        return envelope({"action": "read", "handles": ["h1"]})
    citations = [1] if goal == LEGACY_TASK else [2, 3]
    return envelope({"action": "finish", "result": {
        "status": "complete", "summary": "The records specify eleven racks and the north room.", "citations": citations,
    }})


def step(record):
    return record["provider_outcome"]["draft"]


def projection(record):
    return json.loads(record["effective_messages"][-1]["content"])


def source_messages(messages):
    for message in messages:
        if message["role"] != "user":
            continue
        try:
            parsed = json.loads(message["content"])
        except (json.JSONDecodeError, TypeError):
            continue
        if isinstance(parsed, dict) and "source_scope" in parsed:
            yield parsed


def check_wire(turn, calls, index):
    assert len(calls) == index + 1, (len(calls), index)
    frame = calls[index]
    wire = frame["request_utf8"].encode()
    ledger_input = turn["effective_messages_utf8"].encode()
    assert turn["input_sha256"] == sha(ledger_input)
    assert turn["wire_request_sha256"] == frame["request_sha256"] == sha(wire)
    assert json.loads(wire)["messages"] == turn["effective_messages"]
    return frame


@contextmanager
def pause_at_receiver(gate):
    gate["entered"].clear()
    gate["release"].clear()
    gate["mode"] = "pause_fixture"
    try:
        yield
    finally:
        gate["release"].set()
        gate["mode"] = "fixture"


def confirm_range(start, end, *, handle="h1", version=1, data=ORIGINAL):
    return {"handle": handle, "version": version, "original_sha256": sha(data), "start": start, "end": end}


def receipt_source(turn, expected_range, expected_citation, data):
    receipt = projection(turn)["tool_result"]
    entries = receipt["confirmed_ranges"]
    assert len(entries) == 1
    item = entries[0]
    assert item["handle"] == "h1" and item["citation_index"] == expected_citation
    assert item["content_state"] == "prepared" and receipt["read_handles"] == ["h1"]
    source = item["source"]
    start, end = expected_range
    assert source["range"] == {"start": start, "end": end}
    assert source["version"] == 1 and source["original_sha256"] == sha(data)
    assert source["excerpt_sha256"] == sha(data[start:end])
    fixed = turn["source_refs"][expected_citation - 1]
    for key in ("kind", "id", "version", "original_sha256", "excerpt_sha256", "range"):
        assert fixed[key] == source[key], (key, fixed, source)
    delivered = list(source_messages(turn["effective_messages"]))
    current = [ref for ref in delivered if ref["source_scope"] == "current"]
    assert current[expected_citation - 1]["citation_index"] == expected_citation
    assert current[expected_citation - 1]["content"].encode() == data[start:end]
    return source, delivered


def exercise(api, app, legacy_binary, sql, profile, blobs, calls, gate, report):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    p, material, _ = prepare(api)
    for capability in ("model.invoke@1", "words@1"):
        permission(api, p, capability)
    man = manifest(api, p, "progressive-confirmed", "document-feedback")
    execution_count = sql("SELECT count(*) FROM executions")
    block_size = int(sql("SHOW block_size"))

    def artifact(name, body):
        path = f"{p}/artifact-streams?material_id={material}&name={name}&filename={name}.txt"
        return json.loads(raw(api, "editor", "POST", path, body))["id"]

    aid = artifact("inventory", ORIGINAL)
    raw(api, "editor", "POST", p + f"/artifacts/{aid}/streams?expected_revision=1&filename=inventory.txt", NEW_VERSION)
    full_pin = pin("artifact", aid, "approved-inventory", ORIGINAL, span=BOUNDS)
    locator = dict(kind="artifact", id=str(aid), role="next-version-locator", origin="explicit",
                   version=2, representation="metadata", original_sha256=sha(NEW_VERSION))
    approved = freeze(typed, p, [full_pin, locator])
    preview = freeze(typed, p, [pin("artifact", aid, "approved-inventory", ORIGINAL, span=(BOUNDS[0], FIRST_RANGE[0]))])
    empty = freeze(typed, p, [])

    def start(key, goal, initial=preview, catalog=approved, mode=MODE):
        offset = len(calls)
        turn = begin(api, p, man, initial, catalog, key, mode, goal)
        ledger = completion(api, p, turn, {"succeeded"})
        frame = check_wire(ledger, calls, offset)
        return p + f"/conversations/{turn['id']}", ledger, frame

    def body(path, proposal, *ranges, key="confirmed"):
        detail = must(api, "editor", "GET", path)
        return dict(request_key=key, revision=detail["revision"],
                    confirm_read={"proposal_invocation_id": proposal["id"], "ranges": list(ranges)})

    def advance(path):
        return path + "/document-feedback/advance"

    def reject(label, path, request, expected=(400, 409), actor="editor", *, reason=None):
        count = len(calls)
        status, response = api.request(actor, "POST", advance(path), request)
        assert status in expected, (label, status, response)
        if reason is not None:
            assert response.get("reason") == reason, (label, response)
        assert len(calls) == count, f"{label} reached the receiver"
        report["rejections"][label] = {"status": status, "response": response}

    def measured_approval(path, request):
        offset = len(calls)
        before = pg_snapshot(sql)
        with pause_at_receiver(gate), trace_file(profile):
            then = time.perf_counter_ns()
            queued = must(api, "editor", "POST", advance(path), request, 202)
            accepted_ns = time.perf_counter_ns() - then
            assert gate["entered"].wait(25), "approved context did not reach the receiver"
            receiver_ns = time.perf_counter_ns() - then
            phases, events = trace(profile)
            after = pg_snapshot(sql)
        ledger = completion(api, p, queued, {"succeeded"})
        frame = check_wire(ledger, calls, offset)
        measured = {
            "accepted_ns": accepted_ns, "receiver_ns": receiver_ns, "phases": phases, "events": events,
            "postgres": pg_delta(before, after, block_size), "input_tokens": ledger["capacity"]["input_tokens"],
            "effective_message_bytes": len(ledger["effective_messages_utf8"].encode()),
            "http_request_bytes": len(frame["request_utf8"].encode()),
        }
        assert measured["postgres"]["totals"]["calls"] > 0
        assert phases["blob_read"]["bytes"] > 0 and phases["work_view"]["count"] >= 1
        return ledger, frame, measured, queued

    path, initial, initial_wire = start("a09-progressive", TASK)
    assert step(initial) == {"action": "read", "handles": ["h1"]}
    listing = projection(initial)["candidates"]
    assert [(x["handle"], x["body_availability"], x["delivery"]) for x in listing] == [
        ("h1", "bounded_range", "partial"), ("h2", "locator_only", "none")]
    assert listing[0]["source"]["range"] == full_pin["range"] and listing[0]["original_bytes"] == len(ORIGINAL)
    assert listing[0]["covered_ranges"] == [{"start": BOUNDS[0], "end": FIRST_RANGE[0]}]
    assert listing[1]["source"]["version"] == 2 and listing[1]["source"]["original_sha256"] == sha(NEW_VERSION)
    assert [x["content"].encode() for x in source_messages(initial["effective_messages"])] == [PREVIEW]
    report["initial"] = {"ledger": initial, "wire": initial_wire, "approved_catalog": approved, "preview": preview}

    requested = body(path, initial, confirm_range(*FIRST_RANGE))
    if legacy_binary:
        old = Service(legacy_binary, app.env)
        count = len(calls)
        try:
            old_api = Client(old.start(), api.tokens)
            old_payload = {key: value for key, value in requested.items() if key != "confirm_read"}
            status, response = old_api.request("editor", "POST", advance(path), old_payload)
            assert status == 409 and response.get("reason") == "feedback_disabled", (status, response)
            assert len(calls) == count
            assert must(api, "editor", "GET", path)["revision"] == requested["revision"]
            report["legacy_writer_guard"] = {"status": status, "response": response, "receiver_requests": 0}
        finally:
            old.kill()
    else:
        report["legacy_writer_guard"] = {"status": "not_run"}
    reject("missing_confirmation", path, {k: v for k, v in requested.items() if k != "confirm_read"})
    reject("foreign_actor", path, requested, (403, 404), "outside")
    reject("wrong_owner", path, requested, (403, 404), "owner")
    reject("stale_revision", path, requested | {"revision": requested["revision"] - 1})
    reject("wrong_proposal", path, body(path, initial | {"id": initial["id"] + 100}, confirm_range(*FIRST_RANGE)))
    reject("unproposed_handle", path, body(path, initial, confirm_range(0, 1, handle="h2", version=2, data=NEW_VERSION)))
    reject("wrong_version", path, body(path, initial, confirm_range(*FIRST_RANGE, version=2)))
    reject("wrong_digest", path, body(path, initial, confirm_range(*FIRST_RANGE) | {"original_sha256": "0" * 64}))
    reject("outside_approved_range", path, body(path, initial, confirm_range(FIRST_RANGE[0], len(ORIGINAL))))
    reject("utf8_boundary", path, body(path, initial, confirm_range(FIRST_RANGE[0] + 1, FIRST_RANGE[1])))
    reject("overlap_preview", path, body(path, initial, confirm_range(BOUNDS[0], FIRST_RANGE[1])))

    blob = blobs / sha(ORIGINAL)[:2] / (sha(ORIGINAL) + ".blob")
    assert blob.read_bytes() == ORIGINAL
    parked = blob.with_suffix(".parked")
    blob.rename(parked)
    try:
        reject("missing_original", path, requested, (409,), reason="feedback_original_missing")
    finally:
        parked.rename(blob)
    blob.write_bytes(b"X" + ORIGINAL[1:])
    try:
        reject("corrupted_original", path, requested, (409,), reason="feedback_source_integrity")
    finally:
        blob.write_bytes(ORIGINAL)

    assert must(api, "editor", "GET", path)["revision"] == requested["revision"]
    first, wire1, metrics1, queued1 = measured_approval(path, requested)
    receipt1, messages1 = receipt_source(first, FIRST_RANGE, 2, ORIGINAL)
    assert receipt1["id"] == str(aid)
    assert [m["content"].encode() for m in messages1] == [PREVIEW, FIRST]
    assert projection(first)["candidates"][0]["delivery"] == "partial"
    assert step(first) == {"action": "read", "handles": ["h1"]}
    offset = len(calls)
    replay = must(api, "editor", "POST", advance(path), requested, 202)
    assert replay["invocation_id"] == queued1["invocation_id"] and len(calls) == offset
    same_key_changed_range = body(path, initial, confirm_range(*SECOND_RANGE)) | {"revision": requested["revision"]}
    reject("changed_same_request_key", path, same_key_changed_range)
    reject("stale_proposal_after_approval", path, body(path, initial, confirm_range(*SECOND_RANGE), key="stale-turn"))
    reject("already_delivered", path, body(path, first, confirm_range(*FIRST_RANGE), key="already-delivered"))
    reject("overlap_delivered", path, body(path, first, confirm_range(FIRST_RANGE[0], SECOND_RANGE[1]), key="overlap"))

    approved_second = body(path, first, confirm_range(*SECOND_RANGE), key="next-confirmed")
    app.kill()
    api.base = app.start()
    typed.base = api.base.replace("/v1/projects", "/v2/projects")
    resumed = must(api, "editor", "GET", p + f"/invocations/{first['id']}")
    assert resumed["input_sha256"] == first["input_sha256"]
    assert resumed["effective_messages_utf8"] == first["effective_messages_utf8"]
    assert step(resumed) == step(first)
    assert must(api, "editor", "GET", path)["revision"] == approved_second["revision"]
    report["restart"] = {"proposal_invocation_id": first["id"], "revision": approved_second["revision"],
                         "input_sha256": resumed["input_sha256"], "effective_messages_unchanged": True}
    second, wire2, metrics2, _ = measured_approval(path, approved_second)
    receipt2, messages2 = receipt_source(second, SECOND_RANGE, 3, ORIGINAL)
    assert receipt2["id"] == receipt1["id"]
    assert [m["content"].encode() for m in messages2] == [PREVIEW, FIRST, SECOND]
    assert projection(second)["candidates"][0]["delivery"] == "complete"
    assert "read" not in projection(second)["available_actions"]
    assert step(second)["result"]["citations"] == [2, 3]
    unchanged = must(api, "editor", "GET", p + f"/invocations/{first['id']}")
    assert unchanged["input_sha256"] == first["input_sha256"] and unchanged["effective_messages"] == first["effective_messages"]
    for done in (first, second):
        assert SUFFIX.decode().strip() not in done["effective_messages_utf8"]
        assert NEW_VERSION.decode() not in done["effective_messages_utf8"]
    for metrics, delivered in ((metrics1, FIRST), (metrics2, SECOND)):
        metrics["new_approved_excerpt_bytes"] = len(delivered)
    report["advances"] = [
        {"ledger": first, "wire": wire1, "measurement": metrics1},
        {"ledger": second, "wire": wire2, "measurement": metrics2},
    ]

    lp, loc, _ = start("a09-locator", LOCATOR_TASK, empty)
    assert step(loc) == {"action": "read", "handles": ["h2"]}
    assert projection(loc)["candidates"][1]["body_availability"] == "locator_only"
    assert not list(source_messages(loc["effective_messages"]))
    reject("locator_is_not_readable_body", lp, body(lp, loc, confirm_range(0, 1, handle="h2", version=2, data=NEW_VERSION)))

    overflow = artifact("large", LARGE)
    large_catalog = freeze(typed, p, [pin("artifact", overflow, "appendix", LARGE)])
    cap_path, cap_initial, _ = start("a09-capacity", CAPACITY_TASK, empty, large_catalog)
    request = body(cap_path, cap_initial, confirm_range(0, len(LARGE), data=LARGE))
    offset = len(calls)
    got = must(api, "editor", "POST", advance(cap_path), request, 202)
    rejected = completion(api, p, got, {"input_rejected"})
    assert rejected["capacity_status"] == "budget_exceeded"
    assert rejected["capacity"]["input_tokens"] > rejected["capacity"]["available_input_tokens"]
    assert len(calls) == offset and not rejected.get("wire_request_sha256")
    report["capacity_rejected"] = {"ledger": rejected, "receiver_requests": 0}

    legacy_catalog = freeze(typed, p, [full_pin])
    legacy_path, legacy_initial, _ = start("a09-legacy", LEGACY_TASK, empty, legacy_catalog, "feedback")
    assert step(legacy_initial) == {"action": "read", "handles": ["h1"]}
    legacy_body = dict(request_key="legacy-without-confirm", revision=must(api, "editor", "GET", legacy_path)["revision"])
    offset = len(calls)
    accepted = must(api, "editor", "POST", advance(legacy_path), legacy_body, 202)
    legacy_done = completion(api, p, accepted, {"succeeded"})
    check_wire(legacy_done, calls, offset)
    assert projection(legacy_done)["tool_result"]["read_handles"] == ["h1"]
    assert "confirmed_ranges" not in projection(legacy_done)["tool_result"]
    assert list(source_messages(legacy_done["effective_messages"]))[-1]["content"].encode() == ORIGINAL[BOUNDS[0]:BOUNDS[1]]
    report["legacy"] = {"invocation_id": legacy_done["id"], "wire_sha256": legacy_done["wire_request_sha256"]}

    revoked_path, rev, _ = start("a09-revoke", TASK, empty)
    formerly = body(revoked_path, rev, confirm_range(*FIRST_RANGE))
    must(api, "owner", "PUT", p + "/members", {"member": "editor", "role": "viewer"}, 204)
    reject("revoked_editor", revoked_path, formerly, (403, 404))
    must(api, "owner", "PUT", p + "/members", {"member": "editor", "role": "editor"}, 204)
    reject("old_epoch_after_regrant", revoked_path, formerly, (403, 404))
    assert sql("SELECT count(*) FROM executions") == execution_count
    assert all(frame["mode"] in ("fixture", "pause_fixture") for frame in calls)
    report.update(receiver_requests=len(calls), real_model_generations=0, tool_executions=0)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--legacy-server", type=Path, help="A08 baseline service binary")
    args = parser.parse_args()
    if args.out.exists():
        parser.error(f"output already exists: {args.out}")
    if args.legacy_server and (not args.legacy_server.is_absolute() or not args.legacy_server.is_file()):
        parser.error("--legacy-server must name an existing absolute path")
    args.out.parent.mkdir(parents=True, exist_ok=True)
    report = {"status": "unverified", "mode": MODE, "window": WINDOW, "rejections": {},
              "measurement_scope": "isolated SQL deltas and inclusive Go phases through deterministic receiver arrival"}
    try:
        with TemporaryDirectory(prefix="a09-progressive-", dir="/tmp") as folder:
            temp = Path(folder)
            pg = temp / "pg"
            pg.mkdir()
            binary = build_probe(temp)
            with private_database(pg) as (dsn, sql, _, _, _):
                binary, env, tokens = environment(temp, dsn, binary)
                sql("CREATE EXTENSION pg_stat_statements")
                base_env = {"AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES", "AEGIS_WORKERS"}
                env = {key: val for key, val in env.items()
                       if (key in base_env or not key.startswith("AEGIS_")) and not key.upper().endswith("_API_KEY")}
                blobs = temp / "blobs"
                blobs.mkdir(mode=0o700)
                profile = temp / "phase.jsonl"
                with local_server(args.server.resolve(), args.model.resolve(), WINDOW) as native:
                    with recording_relay(native, fixture) as (endpoint, calls, gate, _):
                        gate["mode"] = "fixture"
                        capacity = write_contract(temp / "capacity.json", endpoint, args.server, args.model,
                                                  reserve=700, context_window=WINDOW)
                        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                                   AEGIS_BLOB_DIR=str(blobs), AEGIS_MODEL_CAPACITY_FILE=str(capacity),
                                   **{PROFILE_ENV: str(profile)})
                        app = Service(binary, env)
                        try:
                            exercise(Client(app.start(), tokens), app, args.legacy_server, sql, profile, blobs,
                                     calls, gate, report)
                        finally:
                            app.kill()
        report["status"] = "passed"
        print(f"PASS A09 progressive confirmation, two measured reads and {len(report['rejections'])} rejections")
    except Exception as failure:
        report.update(status="failed", failure=repr(failure))
        raise
    finally:
        save(args.out, report)


if __name__ == "__main__":
    main()
