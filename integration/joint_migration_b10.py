"""Check a joint successor against exact schema-11 history, with isolated DB/Blob recovery."""
import argparse
from contextlib import ExitStack
import json
from pathlib import Path
import re
from tempfile import TemporaryDirectory

from acceptance import ROOT, run
from agent_local_model import local_server
from core_c1_joint import completion, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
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


def seed_v4(api, calls, gate):
    from track_c02 import PROMPT, TERMINAL, analysis_payload, approve, begin, deploy, steps, submit
    from track_c01 import watch

    p, d, manifest, snapshots = deploy(api)
    history = []
    for label, mode, expected in (("joint-native", "native", "succeeded"),
                                  ("unknown-joint", "fixture", "unknown")):
        route = begin(api, p, d, snapshots["mismatch"], label)
        approve(api, route, label + "-gate")
        gate["mode"] = mode
        request = analysis_payload(api, route, manifest, snapshots["mismatch"], label + "-model",
                                   PROMPT if mode == "native" else "unknown " + PROMPT)
        created = submit(api, route, request)
        ledger = completion(api, p, created, TERMINAL)
        assert ledger["state"] == expected and ledger["wire_request_sha256"] == calls[-1]["request_sha256"]
        run_view = watch(api, route, {"succeeded"} if expected == "succeeded" else {"blocked"})
        invocation_uri = route + "/steps/analyze/invocation"
        invocation = must(api, "editor", "GET", invocation_uri)
        assert invocation["attempt"] == 1
        current_steps = steps(api, route, "viewer")
        if expected == "succeeded":
            archived = invocation["archive_checkpoint_outputs"]["archive"]
            assert archived["result_ref"]["invocation_id"] == str(invocation["invocation_id"])
            assert archived["result_ref"]["message_seq"] == invocation["assistant_message_seq"]
            assert archived["citations"] == [1, 2] and "12" in archived["summary"] and "9" in archived["summary"]
            assert current_steps["record"]["checkpoint"]["attempt"] == current_steps["record"]["attempt"] == 1
        else:
            assert invocation["state"] == "unknown" and current_steps["record"]["checkpoint"] is None
        history.extend([
            ("viewer", route, run_view),
            ("viewer", route + "/steps", must(api, "viewer", "GET", route + "/steps")),
            ("editor", invocation_uri, invocation),
            ("editor", p + f"/invocations/{ledger['id']}", ledger),
        ])
    assert len(calls) == 2
    return history


def exercise(tmp, dsn, sql, args, proxy, cert, frames, local=None):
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
        assert_fenced(new, "migrate", settings, args.collision_marker or args.collision)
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

    v4 = []
    calls = []
    if local:
        endpoint, calls, gate, _ = local
        capacity = write_contract(tmp / "local-capacity.json", endpoint, args.server.resolve(), args.model.resolve())
        settings.update(AEGIS_MODEL_ID=ALIAS, AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_CAPACITY_FILE=str(capacity))
        current = Service(new, settings)
        try:
            v4 = seed_v4(Client(current.start(), tokens), calls, gate)
        finally:
            current.kill()
        read_back(new, settings, tokens, history, v3 + v4, frames)
        assert len(calls) == 2
    pair = tmp / "joint-pair"
    after = blob_backup.backup(dsn, blobs, pair)
    assert after["schema"] == args.target_schema
    sql("CREATE DATABASE b10_joint_restore")
    target_dsn = dsn.replace("dbname=postgres", "dbname=b10_joint_restore")
    target_blob = tmp / "restored-joint-blobs"
    assert blob_backup.restore(target_dsn, pair, target_blob) == after
    read_back(new, dict(settings, AEGIS_DSN=target_dsn, AEGIS_BLOB_DIR=str(target_blob)), tokens,
              history, v3 + v4, frames)
    unknown_count = 2 if local else 1
    assert blob_backup.once(target_dsn, "SELECT count(*) FROM coreb_invocations WHERE state='unknown'") == str(unknown_count)
    assert len(frames) == 3
    assert len(calls) == (2 if local else 0)
    return {"before": before["schema"], "after": after["schema"], "before_database_sha256": before["db_sha256"],
            "restored_database_sha256": after["db_sha256"], "blob_objects": len(after["objects"]),
            "ddl_failure_rolled_back": args.target_schema > 11, "historical_v3": v3,
            "typed_history": v4, "unknown_retained": unknown_count, "additional_provider_sends": 0, "real_cloud_calls": 0,
            "provider_frames": frames, "local_wire": calls}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--baseline", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--target-schema", required=True, type=int)
    parser.add_argument("--collision")
    parser.add_argument("--collision-marker")
    parser.add_argument("--first-relation")
    parser.add_argument("--server", type=Path)
    parser.add_argument("--model", type=Path)
    args = parser.parse_args()
    supplied = (args.collision, args.first_relation)
    if args.target_schema < 11 or (args.target_schema > 11 and (
            supplied[0] == supplied[1] or not all(v and re.fullmatch(r"[a-z][a-z0-9_]*", v) for v in supplied))):
        parser.error("successor migration needs distinct earlier and colliding table names")
    if args.target_schema > 11 and not (args.server and args.model):
        parser.error("successor verification needs the local model and server for v4 analysis")
    if args.out.exists():
        parser.error("choose a new evidence path")
    with TemporaryDirectory(prefix="aegis-b10-joint-", dir="/tmp") as folder:
        tmp = Path(folder)
        pg = tmp / "pg"
        pg.mkdir()
        with ExitStack() as sessions, private_database(pg) as (dsn, sql, _, _, _), \
                cloud_fixture(tmp, respond=response) as (proxy, cert, frames, _):
            local = None
            if args.target_schema > 11:
                from track_c02 import fixture_reply
                native = sessions.enter_context(local_server(args.server.resolve(), args.model.resolve()))
                local = sessions.enter_context(recording_relay(native, fixture_reply))
            result = exercise(tmp, dsn, sql, args, proxy, cert, frames, local)
    args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"PASS v11 source to v{args.target_schema}, fixed v3 provenance and paired restore with zero replay")


if __name__ == "__main__":
    main()
