"""Controlled PostgreSQL transaction-order acceptance for TC021-R02.

The helpers pause real API transactions at audit insertion after business row
locks have been acquired, then prove the competing transaction is blocked in
PostgreSQL before releasing the first transaction.
"""
import json
import os
import select
import subprocess
import time
from contextlib import contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory

import track_c02 as base
from concurrent.futures import ThreadPoolExecutor

LOCK_NS = 4021021
LOCK_ADMISSION = 1
LOCK_CANCEL = 2
LOCK_REVOKE = 3


def install_barrier(sql):
    sql(f"""
      CREATE OR REPLACE FUNCTION tc021_barrier() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
        IF NEW.action='workflow.model.authorized' THEN
          PERFORM pg_advisory_xact_lock({LOCK_NS}, {LOCK_ADMISSION});
        ELSIF NEW.action='run.cancel' THEN
          PERFORM pg_advisory_xact_lock({LOCK_NS}, {LOCK_CANCEL});
        ELSIF NEW.action='agent.capability.revoke' THEN
          PERFORM pg_advisory_xact_lock({LOCK_NS}, {LOCK_REVOKE});
        END IF;
        RETURN NEW;
      END $$;
      DROP TRIGGER IF EXISTS tc021_barrier ON audit_events;
      CREATE TRIGGER tc021_barrier BEFORE INSERT ON audit_events
      FOR EACH ROW EXECUTE FUNCTION tc021_barrier();
    """)


def remove_barrier(sql):
    sql("DROP TRIGGER IF EXISTS tc021_barrier ON audit_events; DROP FUNCTION IF EXISTS tc021_barrier()")


def wait_blocked(sql, fragment, timeout=12, minimum=1):
    deadline = time.monotonic() + timeout
    last = []
    while time.monotonic() < deadline:
        raw = sql("""
          SELECT coalesce(json_agg(json_build_object('pid',pid,'query',query,
            'wait_event_type',wait_event_type,'wait_event',wait_event,
            'blockers',pg_blocking_pids(pid))),'[]'::json)::text
          FROM pg_stat_activity
          WHERE datname=current_database() AND query LIKE '%""" + fragment + """%'
            AND cardinality(pg_blocking_pids(pid)) > 0
        """)
        last = json.loads(raw)
        if len(last) >= minimum:
            return last
        time.sleep(.025)
    raise AssertionError({"expected_blocked_query": fragment, "last": last})


def pg_snapshot(sql, project, run_id):
    raw = sql(f"""
      SELECT json_build_object(
        'run', (SELECT to_jsonb(r) FROM workflow_runs r WHERE r.project_id={project} AND r.id={run_id}),
        'steps', (SELECT coalesce(jsonb_agg(to_jsonb(s) ORDER BY step_key),'[]'::jsonb)
                  FROM workflow_steps s WHERE s.project_id={project} AND s.run_id={run_id}),
        'attempts', (SELECT coalesce(jsonb_agg(to_jsonb(a) ORDER BY step_key,attempt),'[]'::jsonb)
                     FROM workflow_step_attempts a WHERE a.project_id={project} AND a.run_id={run_id}),
        'invocations', (SELECT coalesce(jsonb_agg(to_jsonb(i) ORDER BY i.id),'[]'::jsonb)
                        FROM coreb_invocations i JOIN workflow_step_invocations a
                          ON (a.project_id,a.invocation_id)=(i.project_id,i.id)
                        WHERE a.project_id={project} AND a.run_id={run_id}),
        'checkpoints', (SELECT coalesce(jsonb_agg(to_jsonb(c) ORDER BY step_key,attempt),'[]'::jsonb)
                        FROM workflow_checkpoints c WHERE c.project_id={project} AND c.run_id={run_id}),
        'model_grant', (SELECT to_jsonb(g) FROM agent_capability_grants g
                        WHERE g.project_id={project} AND g.actor='editor' AND g.capability_key='model.invoke@1'),
        'audit', (SELECT coalesce(jsonb_agg(action ORDER BY id),'[]'::jsonb) FROM audit_events
                  WHERE object_id={run_id} AND action IN ('workflow.model.authorized','workflow.step.admitted','run.cancel','agent.capability.revoke'))
      )::text
    """)
    return json.loads(raw)


