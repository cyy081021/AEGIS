"""AUD-016: verify paired restore across the committed T1 boundary."""
import argparse
import base64
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import select
import shutil
import subprocess
from tempfile import TemporaryDirectory
from threading import Event, Thread
import time

from acceptance import ROOT, database, run
from b12_authorization import KEY
from b12_reference_baseline import frozen_inputs, save, setup_reference
from b12_signed_dispatch import create, pin_snapshot, prepare_manifests, set_grant, wait_for
from core_c1_joint import pin
from core_c1_tokenizer import ALIAS, CHAT, sha
from core_r1_faults import Service
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment


OLD = "5acc83cfbbf1179c0716a77d5c10482cf9b43021"


@contextmanager
def receiver(root, response_for=None):
    """HTTP and tokenizer stand-in. No model weights or generation process."""
    fixture = root / "not-a-model.fixture"
    fixture.write_bytes(b"AUD-016 deterministic transport fixture")
    template = "AUD-016 deterministic template fixture"
    build = "aud016-deterministic"
    config = root / "capacity.json"
    config.write_text(json.dumps(dict(
        version="llama.cpp-text-chat@1", model=ALIAS, model_path=str(fixture),
        model_sha256=sha(fixture.read_bytes()), template_sha256=sha(template.encode()),
        build_info=build, context_window=4096, output_reserve=384, safety_margin=64,
    )), encoding="utf-8")
    requests = []
    release = Event()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            if self.path != "/props":
                return self.send_error(404)
            self.write_reply(dict(model_alias=ALIAS, model_path=str(fixture), build_info=build,
                                  chat_template=template, default_generation_settings={"n_ctx": 4096}))

        def do_POST(self):
            wire = self.rfile.read(int(self.headers.get("Content-Length", 0)))
            body = json.loads(wire)
            if self.path == "/apply-template":
                return self.write_reply({"prompt": json.dumps(body["messages"], ensure_ascii=False)})
            if self.path == "/tokenize":
                return self.write_reply(dict(tokens=list(range(1, max(2, len(body["content"].encode()) // 12)))))
            if self.path != CHAT:
                return self.send_error(404)
            # Padding separates inline and Blob storage without changing the
            # same bounded, valid document-review payload.
            is_blob = any("Blob receipt fixture" in m["content"] for m in body["messages"])
            result = {"status": "partial", "summary": "The threshold is 48 crates. The retention window is unknown.", "citations": [1]}
            out = dict(model=ALIAS, choices=[dict(finish_reason="stop", message={"content": json.dumps(result)})])
            if is_blob:
                out["fixture_padding"] = "x" * 70000
            response = json.dumps(out).encode()
            status, media, declared = 200, "application/json", len(response)
            if response_for is not None:
                status, media, response, declared = response_for(body["messages"], response)
            requests.append(dict(invocation_id=self.headers["X-AEGIS-Invocation-ID"],
                                 request_sha256=sha(wire), request_utf8=wire.decode(),
                                 response_sha256=sha(response), response_utf8=response.decode(), status=status,
                                 declared_length=declared))
            if not release.wait(15):
                return self.send_error(503)
            if status is None:
                self.close_connection = True
                return
            self.write_reply(response, status, media, declared)

        def write_reply(self, data, status=200, media="application/json", declared=None):
            wire = data if isinstance(data, bytes) else json.dumps(data).encode()
            self.send_response(status)
            self.send_header("Content-Type", media)
            self.send_header("Content-Length", str(len(wire) if declared is None else declared))
            self.end_headers()
            try:
                self.wfile.write(wire)
            except (BrokenPipeError, ConnectionResetError):
                # The receiver keeps its own observation when the client is retired.
                pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}{CHAT}", config, requests, release
        finally:
            release.set()
            server.shutdown()
            thread.join()


def build(root, commit):
    source = root / commit
    source.mkdir()
    archive = source / "source.tar"
    run(["git", "archive", "--output", archive, commit, "cmd", "internal", "go.mod", "go.sum"], cwd=ROOT)
    run(["tar", "-xf", archive, "-C", source])
    binary = source / "aegis"
    run(["go", "build", "-buildvcs=false", "-tags", "aegis_b12_fixture", "-o", binary, "./cmd/aegis"], cwd=source)
    return binary


@contextmanager
def hold_settlement(dsn, conversation):
    # T1 locks only the Invocation. The later T2 needs the Conversation first.
    with subprocess.Popen([blob_backup.program("psql"), "-XAtq", "-v", "ON_ERROR_STOP=1", dsn],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1) as client:
        try:
            client.stdin.write(f"BEGIN;\nSELECT 'ready' FROM coreb_conversations WHERE id={int(conversation)} FOR UPDATE;\n")
            client.stdin.flush()
            assert select.select([client.stdout], [], [], 10)[0]
            assert client.stdout.readline().strip() == "ready"
            yield
        finally:
            client.terminate()
            client.wait(timeout=10)


def ledger(query, invocation):
    return json.loads(query(f"""SELECT jsonb_build_object(
      'invocation', to_jsonb(i), 'receipt', to_jsonb(r), 'publication', to_jsonb(v),
      'assistant', (SELECT coalesce(jsonb_agg(m ORDER BY m.seq),'[]')
        FROM coreb_messages m WHERE (m.project_id,m.conversation_id)=(i.project_id,i.conversation_id) AND m.role='assistant'))
      FROM coreb_invocations i
      LEFT JOIN corec2_invocation_outputs r ON(r.project_id,r.invocation_id)=(i.project_id,i.id)
      LEFT JOIN coreb_signed_result_publications v ON(v.project_id,v.invocation_id)=(i.project_id,i.id)
      WHERE i.id={int(invocation)}"""))


def pending_receipt(sql, invocation, storage):
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        entry = ledger(sql, invocation)
        if entry["receipt"] and sql("""SELECT EXISTS(SELECT FROM pg_stat_activity
          WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%coreb_conversations%' AND query LIKE '%FOR UPDATE%')""") == "t":
            assert entry["invocation"]["state"] == "running" and entry["publication"] is None and not entry["assistant"]
            assert entry["receipt"]["storage"] == storage
            return entry
        time.sleep(.03)
    raise AssertionError("No committed T1 with active T2 wait")


def old_serve_must_reject(binary, env, expected, output, case):
    actual = subprocess.run([binary, "serve"], env=env, capture_output=True, text=True, timeout=12)
    assert actual.returncode != 0, actual.stderr
    assert f"unsupported AEGIS schema version {expected} (want 13)" in actual.stderr
    assert "listening on" not in actual.stderr
    save(output, f"old-v13-{case}", dict(exit_status=actual.returncode, stderr=actual.stderr))


def fixture_env(env, blobs, endpoint, capacity):
    isolated = dict(env, AEGIS_BLOB_DIR=str(blobs), AEGIS_MODEL_ENDPOINT=endpoint,
                    AEGIS_MODEL_CAPACITY_FILE=str(capacity), AEGIS_MODEL_ID=ALIAS, AEGIS_SKILL_TRUST_ADMINS="owner")
    for name in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY"):
        isolated.pop(name, None)
    return isolated


def exercise(root, out, old, new, dsn, sql, schema, protocol, source, endpoint, capacity, calls, release, mode):
    _, env, tokens = environment(root, dsn, old)
    assert sql("SELECT version FROM aegis_version") == "13"
    env = fixture_env(env, root / "source-blobs", endpoint, capacity)
    run([new, "migrate"], env=env)
    assert sql("SELECT version FROM aegis_version") == str(schema)
    old_serve_must_reject(old, env, schema, out, "before-t1")
    assert not calls
    api_server = Service(new, env)
    try:
        api = Client(api_server.start(), tokens)
        project, aid, rid, statement = setup_reference(api, root, source)
        exported = must(api, "owner", "GET", f"{project}/skill-releases/{rid}")
        save(out, "signed-release", dict(statement=statement, exported=exported))
        (out / "signed-statement.bin").write_bytes((root / "statement.bin").read_bytes())
        (out / "signature.bin").write_bytes(base64.b64decode(statement["signature_base64"], validate=True))
        run(["openssl", "pkey", "-in", root / "quartz-reference.pem", "-pubout", "-out", out / "public-key.pem"])
        run(["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", out / "public-key.pem",
             "-rawin", "-in", out / "signed-statement.bin", "-sigfile", out / "signature.bin"])
        (out / "reference.md").write_bytes(source)
        manifests = prepare_manifests(api, project)
        for key in (manifests["signed"]["effective"]["capability"], "model.invoke@1", KEY):
            set_grant(api, project, key, True)
        ref = pin("artifact", aid, "reference", source)
        ref["signed_reference"] = dict(contract_version=1, release_id=str(rid), version=statement["version"], revision=1)
        snapshot = pin_snapshot(api, project, ref)
        save(out, "fixed-snapshot", snapshot)
        prefix = "Blob receipt fixture. " if mode == "blob" else ""
        invocation = create(api, project, manifests, "signed", snapshot, f"aud016-{mode}",
                            prefix + protocol["question"])["invocation_id"]
        deadline = time.monotonic() + 10
        while not calls and time.monotonic() < deadline:
            time.sleep(.03)
        assert len(calls) == 1 and calls[0]["invocation_id"] == str(invocation)
        conversation = ledger(sql, invocation)["invocation"]["conversation_id"]
        with hold_settlement(dsn, conversation):
            release.set()
            original = pending_receipt(sql, invocation, "file_sha256" if mode == "blob" else "inline")
            api_server.kill()
    finally:
        api_server.kill()
    return project, tokens, env, invocation, original


def reject_bad_bundles(root, out, dsn, sql, bundle, key):
    checks = {}
    for defect in ("missing", "damaged"):
        sql(f"CREATE DATABASE aud016_{defect}")
        target_dsn = dsn.replace("dbname=postgres", f"dbname=aud016_{defect}")
        altered = root / f"bundle-{defect}"
        restored = root / f"blobs-{defect}"
        shutil.copytree(bundle, altered)
        blob = blob_backup.object_path(altered / "blobs", key)
        if defect == "missing":
            blob.unlink()
        else:
            with blob.open("r+b") as stream:
                stream.write(bytes([stream.read(1)[0] ^ 1]))
        try:
            blob_backup.restore(target_dsn, altered, restored)
        except (FileNotFoundError, ValueError) as err:
            if defect == "missing":
                assert isinstance(err, FileNotFoundError)
            else:
                assert "blob integrity mismatch" in str(err)
            assert not restored.exists()
            assert blob_backup.once(target_dsn, "SELECT to_regclass('aegis_version') IS NULL") == "t"
            checks[defect] = dict(error=str(err), database_empty=True, target_unpublished=True)
        else:
            raise AssertionError(f"restored a {defect} receipt Blob")
    save(out, "rejected-bundles", checks)


def reject_damaged_restores(root, out, new, dsn, sql, bundle, env, tokens, project, invocation, key, calls):
    checks = {}
    for defect in ("missing", "damaged"):
        sql(f"CREATE DATABASE aud016_runtime_{defect}")
        target = dsn.replace("dbname=postgres", f"dbname=aud016_runtime_{defect}")
        blobs = root / f"runtime-{defect}"
        blob_backup.restore(target, bundle, blobs)
        blob = blob_backup.object_path(blobs, key)
        if defect == "missing":
            blob.unlink()
        else:
            with blob.open("r+b") as stream:
                stream.write(bytes([stream.read(1)[0] ^ 1]))
        app = Service(new, dict(env, AEGIS_DSN=target, AEGIS_BLOB_DIR=str(blobs)))
        try:
            api = Client(app.start(), tokens)
            private = wait_for(api, project, invocation)
            assert private["state"] == "provider_error"
            final = ledger(lambda statement: blob_backup.once(target, statement), invocation)
            assert final["publication"]["decision"] == "not_published"
            assert final["publication"]["reason"] == "receipt_unavailable" and not final["assistant"]
            assert len(calls) == 1
            checks[defect] = dict(ledger=final, private=private, additional_requests=0)
        finally:
            app.kill()
    save(out, "rejected-restored-originals", checks)


def inspect_pair(root, out, old, new, schema, protocol, source, mode):
    with receiver(root) as (endpoint, capacity, calls, release), database(root) as (dsn, sql, _):
        try:
            project, tokens, env, invocation, original = exercise(
                root, out, old, new, dsn, sql, schema, protocol, source, endpoint, capacity, calls, release, mode,
            )
            verify_restore(root, out, old, new, schema, dsn, sql, project, tokens, env, invocation, original, calls, mode)
        finally:
            save(out, "http-receiver", calls)


def verify_restore(root, out, old, new, schema, dsn, sql, project, tokens, env, invocation, original, calls, mode):
    assert len(calls) == 1 and original["invocation"]["wire_request_sha256"] == calls[0]["request_sha256"]
    receipt, wire = original["receipt"], calls[0]
    digest = wire["response_sha256"]
    assert receipt["sha256"].removeprefix("\\x") == digest
    assert receipt["signed_request_sha256"] == wire["request_sha256"]
    assert receipt["signed_http"]["http_status"] == wire["status"] == 200
    assert receipt["signed_http"]["body_sha256"] == digest
    bundle = out / "t1-pair"
    manifest = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), bundle)
    if mode == "blob":
        assert receipt["storage_key"] == digest
        assert blob_backup.digest(blob_backup.object_path(bundle / "blobs", digest)) == digest
        reject_bad_bundles(root, out, dsn, sql, bundle, digest)
        reject_damaged_restores(root, out, new, dsn, sql, bundle, env, tokens, project, invocation, digest, calls)
    else:
        assert sha(bytes.fromhex(original["invocation"]["raw_result"].removeprefix("\\x"))) == digest
    sql("CREATE DATABASE aud016_independent")
    recovered_dsn = dsn.replace("dbname=postgres", "dbname=aud016_independent")
    recovered_blobs = root / "independent-blobs"
    assert blob_backup.restore(recovered_dsn, bundle, recovered_blobs) == manifest

    def restored_query(statement):
        return blob_backup.once(recovered_dsn, statement)

    assert ledger(restored_query, invocation) == original
    restore_env = dict(env, AEGIS_DSN=recovered_dsn, AEGIS_BLOB_DIR=str(recovered_blobs))
    old_serve_must_reject(old, restore_env, schema, out, "after-t1")
    assert ledger(restored_query, invocation) == original and len(calls) == 1
    recovered = Service(new, restore_env)
    try:
        api = Client(recovered.start(), tokens)
        readback = wait_for(api, project, invocation)
        assert readback["state"] == "succeeded"
    finally:
        recovered.kill()
    assert len(calls) == 1
    finished = ledger(restored_query, invocation)
    assert finished["publication"]["decision"] == "published" and len(finished["assistant"]) == 1
    assert finished["receipt"] == original["receipt"]
    complete = out / "t2-pair"
    complete_manifest = blob_backup.backup(recovered_dsn, recovered_blobs, complete)
    sql("CREATE DATABASE aud016_completed")
    completed_dsn = dsn.replace("dbname=postgres", "dbname=aud016_completed")
    completed_blobs = root / "completed-blobs"
    assert blob_backup.restore(completed_dsn, complete, completed_blobs) == complete_manifest
    completed = Service(new, dict(env, AEGIS_DSN=completed_dsn, AEGIS_BLOB_DIR=str(completed_blobs)))
    try:
        complete_api = Client(completed.start(), tokens)
        assert wait_for(complete_api, project, invocation) == readback
    finally:
        completed.kill()
    assert ledger(lambda statement: blob_backup.once(completed_dsn, statement), invocation) == finished
    assert len(calls) == 1
    save(out, "pair-verification", dict(before=original, after=finished, readback=readback, receiver=calls,
                                        completed_restored_identically=True, restored_store_id=manifest["storage_id"], new_requests=0))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate-commit", required=True)
    parser.add_argument("--approved-schema", required=True, type=int)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if args.approved_schema <= 13:
        parser.error("the approved startup fence must reject exact v13 before T1 writes")
    commit = run(["git", "rev-parse", f"{args.candidate_commit}^{{commit}}"], cwd=ROOT).stdout.strip()
    args.out.mkdir(parents=True, exist_ok=False)
    with TemporaryDirectory(prefix="aegis-aud016-pair-", dir="/tmp") as name:
        root = Path(name)
        old, new = build(root, OLD), build(root, commit)
        save(args.out, "builds", dict(old_source=OLD, old_sha256=blob_backup.digest(old),
                                     candidate_source=commit, candidate_sha256=blob_backup.digest(new),
                                     build_tags="aegis_b12_fixture"))
        protocol, original = frozen_inputs()
        for mode in ("inline", "blob"):
            case, out = root / mode, args.out / mode
            case.mkdir()
            out.mkdir()
            inspect_pair(case, out, old, new, args.approved_schema, protocol, original, mode)


if __name__ == "__main__":
    main()
