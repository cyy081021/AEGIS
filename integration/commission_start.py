"""Run with python3 integration/commission_start.py on Linux/WSL as a non-root user.

Requires the existing integration dependencies, PostgreSQL tools, OpenSSL,
and a local Go toolchain with cached modules. All requests stay on loopback.
"""
import base64
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
from threading import Barrier
import time
from unittest.mock import patch
from urllib.parse import urlencode

from acceptance import ROOT, database, run, service
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_r1_slices import upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import observation_sources, state_from_wire, step_response
from research_acceptance import environment, prepare
from runtime_v030 import grant

TABLES = (
    "materials", "artifacts", "artifact_versions", "graph_nodes", "graph_node_versions",
    "fixed_context_snapshots", "fixed_context_source_members", "export_check_runs", "audit_events",
)


def table_counts(sql):
    counts = sql("SELECT " + ", ".join(f"(SELECT count(*) FROM {table})" for table in TABLES))
    return dict(zip(TABLES, map(int, counts.split("|")), strict=True))


def prepare_commissions(api, reader, deployment, *, prompt_version=None):
    project, _, _ = prepare(api)
    grant_scheduler(api, project)
    grant(api, project)
    for capability in ("model.invoke@1", "words@1"):
        permission(api, project, capability)
    must(api, "owner", "PUT", project + "/research-tool-grants",
         {"tool": "material-read", "actor": "editor", "enabled": True}, 204)
    config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    config.update(provider=deployment["provider"], model=deployment["model"], budget=64000,
                  goal="Review only the selected fixture documents.",
                  system="Read only the selected text and cite supplied evidence.")
    must(api, "owner", "POST", project + "/agent-configs",
         {"profile": "commission-fixture", "config": config}, 201)
    manifest = must(api, "owner", "POST", project + "/agent-manifests", {
        "profile": "commission-fixture", "version": 1, "request_key": "fixture-manifest",
        "contract_version": 2, "result_profile": "research-step",
        "provider_protocol": deployment["protocol"],
        **({"prompt_profile_version": prompt_version} if prompt_version is not None else {}),
    }, 201)
    # The newest published configuration needs a grant the editor lacks.
    # The original one must still work when explicitly chosen.
    must(api, "owner", "POST", project + "/agent-configs",
         {"profile": "needs-line-grant", "config": dict(config, capability="lines@1")}, 201)
    must(api, "owner", "POST", project + "/agent-manifests", {
        "profile": "needs-line-grant", "version": 1, "request_key": "denied-manifest",
        "contract_version": 2, "result_profile": "research-step",
        "provider_protocol": deployment["protocol"],
    }, 201)
    must(api, "owner", "POST", project + "/workflow-definitions", {
        "contract_version": 2, "key": "commission-fixture", "request_key": "fixture-definition",
        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
    }, 201)
    material = must(api, "editor", "POST", project + "/materials",
                    {"name": "Reader installation", "body": "Local read-only test reader."}, 201)["id"]
    upload(api, project, material, "program", "material-read", reader.read_bytes())
    protocol = ROOT / "internal/execution/protocols/material-read.json"
    upload(api, project, material, "protocol", "material-read-protocol", protocol.read_bytes())
    return project, int(manifest["id"])


def wait_terminal(api, project, run_id, expected="finished"):
    deadline = time.monotonic() + 40
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row["state"] == expected:
            assert len(row["invocations"]) == 1 and not row["actions"], row
            return row
        time.sleep(0.2)
    raise AssertionError(f"Commission {run_id} did not reach {expected}")


