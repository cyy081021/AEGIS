"""Audit the v13 writer retirement, atomic v14 DDL and exact v13 startup fence."""
import argparse
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, run
from b12_aud016_pair import OLD, build, fixture_env, old_serve_must_reject, receiver
from b12_authorization import KEY
from b12_reference_baseline import frozen_inputs, save, setup_reference
from b12_signed_dispatch import create, pin_snapshot, prepare_manifests, set_grant, wait_for
from core_c1_joint import pin
from core_r1_faults import Service
from http_fixture import Client
from migration_v4 import blob_backup
from research_acceptance import environment


def historical_state(query):
    return json.loads(query("""SELECT jsonb_build_object(
        'invocations',(SELECT coalesce(jsonb_agg(to_jsonb(i)-'result_use_contract' ORDER BY id),'[]') FROM coreb_invocations i),
        'outputs',(SELECT coalesce(jsonb_agg(to_jsonb(o)-ARRAY['signed_request_sha256','signed_http','signed_body_bytes','signed_captured_at']
          ORDER BY invocation_id),'[]') FROM corec2_invocation_outputs o),
        'messages',(SELECT coalesce(jsonb_agg(to_jsonb(m) ORDER BY conversation_id,seq),'[]') FROM coreb_messages m),
        'releases',(SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY id),'[]') FROM skill_releases r),
        'audits',(SELECT coalesce(jsonb_agg(to_jsonb(a) ORDER BY id),'[]') FROM audit_events a))"""))


def run_cli(binary, action, env):
    return subprocess.run([binary, action], env=env, capture_output=True, text=True, timeout=40)


def migrate_with_injected_failure(new, env, query, relation, expected_history):
    # Inject at DDL command end. The marker has already advanced inside the
    # transaction, but the injected SQL proves no other session can see it.
    assert relation in ("aegis_version", "coreb_invocations", "corec2_invocation_outputs", "coreb_signed_result_publications")
    query(f"""CREATE FUNCTION aud017_ddl_failure() RETURNS event_trigger LANGUAGE plpgsql AS $$
       BEGIN
           IF (SELECT version FROM aegis_version)=14 AND EXISTS(
               SELECT FROM pg_event_trigger_ddl_commands() WHERE objid=to_regclass('{relation}')
           ) THEN RAISE EXCEPTION 'AUD017 injected failure after {relation}'; END IF;
       END $$;
       CREATE EVENT TRIGGER aud017_ddl_failure ON ddl_command_end
       WHEN TAG IN ('ALTER TABLE','CREATE TABLE') EXECUTE FUNCTION aud017_ddl_failure()""")
    try:
        failed = run_cli(new, "migrate", env)
        assert failed.returncode != 0 and f"AUD017 injected failure after {relation}" in failed.stderr, failed.stderr
        assert query("SELECT version FROM aegis_version") == "13"
        assert query("SELECT to_regclass('coreb_signed_result_publications') IS NULL") == "t"
        assert query("""SELECT NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='coreb_invocations'::regclass
                     AND attname='result_use_contract' AND NOT attisdropped)""") == "t"
        assert historical_state(query) == expected_history
        return dict(event_target=relation, exit_status=failed.returncode, stderr=failed.stderr, version_after=13,
                    publication_table_absent=True, history_unchanged=True)
    finally:
        query("DROP EVENT TRIGGER aud017_ddl_failure; DROP FUNCTION aud017_ddl_failure()")


def test_fresh(root, new):
    root.mkdir()
    with database(root) as (dsn, query, _):
        _, env, _ = environment(root, dsn, new)
        assert query("SELECT version FROM aegis_version") == "14"
        assert query("SELECT to_regclass('coreb_signed_result_publications') IS NOT NULL") == "t"
        assert query("SELECT count(*) FROM coreb_signed_result_publications") == "0"
        app = Service(new, env)
        try:
            app.start()
            return dict(schema=14, startup_listened=True, publication_rows=0)
        finally:
            app.kill()


