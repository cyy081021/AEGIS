"""AUD-012 isolated v12/v13 migration, retirement, and paired-restore harness.

Runs only against a disposable PostgreSQL cluster and private Blob directories.
The exact legacy binary is built from d7c7727; the candidate is built from the
current committed HEAD archive so concurrent working-tree edits are excluded.
No model provider is configured and no production database is accepted.
"""
import argparse
from contextlib import contextmanager
import hashlib
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import sys
import tarfile
from tempfile import TemporaryDirectory
from threading import Thread
import time
from urllib.parse import urlsplit

from acceptance import ROOT, database, run
from b12_authorization import build_old
from b12_reference_baseline import setup_reference
from core_c1_joint import pin
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import prepare
from runtime_v030 import raw

sys.path.insert(0, str(ROOT / "ops"))
import blob_backup


LEGACY = "d7c7727b7449bb8e860c7133ea5a8710d6bc7340"
TABLES = (
    "projects", "materials", "members", "evidence", "jobs", "audit_events",
    "artifacts", "artifact_versions", "artifact_blob_versions",
    "graph_nodes", "graph_node_versions", "graph_edges", "observation_evidence",
    "findings", "finding_reviews", "goal_acceptances", "workflow_definitions",
    "workflow_definition_versions", "workflow_runs", "workflow_steps",
    "context_snapshots", "context_snapshot_items", "fixed_context_snapshots",
    "fixed_context_source_members", "skill_trust_keys", "skill_releases",
)
OLD_BODY = b"AUD-012 harmless archived manual\n" * 65536
NEW_BODY = b"AUD-012 post-migration harmless note\n" * 32768
REFERENCE_BODY = b"Ordinary published reference in the pre-upgrade archive.\n"


def configure_git_context():
    """Translate this Windows worktree's .git pointer for Linux/WSL git."""
    pointer = (ROOT / ".git").read_text(encoding="utf-8").strip()
    if not pointer.startswith("gitdir:"):
        return
    target = pointer.split(":", 1)[1].strip()
    if os.name == "posix" and len(target) > 2 and target[1:3] == ":/":
        target = "/mnt/" + target[0].lower() + target[2:]
    worktree_git = Path(target)
    common = worktree_git.parents[1]
    os.environ["GIT_DIR"] = str(worktree_git)
    os.environ["GIT_WORK_TREE"] = str(ROOT)
    os.environ["GIT_COMMON_DIR"] = str(common)
    go_bin = Path("/usr/lib/go-1.26/bin")
    if go_bin.is_dir():
        os.environ["PATH"] = str(go_bin) + os.pathsep + os.environ.get("PATH", "")


def save(out, name, value):
    with (out / (name + ".json")).open("x", encoding="utf-8") as f:
        json.dump(value, f, ensure_ascii=False, indent=2)
        f.write("\n")


def query(dsn, statement):
    return blob_backup.once(dsn, statement)


def row_digest(dsn):
    result = {}
    for table in TABLES:
        rows = query(dsn, f"SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY to_jsonb(r)::text),'[]'::jsonb) FROM {table} r")
        result[table] = {"sha256": hashlib.sha256(rows.encode()).hexdigest(), "rows_json_bytes": len(rows.encode())}
    return result


def counts(dsn):
    tables = ("projects", "materials", "artifacts", "artifact_versions", "artifact_blob_versions",
              "jobs", "audit_events", "coreb_invocations", "coreb_provider_dispatches")
    return {table: int(query(dsn, f"SELECT count(*) FROM {table}")) for table in tables}


def make_candidate(tmp):
    """Build exactly the committed candidate, not dirty shared worktree files."""
    archive = tmp / "candidate.tar"
    run(["git", "archive", "--format=tar", "--output", archive, "HEAD"], cwd=ROOT)
    source = tmp / "candidate-source"
    source.mkdir()
    with tarfile.open(archive) as bundle:
        bundle.extractall(source, filter="data")
    binary = tmp / "aegis-v13"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=source)
    return binary, source


