"""Migrate actual B08 records and verify B08/Track-C01 compatibility on schema 11."""
import argparse
import base64
import hashlib
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from acceptance import ROOT, run
from agent_v040 import create_fixture
from component_compatibility_b08 import expiry, mcp_authority
from component_trust_b07 import core_fixture, skills_fixture
from context_core_a_resources import private_database
from core_a_fixtures import launch, publish
from core_c3_run import wait
from core_r1_faults import Service
from http_fixture import Client, must
from migration_v4 import blob_backup
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, seed, start
from research_acceptance import environment
from runtime_v030 import raw


def sha(data):
    return hashlib.sha256(data).hexdigest()


def reply(_payload, wire, mode):
    if mode != "ok":
        return None
    return {
        "model": wire["model"],
        "choices": [{"finish_reason": "stop", "message": {
            "content": '{"status":"complete","summary":"The synthetic record says blue.","citations":[1]}'
        }}],
        "usage": {"prompt_tokens": 100, "completion_tokens": 40,
                  "prompt_tokens_details": {"cached_tokens": 20, "cache_write_tokens": 30}},
        "fixture_metadata": " " * 70000,
    }


def large_output(api, path, receipt):
    value = bytearray()
    for offset in range(0, receipt["byte_length"], 65536):
        result = must(api, "editor", "GET", f"{path}/output?offset={offset}&limit=65536")
        chunk = base64.b64decode(result["content_base64"], validate=True)
        assert sha(chunk) == result["excerpt_sha256"]
        value.extend(chunk)
    assert len(value) == receipt["byte_length"] and sha(value) == receipt["sha256"]
    return bytes(value)


def seed_v10(api, tmp):
    p, material, _, _ = create_fixture(api)
    document = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
    man = core_fixture(api, p, document, exercise=False)[0]
    workflow = must(api, "editor", "POST", p + "/workflow-runs",
                    launch(publish(api, p), material, "b09-old-v1"), 202)
    entry = f"{p}/workflow-runs/{workflow['id']}"
    evidence = must(api, "editor", "POST", p + "/evidence",
                    {"material_id": material, "note": "Reference recorded on schema v10."}, 201)
    project_history = must(api, "viewer", "GET", p)
    historical_material = next(row for row in project_history["materials"] if str(row["id"]) == str(material))
    assert any(str(item["id"]) == str(evidence["id"]) for item in historical_material["evidence"])
    readbacks = {
        entry: must(api, "viewer", "GET", entry),
        entry + "/steps": must(api, "viewer", "GET", entry + "/steps"),
        f"{p}/agent-manifests/{man['id']}": man,
        f"{p}/agent-manifests/{man['id']}/assembly":
            must(api, "viewer", "GET", f"{p}/agent-manifests/{man['id']}/assembly"),
        p: project_history,
    }
    skill_dir = tmp / "signers"
    skill_dir.mkdir()
    readbacks.update(skills_fixture(api, p, material, skill_dir))
    project, published, snapshot = seed(api, "openai", "Synthetic record says blue.")
    invocations = {}
    for mode, state in (("ok", "succeeded"), ("unknown", "unknown")):
        call, _ = start(api, project, published, snapshot, mode)
        row = wait(api, project, call)
        assert row["state"] == state
        check_wire(row, DEPLOYMENTS["openai"])
        invocations[mode] = (f"{project}/invocations/{row['id']}", row)
    path, ok = invocations["ok"]
    assert ok["output_receipt"]["storage"] == "file_sha256"
    body = large_output(api, path, ok["output_receipt"])
    assert len(body) > 65536
    assert invocations["unknown"][1]["provider_dispatch"]["receipt"]["stage"] == "receipt_unknown"
    return readbacks, invocations, body


def verify_history(api, history):
    readbacks, invocations, body = history
    for path, expected in readbacks.items():
        assert must(api, "viewer", "GET", path) == expected, path
    for mode, (path, expected) in invocations.items():
        row = must(api, "editor", "GET", path)
        assert row == expected, mode
        if mode == "ok":
            assert large_output(api, path, row["output_receipt"]) == body


def assert_fenced(binary, command, settings, marker):
    result = subprocess.run([binary, command], env=settings, capture_output=True, text=True, timeout=20)
    assert result.returncode != 0 and marker in result.stderr, result.stderr
    return marker


def read_phase(binary, env, tokens, history, frames):
    prior = len(frames)
    app = Service(binary, env)
    try:
        verify_history(Client(app.start(), tokens), history)
    finally:
        app.kill()
    assert len(frames) == prior