def fill_v13_and_retire(root, old, env, query, tokens, body, question, calls, release):
    query("""CREATE ROLE aud017_legacy LOGIN;
       CREATE ROLE aud017_probe LOGIN;
       GRANT USAGE ON SCHEMA public TO aud017_legacy, aud017_probe;
       GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO aud017_legacy;
       GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO aud017_legacy;
       GRANT SELECT ON aegis_version TO aud017_probe""")
    old_dsn = env["AEGIS_DSN"].replace(" user=fixture ", " user=aud017_legacy ")
    old_env = dict(env, AEGIS_DSN=old_dsn)
    app = Service(old, old_env)
    try:
        api = Client(app.start(), tokens)
        project, artifact, release_id, statement = setup_reference(api, root, body)
        manifests = prepare_manifests(api, project)
        for key in (manifests["signed"]["effective"]["capability"], "model.invoke@1", KEY):
            set_grant(api, project, key, True)
        ref = pin("artifact", artifact, "reference", body)
        ordinary = pin_snapshot(api, project, ref)
        signed_ref = dict(ref, signed_reference=dict(contract_version=1, release_id=str(release_id),
                                                   version=statement["version"], revision=1))
        signed = pin_snapshot(api, project, signed_ref)
        release.set()
        first = create(api, project, manifests, "ordinary", ordinary, "aud017-old-published", question)["invocation_id"]
        assert wait_for(api, project, first)["state"] == "succeeded" and len(calls) == 1
        release.clear()
        inflight = create(api, project, manifests, "signed", signed, "aud017-old-inflight", question)["invocation_id"]
        deadline = time.monotonic() + 10
        while len(calls) < 2 and time.monotonic() < deadline:
            time.sleep(.03)
        assert len(calls) == 2 and calls[-1]["invocation_id"] == str(inflight)
        assert query(f"SELECT state FROM coreb_invocations WHERE id={int(inflight)}") == "running"
        assert int(query("SELECT count(*) FROM pg_stat_activity WHERE usename='aud017_legacy'")) > 0
        old_pid, old_url = app.proc.pid, app.url
        # This isolated writer has no other clients. Never retry its
        # in-flight HTTP exchange after retiring the process.
        app.kill()
        assert app.proc.poll() is not None
        release.set()
    finally:
        app.kill()
    query("""ALTER ROLE aud017_legacy NOLOGIN;
          SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename='aud017_legacy'""")
    before = historical_state(query)
    relogin = subprocess.run([blob_backup.program("psql"), "-XAt", old_dsn, "-c", "SELECT 1"],
                             capture_output=True, text=True, timeout=8)
    assert relogin.returncode != 0 and "not permitted to log in" in relogin.stderr
    assert query("SELECT count(*) FROM pg_stat_activity WHERE usename='aud017_legacy'") == "0"
    assert history_shape(before, first, inflight) and historical_state(query) == before and len(calls) == 2
    return before, inflight, dict(old_pid=old_pid, old_listener=old_url, old_exit=app.proc.returncode,
                                  database_connections=0, reconnect_exit=relogin.returncode,
                                  reconnect_error=relogin.stderr, sends_at_retirement=len(calls))


def history_shape(snapshot, first, inflight):
    return [(row["id"], row["state"]) for row in snapshot["invocations"]] == [(first, "succeeded"), (inflight, "running")]