def configure(binary, dsn, tmp, *, blob, workers="0", tokens=None):
    tokens = tokens or {name: secrets.token_urlsafe(32) for name in ("owner", "editor", "viewer", "outside")}
    identity_file = tmp / ("actors-" + hashlib.sha256(dsn.encode()).hexdigest()[:8] + ".json")
    identity_file.write_text(json.dumps({key: hashlib.sha256(value.encode()).hexdigest()
                                         for key, value in tokens.items()}), encoding="utf-8")
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identity_file),
               AEGIS_ADDR="127.0.0.1:0", AEGIS_WORKERS=workers, AEGIS_BLOB_DIR=str(blob),
               AEGIS_BLOB_MAX_BYTES=str(8 << 20), AEGIS_BLOB_PROJECT_BYTES=str(16 << 20),
               AEGIS_SKILL_TRUST_ADMINS="owner")
    for key in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY",
                "AEGIS_MODEL_ENDPOINT", "AEGIS_MODEL_CAPACITY_FILE", "AEGIS_MODEL_ID",
                "AEGIS_R1_FIXTURES", "AEGIS_EXPORT_CHECK", "AEGIS_SELECTOR_PROVIDER_PROTOCOL"):
        env.pop(key, None)
    return env, tokens


def stream(api, project, material, name, body):
    result = raw(api, "editor", "POST",
                 f"{project}/artifact-streams?material_id={material}&name={name}&filename={name}.txt", body)
    return json.loads(result)


def published_reference(api, release_path, snapshot_path):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    return {
        "release": must(api, "viewer", "GET", release_path),
        "ordinary_fixed_source": must(typed, "editor", "GET", snapshot_path),
    }


def grant_legacy_writer(sql, dsn):
    sql("""CREATE ROLE v12_writer LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
    GRANT CONNECT ON DATABASE aud012_v12 TO v12_writer;""")
    blob_backup.once(dsn, """GRANT USAGE ON SCHEMA public TO v12_writer;
    GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO v12_writer;
    GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO v12_writer;""")


def old_start_probe(old, env, expected_version):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        address = sock.getsockname()
    result = subprocess.run([old, "serve"], env=dict(env, AEGIS_ADDR=f"127.0.0.1:{address[1]}"),
                            capture_output=True, text=True, timeout=15)
    with socket.socket() as sock:
        sock.settimeout(.25)
        listening = sock.connect_ex(address) == 0
    assert result.returncode != 0 and not listening, (result.returncode, result.stdout, result.stderr, listening)
    assert f"unsupported AEGIS schema version {expected_version} (want 12)" in result.stderr, result.stderr
    return {"exit_code": result.returncode, "listening": listening, "stderr": result.stderr.strip(),
            "binary_sha256": hashlib.sha256(Path(old).read_bytes()).hexdigest(), "schema": expected_version}


def retired_role_restart_probe(old, env):
    """Try an automatic-restart equivalent with the revoked DB identity."""
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        address = sock.getsockname()
    result = subprocess.run([old, "serve"], env=dict(env, AEGIS_ADDR=f"127.0.0.1:{address[1]}"),
                            capture_output=True, text=True, timeout=15)
    with socket.socket() as sock:
        sock.settimeout(.25)
        listening = sock.connect_ex(address) == 0
    assert result.returncode != 0 and not listening, (result.returncode, result.stderr, listening)
    assert "v12_writer" in result.stderr and "not permitted to log in" in result.stderr, result.stderr
    return {"exit_code": result.returncode, "listening": listening,
            "stderr": result.stderr.strip(), "database_identity": "v12_writer NOLOGIN"}


def readonly_blob_probe(blob_dir):
    """Exercise a read-only, network-isolated retirement namespace."""
    probe = blob_dir / "aud012-readonly-retirement-probe"
    assert not probe.exists()
    code = "from pathlib import Path; Path(" + repr(str(probe)) + ").write_bytes(b'x')"
    result = subprocess.run(["bwrap", "--unshare-user", "--unshare-net", "--ro-bind", "/", "/",
                             "--", "python3", "-c", code], capture_output=True, text=True, timeout=10)
    assert result.returncode != 0 and "Read-only file system" in result.stderr, (result.returncode, result.stderr)
    assert not probe.exists()
    return {"write_denied": True, "stderr": result.stderr.strip(),
            "boundary": "same-user read-only namespace; not an OS identity or live-service ACL proof"}


