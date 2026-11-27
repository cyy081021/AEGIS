"""Verify fixed-context v6→v7 against a real history and paired database/Blob backup."""
import argparse
import json
import subprocess
import tarfile
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from agent_local_model import local_server
from agent_v040 import permission
from context_selection import FIX, begin, control, publication, selection_manifest
from context_selection_migration import BLOB, setup_env, stable_json
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c2_joint import rejection
from core_c31 import manifest, request
from core_c3_packets import read, write
from core_c3_retrieval import seed_index
from core_c3_run import wait
from core_r1_slices import upload
from http_fixture import Client, must
from migration_core_c0 import build_revision
from migration_core_c1 import readback, restored_env, sha
from migration_v4 import blob_backup, reviewed_fixture
from runtime_v030 import raw

BASE = "4cf240cab772a92f381710a02ece794ab4a080e3"
TABLES = {
    "coreb_manifests": "id",
    "coreb_conversations": "id",
    "coreb_messages": "project_id,conversation_id,seq",
    "coreb_invocations": "id",
    "corec2_invocation_outputs": "project_id,invocation_id",
    "coreb_context_selection_publications": "project_id,invocation_id",
    "fixed_context_source_members": "project_id,snapshot_id,ordinal",
    "artifact_versions": "project_id,artifact_id,version",
}


def historical_binary(tmp):
    probe = subprocess.run(["git", "rev-parse", "--verify", "HEAD"], cwd=ROOT, capture_output=True)
    if probe.returncode == 0:
        return build_revision(tmp, BASE)
    # A Windows-linked worktree references a Windows gitdir from WSL.
    archive = tmp / "selector-v6.tar"
    with archive.open("wb") as handle:
        subprocess.run(["git.exe", "archive", BASE, "go.mod", "go.sum", "cmd", "internal"],
                       cwd=ROOT, stdout=handle, check=True)
    source = tmp / "selector-v6"
    source.mkdir()
    with tarfile.open(archive) as bundle:
        bundle.extractall(source, filter="data")
    binary = tmp / "aegis-selector-v6"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=source)
    return binary


def fingerprint(query):
    result = {}
    for table, order in TABLES.items():
        row = "to_jsonb(t)"
        if table == "coreb_invocations":
            row += " - ARRAY['selector_wire_request','selector_wire_result']"
        value = query(f"SELECT coalesce(jsonb_agg({row} ORDER BY {order}),'[]') FROM {table} t")
        count = len(json.loads(value))
        assert count > 0, table
        result[table] = {"rows": count, "sha256": sha(value.encode())}
    return result


def seed_history(binary, env, tokens, relay):
    with service(binary, env) as origin:
        api = Client(origin, tokens)
        typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
        p, material, _ = reviewed_fixture(api)
        for key in ("model.invoke@1", "words@1"):
            permission(api, p, key, True)
        artifact = upload(api, p, material, "legacy", "selector-protocol-migration", BLOB)
        content = p + f"/artifacts/{artifact['id']}/versions/{artifact['version']}/content"
        assert sha(raw(api, "viewer", "GET", content)) == sha(BLOB)
        select = selection_manifest(api, p)
        target = manifest(api, p, "selector-target", "document-review")
        q = next(item for item in read(FIX / "questions.json") if item["id"] == "en04")
        seed_index(api, p, [d for d in read(FIX / "documents.json") if d["family"] == q["family"]])
        search = request(typed, p, q, "g8")["response"]
        relay[2]["mode"] = "fixture"
        _, turn = begin(typed, p, select, target, q, search, "strict-before-protocol")
        invocation = wait(api, p, turn)
        published = publication(typed, p, turn, "published")
        assert len(relay[1]) == 1 and invocation["state"] == "succeeded"
        assert json.loads(relay[1][0]["request_utf8"])["response_format"]["type"] == "json_schema"
        assert "selector_wire_request" not in invocation and "selector_wire_result" not in invocation
        invocation_path = p + f"/invocations/{invocation['id']}"
        output_path = invocation_path + "/output"
        output = must(api, "editor", "GET", output_path)
        publication_path = p + f"/context-selections/{turn['id']}"
        return {"originals": {invocation_path: invocation, output_path: output},
                "content": {content: sha(BLOB)}, "publication_path": publication_path, "publication": published}


def check_history(binary, env, tokens, history):
    readback(binary, env, tokens, history)
    with service(binary, env) as origin:
        typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
        assert must(typed, "editor", "GET", history["publication_path"]) == history["publication"]


