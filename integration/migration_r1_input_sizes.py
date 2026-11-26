"""Exercise the R1/v9 fixed-input-size amendment with an archived v9 writer and a real private database."""
import base64
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile

from acceptance import ROOT, database, run, service
from core_a_fixtures import grant_scheduler
from core_r1_faults import prepare_run
from core_r1_slices import upload
from http_fixture import Client, must
from migration_core_c0 import build_revision
from research_acceptance import prepare
from runtime_v030 import grant, raw, terminal

OLD = "4c9114b92b956e04f6652c82d51860ad3f62b2f2"
OUT = ROOT / "docs/verification/core-r1"


def migration_check(tmp, dsn, sql):
    old = build_revision(tmp, OLD)
    src = tmp / ("src-" + OLD)
    current = tmp / "current"
    run(["go", "build", "-o", current, "./cmd/aegis"], cwd=ROOT)
    fixture = tmp / "exporter"
    run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", fixture,
         "./internal/r1fixture/testdata/a_export_v2.go"], cwd=src, env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    program = fixture.read_bytes()
    protocol = (src / "internal/execution/protocols/export.json").read_bytes()
    sample = b'{"records":[{"public_id":"sample","count":4}]}'
    records = [program, protocol, sample]
    cfg = tmp / "registry.json"
    cfg.write_text(json.dumps({"a-export-v2": {"path": str(fixture), "sha256": hashlib.sha256(program).hexdigest()}}))
    identities = tmp / "ids.json"
    tokens = {actor: secrets.token_urlsafe(32) for actor in ("owner", "editor", "viewer")}
    identities.write_text(json.dumps({k: hashlib.sha256(v.encode()).hexdigest() for k, v in tokens.items()}))
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identities), AEGIS_ADDR="127.0.0.1:0",
               AEGIS_BLOB_DIR=str(blobs), AEGIS_R1_FIXTURES=str(cfg), AEGIS_WORKERS="1")
    run([old, "migrate"], env=env)
    assert sql("SELECT version FROM aegis_version") == "9"
    assert sql("SELECT to_regclass('r1_workflow_input_sizes') IS NULL") == "t"
    with service(old, env) as url:
        api = Client(url, tokens)
        project, material, _ = prepare(api)
        grant_scheduler(api, project)
        grant(api, project)
        must(api, "owner", "PUT", project + "/research-tool-grants",
             {"tool": "a-export-v2", "actor": "editor", "enabled": True}, 204)
        definition = must(api, "owner", "POST", project + "/workflow-definitions", {
            "contract_version": 2, "key": "size-amendment", "request_key": "definition",
            "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}]}, 201)
        program_ref = upload(api, project, material, "program", "exporter", program)
        inline = must(api, "editor", "POST", project + "/artifacts", {
            "material_id": material, "name": "frozen protocol", "filename": "protocol.json",
            "content_base64": base64.b64encode(protocol).decode()}, 201)
        protocol_ref = dict(kind="artifact", role="protocol", id=str(inline["id"]),
                            version=inline["version"], sha256=hashlib.sha256(protocol).hexdigest())
        sample_ref = upload(api, project, material, "test-input", "sample", sample)
        pins = [program_ref, protocol_ref, sample_ref]

        def launch(client, key):
            rid = prepare_run(client, project, definition, pins, key)
            eid = must(client, "editor", "POST", project + "/research-executions",
                       dict(run_id=str(rid), tool="a-export-v2", request_key=key, timeout_ms=10000), 202)["id"]
            assert terminal(client, project, eid)["state"] == "succeeded"
            return rid, eid

        def receipt(client, eid):
            result = must(client, "viewer", "GET", f"{project}/research-executions/{eid}")
            inputs = result["input_members"]
            assert len(inputs) == len(records)
            for i, (pin, data, entry) in enumerate(zip(pins, records, inputs)):
                assert (entry["ordinal"], entry["role"], str(entry["artifact_id"]), entry["artifact_version"],
                        entry["byte_length"], entry["sha256"]) == (i, pin["role"], pin["id"], pin["version"], len(data), pin["sha256"])
                assert raw(client, "viewer", "GET", f"{project}/artifacts/{pin['id']}/versions/{pin['version']}/content") == data
            return result

        original_run, original_id = launch(api, "prior-to-amendment")
        original = receipt(api, original_id)
    proj = int(project[1:])
    def bound_rows():
        return json.loads(sql("""SELECT coalesce(json_agg(i ORDER BY run_id,ordinal),'[]') FROM r1_workflow_inputs i"""))
    def stored_sizes():
        return json.loads(sql("""SELECT coalesce(json_agg(s ORDER BY run_id,ordinal),'[]') FROM r1_workflow_input_sizes s"""))
    old_rows = bound_rows()
    assert len(old_rows) == 3
    storage = json.loads(sql("""SELECT json_agg(coalesce(b.backend,'inline') ORDER BY i.ordinal)
          FROM r1_workflow_inputs i JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(i.project_id,i.artifact_id,i.artifact_version)
          LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)"""))
    assert storage == ["file_sha256", "inline", "file_sha256"]

    # Fail at the last trigger, after the component has filled its rows from the exact historical bindings.
    sql("""CREATE FUNCTION fail_size_install() RETURNS event_trigger LANGUAGE plpgsql AS $$
           BEGIN
             IF EXISTS(SELECT FROM pg_trigger WHERE tgname='retain_r1_input_size')
             THEN RAISE EXCEPTION 'injected end of size component installation'; END IF;
           END $$;
           CREATE EVENT TRIGGER fail_size_installation ON ddl_command_end WHEN TAG IN ('CREATE TRIGGER')
           EXECUTE FUNCTION fail_size_install();""")
    attempt = subprocess.run([current, "migrate"], env=env, capture_output=True, text=True, timeout=60)
    fault = "injected end of size component installation"
    assert attempt.returncode != 0 and fault in attempt.stderr, (attempt.returncode, attempt.stderr)
    assert sql("""SELECT to_regclass('r1_workflow_input_sizes') IS NULL
         AND to_regprocedure('aegis_capture_r1_input_size()') IS NULL
         AND NOT EXISTS(SELECT FROM pg_trigger WHERE tgname IN ('retain_r1_input_size','capture_r1_input_size'))""") == "t"
    assert bound_rows() == old_rows and sql("SELECT version FROM aegis_version") == "9"
    sql("DROP EVENT TRIGGER fail_size_installation; DROP FUNCTION fail_size_install()")
    with service(old, env) as url:
        assert receipt(Client(url, tokens), original_id) == original
    run([current, "migrate"], env=env)
    expected = [dict(project_id=proj, run_id=int(original_run), ordinal=i, byte_length=len(data))
                for i, data in enumerate(records)]
    assert stored_sizes() == expected and bound_rows() == old_rows
    run([current, "migrate"], env=env)
    assert stored_sizes() == expected and bound_rows() == old_rows
    with service(old, env) as url:
        api = Client(url, tokens)
        assert receipt(api, original_id) == original
        second_run, second_id = launch(api, "archived-writer-after-upgrade")
        second = receipt(api, second_id)
    expected += [dict(project_id=proj, run_id=int(second_run), ordinal=i, byte_length=len(data))
                 for i, data in enumerate(records)]
    assert stored_sizes() == expected
    with service(current, env) as url:
        api = Client(url, tokens)
        assert receipt(api, original_id) == original
        assert receipt(api, second_id) == second
    return {"status": "PASS", "previous_build_sha": OLD, "postgres": sql("SHOW server_version"),
            "base_schema": int(sql("SELECT version FROM aegis_version")), "source_storage": storage,
            "pins": pins, "resulting_size_rows": stored_sizes(), "prior_execution_id": original_id,
            "post_upgrade_archived_writer_execution_id": second_id, "injected_failure_stderr": attempt.stderr.strip(),
            "checks": ["late DDL rollback removed component table, function and triggers",
                       "old rows and old HTTP receipt survived failure",
                       "exact input sizes were backfilled from pinned versions and survived repeat migration",
                       "archive-built writer inserted fresh bindings under the new trigger",
                       "full old and new HTTP receipts matched, including input bytes, lengths and SHA-256"]}


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-size-upgrade-", dir="/tmp") as name:
        tmp = Path(name)
        with database(tmp) as (dsn, sql, _):
            result = migration_check(tmp, dsn, sql)
    OUT.mkdir(parents=True, exist_ok=True)
    (OUT / "input-size-migration.json").write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    log = "\n".join("PASS " + check for check in result["checks"]) + "\n"
    (OUT / "input-size-migration.log").write_text(log, encoding="utf-8")
    print(log, end="")
