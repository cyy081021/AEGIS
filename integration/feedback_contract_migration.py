"""Verify the real fixed-context v7→v8 feedback-contract migration."""
import argparse
import json
import subprocess
import tarfile
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from agent_local_model import local_server
from context_selection_migration import fingerprint, http_readback, seed_history, setup_env, stable_json
from core_a3_encoder_fixture import encoder
from core_c1_joint import pin, recording_relay
from core_c2_joint import rejection
from core_c31 import freeze, manifest, project as create_project
from core_c3_run import wait
from document_feedback import fixture
from http_fixture import Client, must
from migration_core_c0 import build_revision
from migration_core_c1 import restored_env, sha
from migration_v4 import blob_backup
from core_c3_packets import write

BASE = "14516cc"
SEC08_CONFLICT = "v1 access-cross-return returns B-1 protected content; v2 access-v2-retest denies B-1 under same dataset/identity/item — differing outcomes across builds, cause not asserted"


def migration_fixture(payload):
    projection = json.loads(payload["messages"][-1]["content"])
    if projection.get("strategy") != "llm_semantic_v1":
        return fixture(payload)
    selected = [dict(span_handle=span["span_handle"], priority=i, bundle="v8-conflict",
                     covers=["different responses for the same principal and item"],
                     role="supporting" if i == 1 else "counterevidence")
                for i, span in enumerate(projection["presented_spans"], 1)]
    plan = dict(contract="context-selection@2", decision="selection_ready", selected=selected,
                read_requests=[], coverage=dict(status="sufficient", covered=["same principal and item"],
                                                missing=[], conflicts=[SEC08_CONFLICT]))
    body = json.dumps(dict(model=payload["model"], choices=[dict(finish_reason="stop",
                        message=dict(content=json.dumps(plan, ensure_ascii=False)))]), ensure_ascii=False)
    return body.encode()


def publish_v2_selector(binary, env, tokens, relay):
    relay[2]["mode"] = "fixture"
    with service(binary, env) as origin:
        api = Client(origin, tokens)
        typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
        project = create_project(api, "Feedback contract v8 Selector smoke")
        config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
        config.update(provider="local", model="aegis-synthetic", budget=64000,
                      goal="Select the evidence that shows whether the two access outcomes conflict.",
                      system="Preserve the conditions attached to both access observations.")
        profile = "feedback-v8-selector-v2"
        must(api, "owner", "POST", project + "/agent-configs", dict(profile=profile, config=config), 201)
        selector = must(api, "owner", "POST", project + "/agent-manifests",
                        dict(profile=profile, version=1, request_key=profile, contract_version=2,
                             result_profile="context-selection-v2"), 201)
        target = manifest(api, project, "feedback-v8-selector-target", "document-review")
        clauses = [
            ("Earlier access observation", "Under the stated access rule, reader-A requested item B-1 from blue and received the protected item fields."),
            ("Later access observation", "Under the same dataset and identity, reader-A requested item B-1 and received 403 with no result body."),
        ]
        sources = []
        for i, (name, body) in enumerate(clauses, 1):
            material = must(api, "editor", "POST", project + "/materials", dict(name=name, body=body), 201)
            sources.append(pin("material", material["id"], f"span-{i}", body.encode()))
        candidate = freeze(typed, project, sources)
        request = dict(request_key="feedback-v8-selector-v2-turn",
                       message="Do these access outcomes conflict under the same conditions?",
                       manifest=dict(id=selector["id"], version=selector["version"]),
                       context_selection=dict(candidate_snapshot_id=candidate["id"], target_manifest_id=target["id"],
                                             final_input_tokens=3500))
        turn = must(typed, "editor", "POST", project + "/context-selections", request, 201)
        ledger = wait(api, project, turn)
        assert ledger["state"] == "succeeded", ledger
        route = project + "/context-selections/" + str(turn["id"])
        receipt = must(typed, "editor", "POST", route + "/publish", {})
        assert receipt["status"] == "published", receipt
        assert receipt["plan"]["contract"] == "context-selection@2"
        assert receipt["plan"]["coverage"]["conflicts"] == [SEC08_CONFLICT]
        assert must(typed, "editor", "GET", route) == receipt
        assert receipt.get("snapshot_id", 0) > 0
        snapshot = must(typed, "editor", "GET", project + "/fixed-context-snapshots/" + str(receipt["snapshot_id"]))
        return dict(route=route, request=request, selector=selector, target=target, candidate=candidate,
                    turn=turn, ledger=ledger, receipt=receipt, snapshot=snapshot)


def historical_binary(tmp):
    probe = subprocess.run(["git", "rev-parse", "--verify", "HEAD"], cwd=ROOT, capture_output=True)
    if probe.returncode == 0:
        return build_revision(tmp, BASE)
    # The WSL worktree can point at a Windows gitdir; archive through Windows Git.
    archive = tmp / "aegis-v7.tar"
    with archive.open("wb") as target:
        subprocess.run(["git.exe", "archive", BASE, "go.mod", "go.sum", "cmd", "internal"],
                       cwd=ROOT, stdout=target, check=True)
    source = tmp / "aegis-v7"
    source.mkdir()
    with tarfile.open(archive) as bundle:
        bundle.extractall(source, filter="data")
    binary = tmp / "aegis-v7-bin"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=source)
    return binary


def migration_metadata(sql):
    return {
        "manifest_shape": sql("SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname='coreb_manifest_contract_shape'"),
        "source_free_guard": sql("SELECT pg_get_functiondef('aegis_c31_require_document_profile()'::regprocedure)"),
        "version_guard": sql("SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname='fixed_context_schema_version_check'"),
    }


