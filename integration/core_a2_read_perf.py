#!/usr/bin/env python3
"""Real PostgreSQL/HTTP provenance-read regression and paired A/B benchmark.

Both binaries are built from the frozen Core-A.1 commit (schema 7); the treatment
copy differs only in internal/server/core_retrieval.go. One immutable snapshot is
read through both services, so the source set and captured versions are identical.
"""
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from datetime import datetime, timezone
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import platform
import random
import re
import secrets
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.request

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0, str(HERE))
from context_core_a_resources import private_database, Sampler, stats_snapshot, diff_stats

BASELINE = "88dcca7"
DEFAULT_OUT = ROOT / "docs/verification/core-a2/read-perf/isolated"
MATERIALS = 100
PAGE = 10
ROUNDS = 3
PER_CELL = 25
CONCURRENCY = (1, 4)


def run(args, **kw):
    try:
        if "stdout" in kw:
            return subprocess.run(args, check=True, **kw)
        return subprocess.run(args, check=True, text=True, capture_output=True, **kw)
    except subprocess.CalledProcessError as exc:
        if exc.stdout:
            print(exc.stdout, file=sys.stderr)
        if exc.stderr:
            print(exc.stderr, file=sys.stderr)
        raise


def build_copy(src, target, treatment=False):
    target.mkdir(parents=True)
    with tempfile.NamedTemporaryFile(dir=target.parent, suffix=".tar") as archive:
        run(["git", "archive", "--format=tar", BASELINE], cwd=ROOT, stdout=archive)
        archive.flush()
        with tarfile.open(archive.name) as tar:
            tar.extractall(target, filter="data")
    if treatment:
        shutil.copy2(src / "internal/server/core_retrieval.go", target / "internal/server/core_retrieval.go")
    binary = target / "aegis"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=target)
    return binary


def api(base, token, method, path, payload=None, expected=(200,)):
    data = None if payload is None else json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode()
    req = urllib.request.Request(base + path, data=data, method=method, headers={
        "Authorization": "Bearer " + token, "Content-Type": "application/json"})
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(req, timeout=30)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        raw = response.read()
        parsed = json.loads(raw) if raw else None
        if response.status not in expected:
            raise RuntimeError(f"HTTP {method} {path}: {response.status}: {parsed}")
        return parsed, raw, response.status


@contextmanager
def service(binary, env):
    proc = subprocess.Popen([binary, "serve"], env=env, stderr=subprocess.PIPE, text=True)
    line = proc.stderr.readline()
    match = re.search(r"listening on (127\.0\.0\.1:\d+)", line)
    if not match:
        proc.kill()
        raise RuntimeError(f"service did not start: {line}")
    try:
        yield "http://" + match[1] + "/v1/projects", proc.pid
    finally:
        proc.kill()
        proc.wait(timeout=10)
        proc.stderr.close()


def read_page(base, token, project, snapshot, ordinal, after, limit=PAGE):
    path = f"/{project}/context-snapshots/{snapshot}/items/{ordinal}/sources?after={after}&limit={limit}"
    parsed, raw, _ = api(base, token, "GET", path)
    return parsed, raw


def read_all(base, token, project, snapshot, ordinal):
    values, pages, payload_bytes, after = [], [], 0, 0
    while True:
        page, raw = read_page(base, token, project, snapshot, ordinal, after)
        pages.append({"after": after, "count": len(page["items"]), "response_bytes": len(raw),
                      "next_after": page.get("next_after")})
        payload_bytes += len(raw)
        values.extend(page["items"])
        next_after = page.get("next_after")
        if next_after is None:
            break
        if not isinstance(next_after, int) or next_after <= after:
            raise AssertionError(("non-advancing cursor", after, next_after))
        after = next_after
        if len(pages) > MATERIALS + 1:
            raise AssertionError("page limit guard exceeded")
    return values, pages, payload_bytes