def retired_egress_probe():
    received = []

    class Receiver(BaseHTTPRequestHandler):
        def do_POST(self):
            received.append(self.path)
            self.send_response(204)
            self.end_headers()

        def log_message(self, *_):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Receiver) as receiver:
        worker = Thread(target=receiver.serve_forever, daemon=True)
        worker.start()
        try:
            port = receiver.server_port
            connection = HTTPConnection("127.0.0.1", port, timeout=3)
            try:
                connection.request("POST", "/ordinary-positive-control")
                assert connection.getresponse().status == 204
            finally:
                connection.close()
            code = ("from http.client import HTTPConnection; "
                    f"c=HTTPConnection('127.0.0.1', {port}, timeout=3); "
                    "c.request('POST','/retired-namespace'); c.getresponse()")
            result = subprocess.run(["bwrap", "--unshare-user", "--unshare-net", "--ro-bind", "/", "/",
                                     "--", "python3", "-c", code], capture_output=True, text=True, timeout=8)
            assert result.returncode != 0 and received == ["/ordinary-positive-control"]
            assert "Connection refused" in result.stderr or "Network is unreachable" in result.stderr, result.stderr
            return {"positive_control_requests": 1, "retired_namespace_requests": 0, "stderr": result.stderr.strip()}
        finally:
            receiver.shutdown()
            worker.join(timeout=5)


@contextmanager
def live_api(binary, env, tokens):
    process = Service(binary, env)
    try:
        yield Client(process.start(), tokens)
    finally:
        process.kill()


def wait_for_no_sessions(sql, role):
    end = time.monotonic() + 8
    while time.monotonic() < end:
        count_now = int(sql(f"SELECT count(*) FROM pg_stat_activity WHERE usename='{role}' AND backend_type='client backend'"))
        if count_now == 0:
            return count_now
        time.sleep(.05)
    raise AssertionError(f"{role} connections remain: {count_now}")