def exercise(tmp, dsn, sql, native, embedding, args):
    old = historical_binary(tmp)
    new = tmp / "aegis-v8"
    run(["go", "build", "-o", new, "./cmd/aegis"], cwd=ROOT)
    env, tokens = setup_env(tmp, dsn, native, embedding, args.server, args.model)
    run([old, "migrate"], env=env)
    assert sql("SELECT version FROM fixed_context_schema") == "7"
    assert sql("SELECT version FROM aegis_version") == "9"

    history = seed_history(old, env, tokens, native)
    before = fingerprint(sql)
    old_metadata = migration_metadata(sql)
    print("PASS v7 binary created feedback history, fixed snapshots and archived Blob", flush=True)

    with service(old, env):
        live_writer = rejection(new, "migrate", env, "disconnect")
    assert sql("SELECT version FROM fixed_context_schema") == "7"

    pre_path = tmp / "feedback-v7-backup"
    pre = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), pre_path)
    assert pre["objects"]
    pre_env = restored_env(tmp, "feedback_v7_restore", env, pre_path, sql)
    http_readback(old, pre_env, tokens, history)
    assert fingerprint(lambda q: blob_backup.once(pre_env["AEGIS_DSN"], q)) == before
    print("PASS live v7 writer fenced and paired v7 database/Blob backup restored", flush=True)

    sql("""CREATE FUNCTION fail_feedback_contract_v8() RETURNS event_trigger LANGUAGE plpgsql AS $$
      BEGIN IF EXISTS (SELECT FROM fixed_context_schema WHERE version=8) THEN
      RAISE EXCEPTION 'injected feedback contract DDL failure'; END IF; END $$;
      CREATE EVENT TRIGGER fail_feedback_contract_v8 ON ddl_command_end WHEN TAG IN ('ALTER TABLE')
      EXECUTE FUNCTION fail_feedback_contract_v8()""")
    rollback = rejection(new, "migrate", env, "injected feedback contract DDL failure")
    assert sql("SELECT version FROM fixed_context_schema") == "7"
    assert migration_metadata(sql) == old_metadata
    assert fingerprint(sql) == before
    sql("DROP EVENT TRIGGER fail_feedback_contract_v8; DROP FUNCTION fail_feedback_contract_v8()")
    http_readback(old, env, tokens, history)
    print("PASS injected late DDL failure rolled back v8 constraint and version changes", flush=True)

    run([new, "migrate"], env=env)
    run([new, "migrate"], env=env)
    assert sql("SELECT version FROM fixed_context_schema") == "8"
    assert sql("SELECT version FROM aegis_version") == "9"
    old_fence = rejection(old, "serve", env, "fixed context schema v1 is incomplete")
    http_readback(new, env, tokens, history)
    assert fingerprint(sql) == before

    v2_smoke = publish_v2_selector(new, env, tokens, native)
    after_smoke = fingerprint(sql)

    post_path = tmp / "feedback-v8-backup"
    post = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), post_path)
    assert post["objects"] == pre["objects"]
    post_env = restored_env(tmp, "feedback_v8_restore", env, post_path, sql)
    assert blob_backup.once(post_env["AEGIS_DSN"], "SELECT version FROM fixed_context_schema") == "8"
    http_readback(new, post_env, tokens, history)
    assert fingerprint(lambda q: blob_backup.once(post_env["AEGIS_DSN"], q)) == after_smoke
    with service(new, post_env) as origin:
        typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
        assert must(typed, "editor", "GET", v2_smoke["route"]) == v2_smoke["receipt"]
    print("PASS idempotent v7→v8 upgrade, old serve fenced and paired v8 restore retained history", flush=True)

    return dict(
        historical_revision=BASE,
        fixed_context_schema=[7, 8],
        aegis_schema=[9, 9],
        postgres=sql("SHOW server_version"),
        live_v7_writer_rejected=live_writer,
        late_ddl_rollback=rollback,
        old_v7_serve_fenced=old_fence,
        preserved_rows=before,
        v2_selector_after_upgrade=dict(manifest_id=v2_smoke["selector"]["id"],
                                       invocation_id=v2_smoke["turn"]["invocation_id"],
                                       publication=v2_smoke["receipt"],
                                       restored_publication_status=v2_smoke["receipt"]["status"]),
        post_smoke_rows=after_smoke,
        historical_feedback_invocations=history["feedback_calls"],
        historical_http_sha256={path: sha(stable_json(value)) for path, value in history["originals"].items()},
        preserved_blob_sha256=history["content"],
        paired_backup_restore=[
            dict(version=7, object_count=len(pre["objects"]), db_sha256=pre["db_sha256"]),
            dict(version=8, object_count=len(post["objects"]), db_sha256=post["db_sha256"]),
        ],
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("server", "model", "out"):
        parser.add_argument("--" + name, type=Path, required=True)
    args = parser.parse_args()
    if args.out.exists():
        parser.error("choose a new evidence path")
    with TemporaryDirectory(prefix="feedback-contract-migration-", dir="/tmp") as folder:
        tmp = Path(folder)
        with (database(tmp) as (dsn, sql, _), encoder() as embedding,
              local_server(args.server.resolve(), args.model.resolve()) as native,
              recording_relay(native, migration_fixture) as relay):
            result = exercise(tmp, dsn, sql, relay, embedding, args)
    write(args.out, result)


if __name__ == "__main__":
    main()