def exercise(tmp, dsn, sql, relay, embedding, args):
    old = historical_binary(tmp)
    new = tmp / "aegis-selector-protocol"
    run(["go", "build", "-o", new, "./cmd/aegis"], cwd=ROOT)
    env, tokens = setup_env(tmp, dsn, relay, embedding, args.server, args.model)
    run([old, "migrate"], env=env)
    assert sql("SELECT version FROM fixed_context_schema") == "6"
    history = seed_history(old, env, tokens, relay)
    before = fingerprint(sql)
    print("PASS strict v6 binary created historical Selector and archived Blob", flush=True)

    with service(old, env):
        live_writer = rejection(new, "migrate", env, "disconnect")
    blobs = Path(env["AEGIS_BLOB_DIR"])
    pre_path = tmp / "v6-backup"
    pre = blob_backup.backup(dsn, blobs, pre_path)
    assert pre["objects"]
    old_copy = restored_env(tmp, "selector_protocol_pre", env, pre_path, sql)
    check_history(old, old_copy, tokens, history)
    assert fingerprint(lambda q: blob_backup.once(old_copy["AEGIS_DSN"], q)) == before
    print("PASS fenced live v6 writer and restored paired v6 backup", flush=True)

    sql("""CREATE FUNCTION fail_selector_protocol() RETURNS event_trigger LANGUAGE plpgsql AS $$
      BEGIN IF EXISTS (SELECT FROM fixed_context_schema WHERE version=7) THEN
      RAISE EXCEPTION 'injected protocol DDL failure'; END IF; END $$;
      CREATE EVENT TRIGGER fail_selector_protocol ON ddl_command_end WHEN TAG IN ('ALTER TABLE')
      EXECUTE FUNCTION fail_selector_protocol()""")
    rollback = rejection(new, "migrate", env, "injected protocol DDL failure")
    assert sql("SELECT version FROM fixed_context_schema") == "6"
    assert sql("""SELECT count(*) FROM pg_attribute WHERE attrelid='coreb_invocations'::regclass
        AND attname IN ('selector_wire_request','selector_wire_result') AND NOT attisdropped""") == "0"
    assert fingerprint(sql) == before
    sql("DROP EVENT TRIGGER fail_selector_protocol; DROP FUNCTION fail_selector_protocol()")
    print("PASS late DDL failure rolled back columns, marker, and historical rows", flush=True)

    for _ in range(2):
        run([new, "migrate"], env=env)
    assert sql("SELECT version FROM fixed_context_schema") == "7"
    assert sql("SELECT version FROM aegis_version") == "9"
    assert sql("""SELECT count(*) FROM coreb_invocations
        WHERE selector_wire_request IS NOT NULL OR selector_wire_result IS NOT NULL""") == "0"
    legacy_fence = {mode: rejection(old, mode, env, "fixed context schema") for mode in ("serve", "migrate")}
    check_history(new, env, tokens, history)
    assert fingerprint(sql) == before
    post_path = tmp / "v7-backup"
    post = blob_backup.backup(dsn, blobs, post_path)
    assert post["objects"] == pre["objects"]
    new_copy = restored_env(tmp, "selector_protocol_post", env, post_path, sql)
    check_history(new, new_copy, tokens, history)
    assert fingerprint(lambda q: blob_backup.once(new_copy["AEGIS_DSN"], q)) == before
    print("PASS idempotent 6→7, old binary fencing, exact historical GETs and paired v7 restore", flush=True)
    return dict(
        historical_revision=BASE, fixed_context_schema=[6, 7], aegis_schema=[9, 9],
        postgres=sql("SHOW server_version"), live_writer_fenced=live_writer, late_ddl_rollback=rollback,
        old_binary_fenced=legacy_fence, preserved_rows=before, invented_wire_metadata=0,
        historical_receipt_sha256={path: sha(stable_json(value))
                                  for path, value in history["originals"].items()},
        historical_publication_sha256=sha(stable_json(history["publication"])),
        preserved_blob_sha256=history["content"],
        paired_backup_restore=[
            dict(component_version=version, object_count=len(bundle["objects"]), db_sha256=bundle["db_sha256"])
            for version, bundle in ((6, pre), (7, post))
        ],
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("server", "model", "out"):
        parser.add_argument("--" + key, type=Path, required=True)
    args = parser.parse_args()
    if args.out.exists():
        parser.error("choose a new evidence path")
    options = dict(invalid_reference=False, omit_mandatory=False, insufficient=False, one_only=False)
    with TemporaryDirectory(prefix="selector-protocol-migration-", dir="/tmp") as folder:
        tmp = Path(folder)
        with (database(tmp) as (dsn, sql, _), encoder() as embedding,
              local_server(args.server.resolve(), args.model.resolve()) as native,
              recording_relay(native, lambda payload: control(payload, options)) as relay):
            result = exercise(tmp, dsn, sql, relay, embedding, args)
    write(args.out, result)


if __name__ == "__main__":
    main()