def exercise(api, project, manifest, sql, pg_log, calls):
    route = project + "/research-commissions"
    presets = must(api, "editor", "GET", route + "/presets")
    assert presets["ready"] and presets["can_include_originals"], presets
    denied, permitted = presets["manifests"]
    assert denied["blocker"] == "capability_grant_missing" and not permitted.get("blocker")
    assert int(permitted["id"]) == manifest and denied["capability"] == "lines@1"
    assert api.request("viewer", "GET", route + "/presets")[0] == 403

    def material(label):
        row = must(api, "editor", "POST", project + "/materials",
                   {"name": label, "body": f"Synthetic minutes for {label}. Follow up tomorrow."}, 201)
        return [{"material_id": int(row["id"]), "inputs": [{"kind": "body"}]}]

    def order(key, materials):
        return {"request_key": key, "goal": key, "authorization_scope": "Read selected text only.",
                "include_originals": True, "materials": materials, "manifest_id": manifest,
                "budget": {"max_model_calls": 3, "max_executions": 2, "wall_seconds": 120}}

    def submit(payload):
        return must(api, "editor", "POST", route, payload, 202)["run"]

    unavailable = order("missing-grant", material("Owner choice"))
    before = table_counts(sql)
    for explicit in (False, True):
        candidate = unavailable.copy()
        if explicit:
            candidate["manifest_id"] = int(denied["id"])
        else:
            del candidate["manifest_id"]
        error = must(api, "editor", "POST", route, candidate, 409)
        assert error["reason"] == "capability_grant_missing", error
    assert before == table_counts(sql) and not calls

    def parallel(payloads):
        gate = Barrier(len(payloads))

        def start(payload):
            gate.wait(timeout=10)
            return submit(payload)

        with ThreadPoolExecutor(max_workers=len(payloads)) as workers:
            return list(workers.map(start, payloads))

    def check_created(before, run_count, body_count):
        after = table_counts(sql)
        delta = {table: after[table] - before[table] for table in TABLES}
        assert all(delta[table] == run_count for table in
                   ("materials", "graph_nodes", "graph_node_versions", "export_check_runs")), delta
        assert delta["artifacts"] == delta["artifact_versions"] == run_count + body_count, delta

    failed = order("audit-failure", material("Audit failure"))
    before = table_counts(sql)
    # The SQL handle comes exclusively from this script's disposable cluster.
    sql("""CREATE FUNCTION reject_commission_start() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
        IF NEW.action = 'export_check.start' THEN RAISE EXCEPTION 'fixture start audit failure'; END IF;
        RETURN NEW;
      END $$;
      CREATE TRIGGER reject_commission_start BEFORE INSERT ON audit_events
        FOR EACH ROW EXECUTE FUNCTION reject_commission_start()""")
    try:
        must(api, "editor", "POST", route, failed, 500)
        log = pg_log.read_text(errors="replace")
        assert any("ERROR:" in line and "fixture start audit failure" in line for line in log.splitlines())
        after = table_counts(sql)
        assert before == after and not calls, (before, after, calls)
    finally:
        sql("DROP TRIGGER reject_commission_start ON audit_events; DROP FUNCTION reject_commission_start()")

    parent = material("Versioned attachment")[0]["material_id"]
    wrong_parent = material("Unrelated_50%")[0]["material_id"]
    _, _, foreign_artifact = prepare(api)
    text, binary = b"Follow up tomorrow.", b"bad\x00end\xff"
    artifact = must(api, "editor", "POST", project + "/artifacts", {
        "material_id": parent, "name": "Versioned minutes", "filename": "minutes.txt",
        "content_base64": base64.b64encode(text).decode(),
    }, 201)["id"]
    must(api, "editor", "POST", f"{project}/artifacts/{artifact}/versions", {
        "expected_revision": 1, "filename": "minutes.bin", "content_base64": base64.b64encode(binary).decode(),
    }, 201)

    def attachment_path(material_id, artifact_id, version):
        return f"{route}/materials/{material_id}/artifacts/{artifact_id}/versions/{version}"

    before = table_counts(sql)
    for term, expected in (("MINUTES.TXT", [parent]), ("minutes.bin", [parent]), ("Versioned minutes", [parent]),
                           ("minutes.", [parent]), ("_50%", [wrong_parent]), ("Follow up tomorrow.", [])):
        page = must(api, "editor", "GET", route + "/materials?" + urlencode({"q": term, "limit": 1}))
        assert [int(m["material_id"]) for m in page["items"]] == expected and page["next_after"] is None, (term, page)
    for version, name, data, issue in (
        (1, "minutes.txt", text, ""), (2, "minutes.bin", binary, "commission_input_not_text"),
    ):
        found = must(api, "editor", "GET", attachment_path(parent, artifact, version))
        assert found == {
            "material_id": str(parent), "artifact_id": str(artifact), "version": version,
            "filename": name, "byte_length": len(data), "sha256": hashlib.sha256(data).hexdigest(), "issue": issue,
        }, found
    valid_path = attachment_path(parent, artifact, 1)
    for role in ("viewer", "outside"):
        must(api, role, "GET", valid_path, expected=403)
    for material_id, artifact_id, version, reason in (
        (wrong_parent, artifact, 1, "material_input_mismatch"),
        (parent, foreign_artifact, 1, "material_input_not_found"),
        (parent, artifact, 3, "material_input_not_found"),
    ):
        denied = must(api, "editor", "GET", attachment_path(material_id, artifact_id, version), expected=400)
        assert denied["reason"] == reason, denied
    after = table_counts(sql)
    assert before == after and not calls, (before, after, calls)

    # Submission must check the version again even when a preflight accepted v1.
    for material_id, artifact_id, version, reason in (
        (parent, artifact, 2, "commission_input_not_text"),
        (wrong_parent, artifact, 1, "material_input_mismatch"),
        (parent, foreign_artifact, 1, "material_input_not_found"),
    ):
        selection = [{"material_id": material_id, "inputs": [
            {"kind": "artifact", "artifact_id": int(artifact_id), "version": version},
        ]}]
        denied = must(api, "editor", "POST", route, order("attachment-rejected", selection), 400)
        assert denied["reason"] == reason, denied
    after = table_counts(sql)
    assert before == after and not calls, (before, after, calls)

    duplicate = order("duplicate", material("Repeat request"))
    # The same title and text do not establish lineage to a commission.
    brief_name = "research-commission:duplicate"
    ordinary = must(api, "editor", "POST", project + "/materials", {
        "name": brief_name, "body": "研究目标：\nduplicate\n\n授权范围：\nRead selected text only.\n",
    }, 201)
    before = table_counts(sql)
    repeats = parallel([duplicate] * 5)
    run_id = repeats[0]["id"]
    assert all(row["id"] == run_id for row in repeats), repeats
    wait_terminal(api, project, run_id)
    check_created(before, run_count=1, body_count=1)
    assert len(calls) == 1, calls
    items = must(api, "editor", "GET", route + "/materials?limit=50")["items"]
    matches = [item for item in items if item["name"] == brief_name]
    assert len(matches) == 2, matches
    assert [int(item["material_id"]) for item in matches
            if not item.get("contains_commission_brief")] == [int(ordinary["id"])], matches

    changed = dict(duplicate, materials=material("Different input"))
    before = table_counts(sql)
    conflict = must(api, "editor", "POST", route, changed, 409)
    assert conflict["reason"] == "idempotency_conflict", conflict
    after = table_counts(sql)
    assert before == after and len(calls) == 1, (before, after, calls)

    shared = material("Shared original · 交接")
    before = table_counts(sql)
    first, second = parallel([order("shared-first", shared), order("shared-second", shared)])
    assert first["id"] != second["id"], (first, second)
    assert len(first["plan"]["corpus"]) == len(second["plan"]["corpus"]) == 1, (first, second)
    assert first["plan"]["corpus"] == second["plan"]["corpus"], (first, second)
    for row in (first, second):
        wait_terminal(api, project, row["id"])
    check_created(before, run_count=2, body_count=1)

    # Both runs received the same original. Only the first explicitly
    # attaches quotations to its citation. Text in the reply is untrusted.
    before = table_counts(sql)
    for row in (first, second):
        path = f"{project}/research-checks/{row['id']}/review-brief"
        for role in ("viewer", "outside"):
            assert api.request(role, "GET", path)[0] in (403, 404)
        brief = must(api, "editor", "GET", path)
        item, = brief["delivery"]["inputs"]
        if row == second:
            assert not item.get("quote_checks"), item
            continue
        index, = brief["draft"]["stop_source_indices"]
        start = len("Synthetic minutes for Shared original · 交接. ".encode())
        end = start + len("Follow up tomorrow.")
        assert item.get("quote_checks") == [
            {"citation_index": index, "text": "Follow up tomorrow.", "match": "unique",
             "range": {"start": start, "end": end}},
            {"citation_index": index, "text": "已确认", "match": "absent"},
            {"citation_index": index, "text": "r", "match": "multiple"},
        ], item
        assert f"[{start}, {end})" in brief["report_markdown"]
        assert "#1「不是登记原文」" in brief["draft"]["summary"]
        assert brief["draft"]["stop_source_indices"] == item["cited_indices"]
    assert before == table_counts(sql)

    # These two attempts have the same out-of-range citation. Only the
    # complete stop receipt permits a precise diagnosis. Neither is an answer.
    for goal in ("bad-reference", "truncated"):
        run_id = submit(order(goal, shared))["id"]
        row = wait_terminal(api, project, run_id, "blocked")
        assert row["reason"] == "invocation_invalid_output", row
        path = f"{project}/research-checks/{run_id}/review-brief"
        brief = must(api, "editor", "GET", path)
        assert not brief["draft"] and "rejected prose" not in json.dumps(brief), brief
        expected = goal == "bad-reference"
        assert ("范围外的 #7" in brief["delivery"]["answer"]) == expected, brief
        assert (r"范围外的 \#7" in brief["report_markdown"]) == expected, brief
        # The rejected turn has a verified request even when the response is
        # truncated. It does not acquire a tool receipt or a closing citation.
        original, = brief["delivery"]["inputs"]
        assert original["interrupted_request"] == 1 and brief["delivery"]["read_count"] == 0, original
        assert not any(original.get(k) for k in ("final_indices", "cited_indices", "observations")), original
        assert "第 1 次调用输入含完整原文" in brief["report_markdown"]
        assert api.request("viewer", "GET", path)[0] in (403, 404)
        # A history row uses the saved checkpoint only. No model response,
        # source text or detailed inference from a rejected output belongs here.
        history = project + "/research-checks?sort=-id&limit=1"
        last, = must(api, "editor", "GET", history)["items"]
        assert int(last["id"]) == int(run_id) and last["state"] == "blocked", last
        assert last["reading_summary"] == "请求首轮随附 1 项原文 · 已记录 1 次模型调用", last
        assert "模型输出未通过校验" in last["progress"] and "reading_summary" not in brief["run"]
        assert all(text not in json.dumps(last, ensure_ascii=False)
                   for text in ("#7", "rejected prose", "Follow up tomorrow.", "quote_checks")), last
        for role in ("owner", "viewer", "outside"):
            status, page = api.request(role, "GET", history)
            assert status in (403, 404) or (status == 200 and page["items"] == []), (role, status)
        assert api.request("owner", "GET", path)[0] in (403, 404)


