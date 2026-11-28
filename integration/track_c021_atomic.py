"""TC021-R01/R03: real PostgreSQL atomic pure-step checkpoint and recovery."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import secrets
import time
from tempfile import TemporaryDirectory
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
import select
import subprocess

from acceptance import ROOT, database, run
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_r1_faults import Service
from http_fixture import Client, must
from track_c02 import SUITE


def wait(api, route, states, timeout=20):
    until = time.monotonic() + timeout
    while time.monotonic() < until:
        row = must(api, "editor", "GET", route)
        if row["state"] in states:
            return row
        time.sleep(.04)
    raise AssertionError((route, states, row))


def witness(sql, query, predicate):
    end = time.monotonic() + 12
    while time.monotonic() < end:
        value = sql(query)
        if predicate(value):
            return value
        time.sleep(.025)
    raise AssertionError((query, value))


@contextmanager
def checkpoint_gate(dsn):
    executable = Path(os.environ["PGBIN"]) / "psql"
    with subprocess.Popen([executable, "-XAtq", "-v", "ON_ERROR_STOP=1", dsn], text=True,
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as psql:
        try:
            psql.stdin.write("SELECT pg_advisory_lock(4021022,1);\nSELECT 'READY';\n")
            psql.stdin.flush()
            assert select.select([psql.stdout], [], [], 10)[0]
            assert psql.stdout.readline().strip() == "" and psql.stdout.readline().strip() == "READY"
            def release():
                psql.stdin.write("SELECT pg_advisory_unlock(4021022,1);\n")
                psql.stdin.flush()
            yield release
        finally:
            psql.terminate()
            psql.wait(timeout=10)


def competing_cancel(api, sql, dsn, start):
    sql("""CREATE FUNCTION tc021_checkpoint_gate() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
          IF NEW.action='workflow.checkpoint' THEN PERFORM pg_advisory_xact_lock(4021022,1); END IF;
          RETURN NEW;
        END $$;
        CREATE TRIGGER tc021_gate BEFORE INSERT ON audit_events
        FOR EACH ROW EXECUTE FUNCTION tc021_checkpoint_gate()""")
    with checkpoint_gate(dsn) as release:
        route, rid = start("checkpoint-versus-cancel")
        holder = int(witness(sql, """SELECT pid FROM pg_stat_activity WHERE query LIKE 'INSERT INTO audit_events%'
            AND wait_event='advisory' AND datname=current_database() ORDER BY pid LIMIT 1""", bool))
        view = must(api, "editor", "GET", route)
        assert sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={rid}") == "0"
        body = dict(action="cancel",expected_revision=view["revision"],request_key="pure-cancel",reason="Stop the pure workflow.")
        with ThreadPoolExecutor(max_workers=1) as pool:
            pending=pool.submit(api.request,"editor","POST",route+"/actions",body)
            waiter=int(witness(sql, f"""SELECT pid FROM pg_stat_activity WHERE {holder}=ANY(pg_blocking_pids(pid))
                AND query LIKE 'SELECT state,revision,%' AND query LIKE '%workflow_runs%' LIMIT 1""",bool))
            release()
            status, reply=pending.result(timeout=16)
        assert status == 200, reply
    end=wait(api,route,{"cancelled"})
    order=json.loads(sql(f"""SELECT json_agg(json_build_object('id',id,'action',action) ORDER BY id)
        FROM audit_events WHERE object_id={rid} AND action IN ('workflow.checkpoint','run.cancel','workflow.run.cancelled')"""))
    cancel=next(row["id"] for row in order if row["action"]=="run.cancel")
    checkpoint_events=[row for row in order if row["action"]=="workflow.checkpoint"]
    assert checkpoint_events and all(row["id"] < cancel for row in checkpoint_events)
    assert sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={rid}") == str(len(checkpoint_events))
    stale, refusal=api.request("editor","POST",route+"/actions",dict(body,request_key="pure-cancel-stale"))
    assert stale==409 and end["revision"]>view["revision"]
    sql("DROP TRIGGER tc021_gate ON audit_events; DROP FUNCTION tc021_checkpoint_gate()")
    return {"run":end,"checkpoint_holder_pid":holder,"cancel_waiter_pid":waiter,"commit_order":order,"stale_revision_http":stale,
            "checkpoints_after_cancellation":0}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    evidence = {"suite": "AUD-004-TC021-R01/R03", "external_generations": 0}
    with TemporaryDirectory(prefix="tc021-atomic-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, restart_db):
            binary = tmp / "aegis"
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
            tokens = {a: secrets.token_urlsafe(32) for a in ("owner", "editor", "viewer", "outside")}
            identity = tmp / "actors.json"
            identity.write_text(json.dumps({k: hashlib.sha256(v.encode()).hexdigest() for k, v in tokens.items()}))
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_IDENTITIES=str(identity), AEGIS_ADDR="127.0.0.1:0",
                       AEGIS_WORKERS="1", AEGIS_BLOB_DIR=str(blobs))
            run([binary, "migrate"], env=env)
            app = Service(binary, env)
            try:
                api = Client(app.start(), tokens)
                project = "/" + str(must(api, "owner", "POST", "", {"name": "TC021 pure step"}, 201)["id"])
                for actor in ("editor", "viewer"):
                    must(api, "owner", "PUT", project + "/members", {"member": actor, "role": actor}, 204)
                body = SUITE["data"]["match"].encode()
                reference = SUITE["data"]["reference"].encode()
                material = must(api, "editor", "POST", project + "/materials", {"name": "manual", "body": reference.decode()}, 201)["id"]
                artifact = must(api, "editor", "POST", project + "/artifacts", {"material_id": material, "name": "fixture", "filename": "fixture.json",
                                  "content_base64": base64.b64encode(body).decode()}, 201)["id"]
                typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
                snapshot = must(typed, "editor", "POST", project + "/fixed-context-snapshots",
                                {"contract_version": 2, "sources": [pin("material", material, "reference", reference), pin("artifact", artifact, "observed", body)]}, 201)
                grant_scheduler(api, project)
                definition = {
                    "contract_version": 4, "key": "tc021-pure", "profile_ref": "tc021.pure@1",
                    "input_slots": {
                        "reference": {"type_ref": "context.source_binding@2", "role": "reference", "min": 1, "max": 1},
                        "observed": {"type_ref": "context.source_binding@2", "role": "observed", "min": 1, "max": 1}},
                    "steps": {
                        "verify_reference": {"handler": "source.verify@1", "inputs": {"source": {"run_slot": "reference"}}, "outputs": {"fixed_source": "context.source_binding@2"}},
                        "verify_observed": {"handler": "source.verify@1", "inputs": {"source": {"run_slot": "observed"}}, "outputs": {"fixed_source": "context.source_binding@2"}},
                        "compare": {"handler": "inventory.compare@1", "inputs": {
                            "reference": {"from": {"step": "verify_reference", "port": "fixed_source"}},
                            "observed": {"from": {"step": "verify_observed", "port": "fixed_source"}}},
                            "outputs": {"matches": "primitive.boolean@1", "comparison": "inventory.comparison@1"}}},
                    "exports": {"comparison": {"step": "compare", "port": "comparison"}}}
                published = must(api, "owner", "POST", project + "/workflow-definitions", dict(definition, request_key="tc021-def"), 201)
                def start(key):
                    rec = must(api, "editor", "POST", project + "/workflow-runs", {
                        "contract_version": 4, "definition_id": published["id"], "version": published["version"],
                        "request_key": key, "context_snapshot_id": str(snapshot["id"]), "input_bindings": {"reference": [1], "observed": [2]}}, 202)
                    return project + "/workflow-runs/" + str(rec["id"]), int(rec["id"])

                # Fail audit after the checkpoint INSERT; PostgreSQL must roll back both writes.
                sql("""CREATE SEQUENCE tc021_failed_checkpoints;
                    CREATE FUNCTION tc021_checkpoint_fault() RETURNS trigger LANGUAGE plpgsql AS $$
                    BEGIN
                      IF NEW.action='workflow.checkpoint' THEN
                        PERFORM nextval('tc021_failed_checkpoints');
                        RAISE EXCEPTION 'tc021 injected checkpoint audit fault' USING ERRCODE='23514';
                      END IF;
                      RETURN NEW;
                    END $$;
                    CREATE TRIGGER tc021_fault BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION tc021_checkpoint_fault()""")
                failed_route, failed_id = start("audit-rollback")
                witness(sql, "SELECT is_called FROM tc021_failed_checkpoints", lambda value: value=="t")
                assert sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={failed_id}") == "0"
                assert sql(f"SELECT count(*) FROM workflow_step_attempts WHERE run_id={failed_id}") == "0"
                app.kill()
                restart_db()
                sql("DROP TRIGGER tc021_fault ON audit_events; DROP FUNCTION tc021_checkpoint_fault()")
                api = Client(app.start(), tokens)
                recovered = wait(api, failed_route, {"succeeded"})
                assert recovered["state"] == "succeeded"
                # Final state is read after real service restart; pure handler output must match the fixture inputs.
                rid = failed_id
                counts = sql(f"SELECT count(*),count(DISTINCT step_key),count(DISTINCT attempt) FROM workflow_checkpoints WHERE run_id={rid}")
                assert counts == "3|3|1", counts
                attempts = sql(f"SELECT count(*),count(*) FILTER(WHERE state='succeeded'),count(DISTINCT (step_key,attempt)) FROM workflow_step_attempts WHERE run_id={rid}")
                assert attempts == "3|3|3", attempts
                comparison = json.loads(sql(f"SELECT outputs->'comparison' FROM workflow_checkpoints WHERE run_id={rid} AND step_key='compare'"))
                assert comparison == {"label": "blue", "expected": 12, "observed": 12}, comparison
                events = sql(f"SELECT count(*) FROM audit_events WHERE object_id={rid} AND action='workflow.checkpoint'")
                assert events == "3", events
                evidence["audit_rollback_restart"] = {"run_id": rid, "checkpoint_counts": counts,
                    "attempt_counts": attempts, "checkpoint_audits": events, "comparison": comparison,
                    "final_state": recovered["state"], "db_restarted": True,"fault_probe_observed":True}
                evidence["atomic_cancel_competition"] = competing_cancel(api,sql,dsn,start)
                # Concurrent retries of the same start must converge on one run.
                with ThreadPoolExecutor(max_workers=8) as pool:
                    concurrent = list(pool.map(lambda _: start("contended"), range(16)))
                assert len({rid for _, rid in concurrent}) == 1
                route, rid2 = concurrent[0]
                wait(api, route, {"succeeded"})
                evidence["duplicate_start"] = {"requests": 16, "run_id": rid2, "state": "succeeded",
                    "run_start_audits": sql(f"SELECT count(*) FROM audit_events WHERE object_id={rid2} AND action='run.start'"),
                    "checkpoint_count": sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={rid2}")}
                evidence["legacy_workunit_lease"] = {
                    "status": "separate_suite", "entrypoint": "integration/acceptance.py"}
                evidence["scope_limits"] = ["no independent typed-step lease", "no cross-transaction pure-handler late completion"]
                evidence["completed"] = True
            finally:
                app.kill()
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(evidence, indent=2) + "\n", encoding="utf-8")
    print("PASS TC021 atomic pure workflow")


if __name__ == "__main__":
    main()
