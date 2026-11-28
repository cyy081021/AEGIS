"""Isolated PostgreSQL+Blob restore for the B01 deterministic provider dispatch fixture."""
import argparse
import shutil
import hashlib
import json
import os
from pathlib import Path
import base64

from acceptance import database, run
from http_fixture import Client, must
from migration_v4 import blob_backup
import provider_runtime_b01
from provider_runtime_b01 import offline
from research_acceptance import environment
from runtime_v030 import raw


def exercise(tmp, dsn, sql, out):
    binary, env, tokens = environment(tmp, dsn)
    blobs = tmp / "source-blobs"
    blobs.mkdir(mode=0o700)
    # Make the existing B01 TLS fixture return a valid, response-sized envelope
    # on the ordinary `ok` mode. The large ignored metadata field crosses the
    # inline threshold while the contracted assistant JSON stays unchanged.
    response_bytes = {}
    def respond(payload, wire, mode):
        if mode != "ok":
            return None
        response = dict(model="gpt-6.2-sol", choices=[dict(finish_reason="stop",
            message=dict(content='{"status":"complete","summary":"The synthetic record says blue.","citations":[1]}'))])
        response["usage"] = dict(prompt_tokens=100, completion_tokens=40,
            prompt_tokens_details=dict(cached_tokens=20, cache_write_tokens=30),
            completion_tokens_details=dict(reasoning_tokens=12))
        response["fixture_metadata"] = " " * 70000
        response_bytes[mode] = provider_runtime_b01.encode(response)
        return response

    old_fixture = provider_runtime_b01.cloud_fixture
    previous_blob_dir = os.environ.get("AEGIS_BLOB_DIR")
    previous_project_quota = os.environ.get("AEGIS_BLOB_PROJECT_BYTES")
    provider_runtime_b01.cloud_fixture = lambda path: old_fixture(path, respond=respond)
    os.environ["AEGIS_BLOB_DIR"] = str(blobs)
    os.environ["AEGIS_BLOB_PROJECT_BYTES"] = str(16 << 20)
    try:
        result = offline(tmp, dsn, sql)
    finally:
        provider_runtime_b01.cloud_fixture = old_fixture
        if previous_blob_dir is None: os.environ.pop("AEGIS_BLOB_DIR", None)
        else: os.environ["AEGIS_BLOB_DIR"] = previous_blob_dir
        if previous_project_quota is None: os.environ.pop("AEGIS_BLOB_PROJECT_BYTES", None)
        else: os.environ["AEGIS_BLOB_PROJECT_BYTES"] = previous_project_quota
    ok = result["records"]["ok"]
    missing = result["records"]["missing"]
    assert ok["provider_dispatch"]["receipt"]["usage"]["uncached_input_tokens"] == 50
    assert missing["provider_dispatch"]["receipt"]["usage"] is None
    envelope = response_bytes["ok"]
    assert len(envelope) > 65536
    assert ok["output_receipt"]["storage"] == "file_sha256"
    assert ok["output_receipt"]["bytes_seen"] == len(envelope)
    assert ok["output_receipt"]["sha256"] == hashlib.sha256(envelope).hexdigest()
    invocation = int(ok["id"])
    provider_project = "/" + sql(f"SELECT project_id FROM coreb_provider_dispatches WHERE invocation_id={invocation}")
    row = sql(f"SELECT encode(request_body,'base64') || '|' || request_sha256 || '|' || receipt::text FROM coreb_provider_dispatches WHERE invocation_id={invocation}")
    raw_request, request_sha, receipt_text = row.split("|", 2)
    request_bytes = base64.b64decode(raw_request)
    assert hashlib.sha256(request_bytes).hexdigest() == request_sha
    dispatch = ok["provider_dispatch"]
    assert request_bytes.decode() == dispatch["request_body_utf8"]
    assert json.loads(receipt_text) == dispatch["receipt"]

    # The same disposable database also carries a small deterministic artifact
    # Blob, providing a second raw-byte path through the bundle.
    binary, env, tokens = environment(tmp, dsn)
    env["AEGIS_BLOB_DIR"] = str(blobs)
    with __import__("acceptance").service(binary, env) as url:
        api = Client(url, tokens)
        def read_output():
            parts = []
            for offset in range(0, len(envelope), 65536):
                view = must(api, "editor", "GET", f"{provider_project}/invocations/{invocation}/output?offset={offset}&limit=65536")
                part = base64.b64decode(view["content_base64"])
                assert hashlib.sha256(part).hexdigest() == view["excerpt_sha256"]
                assert view["sha256"] == hashlib.sha256(envelope).hexdigest()
                parts.append(part)
            return b"".join(parts)
        assert read_output() == envelope
        p = "/" + str(must(api, "owner", "POST", "", {"name": "I01 restore blob fixture"}, 201)["id"])
        must(api, "owner", "PUT", p + "/members", {"member":"editor","role":"editor"}, 204)
        must(api, "owner", "PUT", p + "/members", {"member":"viewer","role":"viewer"}, 204)
        material = must(api, "editor", "POST", p + "/materials", {"name":"response fixture","body":"fixed"}, 201)
        payload = b'{"fixture":"B01-response-blob","status":"complete","usage":{"prompt_tokens":100,"completion_tokens":40}}\n'
        import urllib.request
        req = urllib.request.Request(api.base + p + f"/artifact-streams?material_id={material['id']}&name=response&filename=response.json", data=payload,
            method="POST", headers={"Authorization":"Bearer "+tokens["editor"],"Content-Type":"application/octet-stream"})
        with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=30) as response:
            assert response.status == 201
            artifact = json.loads(response.read())
        assert artifact["sha256"] == hashlib.sha256(payload).hexdigest()
        artifact_path = f"{p}/artifacts/{artifact['id']}/versions/1/content"
        assert raw(api, "viewer", "GET", artifact_path) == payload

    bundle = tmp / "paired-bundle"
    manifest = blob_backup.backup(dsn, blobs, bundle)
    source_schema = int(sql("SELECT version FROM aegis_version"))
    assert manifest["schema"] == source_schema, manifest["schema"]
    sql("CREATE DATABASE i01_pair_restored")
    restored_dsn = dsn.replace("dbname=postgres", "dbname=i01_pair_restored")
    restored_blobs = tmp / "restored-blobs"
    blob_backup.restore(restored_dsn, bundle, restored_blobs)
    assert blob_backup.once(restored_dsn, "SELECT version FROM aegis_version") == str(source_schema)
    restored_env = dict(env, AEGIS_DSN=restored_dsn, AEGIS_BLOB_DIR=str(restored_blobs))
    with __import__("acceptance").service(binary, restored_env) as url:
        api = Client(url, tokens)
        replayed = must(api, "editor", "GET", f"{provider_project}/invocations/{invocation}")
        assert replayed == ok, (replayed, ok)
        assert replayed["output_receipt"]["storage"] == "file_sha256"
        parts = []
        for offset in range(0, len(envelope), 65536):
            view = must(api, "editor", "GET", f"{provider_project}/invocations/{invocation}/output?offset={offset}&limit=65536")
            part = base64.b64decode(view["content_base64"])
            assert hashlib.sha256(part).hexdigest() == view["excerpt_sha256"]
            assert view["sha256"] == hashlib.sha256(envelope).hexdigest()
            parts.append(part)
        restored_envelope = b"".join(parts)
        assert restored_envelope == envelope
        assert hashlib.sha256(restored_envelope).hexdigest() == ok["output_receipt"]["sha256"]
        assert raw(api, "viewer", "GET", artifact_path) == payload
        assert must(api, "editor", "GET", f"{provider_project}/invocations/{int(missing['id'])}") == missing

    # Integrity negative control: a corrupt stored object must be refused
    # before PostgreSQL restore or destination publication.
    sql("CREATE DATABASE i01_pair_corrupt")
    corrupt_dsn = dsn.replace("dbname=postgres", "dbname=i01_pair_corrupt")
    corrupt_bundle = tmp / "corrupt-bundle"
    shutil.copytree(bundle, corrupt_bundle)
    obj = manifest["objects"][0]
    damaged = blob_backup.object_path(corrupt_bundle / "blobs", obj["key"])
    damaged.write_bytes(b"corrupt fixture")
    corrupt_target = tmp / "corrupt-restored-blobs"
    try:
        blob_backup.restore(corrupt_dsn, corrupt_bundle, corrupt_target)
    except ValueError as exc:
        assert "blob integrity mismatch" in str(exc), str(exc)
    else:
        raise AssertionError("corrupt Blob bundle unexpectedly restored")
    assert not corrupt_target.exists()
    assert blob_backup.once(corrupt_dsn, "SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relkind IN ('r','p','S','v','m','f')") == "0"
    output = {
        "schema": manifest["schema"], "bundle_objects": len(manifest["objects"]),
        "provider_invocation": invocation, "exact_request_bytes_and_sha256": True,
        "receipt_exact_and_usage": True, "missing_usage_preserved": True,
        "provider_response_blob_bytes": len(envelope), "provider_response_blob_sha256": hashlib.sha256(envelope).hexdigest(),
        "provider_response_blob_api_read_before_restore": True, "provider_response_blob_api_read_after_restore": True,
        "raw_blob_sha256": hashlib.sha256(payload).hexdigest(), "raw_blob_bytes": len(payload),
        "restored_invocation_matches": True, "restored_blob_matches": True,
        "corrupt_blob_refused_without_database_or_directory_publish": True,
        "fixture_mode": "local deterministic TLS provider; no cloud calls"
    }
    out.write_text(json.dumps(output, indent=2) + "\n", encoding="utf-8")
    return output


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    with __import__("tempfile").TemporaryDirectory(prefix="i01-provider-pair-", dir="/tmp") as directory:
        tmp = Path(directory)
        with database(tmp) as (dsn, sql, _):
            print(json.dumps(exercise(tmp, dsn, sql, args.out), indent=2))