@contextmanager
def session_advisory_lock(dsn, namespace, key):
    pg = os.path.join(os.environ["PGBIN"], "psql")
    client = subprocess.Popen([pg, "-XAtq", "-v", "ON_ERROR_STOP=1", dsn],
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, text=True)
    try:
        client.stdin.write(f"SELECT pg_advisory_lock({namespace},{key});\nSELECT 'READY';\n")
        client.stdin.flush()
        ready, _, _ = select.select([client.stdout], [], [], 10)
        assert ready and client.stdout.readline().strip() == "" and client.stdout.readline().strip() == "READY"
        yield lambda: (client.stdin.write(f"SELECT pg_advisory_unlock({namespace},{key});\n"), client.stdin.flush())
    finally:
        client.terminate()
        client.wait(timeout=10)


def ordered_cancel_admission(api, sql, route, payload, cancel_body, lock_session, order):
    """Execute admission/cancel in a selected commit order with DB proof.

    lock_session(namespace, key) must hold an ordinary PostgreSQL session-level
    advisory lock and return a callable that releases that same lock.
    """
    key = LOCK_ADMISSION if order == "admission_first" else LOCK_CANCEL
    release = lock_session(LOCK_NS, key)
    try:
        with ThreadPoolExecutor(max_workers=2) as pool:
            if order == "admission_first":
                first = pool.submit(api.request, "editor", "POST", route + "/steps/analyze/invocation", payload)
                first_wait = wait_blocked(sql, "audit_events")
                second = pool.submit(api.request, "editor", "POST", route + "/actions", cancel_body)
                opponent_wait = wait_blocked(sql, "workflow_runs")
                assert opponent_wait[0]["pid"] != first_wait[0]["pid"]
                assert first_wait[0]["pid"] in opponent_wait[0]["blockers"]
                release()
                admitted, cancelled = first.result(timeout=18), second.result(timeout=18)
            elif order == "cancellation_first":
                first = pool.submit(api.request, "editor", "POST", route + "/actions", cancel_body)
                first_wait = wait_blocked(sql, "audit_events")
                second = pool.submit(api.request, "editor", "POST", route + "/steps/analyze/invocation", payload)
                opponent_wait = wait_blocked(sql, "workflow_runs")
                assert opponent_wait[0]["pid"] != first_wait[0]["pid"]
                assert first_wait[0]["pid"] in opponent_wait[0]["blockers"]
                release()
                cancelled, admitted = first.result(timeout=18), second.result(timeout=18)
            else:
                raise ValueError(order)
    finally:
        release()
    return {"order": order, "first_wait": first_wait, "opponent_wait": opponent_wait,
            "admission": admitted, "cancellation": cancelled}


def ordered_withdraw_admission(api, sql, project, route, payload, lock_session, order):
    """Race an editor model grant withdrawal against explicit workflow admission."""
    key = LOCK_ADMISSION if order == "admission_first" else LOCK_REVOKE
    release = lock_session(LOCK_NS, key)
    try:
        with ThreadPoolExecutor(max_workers=2) as pool:
            withdrawal_body = {"actor": "editor", "key": "model.invoke@1", "enabled": False}
            if order == "admission_first":
                first = pool.submit(api.request, "editor", "POST", route + "/steps/analyze/invocation", payload)
                first_wait = wait_blocked(sql, "audit_events")
                second = pool.submit(api.request, "owner", "PUT", project + "/agent-capability-grants", withdrawal_body)
                opponent_wait = wait_blocked(sql, "members")
                assert opponent_wait[0]["pid"] != first_wait[0]["pid"]
                assert first_wait[0]["pid"] in opponent_wait[0]["blockers"]
                release()
                admitted, withdrawn = first.result(timeout=18), second.result(timeout=18)
            elif order == "withdrawal_first":
                first = pool.submit(api.request, "owner", "PUT", project + "/agent-capability-grants", withdrawal_body)
                first_wait = wait_blocked(sql, "audit_events")
                second = pool.submit(api.request, "editor", "POST", route + "/steps/analyze/invocation", payload)
                # The current activation path locks/validates the editor's
                # membership before acquiring the capability grant row.
                opponent_wait = wait_blocked(sql, "members")
                assert opponent_wait[0]["pid"] != first_wait[0]["pid"]
                assert first_wait[0]["pid"] in opponent_wait[0]["blockers"]
                release()
                withdrawn, admitted = first.result(timeout=18), second.result(timeout=18)
            else:
                raise ValueError(order)
    finally:
        release()
    return {"order": order, "first_wait": first_wait, "opponent_wait": opponent_wait,
            "admission": admitted, "withdrawal": withdrawn}