def upgrade(root, out, old, new, body, protocol):
    root.mkdir()
    with receiver(root) as (endpoint, config, calls, release), database(root) as (dsn, query, _):
        _, env, tokens = environment(root, dsn, old)
        env = fixture_env(env, root / "blobs", endpoint, config)
        before, inflight, retired = fill_v13_and_retire(root, old, env, query, tokens, body,
                                                      protocol["question"], calls, release)
        save(out, "p04-old-writer", retired)
        save(out, "history-v13", before)
        bundle = out / "stopped-v13-pair"
        manifest = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), bundle)
        assert manifest["schema"] == 13 and manifest["objects"]
        query("CREATE DATABASE aud017_v13_readback")
        isolated_dsn = dsn.replace("dbname=postgres", "dbname=aud017_v13_readback")
        assert blob_backup.restore(isolated_dsn, bundle, root / "v13-readback-blobs") == manifest
        assert historical_state(lambda statement: blob_backup.once(isolated_dsn, statement)) == before
        failures = [migrate_with_injected_failure(new, env, query, relation, before) for relation in (
            "aegis_version", "coreb_invocations", "corec2_invocation_outputs", "coreb_signed_result_publications",
        )]
        save(out, "p02-rollback", failures)
        run([new, "migrate"], env=env)
        assert query("SELECT version FROM aegis_version") == "14"
        assert historical_state(query) == before
        assert query("SELECT count(*) FROM coreb_invocations WHERE result_use_contract IS NOT NULL") == "0"
        run([new, "migrate"], env=env)
        assert historical_state(query) == before
        save(out, "p01-upgrade", dict(schema=14, history_unchanged=True, v13_pair_verified=True, repeat_preserved=True))
        probe_env = dict(env, AEGIS_DSN=dsn.replace(" user=fixture ", " user=aud017_probe "))
        assert blob_backup.once(probe_env["AEGIS_DSN"], "SELECT version FROM aegis_version") == "14"
        old_serve_must_reject(old, probe_env, 14, out, "before-t1")
        assert historical_state(query) == before and len(calls) == 2
        query("ALTER TABLE coreb_signed_result_publications DISABLE TRIGGER retain_coreb_signed_publication")
        try:
            broken = run_cli(new, "serve", env)
            assert broken.returncode != 0 and "incomplete signed-result-use@1 schema" in broken.stderr
            assert "listening on" not in broken.stderr
            assert historical_state(query) == before and len(calls) == 2
            save(out, "p02-incomplete-startup", dict(exit_status=broken.returncode, stderr=broken.stderr))
        finally:
            query("ALTER TABLE coreb_signed_result_publications ENABLE TRIGGER retain_coreb_signed_publication")
        app = Service(new, env)
        try:
            app.start()
            deadline = time.monotonic() + 10
            while query(f"SELECT state FROM coreb_invocations WHERE id={int(inflight)}") == "running" and time.monotonic() < deadline:
                time.sleep(.03)
            assert query(f"SELECT state FROM coreb_invocations WHERE id={int(inflight)}") == "unknown"
            assert query("SELECT count(*) FROM coreb_invocations WHERE result_use_contract IS NOT NULL") == "0"
            assert len(calls) == 2
            save(out, "legacy-interruption-reconciled", dict(id=inflight, state="unknown", new_requests=0, historical=historical_state(query)))
        finally:
            app.kill()
        save(out, "receiver", calls)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate-commit", required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    commit = run(["git", "rev-parse", f"{args.candidate_commit}^{{commit}}"], cwd=ROOT).stdout.strip()
    args.out.mkdir(parents=True, exist_ok=False)
    with TemporaryDirectory(prefix="aegis-aud017-cutover-", dir="/tmp") as path:
        root = Path(path)
        old, new = build(root, OLD), build(root, commit)
        save(args.out, "builds", dict(old=OLD, old_binary_sha256=blob_backup.digest(old),
                                     new=commit, new_binary_sha256=blob_backup.digest(new), tags="aegis_b12_fixture"))
        save(args.out, "p01-fresh", test_fresh(root / "fresh", new))
        protocol, body = frozen_inputs()
        upgrade(root / "upgrade", args.out, old, new, body, protocol)
    print("PASS AUD-017 P01, P02, P03 before T1 and P04; no new T1/T2 writes or model generation")


if __name__ == "__main__":
    main()
