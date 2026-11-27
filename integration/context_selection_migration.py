"""Validate the fixed-context 5→6 upgrade against a real populated v5 deployment."""
import argparse
import json
import os
import secrets
import subprocess
import tarfile
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from agent_local_model import local_server
from core_a3_encoder_fixture import encoder
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c2_joint import rejection
from core_c31 import freeze, manifest, request
from core_r1_slices import upload
from document_feedback import fixture, scenario, seed
from http_fixture import Client, must
from migration_core_c0 import build_revision, create_coreb_history
from migration_core_c1 import readback, restored_env, sha
from migration_v4 import blob_backup, reviewed_fixture
from runtime_v030 import raw

BASE = "41dcf6132bad0a6d192f14dfb05735446feba135"
BLOB = b"Fixed-source component migration fixture.\n" * 15_000
TABLES = {
    "materials": "id",
    "artifact_versions": "project_id,artifact_id,version",
    "fixed_context_snapshots": "id",
    "fixed_context_source_members": "project_id,snapshot_id,ordinal",
    "fixed_context_invocations": "project_id,invocation_id",
    "coreb_manifests": "id",
    "coreb_conversations": "id",
    "coreb_messages": "project_id,conversation_id,seq",
    "coreb_invocations": "id",
    "coreb_document_feedback": "project_id,conversation_id",
    "corec2_invocation_outputs": "project_id,invocation_id",
    "semantic_searches": "id",
    "finding_reviews": "id",
    "goal_acceptances": "id",
    "audit_events": "id",
}


def stable_json(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()


def fingerprint(query):
    result = {}
    for table, order in TABLES.items():
        value = query(f"SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY {order}),'[]') FROM {table} t")
        count = len(json.loads(value))
        assert count > 0, table
        result[table] = {"rows": count, "sha256": sha(value.encode())}
    return result


def historical_binary(tmp):
    probe = subprocess.run(["git", "rev-parse", "--verify", "HEAD"], cwd=ROOT, capture_output=True)
    if probe.returncode == 0:
        return build_revision(tmp, BASE)
    # A Windows-linked worktree stores an absolute Windows gitdir. Windows Git
    # writes the archive to stdout so the WSL verifier can shed that dependency.
    archive = tmp / "historical.tar"
    with archive.open("wb") as target:
        subprocess.run(["git.exe", "archive", BASE, "go.mod", "go.sum", "cmd", "internal"],
                       cwd=ROOT, stdout=target, check=True)
    source = tmp / "historical"
    source.mkdir()
    with tarfile.open(archive) as bundle:
        bundle.extractall(source, filter="data")
    binary = tmp / "aegis-v5"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=source)
    return binary


def setup_env(tmp, dsn, native, embedding, server, model):
    endpoint, _, _, _ = native
    config = write_contract(tmp / "capacity.json", endpoint, server, model, reserve=384)
    tokens = {actor: secrets.token_urlsafe(32) for actor in ("owner", "editor", "viewer", "outside")}
    identities = tmp / "actors.json"
    identities.write_bytes(stable_json({actor: sha(token.encode()) for actor, token in tokens.items()}))
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env = {key: value for key, value in os.environ.items() if "API_KEY" not in key.upper()}
    env.update(AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identities), AEGIS_ADDR="127.0.0.1:0", AEGIS_WORKERS="0",
               AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic", AEGIS_EMBEDDING_URL=embedding,
               AEGIS_MODEL_CAPACITY_FILE=str(config), AEGIS_BLOB_DIR=str(blobs))
    return env, tokens