def main():
    import argparse
    import shutil

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    args.server, args.model = args.server.resolve(), args.model.resolve()
    evidence = {"case": "TC021-R02-controlled-cancel-admission", "external_generations": 0,
                "orders": {}}
    try:
        with TemporaryDirectory(prefix="tc021-r02-", dir="/tmp") as folder:
            tmp = Path(folder)
            model = tmp / args.model.name
            shutil.copyfile(args.model, model)
            with base.database(tmp) as (dsn, sql, _), base.local_server(args.server, model) as endpoint, \
                    base.recording_relay(endpoint, base.fixture_reply) as (relay, calls, gate, timings):
                binary, env, tokens = base.environment(tmp, dsn)
                blobs = tmp / "blobs"
                blobs.mkdir(mode=0o700)
                capacity = base.write_contract(tmp / "capacity.json", relay, args.server, model)
                for key in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY"):
                    env.pop(key, None)
                env.update(AEGIS_MODEL_ID=base.ALIAS, AEGIS_MODEL_ENDPOINT=relay,
                           AEGIS_MODEL_CAPACITY_FILE=str(capacity), AEGIS_BLOB_DIR=str(blobs),
                           AEGIS_WORKERS="2")
                app = base.Service(binary, env)
                try:
                    api = base.Client(app.start(), tokens)
                    p, definition, manifest, snapshots = base.deploy(api)
                    install_barrier(sql)
                    for order in ("admission_first", "cancellation_first"):
                        tag = "tc021-" + order
                        route = base.begin(api, p, definition, snapshots["mismatch"], tag)
                        base.approve(api, route, tag + "-approve")
                        payload = base.analysis_payload(api, route, manifest, snapshots["mismatch"],
                                                        tag + "-call", base.PROMPT)
                        stop = {"action": "cancel", "expected_revision": payload["expected_run_revision"],
                                "request_key": tag + "-cancel", "reason": "Controlled TC021 transaction order."}
                        expected_invocation = int(sql("SELECT CASE WHEN is_called THEN last_value+1 ELSE last_value END FROM coreb_invocations_id_seq"))
                        prior_requests = len(calls)
                        before = pg_snapshot(sql, int(p.rsplit("/", 1)[-1]), int(route.rsplit("/", 1)[-1]))

                        def lock_session(namespace, key):
                            cm = session_advisory_lock(dsn, namespace, key)
                            cm.__enter__()
                            def release():
                                try:
                                    cm.__exit__(None, None, None)
                                except Exception:
                                    pass
                            return release

                        with base.hold_dispatch(dsn, expected_invocation):
                            race = ordered_cancel_admission(api, sql, route, payload, stop, lock_session, order)
                            after_race = pg_snapshot(sql, int(p.rsplit("/", 1)[-1]), int(route.rsplit("/", 1)[-1]))
                            if order == "admission_first" and race["admission"][0] == 201:
                                fresh = base.must(api, "editor", "GET", route)
                                stop["expected_revision"] = fresh["revision"]
                                cancel_receipt = base.must(api, "editor", "POST", route + "/actions", stop, 200)
                                app.kill()
                            else:
                                cancel_receipt = None
                        assert race["cancellation"][0] == (409 if order == "admission_first" else 200)
                        if order == "admission_first":
                            assert race["admission"][0] == 201
                            receipt = race["admission"][1]
                            assert int(receipt["invocation_id"]) == expected_invocation
                            assert cancel_receipt["state"] == "cancelling"
                            api = base.Client(app.start(), tokens)
                            final = base.completion(api, p, receipt, base.TERMINAL)
                            assert final["state"] == "cancelled"
                        else:
                            assert race["admission"][0] == 409
                            final = {"state": "no_invocation"}
                        run = base.must(api, "editor", "GET", route)
                        step = base.steps(api, route)["analyze"]
                        audit = sql("SELECT count(*) FROM audit_events WHERE object_id=" + route.rsplit("/", 1)[-1] +
                                    " AND action IN ('workflow.model.authorized','workflow.step.admitted','run.cancel')")
                        assert len(calls) == prior_requests
                        assert base.steps(api, route)["record"]["checkpoint"] is None
                        evidence["orders"][order] = {"race": race, "final_run": run, "analysis_step": step,
                            "invocation": final, "calls_added": len(calls)-prior_requests, "audit_count": int(audit),
                            "expected_invocation_id": expected_invocation, "before": before, "after_race": after_race}
                    cancel_orders = evidence["orders"]
                    evidence["orders"] = {"cancel_" + k: v for k, v in cancel_orders.items()}
                    for order in ("admission_first", "withdrawal_first"):
                        tag = "tc021-grant-" + order
                        route = base.begin(api, p, definition, snapshots["mismatch"], tag)
                        base.approve(api, route, tag + "-approve")
                        payload = base.analysis_payload(api, route, manifest, snapshots["mismatch"],
                                                        tag + "-call", base.PROMPT)
                        expected_invocation = int(sql("SELECT CASE WHEN is_called THEN last_value+1 ELSE last_value END FROM coreb_invocations_id_seq"))
                        prior_requests = len(calls)
                        before = pg_snapshot(sql, int(p.rsplit("/", 1)[-1]), int(route.rsplit("/", 1)[-1]))

                        with base.hold_dispatch(dsn, expected_invocation):
                            race = ordered_withdraw_admission(api, sql, p, route, payload, lock_session, order)
                            after_race = pg_snapshot(sql, int(p.rsplit("/", 1)[-1]), int(route.rsplit("/", 1)[-1]))
                            if order == "admission_first":
                                assert race["admission"][0] == 201 and race["withdrawal"][0] == 204
                                app.kill()
                            else:
                                assert race["admission"][0] == 403 and race["withdrawal"][0] == 204
                        if order == "admission_first":
                            api = base.Client(app.start(), tokens)
                            invocation_id = int(race["admission"][1]["invocation_id"])
                            assert invocation_id == expected_invocation
                            deadline = time.monotonic() + 12
                            state = ""
                            while time.monotonic() < deadline:
                                state = sql(f"SELECT state FROM coreb_invocations WHERE id={invocation_id}")
                                if state == "revoked":
                                    break
                                time.sleep(.05)
                            assert state == "revoked", state
                        else:
                            invocation_id = None
                            state = "not_admitted"
                        assert len(calls) == prior_requests
                        step = base.steps(api, route)["analyze"]
                        run = base.must(api, "editor", "GET", route)
                        evidence["orders"]["grant_" + order] = {"race": race, "final_run": run, "analysis_step": step,
                            "invocation_state": state, "invocation_id": invocation_id,
                            "calls_added": len(calls)-prior_requests, "expected_invocation_id": expected_invocation,
                            "before": before, "after_race": after_race}
                        base.grant(api, p, "model.invoke@1", True)
                    remove_barrier(sql)
                    evidence["completed"] = True
                finally:
                    gate["release"].set()
                    app.kill()
                    evidence["actual_requests"] = calls
                    evidence["transport_timings"] = timings
    finally:
        args.out.write_text(json.dumps(evidence, indent=2) + "\n", encoding="utf-8")
    print("PASS TC021-R02 transaction order")


if __name__ == "__main__":
    main()