def main():
    # Keep local tool discovery and caches, while excluding inherited credentials,
    # service settings, proxies and PostgreSQL connection overrides.
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-commission-") as directory:
        tmp = Path(directory)
        binary, reader = tmp / "aegis", tmp / "material-read"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT)
        registration = tmp / "reader.json"
        registration.write_text(json.dumps({"material-read": {
            "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
            "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
            "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
        }}))
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=65536, provider_max_generation_tokens=2048)
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))
        goals = []

        def reply(_payload, wire, _mode):
            goal = state_from_wire(wire)["goal"]
            goals.append(goal)
            if goal in ("bad-reference", "truncated"):
                response = step_response(wire["model"], {
                    "schema_version": 1, "kind": "finish", "thought": "done",
                    "summary": "rejected prose", "citations": [7],
                })
                if goal == "truncated":
                    response["choices"][0]["finish_reason"] = "length"
                return response
            citations = sorted({row["citation_index"] for row in observation_sources(wire)
                                if row.get("kind") == "artifact" and row.get("role", "").endswith("-input")})
            if goal == "shared-first":
                index, = citations
                assert index != 1
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "finish", "thought": "done",
                    "summary": f"#{index}「Follow up tomorrow.」 #{index}「已确认」 #{index}「r」 #1「不是登记原文」",
                    "citations": citations,
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "The selected minutes were supplied.",
                "summary": "The synthetic minutes say to follow up tomorrow.", "citations": citations,
            })

        with database(tmp) as (dsn, sql, _restart), cloud_fixture(
            tmp, respond=reply, request_mode=lambda _: "commission", provider="deepseek",
        ) as (proxy, cert, calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            settings.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registration),
                            AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1",
                            AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                            HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            with service(binary, settings) as base:
                api = Client(base, tokens)
                project, manifest = prepare_commissions(api, reader, deployment)
                exercise(api, project, manifest, sql, tmp / "pg.log", calls)
            assert len(calls) == 5 and sorted(goals) == [
                "bad-reference", "duplicate", "shared-first", "shared-second", "truncated",
            ], (len(calls), goals)
    print("PASS commission per-configuration grants, audit rollback, attachment checks, concurrent replay, brief origin, "
          "changed-input conflict, shared original, private rejected reference and truncation")


if __name__ == "__main__":
    main()