def seed_history(old, env, tokens, native):
    _, calls, gate, _ = native
    with service(old, env) as origin:
        api = Client(origin, tokens)
        typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
        p, material_id, old_paths = reviewed_fixture(api)
        legacy = create_coreb_history(api, p, material_id)
        must(api, "owner", "POST", p + "/semantic-index",
             {"material_id": material_id, "family": "Fixture", "edition": "1", "language": "en", "current": True})
        query = {"query": "Which format does the Widget manual support?", "scope": {"version": 1, "mode": "current"}}
        old_search = request(typed, p, query, "g8")["response"]
        assert old_search["items"]
        search_path = p + "/semantic-searches/" + str(old_search["id"])
        assert must(typed, "editor", "GET", search_path) == old_search
        archived = upload(api, p, material_id, "archive", "migration-v5-check", BLOB)
        archive_path = p + f"/artifacts/{archived['id']}/versions/{archived['version']}/content"
        assert sha(raw(api, "viewer", "GET", archive_path)) == sha(BLOB)
        mat = must(api, "editor", "GET", p + "/materials/" + str(material_id))
        snap = freeze(typed, p, [
            pin("material", material_id, "material", mat["body"].encode()),
            pin("artifact", archived["id"], "prefix", BLOB, version=archived["version"], span=(0, 512)),
        ])
        assert snap["fixed_sources"][1]["content"].encode() == BLOB[:512]
        old_manifest = manifest(api, p, "migration-feedback", "document-feedback")
        catalog, initial = seed(api, typed, p, "jade")
        gate["mode"] = "fixture"
        observed = scenario(api, p, old_manifest, initial, catalog, "historical-feedback", "feedback", calls)
        records = observed["records"]
        assert len(records) == 3 and all(r["ledger"]["state"] == "succeeded" for r in records)
        assert records[-1]["ledger"]["provider_outcome"]["draft"]["result"]["summary"] == (
            "Final packing instruction: use a blue wrapper for jade."
        )
        original = {
            legacy["conversation_path"]: legacy["conversation"],
            legacy["invocation_path"]: legacy["invocation"],
            p + f"/conversations/{observed['conversation']['id']}": observed["conversation"],
        }
        for path in old_paths:
            original[path] = must(api, "viewer", "GET", path)
        for row in records:
            led = row["ledger"]
            original[p + f"/invocations/{led['id']}"] = led
        snapshots = {p + f"/fixed-context-snapshots/{s['id']}": s for s in (snap, catalog, initial)}
        for path, expected in snapshots.items():
            assert must(typed, "editor", "GET", path) == expected
    return dict(project=p, originals=original, snapshots=snapshots, content={archive_path: sha(BLOB)},
                searches={search_path:old_search}, legacy=legacy, feedback_calls=len(calls))


def http_readback(binary, env, tokens, old):
    readback(binary, env, tokens, old)
    with service(binary, env) as origin:
        api = Client(origin, tokens)
        typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
        for path, snap in (old["snapshots"] | old["searches"]).items():
            assert must(typed, "editor", "GET", path) == snap
        legacy = old["legacy"]
        replay = must(api, "editor", "POST", old["project"] + "/conversations", legacy["request"], 201)
        assert replay["id"] == legacy["created"]["id"] and replay["invocation_id"] == legacy["created"]["invocation_id"]


def metadata(sql):
    return {
        "manifest_shape": sql("SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname='coreb_manifest_contract_shape'"),
        "zero_sources_guard": sql("SELECT pg_get_functiondef('aegis_c31_require_document_profile()'::regprocedure)"),
    }


