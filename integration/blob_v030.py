"""Standalone PostgreSQL + HTTP acceptance for v0.3 file-backed artifacts."""
import base64
from concurrent.futures import ThreadPoolExecutor
import hashlib
import http.client
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
from urllib.error import HTTPError
from urllib.parse import urlsplit
import urllib.request

from acceptance import database
from http_fixture import Client, must
from runtime_v030 import running_service, setup
from research_acceptance import prepare, check


def raw_call(api, actor, method, path, data=None):
    request = urllib.request.Request(
        api.base + path, data=data, method=method,
        headers={"Authorization": "Bearer " + api.tokens[actor]},
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(request, timeout=45)
    except HTTPError as exc:
        response = exc
    with response:
        return response.status, response.read()


def create_stream(api, project, material, name, data):
    path = f"{project}/artifact-streams?material_id={material}&name={name}&filename={name}.bin"
    status, body = raw_call(api, "editor", "POST", path, data)
    return status, json.loads(body) if status == 201 else body


def upload_partial_and_disconnect(api, project, material, name, payload):
    target = urlsplit(api.base + f"{project}/artifact-streams?material_id={material}&name={name}&filename=partial.bin")
    conn = http.client.HTTPConnection(target.hostname, target.port, timeout=5)
    conn.putrequest("POST", target.path + "?" + target.query)
    conn.putheader("Authorization", "Bearer " + api.tokens["editor"])
    conn.putheader("Content-Type", "application/octet-stream")
    conn.putheader("Content-Length", str(len(payload) + 8192))
    conn.endheaders()
    conn.send(payload)
    conn.sock.shutdown(socket.SHUT_WR)
    response = conn.getresponse()
    status, body = response.status, response.read()
    conn.close()
    return status, body


def exercise(tmp, dsn, sql):
    binary, env, tokens = setup(tmp, dsn)
    blobs = Path(env["AEGIS_BLOB_DIR"])
    env["AEGIS_BLOB_MAX_BYTES"] = str(2 << 20)
    env["AEGIS_BLOB_PROJECT_BYTES"] = str(6 << 20)
    # Without an external directory, preserve the PostgreSQL chunk backend for
    # compatibility through 1 MiB while refusing larger stream bodies.
    legacy_env = dict(env)
    legacy_env.pop("AEGIS_BLOB_DIR")
    with running_service(binary, legacy_env) as (legacy_base, _):
        legacy_api = Client(legacy_base, tokens)
        project, material, old_artifact = prepare(legacy_api)
        pg_payload = bytes((i * 13) & 0xff for i in range(70_123))
        status, pg_version = create_stream(legacy_api, project, material, "pg-chunks", pg_payload)
        check(status, 201)
        check(pg_version["byte_length"], len(pg_payload))
        check(sql(f"SELECT backend FROM artifact_blob_versions WHERE artifact_id={pg_version['id']} AND version=1"), "pg_chunks")
        check(raw_call(legacy_api, "viewer", "GET", f"{project}/artifacts/{pg_version['id']}/versions/1/content"), (200, pg_payload))
        pg_json = must(legacy_api, "viewer", "GET", f"{project}/artifacts/{pg_version['id']}/versions/1")
        check(base64.b64decode(pg_json["content_base64"], validate=True), pg_payload)
        pg_exact = b"p" * (1 << 20)
        status, exact_pg = create_stream(legacy_api, project, material, "pg-exact-limit", pg_exact)
        check((status, exact_pg["byte_length"]), (201, len(pg_exact)))
        status, _ = create_stream(legacy_api, project, material, "pg-over-limit", pg_exact + b"!")
        check(status, 400)

    with running_service(binary, env) as (base, proc):
        api = Client(base, tokens)
        # The same database reopens with its paired, now-identified directory;
        # pre-existing PostgreSQL chunk versions remain readable.
        pg_json = must(api, "viewer", "GET", f"{project}/artifacts/{pg_version['id']}/versions/1")
        check(base64.b64decode(pg_json["content_base64"], validate=True), pg_payload)
        other_project, other_material, _ = prepare(api)

        # The old BYTEA API and the raw historical content route still work.
        old = must(api, "viewer", "GET", f"{project}/artifacts/{old_artifact}/versions/1")
        check(base64.b64decode(old["content_base64"], validate=True), b"Widget manual v1\nSupported format: plain text.\n")
        status, old_raw = raw_call(api, "viewer", "GET", f"{project}/artifacts/{old_artifact}/versions/1/content")
        check((status, old_raw), (200, b"Widget manual v1\nSupported format: plain text.\n"))

        exact = bytes((i * 31 + 9) & 0xff for i in range(2 << 20))
        status, first = create_stream(api, project, material, "exact-limit", exact)
        check(status, 201)
        check((first["byte_length"], first["storage_backend"], first["storage_key"]),
              (len(exact), "file_sha256", hashlib.sha256(exact).hexdigest()))
        object_path = blobs / first["storage_key"][:2] / (first["storage_key"] + ".blob")
        check(object_path.read_bytes(), exact)
        status, got = raw_call(api, "viewer", "GET", f"{project}/artifacts/{first['id']}/versions/1/content")
        check((status, got), (200, exact))
        target = urlsplit(api.base + f"{project}/artifacts/{first['id']}/versions/1/content")
        download = http.client.HTTPConnection(target.hostname, target.port, timeout=5)
        download.request("GET", target.path, headers={"Authorization": "Bearer " + tokens["viewer"]})
        response = download.getresponse()
        expected_download_length = int(response.getheader("Content-Length"))
        prefix = response.read(4096)
        download.close()
        check((response.status, expected_download_length, len(prefix)), (200, len(exact), 4096))
        check(len(prefix) < expected_download_length, True)
        check(must(api, "viewer", "GET", f"{project}/artifacts/{first['id']}/versions/1", expected=400)["error"], "Bad Request")

        # The exact per-version maximum is inclusive; one byte above it rolls
        # back the artifact identity and any staged file.
        before = sql(f"SELECT count(*) FROM artifacts WHERE project_id={project[1:]} AND name='over-limit'")
        status, body = create_stream(api, project, material, "over-limit", exact + b"x")
        check(status, 400)
        check(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project[1:]} AND name='over-limit'"), before)
        check(not any(p.name.startswith(".aegis-blob-tmp-") for p in blobs.iterdir()), True)

        # Fill a second project's stream quota to 5 MiB, then race two distinct
        # 600 KiB creates against the final 1 MiB. The project lock admits one.
        base_payload = b"b" * (2 << 20)
        ids = []
        for n in range(2):
            status, meta = create_stream(api, other_project, other_material, f"quota-base-{n}", base_payload)
            check(status, 201)
            ids.append(meta["id"])
        status, meta = create_stream(api, other_project, other_material, "quota-base-2", b"c" * (1 << 20))
        check(status, 201)
        race = b"quota-race" * 60_000
        def create_race(i):
            return create_stream(api, other_project, other_material, f"quota-race-{i}", race)[0]
        with ThreadPoolExecutor(max_workers=2) as pool:
            statuses = list(pool.map(create_race, (0, 1)))
        check(sorted(statuses), [201, 400])

        # Both cross-project access and missing files fail closed.
        status, missing_body = raw_call(api, "viewer", "GET", f"{other_project}/artifacts/{first['id']}/versions/1/content")
        check(status, 404)
        saved = object_path.read_bytes()
        parked = object_path.with_suffix(".parked")
        object_path.rename(parked)
        try:
            status, missing_body = raw_call(api, "viewer", "GET", f"{project}/artifacts/{first['id']}/versions/1/content")
            check(status, 500)
            check(len(missing_body) < len(exact), True)
        finally:
            parked.rename(object_path)

        # A matching object with damaged bytes is rejected before response
        # output; restore the exact bytes for subsequent read/cleanup checks.
        object_path.write_bytes(b"!" + saved[1:])
        status, broken_body = raw_call(api, "viewer", "GET", f"{project}/artifacts/{first['id']}/versions/1/content")
        check(status, 500)
        check(len(broken_body) < len(exact), True)
        object_path.write_bytes(saved)
        check(raw_call(api, "viewer", "GET", f"{project}/artifacts/{first['id']}/versions/1/content"), (200, exact))

        # Independently corrupt the DB manifest while the retention trigger is
        # paused; StreamTo compares it with artifact_versions before output.
        sql("ALTER TABLE artifact_blob_versions DISABLE TRIGGER retain_artifact_blob_version")
        try:
            sql(f"UPDATE artifact_blob_versions SET sha256=decode(repeat('00',32),'hex') WHERE project_id={project[1:]} AND artifact_id={first['id']} AND version=1")
            status, manifest_body = raw_call(api, "viewer", "GET", f"{project}/artifacts/{first['id']}/versions/1/content")
            check(status, 500)
            check(len(manifest_body) < len(exact), True)
        finally:
            sql(f"UPDATE artifact_blob_versions SET sha256=decode('{first['storage_key']}','hex') WHERE project_id={project[1:]} AND artifact_id={first['id']} AND version=1")
            sql("ALTER TABLE artifact_blob_versions ENABLE TRIGGER retain_artifact_blob_version")

        # Simulate the same session-level exclusive advisory lock used by a
        # DB+directory backup; a file write must wait for the paired snapshot.
        pg = Path(os.environ["PGBIN"])
        locker = subprocess.Popen([pg / "psql", "-XAt", dsn], stdin=subprocess.PIPE,
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1)
        locker.stdin.write("SELECT pg_advisory_lock(88410302003);\n\\echo BLOB_LOCK_HELD\nSELECT pg_sleep(0.9);\nSELECT pg_advisory_unlock(88410302003);\n\\q\n")
        locker.stdin.flush()
        while True:
            line = locker.stdout.readline()
            if not line:
                raise RuntimeError(locker.stderr.read())
            if "BLOB_LOCK_HELD" in line:
                break
        started = time.monotonic()
        status, _ = create_stream(api, project, material, "wait-for-backup-lock", b"backup-lock" * 1000)
        elapsed = time.monotonic() - started
        check(status, 201)
        check(elapsed >= 0.5, True)
        locker.wait(timeout=5)
        check(locker.returncode, 0)

        # Make the expected shard path a regular file to force a real rename
        # destination failure after staging; DB version creation rolls back.
        failure_data = next((b"disk-fault-" + str(i).encode()) * 7000 for i in range(1000)
                            if not (blobs / hashlib.sha256((b"disk-fault-" + str(i).encode()) * 7000).hexdigest()[:2]).exists())
        failure_key = hashlib.sha256(failure_data).hexdigest()
        shard_blocker = blobs / failure_key[:2]
        shard_blocker.write_text("force ENOTDIR", encoding="ascii")
        try:
            status, _ = create_stream(api, project, material, "disk-write-failure", failure_data)
            check(status, 500)
            check(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project[1:]} AND name='disk-write-failure'"), "0")
            check(not any(p.name.startswith(".aegis-blob-tmp-") for p in blobs.iterdir()), True)
        finally:
            shard_blocker.unlink(missing_ok=True)

        # A prematurely closed Content-Length body returns an I/O error and
        # leaves neither artifact identity nor manifest/chunk metadata.
        status, _ = upload_partial_and_disconnect(api, project, material, "truncated", b"t" * 120_000)
        check(status, 400)
        check(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project[1:]} AND name='truncated'"), "0")

        # Force a late audit/SQL error after the atomic rename. The identity and
        # manifest roll back while the uncertain object remains for safe GC.
        audit_fault = b"late-audit-failure" * 9000
        audit_key = hashlib.sha256(audit_fault).hexdigest()
        sql("ALTER TABLE audit_events ADD CONSTRAINT deny_blob_create CHECK(action <> 'artifact.create') NOT VALID")
        try:
            status, _ = create_stream(api, project, material, "late-audit-failure", audit_fault)
            check(status, 400)
            check(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project[1:]} AND name='late-audit-failure'"), "0")
            check((blobs / audit_key[:2] / (audit_key + ".blob")).exists(), True)
        finally:
            sql("ALTER TABLE audit_events DROP CONSTRAINT deny_blob_create")

        # Kill the serving process while it blocks reading the remainder of a
        # raw upload. The uncommitted .tmp survives process death; blob-check
        # removes it only after taking the exclusive maintenance lock.
        target = urlsplit(api.base + f"{project}/artifact-streams?material_id={material}&name=crash-orphan&filename=crash.bin")
        conn = http.client.HTTPConnection(target.hostname, target.port, timeout=5)
        conn.putrequest("POST", target.path + "?" + target.query)
        conn.putheader("Authorization", "Bearer " + api.tokens["editor"])
        conn.putheader("Content-Type", "application/octet-stream")
        conn.putheader("Content-Length", str(2 << 20))
        conn.endheaders()
        conn.send(b"z" * (64 << 10))
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline and not any(p.name.startswith(".aegis-blob-tmp-") for p in blobs.iterdir()):
            time.sleep(0.01)
        check(any(p.name.startswith(".aegis-blob-tmp-") for p in blobs.iterdir()), True)
        proc.kill()
        proc.wait(timeout=10)
        conn.close()
        check(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project[1:]} AND name='crash-orphan'"), "0")

        # Only managed temporaries and orphan objects are removed, under the
        # exclusive maintenance lock; committed references remain intact.
        orphan_key = hashlib.sha256(b"unreferenced managed file").hexdigest()
        orphan = blobs / orphan_key[:2] / (orphan_key + ".blob")
        orphan.parent.mkdir(mode=0o700, exist_ok=True)
        orphan.write_bytes(b"orphan")
        temporary = blobs / ".aegis-blob-tmp-fixture"
        temporary.write_bytes(b"abandoned after crash")
        with running_service(binary, env):
            result = subprocess.run([binary, "blob-check"], env=env, capture_output=True, text=True)
            check(result.returncode, 0)
            report = json.loads(result.stdout)
            check(report["removed_files"] >= 4, True)
        check(not orphan.exists() and not temporary.exists(), True)
        check(sql(f"SELECT count(*) FROM artifact_blob_versions WHERE project_id={project[1:]} AND backend='file_sha256'"), "2")

        # Empty or mismatched directories, and omitted configuration, must not
        # silently serve committed files or let a cleaner run against the wrong
        # data tree.
        no_dir = dict(env)
        no_dir.pop("AEGIS_BLOB_DIR")
        result = subprocess.run([binary, "blob-check"], env=no_dir, capture_output=True, text=True)
        check(result.returncode != 0, True)
        wrong_dir = tmp / "wrong-blob-store"
        wrong_dir.mkdir(mode=0o700)
        os.chmod(wrong_dir, 0o700)
        result = subprocess.run([binary, "blob-check"], env=dict(env, AEGIS_BLOB_DIR=str(wrong_dir)), capture_output=True, text=True)
        check(result.returncode != 0, True)
        wrong_marker = tmp / "wrong-marker-store"
        wrong_marker.mkdir(mode=0o700)
        os.chmod(wrong_marker, 0o700)
        (wrong_marker / ".aegis-blob-store-id").write_text("00000000-0000-0000-0000-000000000000\n", encoding="ascii")
        sentinel = wrong_marker / "keep-me"
        sentinel.write_text("user data", encoding="ascii")
        result = subprocess.run([binary, "blob-check"], env=dict(env, AEGIS_BLOB_DIR=str(wrong_marker)), capture_output=True, text=True)
        check(result.returncode != 0 and sentinel.read_text(encoding="ascii") == "user data", True)

        # A lower limit on a later run affects new writes, never stored reads.
        proc.kill()
        proc.wait(timeout=10)
        lower_env = dict(env, AEGIS_BLOB_MAX_BYTES=str(256 << 10))
        with running_service(binary, lower_env) as (lower_base, _):
            lower_api = Client(lower_base, tokens)
            check(raw_call(lower_api, "viewer", "GET", f"{project}/artifacts/{first['id']}/versions/1/content"), (200, exact))
            check(raw_call(lower_api, "viewer", "GET", f"{project}/artifacts/{exact_pg['id']}/versions/1/content"), (200, pg_exact))
            status, _ = create_stream(lower_api, project, material, "after-limit-reduction", b"n" * (300 << 10))
            check(status, 400)

    print("PASS PostgreSQL fallback through 1 MiB, external objects >1 MiB, inclusive max, project quota race and old API compatibility")
    print("PASS missing/corrupt files fail before payload, write/SQL/transport failures, crash/temp/orphan recovery and backup-lock coordination")
    print("PASS wrong/missing directory refusal and stored versions remain readable after reducing the configured upload cap")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-blob-v030-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _):
            exercise(tmp, dsn, sql)
