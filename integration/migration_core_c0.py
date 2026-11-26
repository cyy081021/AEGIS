"""Exercise Core-C.0 upgrades from A2, A3 and Core-B histories on real PostgreSQL."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import tarfile
import tempfile

from acceptance import ROOT, database, run, service
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import prepare
from runtime_v030 import raw
from core_a3_encoder_fixture import encoder
from agent_v040 import configuration, permission
from core_b_acceptance import wait as wait_coreb

A2 = "66d1f49c43fb706676fa4c20cdbfa2976b8c4cf1"
A3 = "22f576f"
B = "e4c1da0"
PAYLOAD = b"Core-C.0 paired backup fixture\n" * 18000
MATRIX = {
    "A2_to_C0": (A2,),
    "A3_to_C0": (A3,),
    "B_to_C0": (B,),
    "A3_B_C0": (A3, B),
    "B_A3_C0": (B, A3),
}


def build_revision(tmp, revision):
    archive = tmp / (revision + ".tar")
    run(["git", "archive", "-o", archive, revision, "go.mod", "go.sum", "cmd", "internal"], cwd=ROOT)
    src = tmp / ("src-" + revision)
    src.mkdir()
    with tarfile.open(archive) as bundle:
        bundle.extractall(src, filter="data")
    binary = tmp / ("aegis-" + revision)
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=src)
    return binary


def create_semantic_history(api, project_path, material):
    metadata = {"material_id": material, "family": "Fixture", "edition": "1", "language": "en", "current": True}
    must(api, "owner", "POST", project_path + "/semantic-index", metadata, 200)
    query = "What format does the Widget manual support?"
    receipt = must(api, "editor", "POST", project_path + "/semantic-searches", {"query": query}, 201)
    path = project_path + "/semantic-searches/" + str(receipt["id"])
    assert must(api, "editor", "GET", path) == receipt
    return {"kind": "semantic", "path": path, "receipt": receipt}


def create_coreb_history(api, project_path, material):
    api_ref = {"kind": "material", "id": material}
    configuration(api, project_path, "migration-fixture", provider="mock-v1")
    manifest = must(api, "owner", "POST", project_path + "/agent-manifests",
                    {"profile": "migration-fixture", "version": 1, "request_key": "migration-manifest"}, 201)
    for capability in ("model.invoke@1", "words@1"):
        permission(api, project_path, capability, True)
    request = {"request_key": "migration-conversation", "manifest": {"id": manifest["id"], "version": manifest["version"]},
               "message": "What format does the Widget manual support?", "refs": [api_ref]}
    created = must(api, "editor", "POST", project_path + "/conversations", request, 201)
    replay = must(api, "editor", "POST", project_path + "/conversations", request, 201)
    assert created["id"] == replay["id"] and created["invocation_id"] == replay["invocation_id"]
    detail = wait_coreb(api, project_path, created["id"], 1, {"succeeded"})
    invocation_id = detail["invocations"][0]["id"]
    invocation = must(api, "editor", "GET", project_path + "/invocations/" + str(invocation_id))
    return {"kind": "coreb", "request": request, "created": created,
            "conversation_path": project_path + "/conversations/" + str(created["id"]),
            "conversation": detail, "invocation_path": project_path + "/invocations/" + str(invocation_id),
            "invocation": invocation}


def read_feature(api, project_path, feature, integrated=False):
    if feature["kind"] == "semantic":
        assert must(api, "editor", "GET", feature["path"]) == feature["receipt"]
    else:
        replay = must(api, "editor", "POST", project_path + "/conversations", feature["request"], 201)
        assert replay["id"] == feature["created"]["id"] and replay["invocation_id"] == feature["created"]["invocation_id"]
        assert must(api, "editor", "GET", feature["conversation_path"]) == feature["conversation"]
        actual = must(api, "editor", "GET", feature["invocation_path"])
        for key, value in feature["invocation"].items():
            assert actual[key] == value, (key, value, actual.get(key))
        if integrated:
            assert actual["input_evidence"] == "response_recorded"


def counts(sql, project):
    semantic = sql("SELECT to_regclass('semantic_searches') IS NOT NULL") == "t"
    coreb = sql("SELECT to_regclass('coreb_conversations') IS NOT NULL") == "t"
    result = {"members": sql(f"SELECT count(*) FROM members WHERE project_id={project}"),
              "member_epochs": sql(f"SELECT jsonb_agg(jsonb_build_array(actor,generation,present) ORDER BY actor) FROM project_member_epochs WHERE project_id={project}"),
              "materials": sql(f"SELECT count(*) FROM materials WHERE project_id={project}"),
              "semantic_materials": sql("SELECT count(*) FROM semantic_materials") if semantic else "absent",
              "semantic": sql("SELECT count(*) FROM semantic_searches") if semantic else "absent",
              "manifests": sql("SELECT count(*) FROM coreb_manifests") if coreb else "absent",
              "conversations": sql("SELECT count(*) FROM coreb_conversations") if coreb else "absent",
              "messages": sql("SELECT count(*) FROM coreb_messages") if coreb else "absent",
              "invocations": sql("SELECT count(*) FROM coreb_invocations") if coreb else "absent"}
    return result


def history_rows(sql, project):
    tables = ("semantic_materials", "semantic_searches", "coreb_manifests", "coreb_manifest_requests",
              "coreb_conversations", "coreb_messages", "coreb_invocations")
    rows = {}
    for table in tables:
        exists = sql(f"SELECT to_regclass('{table}') IS NOT NULL") == "t"
        rows[table] = sql(f"SELECT coalesce(jsonb_agg(row_json ORDER BY row_json::text),'[]'::jsonb) FROM (SELECT to_jsonb(r) AS row_json FROM {table} r WHERE project_id={project}) q") if exists else "absent"
    return rows


def assert_rows_preserved(before, after):
    changed = {key: (before[key][:500], after[key][:500]) for key in before if before[key] != after[key]}
    assert not changed, changed


def assert_c1_successor_rows(before, after):
    """Check every old column and explicitly account for every new one on historical rows."""
    additions = {
        "coreb_manifests": {"contract_version": 1, "result_profile": "", "contracts": None, "capacity_sha256": None},
        "coreb_invocations": {key: None for key in ("capacity", "capacity_status", "budget_plan",
                                                    "wire_request_sha256", "provider_prompt_tokens", "raw_result")},
    }
    for table, old_json in before.items():
        if table not in additions:
            assert after[table] == old_json, table
            continue
        previous = json.loads(old_json)
        upgraded = json.loads(after[table])
        by_id = {row["id"]: row for row in upgraded}
        assert len(previous) == len(upgraded) == len(by_id), table
        for old_row in previous:
            row = by_id.pop(old_row["id"])
            defaults = additions[table]
            assert row.keys() == old_row.keys() | defaults.keys(), (table, row.keys())
            assert all(row[k] == v for k, v in defaults.items()), (table, old_row["id"], defaults)
            assert {k: row[k] for k in old_row} == old_row, (table, old_row["id"])
        assert not by_id, table


def assert_rows_installed(before, after):
    expected = {key: ("[]" if value == "absent" else value) for key, value in before.items()}
    assert_rows_preserved(expected, after)


def assert_history_preserved(before, after):
    for key, value in before.items():
        if value != "absent":
            assert after[key] == value, (key, value, after[key])
        else:
            assert after[key] in ("absent", "0"), (key, value, after[key])


def exercise_case(tmp, root_dsn, root_sql, c0, binaries, name, revisions, encoder_url, successor=None, successor_kind="r1"):
    dbname = "c0_" + name.lower()
    root_sql("CREATE DATABASE " + dbname)
    dsn = root_dsn.replace("dbname=postgres", "dbname=" + dbname)
    tokens = {actor: secrets.token_urlsafe(32) for actor in ("owner", "editor", "viewer", "outside")}
    identities = tmp / (name + "-identities.json")
    identities.write_text(json.dumps({actor: hashlib.sha256(token.encode()).hexdigest() for actor, token in tokens.items()}))
    blob_dir = tmp / (name + "-blobs")
    blob_dir.mkdir(mode=0o700)
    env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identities), AEGIS_ADDR="127.0.0.1:0",
               AEGIS_WORKERS="0", AEGIS_BLOB_DIR=str(blob_dir), AEGIS_EMBEDDING_URL=encoder_url,
               AEGIS_AGENT_FIXTURES="1")
    first_revision = revisions[0]
    run([binaries[first_revision], "migrate"], env=env)
    features = []
    feature_revisions = {}

    # Produce the first component's historical records through the first binary's real HTTP API.
    first = binaries[first_revision]
    with service(first, env) as url:
        api = Client(url, tokens)
        project_path, material, _ = prepare(api)
        project = int(project_path[1:])
        streamed = json.loads(raw(api, "editor", "POST", project_path + f"/artifact-streams?material_id={material}&name=c0-backup&filename=payload.txt", PAYLOAD))
        blob_path = project_path + f"/artifacts/{streamed['id']}/versions/1/content"
        must(api, "owner", "PUT", project_path + "/members", {"member": "viewer", "role": "editor"}, 204)
        must(api, "owner", "PUT", project_path + "/members", {"member": "viewer", "role": "viewer"}, 204)
        previous_material = must(api, "viewer", "GET", project_path + "/materials/" + str(material))
        if first_revision == A3:
            features.append(create_semantic_history(api, project_path, material))
            feature_revisions["semantic"] = first_revision
        if first_revision == B:
            features.append(create_coreb_history(api, project_path, material))
            feature_revisions["coreb"] = first_revision

    # In mixed histories, install the second historical component only after the first has real data.
    for revision in revisions[1:]:
        run([binaries[revision], "migrate"], env=env)
        with service(binaries[revision], env) as url:
            api = Client(url, tokens)
            existing = {item["kind"] for item in features}
            if revision == A3 and "semantic" not in existing:
                features.append(create_semantic_history(api, project_path, material))
                feature_revisions["semantic"] = revision
            if revision == B and "coreb" not in existing:
                features.append(create_coreb_history(api, project_path, material))
                feature_revisions["coreb"] = revision

    # Upgrade-order combinations retain the component installed by either historical branch.
    # The psql helper connects to postgres, so component state is captured through a per-database connection.
    def dbsql(statement):
        return run(["psql", "-XAt", "-v", "ON_ERROR_STOP=1", dsn, "-c", statement], env=env).stdout.strip()
    semantic = dbsql("SELECT to_regclass('semantic_schema') IS NOT NULL") == "t"
    coreb = dbsql("SELECT to_regclass('coreb_schema_marker') IS NOT NULL") == "t"
    assert dbsql("SELECT version FROM aegis_version") == "8", (name, "base schema is not 8")
    assert semantic == ("semantic" in feature_revisions), (name, semantic, feature_revisions)
    assert coreb == ("coreb" in feature_revisions), (name, coreb, feature_revisions)
    before = counts(dbsql, project)
    historical_rows = history_rows(dbsql, project)

    # A registered but incomplete Core-B component must be rejected, not silently repaired by CREATE IF NOT EXISTS.
    if coreb:
        dbsql("DROP TRIGGER retain_coreb_message ON coreb_messages")
        rejected = subprocess.run([c0, "migrate"], env=env, capture_output=True, text=True)
        assert rejected.returncode, (name, "incomplete Core-B was accepted", rejected.stderr)
        if semantic:
            rejected_serve = subprocess.run([c0, "serve"], env=env, capture_output=True, text=True, timeout=5)
            assert rejected_serve.returncode and "Core-B schema version 1 is incomplete" in rejected_serve.stderr, (name, rejected_serve.stderr)
        assert dbsql("SELECT to_regclass('fixed_context_schema') IS NULL") == "t"
        assert_rows_preserved(historical_rows, history_rows(dbsql, project))
        dbsql("CREATE TRIGGER retain_coreb_message BEFORE UPDATE OR DELETE ON coreb_messages FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot()")
        dbsql("ALTER TABLE coreb_invocations RENAME COLUMN source_refs TO c0_hidden_refs")
        rejected_column = subprocess.run([c0, "migrate"], env=env, capture_output=True, text=True)
        assert rejected_column.returncode and "existing Core-B schema is incomplete" in rejected_column.stderr, (name, rejected_column.stderr)
        assert dbsql("SELECT to_regclass('fixed_context_schema') IS NULL") == "t"
        dbsql("ALTER TABLE coreb_invocations RENAME COLUMN c0_hidden_refs TO source_refs")
        assert_rows_preserved(historical_rows, history_rows(dbsql, project))

    # Independently recover the populated legacy DB/blob pair before migration and read it with its old binary.
    legacy_bundle = tmp / (name + "-legacy-backup")
    legacy_manifest = blob_backup.backup(dsn, blob_dir, legacy_bundle)
    legacy_restored_name = dbname + "_legacy_restored"
    root_sql("CREATE DATABASE " + legacy_restored_name)
    legacy_restored_dsn = root_dsn.replace("dbname=postgres", "dbname=" + legacy_restored_name)
    legacy_restored_blob = tmp / (name + "-legacy-restored-blobs")
    blob_backup.restore(legacy_restored_dsn, legacy_bundle, legacy_restored_blob)
    legacy_env = dict(env, AEGIS_DSN=legacy_restored_dsn, AEGIS_BLOB_DIR=str(legacy_restored_blob))
    with service(binaries[revisions[-1]], legacy_env) as url:
        legacy_api = Client(url, tokens)
        assert must(legacy_api, "viewer", "GET", project_path + "/materials/" + str(material)) == previous_material
        assert raw(legacy_api, "editor", "GET", blob_path) == PAYLOAD
    for feature in features:
        with service(binaries[feature_revisions[feature["kind"]]], legacy_env) as url:
            legacy_api = Client(url, tokens)
            read_feature(legacy_api, project_path, feature)

    # A late DDL failure must roll back the bindings and C.0 coordinator after earlier components ran.
    dbsql("CREATE FUNCTION c0_interrupt() RETURNS event_trigger LANGUAGE plpgsql AS $$ BEGIN IF to_regclass('fixed_context_snapshots') IS NOT NULL THEN RAISE EXCEPTION 'late C0 fixture failure'; END IF; END $$; CREATE EVENT TRIGGER c0_interrupt_ddl ON ddl_command_end EXECUTE FUNCTION c0_interrupt()")
    failed = subprocess.run([c0, "migrate"], env=env, capture_output=True, text=True)
    assert failed.returncode and "late C0 fixture failure" in failed.stderr, (name, failed.stdout, failed.stderr)
    assert dbsql("SELECT to_regclass('fixed_context_schema') IS NULL AND to_regclass('fixed_context_snapshots') IS NULL") == "t"
    assert (dbsql("SELECT to_regclass('semantic_schema') IS NOT NULL") == "t") == semantic
    assert (dbsql("SELECT to_regclass('coreb_schema_marker') IS NOT NULL") == "t") == coreb
    assert_history_preserved(before, counts(dbsql, project))
    assert_rows_preserved(historical_rows, history_rows(dbsql, project))
    dbsql("DROP EVENT TRIGGER c0_interrupt_ddl; DROP FUNCTION c0_interrupt()")

    # The pre-C.0 service binaries still read each preexisting receipt/session after rollback.
    for feature in features:
        with service(binaries[feature_revisions[feature["kind"]]], env) as url:
            read_feature(Client(url, tokens), project_path, feature)

    with ThreadPoolExecutor(max_workers=2) as pool:
        futures = [pool.submit(run, [c0, "migrate"], env=env) for _ in range(2)]
        for future in futures:
            future.result()
    run([c0, "migrate"], env=env)
    assert dbsql("SELECT version FROM aegis_version") == "8"
    assert dbsql("SELECT version FROM fixed_context_schema") == "1"
    assert_history_preserved(before, counts(dbsql, project))
    assert_rows_installed(historical_rows, history_rows(dbsql, project))
    assert dbsql("SELECT count(*) FROM pg_trigger WHERE tgrelid='members'::regclass AND tgname='track_member_epoch' AND tgenabled IN ('O','A')") == "1"
    assert dbsql("SELECT count(*) FROM pg_trigger WHERE tgrelid='semantic_searches'::regclass AND tgname='retain_semantic_search' AND tgenabled IN ('O','A')") == "1"
    assert dbsql("SELECT count(*) FROM pg_trigger WHERE tgrelid='coreb_messages'::regclass AND tgname='retain_coreb_message' AND tgenabled IN ('O','A')") == "1"

    # Existing historical binaries and C.0 read each actual receipt/session and preserve duplicate admission IDs.
    for revision in revisions:
        with service(binaries[revision], env) as url:
            api = Client(url, tokens)
            assert must(api, "viewer", "GET", project_path + "/materials/" + str(material)) == previous_material
            assert raw(api, "editor", "GET", blob_path) == PAYLOAD
            for feature in features:
                if feature_revisions[feature["kind"]] == revision:
                    read_feature(api, project_path, feature)
    with service(c0, env) as url:
        api = Client(url, tokens)
        assert must(api, "viewer", "GET", project_path + "/materials/" + str(material)) == previous_material
        assert raw(api, "editor", "GET", blob_path) == PAYLOAD
        for feature in features:
            read_feature(api, project_path, feature, integrated=True)

    # Verify the paired DB/blob backup and recovery in a separate database instance.
    bundle = tmp / (name + "-backup")
    manifest = blob_backup.backup(dsn, blob_dir, bundle)
    restored_name = dbname + "_restored"
    root_sql("CREATE DATABASE " + restored_name)
    restored_dsn = root_dsn.replace("dbname=postgres", "dbname=" + restored_name)
    restored_blob = tmp / (name + "-restored-blobs")
    blob_backup.restore(restored_dsn, bundle, restored_blob)
    restored_env = dict(env, AEGIS_DSN=restored_dsn, AEGIS_BLOB_DIR=str(restored_blob))
    def restored_sql(q):
        return run(["psql", "-XAt", "-v", "ON_ERROR_STOP=1", restored_dsn, "-c", q], env=restored_env).stdout.strip()
    assert restored_sql("SELECT version FROM fixed_context_schema") == "1"
    assert_history_preserved(before, counts(restored_sql, project))
    assert_rows_installed(historical_rows, history_rows(restored_sql, project))
    if coreb:
        restored_sql("ALTER TABLE coreb_invocations RENAME COLUMN source_refs TO c0_hidden_refs")
        rejected_serve = subprocess.run([c0, "serve"], env=restored_env, capture_output=True, text=True, timeout=5)
        assert rejected_serve.returncode and "Core-B schema version 1 is incomplete" in rejected_serve.stderr, (name, rejected_serve.stderr)
        rejected_migrate = subprocess.run([c0, "migrate"], env=restored_env, capture_output=True, text=True, timeout=12)
        assert rejected_migrate.returncode and "existing Core-B schema is incomplete" in rejected_migrate.stderr, (name, rejected_migrate.stderr)
        assert restored_sql("SELECT to_regclass('semantic_schema') IS NOT NULL AND to_regclass('fixed_context_schema') IS NOT NULL") == "t"
        restored_sql("ALTER TABLE coreb_invocations RENAME COLUMN c0_hidden_refs TO source_refs")
        assert_rows_installed(historical_rows, history_rows(restored_sql, project))
    with service(c0, restored_env) as url:
        restored_api = Client(url, tokens)
        assert must(restored_api, "viewer", "GET", project_path + "/materials/" + str(material)) == previous_material
        assert raw(restored_api, "editor", "GET", blob_path) == PAYLOAD
        for feature in features:
            read_feature(restored_api, project_path, feature, integrated=True)
    continuation = {}
    if successor:
        c0_rows = history_rows(restored_sql, project)
        run([successor, "migrate"], env=restored_env)
        assert restored_sql("SELECT version FROM aegis_version") == "9"
        restored_rows = history_rows(restored_sql, project)
        if successor_kind == "c1":
            assert_c1_successor_rows(c0_rows, restored_rows)
        else:
            assert_rows_preserved(c0_rows, restored_rows)
        assert restored_sql("SELECT count(*) FROM execution_input_members") == "0"
        with service(successor, restored_env) as url:
            r1_api = Client(url, tokens)
            assert must(r1_api, "viewer", "GET", project_path + "/materials/" + str(material)) == previous_material
            assert raw(r1_api, "editor", "GET", blob_path) == PAYLOAD
            for feature in features:
                read_feature(r1_api, project_path, feature, integrated=True)
        continuation[successor_kind] = {"schema": 9, "same_history": True, "original_blob_verified": True,
                              "replayed_features": [feature["kind"] for feature in features]}
    return {**continuation, "path": name, "legacy_binaries": list(revisions), "schema": 8, "semantic_preexisting": semantic,
            "coreb_preexisting": coreb, "late_failure_rolled_back": True, "parallel_replay": True,
            "data_counts_preserved": before, "legacy_pair_restored_by_old_binary": True,
            "blob_bytes": len(PAYLOAD), "blob_sha256": hashlib.sha256(PAYLOAD).hexdigest(),
            "late_ddl_error": failed.stderr.strip(),
            "historical_rows_sha256": {table: hashlib.sha256(rows.encode()).hexdigest()
                                       for table, rows in historical_rows.items() if rows != "absent"},
            "incomplete_component_rejected": coreb,
            "incomplete_component_serve_rejected": coreb,
            "c0_pair_restored": True, "legacy_backup_objects": len(legacy_manifest.get("objects", [])),
            "c0_backup_objects": len(manifest.get("objects", []))}


def main():
    import argparse
    parser = argparse.ArgumentParser()
    options = parser.add_mutually_exclusive_group()
    options.add_argument("--through-c1", action="store_true", help="verify historical values and every C1 additive field with the C1 binary")
    options.add_argument("--through-r1", action="store_true", help="also upgrade each restored C.0 history to the current R.1 binary")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, database(Path(folder)) as (dsn, sql, _), encoder() as encoder_url:
        tmp = Path(folder)
        revisions = (A2, A3, B)
        binaries = {revision: build_revision(tmp, revision) for revision in revisions}
        c0 = build_revision(tmp, "39e492dfdaba4f2132880aa32613166e118f85b2")
        successor = None
        kind = "c1" if args.through_c1 else "r1"
        if args.through_r1 or args.through_c1:
            successor = tmp / f"aegis-{kind}"
            run(["go", "build", "-o", successor, "./cmd/aegis"], cwd=ROOT)
        results = [exercise_case(tmp, dsn, sql, c0, binaries, name, chain, encoder_url, successor, kind) for name, chain in MATRIX.items()]
        print(json.dumps({"matrix": results}, sort_keys=True))


if __name__ == "__main__":
    main()