def exercise(tmp, out, dsn, sql):
    old = build_old(tmp)
    candidate, source = make_candidate(tmp)
    v12_dsn = dsn.replace("dbname=postgres", "dbname=aud012_v12")
    sql("CREATE DATABASE aud012_v12")
    sql("REVOKE CONNECT ON DATABASE aud012_v12 FROM PUBLIC")
    initial_blob = tmp / "blobs-v12"
    initial_blob.mkdir(mode=0o700)
    old_env, tokens = configure(old, v12_dsn, tmp, blob=initial_blob, workers="0")
    run([old, "migrate"], env=old_env)
    grant_legacy_writer(sql, v12_dsn)
    writer_dsn = v12_dsn.replace("user=fixture", "user=v12_writer")
    writer_env, _ = configure(old, writer_dsn, tmp, blob=initial_blob, workers="0", tokens=tokens)

    # Populate actual v12 ordinary records and a file-backed harmless archive.
    service = Service(old, writer_env)
    try:
        api = Client(service.start(), tokens)
        project, material, _ = prepare(api)
        uploaded = stream(api, project, material, "aud012-before", OLD_BODY)
        artifact = uploaded["id"]
        old_content_path = f"{project}/artifacts/{artifact}/versions/1/content"
        assert hashlib.sha256(raw(api, "viewer", "GET", old_content_path)).hexdigest() == hashlib.sha256(OLD_BODY).hexdigest()
        ref_project, ref_artifact, release, _ = setup_reference(api, tmp, REFERENCE_BODY)
        typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
        snapshot = must(typed, "editor", "POST", ref_project+"/fixed-context-snapshots", {
            "contract_version": 2, "sources": [pin("artifact", ref_artifact, "reference", REFERENCE_BODY)],
        }, 201)
        release_path = ref_project+f"/skill-releases/{release}"
        snapshot_path = ref_project+f"/fixed-context-snapshots/{snapshot['id']}"
        historical_reference = published_reference(api, release_path, snapshot_path)
        assert historical_reference["release"]["verification"] == "signature_verified"
        assert historical_reference["ordinary_fixed_source"] == snapshot
        pending_job = must(api, "editor", "POST", project + "/jobs", {"material_id": material}, 201)["id"]
        assert must(api, "viewer", "GET", f"{project}/jobs/{pending_job}")["state"] == "queued"
        stable_reads = {
            "project": must(api, "viewer", "GET", project),
            "job": must(api, "viewer", "GET", f"{project}/jobs/{pending_job}"),
            "raw_sha256": hashlib.sha256(raw(api, "viewer", "GET", old_content_path)).hexdigest(),
        }
        assert int(query(writer_dsn, "SELECT count(*) FROM pg_stat_activity WHERE usename='v12_writer'")) > 0
        before_revoke = counts(writer_dsn)
        sql("ALTER ROLE v12_writer NOLOGIN; REVOKE CONNECT ON DATABASE aud012_v12 FROM v12_writer;")
        terminated = sql("SELECT pg_terminate_backend(pid,5000) FROM pg_stat_activity WHERE usename='v12_writer'")
        assert terminated.splitlines() and set(terminated.splitlines()) == {"t"}
        assert wait_for_no_sessions(sql, "v12_writer") == 0
        status, error_body = api.request("editor", "POST", project + "/materials", {"name": "must not write", "body": "ordinary"})
        assert status >= 400 and counts(v12_dsn) == before_revoke
        assert service.proc.poll() is None
        retired_url = service.url
        service.kill()
        assert service.proc.poll() is not None and wait_for_no_sessions(sql, "v12_writer") == 0
        with socket.socket() as sock:
            parsed = urlsplit(retired_url)
            sock.settimeout(.25)
            listener_after_stop = sock.connect_ex((parsed.hostname, parsed.port)) == 0
        assert not listener_after_stop
        retired_restart = retired_role_restart_probe(old, writer_env)
        blob_retirement = readonly_blob_probe(initial_blob)
        egress_retirement = retired_egress_probe()
        save(out, "d01-old-writer-retirement", {
            "legacy_commit": LEGACY, "old_process_alive_after_login_fence": True,
            "role_sessions_terminated": terminated.splitlines(), "role_sessions_after": 0,
            "write_after_fence_http": status, "write_after_fence_body": error_body,
            "business_counts_unchanged": before_revoke == counts(v12_dsn),
            "process_stopped": service.proc.poll() is not None, "listener_after_stop": listener_after_stop,
            "relaunch_with_retired_database_identity": retired_restart,
            "read_only_blob_namespace_probe": blob_retirement,
            "isolated_egress_probe": egress_retirement,
            "scheduler_workers_configured": 0, "queued_job_state": stable_reads["job"]["state"],
            "job_still_queued_after_retirement": query(v12_dsn, f"SELECT state FROM jobs WHERE id={pending_job}") == "queued",
            "provider_configured": False, "provider_calls": 0,
            "automatic_restart": "no external supervisor is present; same-role relaunch denied before listener",
            "blob_process_access_after_stop": "not tested under a distinct OS identity",
            "evidence_scope": "disposable process, DB role and namespace probes; live deployment pending",
        })
    finally:
        service.kill()

    # Freeze the real populated v12 store and prove the migration's version update
    # is inside the same transaction as its DDL.
    v12_rows = row_digest(v12_dsn)
    v12_counts = counts(v12_dsn)
    pre_bundle = out / "pre-v13-v12-pair"
    pre_bundle.parent.mkdir(parents=True, exist_ok=True)
    pre_manifest = blob_backup.backup(v12_dsn, initial_blob, pre_bundle)
    assert pre_manifest["schema"] == 12 and pre_manifest["objects"]
    blob_backup.once(v12_dsn, """CREATE FUNCTION aud012_fail_v13_version() RETURNS trigger LANGUAGE plpgsql AS $$
    BEGIN RAISE EXCEPTION 'AUD012 injected migration version failure'; END $$;
    CREATE TRIGGER aud012_fail_v13_version BEFORE UPDATE ON aegis_version
    FOR EACH ROW EXECUTE FUNCTION aud012_fail_v13_version();""")
    failed = subprocess.run([candidate, "migrate"], env=dict(old_env, AEGIS_DSN=v12_dsn),
                            capture_output=True, text=True)
    assert failed.returncode != 0 and "AUD012 injected migration version failure" in failed.stderr, failed.stderr
    assert query(v12_dsn, "SELECT version FROM aegis_version") == "12"
    assert row_digest(v12_dsn) == v12_rows and counts(v12_dsn) == v12_counts
    assert query(v12_dsn, "SELECT to_regclass('workflow_signed_consumption') IS NULL") == "t"
    blob_backup.once(v12_dsn, "DROP TRIGGER aud012_fail_v13_version ON aegis_version; DROP FUNCTION aud012_fail_v13_version();")
    save(out, "d03-migration-fault-rollback", {
        "fault": "BEFORE UPDATE trigger raises during aegis_version version bump",
        "migration_exit_code": failed.returncode, "stderr": failed.stderr.strip(),
        "schema_after_failure": 12, "all_v12_row_digests_equal": True,
        "business_counts_equal": True, "unapproved_signed_consumption_table_absent": True,
        "original_v12_blob_pair": str(pre_bundle),
    })

    run([candidate, "migrate"], env=dict(old_env, AEGIS_DSN=v12_dsn))
    run([candidate, "migrate"], env=dict(old_env, AEGIS_DSN=v12_dsn))
    assert query(v12_dsn, "SELECT version FROM aegis_version") == "13"
    assert row_digest(v12_dsn) == v12_rows and counts(v12_dsn) == v12_counts
    old_cold_env, _ = configure(old, v12_dsn, tmp, blob=initial_blob, workers="0")
    cold = old_start_probe(old, old_cold_env, 13)
    assert row_digest(v12_dsn) == v12_rows and counts(v12_dsn) == v12_counts
    save(out, "d01-exact-old-cold-rejection", cold)

    # New ordinary material after v13 is deliberately absent from the rollback
    # pair and present in the independent v13 database+Blob pair.
    new_blob = initial_blob
    sql("CREATE ROLE v13_writer LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE; GRANT CONNECT ON DATABASE aud012_v12 TO v13_writer")
    blob_backup.once(v12_dsn, """GRANT USAGE ON SCHEMA public TO v13_writer;
    GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO v13_writer;
    GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO v13_writer;""")
    v13_writer_dsn = v12_dsn.replace("user=fixture", "user=v13_writer")
    new_env, _ = configure(candidate, v13_writer_dsn, tmp, blob=new_blob, workers="0", tokens=tokens)
    with live_api(candidate, new_env, tokens) as api:
        assert published_reference(api, release_path, snapshot_path) == historical_reference
        new_material = must(api, "editor", "POST", project + "/materials",
                            {"name": "AUD-012 post-migration note", "body": "Harmless v13 ordinary note."}, 201)
        new_upload = stream(api, project, new_material["id"], "aud012-after", NEW_BODY)
        new_content_path = f"{project}/artifacts/{new_upload['id']}/versions/1/content"
        assert hashlib.sha256(raw(api, "viewer", "GET", new_content_path)).hexdigest() == hashlib.sha256(NEW_BODY).hexdigest()
        assert must(api, "viewer", "GET", f"{project}/jobs/{pending_job}")["state"] == "queued"
    post_v13_rows = row_digest(v12_dsn)
    post_v13_counts = counts(v12_dsn)
    assert query(v12_dsn, "SELECT version FROM aegis_version") == "13"

    # Independent v13 restore preserves both the pre-existing history and the
    # later v13 writes. The old-version rollback is a separate v12 pre-upgrade restore.
    v13_bundle = out / "post-v13-pair"
    v13_manifest = blob_backup.backup(v12_dsn, new_blob, v13_bundle)
    assert v13_manifest["schema"] == 13 and len(v13_manifest["objects"]) >= len(pre_manifest["objects"])
    sql("CREATE DATABASE aud012_v13_restore")
    sql("CREATE DATABASE aud012_v12_restore")
    restored_v13_dsn = dsn.replace("dbname=postgres", "dbname=aud012_v13_restore")
    restored_v12_dsn = dsn.replace("dbname=postgres", "dbname=aud012_v12_restore")
    restored_v13_blob, restored_v12_blob = tmp / "blobs-v13-restored", tmp / "blobs-v12-rollback"
    assert blob_backup.restore(restored_v13_dsn, v13_bundle, restored_v13_blob) == v13_manifest
    assert query(restored_v13_dsn, "SELECT version FROM aegis_version") == "13"
    assert row_digest(restored_v13_dsn) == post_v13_rows and counts(restored_v13_dsn) == post_v13_counts
    restored_env, _ = configure(candidate, restored_v13_dsn, tmp, blob=restored_v13_blob, workers="0", tokens=tokens)
    with live_api(candidate, restored_env, tokens) as api:
        assert published_reference(api, release_path, snapshot_path) == historical_reference
        assert hashlib.sha256(raw(api, "viewer", "GET", old_content_path)).hexdigest() == hashlib.sha256(OLD_BODY).hexdigest()
        assert hashlib.sha256(raw(api, "viewer", "GET", new_content_path)).hexdigest() == hashlib.sha256(NEW_BODY).hexdigest()
        assert must(api, "viewer", "GET", f"{project}/jobs/{pending_job}")["state"] == "queued"
    assert blob_backup.restore(restored_v12_dsn, pre_bundle, restored_v12_blob) == pre_manifest
    assert query(restored_v12_dsn, "SELECT version FROM aegis_version") == "12"
    assert row_digest(restored_v12_dsn) == v12_rows and counts(restored_v12_dsn) == v12_counts
    rollback_env, _ = configure(old, restored_v12_dsn, tmp, blob=restored_v12_blob, workers="0", tokens=tokens)
    with live_api(old, rollback_env, tokens) as api:
        assert published_reference(api, release_path, snapshot_path) == historical_reference
        assert hashlib.sha256(raw(api, "viewer", "GET", old_content_path)).hexdigest() == hashlib.sha256(OLD_BODY).hexdigest()
        status, _ = api.request("viewer", "GET", new_content_path)
        assert status == 404
        assert must(api, "viewer", "GET", f"{project}/jobs/{pending_job}")["state"] == "queued"
    save(out, "d03-d04-paired-upgrade-and-rollback", {
        "v12_preupgrade_bundle": str(pre_bundle), "v12_bundle_schema": pre_manifest["schema"],
        "v12_bundle_blob_objects": len(pre_manifest["objects"]),
        "candidate_schema_after_migrate": 13, "migration_idempotent": True,
        "v13_bundle": str(v13_bundle), "v13_bundle_schema": v13_manifest["schema"],
        "v13_bundle_blob_objects": len(v13_manifest["objects"]),
        "v13_restore_row_digests_equal": True, "v13_restore_old_and_new_blobs_verified": True,
        "v13_writer_database_role": "v13_writer", "old_new_writer_identity_separated": True,
        "preexisting_signed_publication_and_ordinary_snapshot_preserved": historical_reference,
        "preupgrade_v12_restore_old_binary_readable": True,
        "post_v13_data_absent_from_v12_rollback": True,
        "no_schema_downgrade_performed": True,
        "v12_source_rows_before_migration": v12_counts,
        "v13_source_rows_after_new_data": post_v13_counts,
    })
    save(out, "receiver-and-provider-scope", {
        "ordinary_static_artifact_content_hashes": {
            "pre_migration": hashlib.sha256(OLD_BODY).hexdigest(),
            "post_migration": hashlib.sha256(NEW_BODY).hexdigest(),
        },
        "provider_configured": False, "provider_calls": 0, "actual_model_calls": 0,
        "ordinary_archival_only": True, "signed_publication_historical_read": True,
        "signed_model_consumption_used": False,
    })


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    configure_git_context()
    try:
        with TemporaryDirectory(prefix="b12-aud012-cutover-", dir="/tmp") as folder:
            tmp = Path(folder)
            with database(tmp) as (dsn, sql, _restart):
                exercise(tmp, args.out, dsn, sql)
    except Exception as error:
        import traceback
        save(args.out, "harness-failure", {"exception_type": type(error).__name__,
             "exception": str(error), "traceback": traceback.format_exc(),
             "classification": "preserved harness failure; no pass claim"})
        raise
    print(f"PASS AUD-012 isolated v12/v13 migration, old cold rejection, and distinct paired restore; evidence={args.out}")


if __name__ == "__main__":
    main()