def exercise(tmp, dsn, sql, native, embedding, args):
    old = historical_binary(tmp)
    new = tmp / "aegis-with-context-selection"
    run(["go", "build", "-o", new, "./cmd/aegis"], cwd=ROOT)
    env, tokens = setup_env(tmp, dsn, native, embedding, args.server, args.model)
    run([old, "migrate"], env=env)
    assert sql("SELECT version FROM fixed_context_schema") == "5"
    assert sql("SELECT version FROM aegis_version") == "9"
    original = seed_history(old, env, tokens, native)
    print("PASS historical v5 writer created Blob, fixed snapshots, G8 receipt, reviews and two conversation types", flush=True)
    before = fingerprint(sql)
    old_shape = metadata(sql)

    with service(old, env):
        busy = rejection(new, "migrate", env, "disconnect")
    assert sql("SELECT version FROM fixed_context_schema") == "5"
    pre = tmp / "pre"
    pre_bundle = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), pre)
    assert len(pre_bundle["objects"]) > 0
    pre_env = restored_env(tmp, "selection_pre", env, pre, sql)
    http_readback(old, pre_env, tokens, original)
    assert fingerprint(lambda q: blob_backup.once(pre_env["AEGIS_DSN"], q)) == before
    print("PASS live writer fenced and pre-upgrade database and Blob restored independently", flush=True)

    sql("""CREATE FUNCTION interrupt_selection() RETURNS event_trigger LANGUAGE plpgsql AS $$
      BEGIN IF EXISTS (SELECT FROM fixed_context_schema WHERE version=6) THEN
      RAISE EXCEPTION 'injected selection DDL failure'; END IF; END $$;
      CREATE EVENT TRIGGER interrupt_selection ON ddl_command_end WHEN TAG IN ('ALTER TABLE') EXECUTE FUNCTION interrupt_selection()""")
    failure = rejection(new, "migrate", env, "injected selection DDL failure")
    assert sql("SELECT version FROM fixed_context_schema") == "5"
    assert sql("SELECT to_regclass('coreb_context_selection_publications') IS NULL") == "t"
    assert metadata(sql) == old_shape
    assert fingerprint(sql) == before
    sql("DROP EVENT TRIGGER interrupt_selection; DROP FUNCTION interrupt_selection()")
    http_readback(old, env, tokens, original)
    print("PASS late schema failure rolled back marker, catalog changes and existing data", flush=True)

    for _ in range(2):
        run([new, "migrate"], env=env)
    assert sql("SELECT version FROM fixed_context_schema") == "6"
    assert sql("SELECT version FROM aegis_version") == "9"
    assert sql("SELECT count(*) FROM coreb_context_selection_publications") == "0"
    fenced = {mode: rejection(old, mode, env, "fixed context schema") for mode in ("serve", "migrate")}
    http_readback(new, env, tokens, original)
    assert fingerprint(sql) == before
    post = tmp / "post"
    post_bundle = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), post)
    assert post_bundle["objects"] == pre_bundle["objects"]
    post_env = restored_env(tmp, "selection_post", env, post, sql)
    version = blob_backup.once(post_env["AEGIS_DSN"], "SELECT version FROM fixed_context_schema")
    assert version == "6"
    http_readback(new, post_env, tokens, original)
    assert fingerprint(lambda q: blob_backup.once(post_env["AEGIS_DSN"], q)) == before
    print("PASS v5→v6 upgrade, idempotent migration, old binary rejection and independent v6 DB/Blob restore", flush=True)
    return dict(
        historical_revision=BASE, fixed_context_schema=[5,6], aegis_schema=[9,9],
        postgres=sql("SHOW server_version"), live_old_writer_rejected=busy, late_ddl_rollback=failure,
        old_binary_fenced=fenced, preserved_rows=before, invented_publications=0,
        historical_feedback_invocations=original["feedback_calls"],
        historical_http_receipt_sha256={p: sha(stable_json(v)) for p,v in
                                       (original["originals"] | original["snapshots"] | original["searches"]).items()},
        preserved_blob_sha256=original["content"],
        paired_backup_restore=[dict(version=5, object_count=len(pre_bundle["objects"]), db_sha256=pre_bundle["db_sha256"]),
                               dict(version=6, object_count=len(post_bundle["objects"]), db_sha256=post_bundle["db_sha256"])],
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("server", "model", "out"):
        parser.add_argument("--" + name, type=Path, required=True)
    args = parser.parse_args()
    if args.out.exists():
        parser.error("choose a new evidence path")
    with TemporaryDirectory(prefix="selector-migration-", dir="/tmp") as folder:
        tmp = Path(folder)
        with (database(tmp) as (dsn, sql, _), encoder() as embedding,
              local_server(args.server.resolve(), args.model.resolve()) as local,
              recording_relay(local, fixture) as native):
            result = exercise(tmp, dsn, sql, native, embedding, args)
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8", newline="\n")


if __name__ == "__main__":
    main()
