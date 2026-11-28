"""Check a joint successor against exact schema-11 history, with isolated DB/Blob recovery."""
import argparse
import json
from pathlib import Path
import re
from tempfile import TemporaryDirectory

from acceptance import ROOT, run
from context_core_a_resources import private_database
from core_a_fixtures import grant_scheduler
from core_r1_faults import Service
from http_fixture import Client, must
from joint_migration_b09 import assert_fenced, reply, seed_v10, verify_history
from migration_v4 import blob_backup
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture, seed
from research_acceptance import environment
from track_c01 import definition, gate_passed, turn, user_options


def response(payload, wire, mode):
    if mode == "b10-historical-v3":
        content = json.dumps({"summary": "The fixed historical inventory says blue.", "citations": [1]})
        return {"model": wire["model"], "choices": [{"finish_reason": "stop", "message": {"content": content}}]}
    return reply(payload, wire, mode)


def seed_v3(api):
    project, manifest, snapshot = seed(api, "openai", "The fixed historical inventory says blue.", "archive-draft")
    grant_scheduler(api, project)
    route, finished = gate_passed(api, project, definition(api, project), snapshot, "b10-history")
    receipt = must(api, "editor", "POST", route + "/invocation",
                   user_options(manifest, snapshot, finished["revision"], "b10-historical-v3"), 201)
    ledger = turn(api, project, receipt, "succeeded")
    return [
        ("viewer", route, finished),
        ("viewer", route + "/steps", must(api, "viewer", "GET", route + "/steps")),
        ("editor", route + "/invocation", must(api, "editor", "GET", route + "/invocation")),
        ("editor", project + f"/invocations/{ledger['id']}", ledger),
    ]


def read_back(binary, settings, tokens, history, v3, frames):
    before = len(frames)
    app = Service(binary, settings)
    try:
        api = Client(app.start(), tokens)
        verify_history(api, history)
        for actor, uri, expected in v3:
            observed = must(api, actor, "GET", uri)
            # Compatible successors can expose additional read-only fields.
            assert all(observed.get(k) == v for k, v in expected.items()), (actor, uri)
    finally:
        app.kill()
    assert len(frames) == before


def exercise(tmp, dsn, sql, args, proxy, cert, frames):
    old = args.baseline.resolve()
    new = tmp / "aegis-joint"
    _, settings, tokens = environment(tmp, dsn, old)
    assert sql("SELECT version FROM aegis_version") == "11"
    settings = {k: v for k, v in settings.items() if k in {"AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES"} or (
        not k.startswith("AEGIS_") and not k.upper().endswith("_API_KEY"))}
    blobs = tmp / "original-blobs"
    blobs.mkdir(mode=0o700)
    config = tmp / "cloud-fixture.json"
    config.write_text(json.dumps({"version": 1, "providers": [DEPLOYMENTS["openai"]]}), encoding="utf-8")
    settings.update(AEGIS_BLOB_DIR=str(blobs), AEGIS_SKILL_TRUST_ADMINS="owner", AEGIS_AGENT_FIXTURES="1",
                    AEGIS_WORKERS="2", AEGIS_CLOUD_PROVIDER_FILE=str(config), OPENAI_API_KEY=FIXTURE_KEY,
                    HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
    run(["go", "build", "-o", new, "./cmd/aegis"], cwd=ROOT)
    app = Service(old, settings)
    try:
        api = Client(app.start(), tokens)
        history = seed_v10(api, tmp)
        v3 = seed_v3(api)
        if args.target_schema > 11:
            assert_fenced(new, "migrate", settings, "offline schema upgrade")
    finally:
        app.kill()
    assert [frame["mode"] for frame in frames] == ["ok", "unknown", "b10-historical-v3"]
    before = blob_backup.backup(dsn, blobs, tmp / "source-pair")
    assert before["schema"] == 11
    if args.target_schema > 11:
        sql(f"CREATE TABLE {args.collision} (fixture_failure integer)")
        assert_fenced(new, "migrate", settings, args.collision)
        assert sql("SELECT version FROM aegis_version") == "11"
        assert sql(f"SELECT to_regclass('{args.first_relation}') IS NULL") == "t"
        sql(f"DROP TABLE {args.collision}")
        read_back(old, settings, tokens, history, v3, frames)
    run([new, "migrate"], env=settings)
    run([new, "migrate"], env=settings)
    assert sql("SELECT version FROM aegis_version") == str(args.target_schema)
    if args.target_schema > 11:
        assert_fenced(old, "serve", settings, f"unsupported AEGIS schema version {args.target_schema}")
    read_back(new, settings, tokens, history, v3, frames)

    pair = tmp / "joint-pair"
    after = blob_backup.backup(dsn, blobs, pair)
    assert after["schema"] == args.target_schema
    sql("CREATE DATABASE b10_joint_restore")
    target_dsn = dsn.replace("dbname=postgres", "dbname=b10_joint_restore")
    target_blob = tmp / "restored-joint-blobs"
    assert blob_backup.restore(target_dsn, pair, target_blob) == after
    read_back(new, dict(settings, AEGIS_DSN=target_dsn, AEGIS_BLOB_DIR=str(target_blob)), tokens,
              history, v3, frames)
    assert blob_backup.once(target_dsn, "SELECT count(*) FROM coreb_invocations WHERE state='unknown'") == "1"
    assert len(frames) == 3
    return {"before": before["schema"], "after": after["schema"], "before_database_sha256": before["db_sha256"],
            "restored_database_sha256": after["db_sha256"], "blob_objects": len(after["objects"]),
            "ddl_failure_rolled_back": args.target_schema > 11, "historical_v3": v3,
            "unknown_retained": 1, "additional_provider_sends": 0, "real_cloud_calls": 0,
            "provider_frames": frames}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--baseline", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--target-schema", required=True, type=int)
    parser.add_argument("--collision")
    parser.add_argument("--first-relation")
    args = parser.parse_args()
    supplied = (args.collision, args.first_relation)
    if args.target_schema < 11 or (args.target_schema > 11 and (
            supplied[0] == supplied[1] or not all(v and re.fullmatch(r"[a-z][a-z0-9_]*", v) for v in supplied))):
        parser.error("successor migration needs distinct earlier and colliding table names")
    if args.out.exists():
        parser.error("choose a new evidence path")
    with TemporaryDirectory(prefix="aegis-b10-joint-", dir="/tmp") as folder:
        tmp = Path(folder)
        pg = tmp / "pg"
        pg.mkdir()
        with private_database(pg) as (dsn, sql, _, _, _), cloud_fixture(tmp, respond=response) as (proxy, cert, frames, _):
            result = exercise(tmp, dsn, sql, args, proxy, cert, frames)
    args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"PASS v11 source to v{args.target_schema}, fixed v3 provenance and paired restore with zero replay")


if __name__ == "__main__":
    main()