def restore_phase(tmp, label, source, dsn, sql, binary, env, tokens, history, frames, schema):
    bundle = tmp / (label + "-bundle")
    pair = blob_backup.backup(dsn, source, bundle)
    assert pair["schema"] == schema
    sql("CREATE DATABASE " + label)
    target_dsn = dsn.replace("dbname=postgres", "dbname=" + label)
    target = tmp / (label + "-blobs")
    assert blob_backup.restore(target_dsn, bundle, target) == pair
    restored = dict(env, AEGIS_DSN=target_dsn, AEGIS_BLOB_DIR=str(target))
    read_phase(binary, restored, tokens, history, frames)
    assert blob_backup.once(target_dsn, "SELECT version FROM aegis_version") == str(schema)
    assert blob_backup.once(target_dsn, "SELECT count(*) FROM coreb_invocations WHERE state='unknown'") == "1"
    return {"schema": schema, "blob_objects": len(pair["objects"]), "database_sha256": pair["db_sha256"],
            "unknown_invocations": 1, "additional_provider_sends": 0}


def exercise(tmp, dsn, sql, old, proxy, cert, frames):
    _, env, tokens = environment(tmp, dsn, old)
    server_settings = {"AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES", "AEGIS_WORKERS"}
    env = {k: v for k, v in env.items() if (not k.startswith("AEGIS_") or k in server_settings)
           and not k.upper().endswith("_API_KEY")}
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    config = tmp / "cloud.json"
    config.write_text(json.dumps({"version": 1, "providers": [DEPLOYMENTS["openai"]]}), encoding="utf-8")
    env.update(AEGIS_BLOB_DIR=str(blobs), AEGIS_SKILL_TRUST_ADMINS="owner", AEGIS_AGENT_FIXTURES="1",
               AEGIS_CLOUD_PROVIDER_FILE=str(config), OPENAI_API_KEY=FIXTURE_KEY,
               HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
    new = tmp / "aegis-v11"
    run(["go", "build", "-o", new, "./cmd/aegis"], cwd=ROOT)
    assert sql("SELECT version FROM aegis_version") == "10"
    old_app = Service(old, env)
    try:
        history = seed_v10(Client(old_app.start(), tokens), tmp)
        online = assert_fenced(new, "migrate", env, "offline schema upgrade")
    finally:
        old_app.kill()
    assert len(frames) == 2 and [frame["mode"] for frame in frames] == ["ok", "unknown"]
    before = restore_phase(tmp, "historical_v10", blobs, dsn, sql, old, env, tokens, history, frames, 10)
    sql("CREATE TABLE workflow_invocation_links (injected_failure integer)")
    ddl = assert_fenced(new, "migrate", env, "workflow_invocation_links")
    assert sql("SELECT version FROM aegis_version") == "10"
    assert sql("SELECT to_regclass('workflow_context_runs') IS NULL") == "t"
    sql("DROP TABLE workflow_invocation_links")
    read_phase(old, env, tokens, history, frames)
    run([new, "migrate"], env=env)
    run([new, "migrate"], env=env)
    assert sql("SELECT version FROM aegis_version") == "11"
    old_writer = assert_fenced(old, "serve", env, "unsupported AEGIS schema version 11")
    read_phase(new, env, tokens, history, frames)
    after = restore_phase(tmp, "historical_v11", blobs, dsn, sql, new, env, tokens, history, frames, 11)

    current = Service(new,env)
    try:
        api=Client(current.start(),tokens)
        p, material, _, job = create_fixture(api)
        expiry_result = expiry(api, p, material, tmp, dsn, sql)
        authority = mcp_authority(api, p, material, job, sql)
    finally:
        current.kill()
    assert sql("SELECT count(*) FROM coreb_invocations WHERE state='unknown'") == "1"
    assert len(frames) == 2
    readbacks, invocations, body = history
    return {"database": {"before": 10, "after": 11}, "offline_fence": online, "injected_ddl_failure": ddl,
            "ddl_rolled_back": True, "old_writer_fence": old_writer, "migration_repeated": True,
            "historical_reads": readbacks, "historical_invocations": invocations,
            "response_blob": {"bytes": len(body), "sha256": sha(body)}, "restores": [before, after],
            "b08_expiry_retest": expiry_result, "b08_mcp_authorization_retest": authority,
            "provider_frames": frames, "additional_provider_sends": 0, "cloud_calls": 0}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    if args.out.exists():
        parser.error("choose a new evidence path")
    with TemporaryDirectory(dir="/tmp", prefix="aegis-b09-joint-") as folder:
        tmp = Path(folder)
        pg = tmp / "pg"
        pg.mkdir()
        with private_database(pg) as (dsn, sql, _, _, _), cloud_fixture(tmp, respond=reply) as (proxy, cert, frames, _):
            result = exercise(tmp, dsn, sql, args.baseline.resolve(), proxy, cert, frames)
    args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print("PASS B09 B08-written schema 10 history, migration rollback, schema 11 pair restore, no replay, Skill and MCP")


if __name__ == "__main__":
    main()