def canonical(records):
    return json.dumps(records, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()


def qtile(values, q):
    values = sorted(values)
    return values[math.ceil(len(values) * q / 100) - 1]


def export_stream(project, snapshot, ordinal, records):
    lines = [json.dumps({"contract": "core-a2-snapshot-provenance.v1", "project": project,
                         "snapshot": snapshot, "ordinal": ordinal, "position": i + 1,
                         **record}, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
             for i, record in enumerate(records)]
    return ("\n".join(lines) + "\n").encode("utf-8")


def benchmark_action(kind, base, token, project, snapshot, ordinal, request_id,
                     prepare_request=None, request_key=None, after=0):
    start = time.perf_counter_ns()
    if kind == "prepare":
        payload = dict(prepare_request, request_key=request_key)
        receipt, raw, _ = api(base, token, "POST", f"/{project}/context-snapshots", payload, (201,))
        stable = {"state": receipt["state"], "selected_count": receipt["selected_count"],
                  "retrieval_policy_version": receipt.get("retrieval_policy_version", 1),
                  "budget": receipt.get("budget")}
        return {"request_id": request_id, "snapshot_id": str(receipt["id"]), "receipt": stable,
                "response_bytes": len(raw), "request_count": 1, "records": receipt["selected_count"],
                "payload_bytes": len(canonical(stable)),
                "result_sha256": hashlib.sha256(canonical(stable)).hexdigest(),
                "latency_ms": (time.perf_counter_ns()-start)/1e6}
    if kind == "single_page":
        page, raw = read_page(base, token, project, snapshot, ordinal, after, PAGE)
        record_bytes = canonical(page["items"])
        return {"request_id": request_id, "response_bytes": len(raw), "request_count": 1,
                "records": len(page["items"]), "pages": 1, "next_after": page.get("next_after"),
                "result_sha256": hashlib.sha256(record_bytes).hexdigest(),
                "payload_bytes": len(record_bytes), "latency_ms": (time.perf_counter_ns()-start)/1e6}
    records, pages, response_bytes = read_all(base, token, project, snapshot, ordinal)
    record_bytes = canonical(records)
    result = {"request_id": request_id, "response_bytes": response_bytes,
              "request_count": len(pages), "records": len(records), "pages": len(pages),
              "result_sha256": hashlib.sha256(record_bytes).hexdigest(),
              "payload_bytes": len(record_bytes), "latency_ms": (time.perf_counter_ns()-start)/1e6}
    if kind == "audit_export":
        stream = export_stream(project, snapshot, ordinal, records)
        result.update(export_bytes=len(stream), export_sha256=hashlib.sha256(stream).hexdigest())
    return result


def provenance_sql_snapshot(sql):
    statement = """SELECT coalesce(json_agg(json_build_object('queryid',queryid::text,'query',query,
      'calls',calls,'total_exec_time',total_exec_time)),'[]'::json)::text
      FROM pg_stat_statements WHERE query ~* '^SELECT' AND query ILIKE '%context_snapshot_items%'
      AND query ILIKE '%material_members%'"""
    return {row["queryid"]: row for row in json.loads(sql(statement))}


def provenance_sql_delta(before, after):
    result = []
    for queryid, row in after.items():
        previous = before.get(queryid, {})
        calls = int(row["calls"] - previous.get("calls", 0))
        elapsed = row["total_exec_time"] - previous.get("total_exec_time", 0)
        if not calls:
            continue
        query = row["query"].lower()
        if "lateral unnest" in query and "left join" in query and "select i.source_ref" in query:
            category = "treatment_combined_page_query"
        elif "lateral unnest" in query and "select m.id" in query:
            category = "baseline_member_page_query"
        elif "select source_ref" in query and "coalesce(cardinality(material_members)" in query:
            category = "baseline_membership_count_query"
        else:
            category = "other_snapshot_material_members_select"
        result.append({"queryid": queryid, "category": category, "calls": calls,
                       "total_exec_time_ms": elapsed, "query": row["query"]})
    return result


def main(out):
    out.mkdir(parents=True, exist_ok=True)
    report = {
        "benchmark": "Core-A.2 provenance page reads; old two-query route vs one-query route",
        "started_utc": datetime.now(timezone.utc).isoformat(),
        "baseline_commit": BASELINE, "schema": 7,
        "treatment_diff_scope": ["internal/server/core_retrieval.go"],
        "round_order": "paired request schedule alternates old/new first by round and shuffles fixed request ids with a recorded seed",
        "percentiles": "nearest-rank; per-request end-to-end HTTP latency including connection setup",
        "cells": [], "checks": {},
        "environment": {"python": platform.python_version(), "platform": platform.platform(),
                        "go": run(["go", "version"]).stdout.strip()},
    }
    with tempfile.TemporaryDirectory(prefix="aegis-a2-read-", dir="/tmp") as td:
        tmp = Path(td)
        with private_database(tmp) as (dsn, sql, _start, _stop, pg_pidfile):
            report["environment"]["postgres"] = sql("SHOW server_version")
            base_dir, opt_dir = tmp / "baseline", tmp / "treatment"
            old_binary = build_copy(ROOT, base_dir)
            new_binary = build_copy(ROOT, opt_dir, treatment=True)
            tokens = {actor: secrets.token_urlsafe(32) for actor in ("owner", "editor", "outsider")}
            identities = tmp / "identities.json"
            identities.write_text(json.dumps({k: hashlib.sha256(v.encode()).hexdigest() for k, v in tokens.items()}))
            env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identities),
                       AEGIS_ADDR="127.0.0.1:0", AEGIS_WORKERS="0")
            run([old_binary, "migrate"], env=env)
            sql("CREATE EXTENSION pg_stat_statements")
            with service(old_binary, env) as (old, old_pid), service(new_binary, env) as (new, new_pid):
                created, _, _ = api(old, tokens["owner"], "POST", "", {"name": "A2 provenance fixture"}, (201,))
                project = str(created["id"])
                for actor, role in (("editor", "editor"), ("outsider", "viewer")):
                    api(old, tokens["owner"], "PUT", f"/{project}/members", {"member": actor, "role": role}, (204,))
                body = "Core-A2 immutable duplicate-source fixture\n" + ("evidence-" * 30)
                digest = hashlib.sha256(body.encode()).hexdigest()
                refs = []
                for i in range(MATERIALS):
                    material, _, _ = api(old, tokens["editor"], "POST", f"/{project}/materials",
                                         {"name": f"Provenance fixture {i:03d}", "body": body}, (201,))
                    refs.append({"kind": "material", "id": str(material["id"]), "sha256": digest})
                request = {"contract_version": 1, "request_key": "core-a2-read-perf", "query": "immutable duplicate source",
                           "source_refs": refs, "purpose": "material_qa", "retrieval_policy_version": 3,
                           "model_profile_ref": {"key": "mock-doc", "version": 1}}
                receipt, _, _ = api(old, tokens["editor"], "POST", f"/{project}/context-snapshots", request, (201,))
                snapshot = str(receipt["id"])
                items, _, _ = api(old, tokens["editor"], "GET", f"/{project}/context-snapshots/{snapshot}/items?limit=100")
                group = next((x for x in items["items"] if x.get("group_size", 1) > 1), None)
                if not group or group["group_size"] != MATERIALS:
                    raise AssertionError(("expected one captured group", items))
                ordinal = int(group["ordinal"])
                report["fixture"] = {"project": project, "snapshot": snapshot, "ordinal": ordinal,
                                     "materials": MATERIALS, "group_size": group["group_size"],
                                     "source_digest": group["original_sha256"], "version_basis": "source_ref ids and digest frozen in one prepared snapshot"}

                # Preparation, first-page-only browsing, full read and export validation.
                one_old, one_new = read_page(old, tokens["editor"], project, snapshot, ordinal, 0, PAGE), read_page(new, tokens["editor"], project, snapshot, ordinal, 0, PAGE)
                if one_old[0] != one_new[0]:
                    raise AssertionError("old/new first-page JSON differs")
                old_records, old_pages, old_bytes = read_all(old, tokens["editor"], project, snapshot, ordinal)
                new_records, new_pages, new_bytes = read_all(new, tokens["editor"], project, snapshot, ordinal)
                if canonical(old_records) != canonical(new_records) or len(new_records) != MATERIALS:
                    raise AssertionError("complete-read identity/order/digest mismatch")
                expected_ids = [r["id"] for r in refs]
                actual_ids = [r["source_ref"]["id"] for r in new_records]
                if actual_ids != expected_ids or any(r["original_sha256"] != digest for r in new_records):
                    raise AssertionError("fixed version or captured order changed")
                report["checks"].update(prepare_state=receipt["state"], selected_group_count=len(items["items"]),
                    first_page_equal=True, first_page_items=len(one_new[0]["items"]), full_read_equal=True,
                    full_read_source_count=len(new_records), full_read_page_count=len(new_pages),
                    full_read_envelope_bytes_old=old_bytes, full_read_envelope_bytes_new=new_bytes,
                    canonical_record_bytes=len(canonical(new_records)), identity_order_and_digest_equal=True)
                # A reusable client-side snapshot provenance export: one canonical JSON record per source.
                export = out / "snapshot-provenance.jsonl"
                lines = [json.dumps({"contract": "core-a2-snapshot-provenance.v1", "project": project,
                                     "snapshot": snapshot, "ordinal": ordinal, "position": i + 1,
                                     **record}, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
                         for i, record in enumerate(new_records)]
                export.write_text("\n".join(lines) + "\n", encoding="utf-8")
                export_bytes = export.read_bytes()
                reparsed = [json.loads(line) for line in export_bytes.splitlines()]
                if len(reparsed) != MATERIALS or [x["source_ref"]["id"] for x in reparsed] != expected_ids:
                    raise AssertionError("provenance export did not round-trip")
                report["checks"].update(export_path=export.name, export_records=len(reparsed),
                                        export_bytes=len(export_bytes), export_sha256=hashlib.sha256(export_bytes).hexdigest(),
                                        export_roundtrip=True)

                # A fixed singleton still emits its one source on page one and
                # terminates without a cursor. Large offsets are empty pages;
                # they must not overflow a PostgreSQL int cast.
                single_body = "Unique singleton-source fixture only; token " + secrets.token_hex(6)
                single_material, _, _ = api(old, tokens["editor"], "POST", f"/{project}/materials",
                                             {"name": "Unique singleton fixture", "body": single_body}, (201,))
                single_ref = {"kind": "material", "id": str(single_material["id"]),
                              "sha256": hashlib.sha256(single_body.encode()).hexdigest()}
                single_request = dict(request, request_key="core-a2-read-single", source_refs=[single_ref],
                                      query=single_body.split()[-1])
                single_receipt, _, _ = api(old, tokens["editor"], "POST", f"/{project}/context-snapshots", single_request, (201,))
                single_items, _, _ = api(old, tokens["editor"], "GET", f"/{project}/context-snapshots/{single_receipt['id']}/items?limit=100")
                single_ordinal = int(single_items["items"][0]["ordinal"])
                single_page_old, _ = read_page(old, tokens["editor"], project, str(single_receipt["id"]), single_ordinal, 0, 1)
                single_page_new, _ = read_page(new, tokens["editor"], project, str(single_receipt["id"]), single_ordinal, 0, 1)
                if (single_page_old != single_page_new or len(single_page_new["items"]) != 1
                        or single_page_new.get("next_after") is not None):
                    raise AssertionError(("singleton source was not a terminating one-item page", single_page_old, single_page_new))
                # Model the legacy inline-source shape in the disposable test
                # DB: historic snapshots have no captured material_members array.
                sql(f"BEGIN; SET LOCAL session_replication_role=replica; UPDATE context_snapshot_items SET material_members=NULL WHERE project_id={int(project)} AND snapshot_id={int(single_receipt['id'])} AND ordinal={single_ordinal}; COMMIT")
                legacy_single_old, _ = read_page(old, tokens["editor"], project, str(single_receipt["id"]), single_ordinal, 0, 1)
                legacy_single_new, _ = read_page(new, tokens["editor"], project, str(single_receipt["id"]), single_ordinal, 0, 1)
                if legacy_single_old != legacy_single_new or len(legacy_single_new["items"]) != 1:
                    raise AssertionError(("legacy inline source mismatch", legacy_single_old, legacy_single_new))
                legacy_large_cursor = {}
                for which, base in (("old", old), ("new", new)):
                    empty, _, status = api(base, tokens["editor"], "GET",
                        f"/{project}/context-snapshots/{single_receipt['id']}/items/{single_ordinal}/sources?after=9223372036854775807&limit=1")
                    if status != 200 or empty["items"] or empty.get("next_after") is not None:
                        raise AssertionError(("legacy null-member cursor failed", which, status, empty))
                    legacy_large_cursor[which] = status
                huge_cursor_results = {}
                for cursor in (2147483647, 9223372036854775807):
                    response, _, status = api(new, tokens["editor"], "GET",
                        f"/{project}/context-snapshots/{snapshot}/items/{ordinal}/sources?after={cursor}&limit=1")
                    if status != 200 or response["items"] or response.get("next_after") is not None:
                        raise AssertionError(("large cursor must be a valid empty page", cursor, response))
                    huge_cursor_results[str(cursor)] = status
                missing, _, missing_status = api(new, tokens["editor"], "GET",
                    f"/{project}/context-snapshots/{snapshot}/items/2147483647/sources?after=0&limit=1", expected=(404,))
                report["checks"].update(singleton_page_terminates=True, singleton_source_count=len(single_page_new["items"]),
                                        legacy_null_members_match=True, legacy_null_members_max_cursor_status=legacy_large_cursor,
                                        large_cursor_empty_status=huge_cursor_results, missing_ordinal_status=missing_status)

                # Cross-project and membership-generation revocation must fail closed.
                foreign, _, _ = api(old, tokens["owner"], "POST", "", {"name": "Separate project"}, (201,))
                api(old, tokens["owner"], "PUT", f"/{foreign['id']}/members", {"member": "editor", "role": "viewer"}, (204,))
                cross, _, cross_status = api(new, tokens["editor"], "GET",
                    f"/{foreign['id']}/context-snapshots/{snapshot}/items/{ordinal}/sources?after=0&limit=1", expected=(403, 404))
                sql(f"DELETE FROM members WHERE project_id={int(project)} AND actor='editor'")
                revoked, _, revoke_status = api(new, tokens["editor"], "GET",
                    f"/{project}/context-snapshots/{snapshot}/items/{ordinal}/sources?after=0&limit=1", expected=(403, 404))
                report["checks"].update(cross_project_denied=True, cross_project_status=cross_status,
                                        revoked_generation_denied=True, revocation_status=revoke_status)

                # Compare preparation on two fresh snapshots, then read both
                # through both servers. Reads in all measured cells use one
                # immutable owner snapshot shared by old and treatment.
                perf_request_old = dict(request, request_key="core-a2-read-validation-old")
                perf_request_new = dict(request, request_key="core-a2-read-validation-new")
                old_receipt, _, _ = api(old, tokens["owner"], "POST", f"/{project}/context-snapshots", perf_request_old, (201,))
                new_receipt, _, _ = api(new, tokens["owner"], "POST", f"/{project}/context-snapshots", perf_request_new, (201,))
                perf_snapshot = str(old_receipt["id"])
                perf_items_old, _, _ = api(old, tokens["owner"], "GET", f"/{project}/context-snapshots/{old_receipt['id']}/items?limit=100")
                perf_items_new, _, _ = api(new, tokens["owner"], "GET", f"/{project}/context-snapshots/{new_receipt['id']}/items?limit=100")
                if canonical(perf_items_old["items"]) != canonical(perf_items_new["items"]):
                    raise AssertionError("old/new prepare results differ")
                perf_group = next(x for x in perf_items_old["items"] if x.get("group_size", 1) > 1)
                perf_group_new = next(x for x in perf_items_new["items"] if x.get("group_size", 1) > 1)
                perf_ordinal = int(perf_group["ordinal"])
                perf_ordinal_new = int(perf_group_new["ordinal"])
                if perf_ordinal != perf_ordinal_new:
                    raise AssertionError("prepare ordinal order differs")
                prep_old_sources, _, _ = read_all(old, tokens["owner"], project, str(old_receipt["id"]), perf_ordinal)
                prep_new_sources, _, _ = read_all(new, tokens["owner"], project, str(new_receipt["id"]), perf_ordinal_new)
                if canonical(prep_old_sources) != canonical(prep_new_sources):
                    raise AssertionError("prepare snapshot provenance differs")
                report["checks"].update(old_new_prepare_items_equal=True, old_new_prepare_sources_equal=True,
                                        old_prepare_snapshot=str(old_receipt["id"]), new_prepare_snapshot=str(new_receipt["id"]))
                warm_old, _ = read_page(old, tokens["owner"], project, perf_snapshot, perf_ordinal, 0, PAGE)
                warm_new, _ = read_page(new, tokens["owner"], project, perf_snapshot, perf_ordinal, 0, PAGE)
                if warm_old != warm_new:
                    raise AssertionError("warm-up route response mismatch")

                # Each old/new path gets an isolated timing cell using identical
                # request ids and source data. First-path order rotates per round.
                # Timed POSTs use fresh keys; cached replays are excluded.
                kinds = ("prepare", "single_page", "complete_read", "audit_export")
                all_samples = {kind: {"old": [], "new": []} for kind in kinds}
                all_cells = []
                for kind in kinds:
                    for conc in CONCURRENCY:
                        for round_no in (1, 2, 3):
                            request_ids = list(range(PER_CELL))
                            seed = 711 + (sum(map(ord, kind)) * 13) + conc * 100 + round_no
                            random.Random(seed).shuffle(request_ids)
                            first = "old" if round_no % 2 else "new"
                            second = "new" if first == "old" else "old"
                            by_pair = {}
                            for path in (first, second):
                                base = old if path == "old" else new
                                begin = time.perf_counter()
                                before = stats_snapshot(sql)
                                source_sql_before = provenance_sql_snapshot(sql)
                                sampler = Sampler({path+"_go": old_pid if path == "old" else new_pid,
                                                   "pg": int(pg_pidfile.read_text().splitlines()[0])})
                                sampler.start()

                                def call(seq, which=path, server=base):
                                    request_key = f"a2-read-perf-{kind}-{conc}-{round_no}-{seq}-{which}"
                                    return benchmark_action(kind, server, tokens["owner"], project, perf_snapshot,
                                        perf_ordinal, seq, prepare_request=request, request_key=request_key,
                                        after=(seq % (MATERIALS // PAGE)) * PAGE)

                                try:
                                    with ThreadPoolExecutor(max_workers=conc) as pool:
                                        rows = list(pool.map(call, request_ids))
                                finally:
                                    resources = sampler.finish()
                                elapsed = time.perf_counter() - begin
                                pg_delta = diff_stats(before, stats_snapshot(sql))
                                source_sql_delta = provenance_sql_delta(source_sql_before, provenance_sql_snapshot(sql))
                                for row in rows:
                                    seq = row["request_id"]
                                    row.update(path=path, kind=kind, concurrency=conc, round=round_no, seed=seed,
                                               request_key=(f"a2-read-perf-{kind}-{conc}-{round_no}-{seq}-{path}" if kind == "prepare" else None))
                                    all_samples[kind][path].append(row)
                                    by_pair.setdefault(seq, {})[path] = row
                                source_categories = (("baseline_membership_count_query", "baseline_member_page_query")
                                                     if path == "old" else ("treatment_combined_page_query",))
                                cell = {"kind": kind, "path": path, "concurrency": conc, "round": round_no,
                                        "first_path": first, "seed": seed, "requests": len(rows),
                                        "elapsed_s": elapsed, "throughput_qps": len(rows) / elapsed,
                                        "resources": resources, "pg": pg_delta, "source_sql": source_sql_delta,
                                        "source_query_calls": sum(x["calls"] for x in source_sql_delta if x["category"] in source_categories)}
                                cell.update(p50_ms=qtile([x["latency_ms"] for x in rows], 50),
                                            p95_ms=qtile([x["latency_ms"] for x in rows], 95),
                                            p99_ms=qtile([x["latency_ms"] for x in rows], 99),
                                            mean_http_response_bytes=sum(x["response_bytes"] for x in rows)//len(rows),
                                            mean_result_payload_bytes=sum(x.get("payload_bytes", x["response_bytes"]) for x in rows)//len(rows),
                                            mean_http_requests_per_operation=sum(x["request_count"] for x in rows)/len(rows))
                                all_cells.append(cell)
                            pairs_equal = all(pair["old"]["result_sha256"] == pair["new"]["result_sha256"] for pair in by_pair.values())
                            if not pairs_equal:
                                raise AssertionError(f"paired {kind} result digest differs")
                            if kind != "prepare" and any(pair["old"]["response_bytes"] != pair["new"]["response_bytes"] for pair in by_pair.values()):
                                raise AssertionError(f"paired {kind} response byte count differs")
                            if kind == "prepare" and any(pair["old"]["payload_bytes"] != pair["new"]["payload_bytes"] for pair in by_pair.values()):
                                raise AssertionError("paired preparation semantic payload size differs")
                            if kind == "prepare" and any(pair["old"]["receipt"] != pair["new"]["receipt"] for pair in by_pair.values()):
                                raise AssertionError("paired preparation receipt semantics differ")
                            if kind == "single_page" and any(pair["old"]["records"] != PAGE for pair in by_pair.values()):
                                raise AssertionError("single-page response count differs from the matched page")
                            if kind in ("complete_read", "audit_export") and any(pair["old"]["records"] != MATERIALS for pair in by_pair.values()):
                                raise AssertionError(f"paired {kind} record count differs from fixture")
                            for cell in all_cells[-2:]:
                                cell["paired_identity_and_bytes_equal"] = True
                report["cells"] = all_cells
                report["paths"] = {}
                for kind in kinds:
                    report["paths"][kind] = {}
                    for path in ("old", "new"):
                        vals = all_samples[kind][path]
                        path_cells = [x for x in all_cells if x["kind"] == kind and x["path"] == path]
                        report["paths"][kind][path] = {"requests": len(vals), "failures": 0,
                            "http_requests": sum(x["request_count"] for x in vals),
                            "p50_ms": qtile([x["latency_ms"] for x in vals], 50),
                            "p95_ms": qtile([x["latency_ms"] for x in vals], 95),
                            "p99_ms": qtile([x["latency_ms"] for x in vals], 99),
                            "throughput_qps": sum(x["requests"] for x in path_cells) / sum(x["elapsed_s"] for x in path_cells),
                            "mean_http_response_bytes": sum(x["response_bytes"] for x in vals) // len(vals),
                            "mean_result_payload_bytes": sum(x.get("payload_bytes", x["response_bytes"]) for x in vals) // len(vals),
                            "mean_export_bytes": (sum(x["export_bytes"] for x in vals) // len(vals) if kind == "audit_export" else None),
                            "source_query_calls": sum(x["source_query_calls"] for x in path_cells),
                            "go_peak_rss_max_bytes": max(x["resources"][path+"_go"]["peak_rss_bytes_sum"] for x in path_cells),
                            "go_proc_io_delta_sum": {key: sum(x["resources"][path+"_go"]["proc_io_delta"].get(key, 0) for x in path_cells)
                                                      for key in ("rchar", "wchar", "syscr", "syscw", "read_bytes", "write_bytes")},
                            "pg_peak_rss_max_bytes": max(x["resources"]["pg"]["peak_rss_bytes_sum"] for x in path_cells),
                            "pg_sql_calls_sum_in_path_cells": sum(x["pg"]["sql_calls"] for x in path_cells),
                            "pg_exec_time_ms_sum_in_path_cells": sum(x["pg"]["total_exec_time_ms"] for x in path_cells)}
                raw = out / "paired-raw.jsonl"
                flat = [row for kind in kinds for path in ("old", "new") for row in all_samples[kind][path]]
                raw.write_text("\n".join(json.dumps(row, sort_keys=True, separators=(",", ":")) for row in flat) + "\n", encoding="utf-8")
                report["raw_samples"] = {"path": raw.name, "records": len(flat), "sha256": hashlib.sha256(raw.read_bytes()).hexdigest()}
                # Final client-side export artifact is byte-for-byte reproducible from the same snapshot.
                measured_records, _, _ = read_all(new, tokens["owner"], project, perf_snapshot, perf_ordinal)
                export = out / "snapshot-provenance.jsonl"
                export.write_bytes(export_stream(project, perf_snapshot, perf_ordinal, measured_records))
                exported = export.read_bytes()
                decoded_export = [json.loads(line) for line in exported.splitlines()]
                if len(decoded_export) != MATERIALS or [x["source_ref"]["id"] for x in decoded_export] != expected_ids:
                    raise AssertionError("audit export contents or order differ from fixed snapshot")
                report["checks"].update(export_path=export.name, export_records=len(decoded_export),
                    export_bytes=len(exported), export_sha256=hashlib.sha256(exported).hexdigest(), export_roundtrip=True)
                report["completed_utc"] = datetime.now(timezone.utc).isoformat()
                report["complete"] = len(report["cells"]) == len(kinds)*len(CONCURRENCY)*ROUNDS*2
                (out / "paired-summary.json").write_text(json.dumps(report, indent=2, ensure_ascii=False)+"\n", encoding="utf-8")
                lines = [
                    "# Core-A.2 出处读取配对实测",
                    "",
                    f"完成时间：{report['completed_utc']}。基线：`{BASELINE}` / schema 7；处理版从同一归档构建，只替换 `internal/server/core_retrieval.go`。两服务共用同一临时 PostgreSQL、同一项目和固定快照。",
                    "",
                    "## 复算",
                    "",
                    "```sh",
                    "wsl -d Ubuntu -- bash work/core-a-env.sh python3 -u integration/core_a2_read_perf.py",
                    "```",
                    "",
                    "此命令重建隔离 PostgreSQL、两份二进制和测试数据，重写本目录下 JSON/JSONL 证据。历史样例短回归：`wsl -d Ubuntu -- bash work/core-a-env.sh python3 integration/context_core_a1_cases.py`（通过：旧响应形状、出处分页、摘要、固定版本、跨项目与成员代次）。Go 定向回归：`wsl -d Ubuntu -- bash work/core-a-env.sh go test -count=1 ./internal/server`。",
                    "",
                    "## 方法与限制",
                    "",
                    f"100 个同文材料形成固定出处组；每页 {PAGE} 项。准备、单页浏览、完整读取、客户端 JSONL 审计导出各自进行 3 轮、并发 1 和 4，每格每版本 {PER_CELL} 个操作；每轮 old/new 首发次序轮替，配对 ID 使用固定种子打乱。准备每次使用从未用过的 request_key，仅计首次 POST，未把幂等重放混入冷准备。读取类均读取同一个不可变 owner 快照。延迟为端到端 HTTP（含 JSON 解析和连接创建）；分位数用 nearest-rank。HTTP 响应封装字节与规范出处字节分别记录。",
                    "",
                    "old/new 按平衡顺序分开计时，每个测量格只承载一个服务版本；两服务仍共用隔离数据库。采样各格的 Go 与 PostgreSQL 进程树峰值 RSS、`/proc/<pid>/io` 增量、`pg_stat_statements` 全部 SQL 增量及出处读取 SQL 形态增量。没有清缓存；操作系统与 PostgreSQL 缓存保持自然状态。该实验只测固定 100 项出处组，不包含长稳或生产负载结论。",
                    "",
                    "## 汇总",
                    "",
                    "| 路径 | 版本 | 样本 | P50 ms | P95 ms | P99 ms | 吞吐 ops/s | HTTP 字节均值 | 结果字节均值 | 来源查询次数 | Go 峰值 RSS MiB | PG SQL 次数 |",
                    "|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|",
                ]
                for kind, path_rows in report["paths"].items():
                    for path, row in path_rows.items():
                        lines.append(f"| {kind} | {path} | {row['requests']} | {row['p50_ms']:.3f} | {row['p95_ms']:.3f} | {row['p99_ms']:.3f} | {row['throughput_qps']:.2f} | {row['mean_http_response_bytes']} | {row['mean_result_payload_bytes']} | {row['source_query_calls']} | {row['go_peak_rss_max_bytes']/2**20:.2f} | {row['pg_sql_calls_sum_in_path_cells']} |")
                lines.extend([
                    "",
                    "## 文件",
                    "",
                    "- `paired-summary.json`：每格吞吐、配对检验、P50/P95/P99、PG/进程资源和环境信息。",
                    "- `paired-raw.jsonl`：逐次操作延迟、返回字节数、出处/导出 SHA-256、轮次、并发与配对 ID。",
                    "- `snapshot-provenance.jsonl`：可复算的具名快照出处导出，每行一条来源，含项目、快照、ordinal、序号、固定 source_ref、原文摘要和名称。",
                    "",
                    "权限用例验证：有权访问另一个项目的 editor 无法用本项目快照 ID 读取来源；删除快照创建者成员后旧 generation 请求被拒；不存在 ordinal 为 404；100 项组在 `after=2147483647` 和 `MaxInt64` 返回空页；NULL material_members 旧式单来源快照末页保持旧/new 响应一致，MaxInt64 也安全返回空页。",
                    "",
                ])
                (out / "README.md").write_text("\n".join(lines), encoding="utf-8")
                print(json.dumps(report, indent=2, ensure_ascii=False))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, default=DEFAULT_OUT,
                        help="output directory (default: docs/verification/core-a2/read-perf/isolated)")
    args = parser.parse_args()
    main(args.out if args.out.is_absolute() else ROOT / args.out)
