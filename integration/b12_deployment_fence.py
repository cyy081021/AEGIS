"""Isolated AUD-009 evidence using the exact v12 service and a test-only version marker."""

import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_local_model import local_server
from b12_authorization import BASE, build_old
from b12_reference_baseline import frozen_inputs, save
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import BODY, environment, prepare
from track_c02 import hold_dispatch


MARKER = """ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=13;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK (version=13);"""


def count(sql):
    tables = ("projects", "materials", "audit_events", "jobs", "executions", "coreb_invocations",
              "coreb_provider_dispatches")
    return {table: int(sql(f"SELECT count(*) FROM {table}")) for table in tables}


def role_sessions(sql):
    return int(sql("SELECT count(*) FROM pg_stat_activity WHERE usename='v12_writer' AND backend_type='client backend'"))


def ordinary_request(api, p, aid, body):
    config = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    config.update(provider="local", model=ALIAS, budget=64000, goal="Summarize the ordinary user manual.")
    must(api, "owner", "POST", p+"/agent-configs", {"profile": "v04-ordinary", "config": config}, 201)
    manifest = must(api, "owner", "POST", p+"/agent-manifests", {
        "request_key": "v04-manifest", "profile": "v04-ordinary", "version": 1,
        "contract_version": 2, "result_profile": "document-review",
    }, 201)
    for key in ("model.invoke@1", config["capability"]):
        must(api, "owner", "PUT", p+"/agent-capability-grants", {"actor": "editor", "key": key, "enabled": True}, 204)
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    snapshot = must(typed, "editor", "POST", p+"/fixed-context-snapshots", {
        "contract_version": 2, "sources": [pin("artifact", aid, "reference", body)],
    }, 201)
    return {
        "manifest": {"id": manifest["id"], "version": 1}, "request_key": "v04-pending",
        "message": "What input format does the manual support?", "context_snapshot_id": snapshot["id"],
    }


def start_rejected(old, env):
    with socket.socket() as reserved:
        reserved.bind(("127.0.0.1", 0))
        addr = reserved.getsockname()
    result = subprocess.run([old, "serve"], env=dict(env, AEGIS_ADDR=f"127.0.0.1:{addr[1]}"),
                            capture_output=True, text=True, timeout=18)
    with socket.socket() as conn:
        conn.settimeout(.25)
        listening = conn.connect_ex(addr) == 0
    return {"exit_code": result.returncode, "stdout": result.stdout, "stderr": result.stderr, "listening": listening}


def exercise(out, old, env, dsn, sql, tokens, calls):
    dsn_old = dsn.replace("user=fixture", "user=v12_writer")
    sql("""CREATE ROLE v12_writer LOGIN NOSUPERUSER NOCREATEROLE NOCREATEDB;
    GRANT CONNECT ON DATABASE postgres TO v12_writer;
    GRANT USAGE ON SCHEMA public TO v12_writer;
    GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO v12_writer;
    GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO v12_writer;""")
    # Validate already-running behavior independently of a cold start.
    live = Service(old, dict(env, AEGIS_DSN=dsn_old))
    with ExitStack() as cleanup:
        cleanup.callback(live.kill)
        api = Client(live.start(), tokens)
        p, _, aid = prepare(api)
        request = ordinary_request(api, p, aid, BODY)
        control = must(api, "editor", "POST", p+"/conversations", dict(request, request_key="v04-positive"), 201)
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            receipt = must(api, "editor", "GET", p+f"/invocations/{control['invocation_id']}")
            if receipt["state"] not in ("accepted", "running"):
                break
            time.sleep(.05)
        assert receipt["state"] == "succeeded" and len(calls) == 1, receipt
        save(out, "receiver-positive-control", {"invocation_id": control["invocation_id"], "state": receipt["state"],
             "request_sha256": calls[0]["request_sha256"], "receipt": calls[0]})
        sends_before = len(calls)
        before = count(sql)
        assert role_sessions(sql) > 0
        try:
            sql("BEGIN;" + MARKER + "SELECT 1/0; COMMIT;")
        except subprocess.CalledProcessError as error:
            assert "division by zero" in error.stderr
        else:
            raise AssertionError("fault transaction unexpectedly committed")
        assert sql("SELECT version FROM aegis_version") == "12" and count(sql) == before
        save(out, "marker-transaction-failure", {"sql_fault": "division by zero", "schema_after": 12,
             "counts_before": before, "counts_after": count(sql), "test_only_marker": True})
        # Deliberately bypass the normal offline-upgrade guard in this scratch DB.
        sql("BEGIN;" + MARKER + "COMMIT;")
        assert sql("SELECT version FROM aegis_version") == "13"
        before_write = count(sql)
        permitted = must(api, "editor", "POST", p+"/materials", {"name": "live writer control", "body": "ordinary"}, 201)
        after_write = count(sql)
        assert after_write["materials"] == before_write["materials"] + 1
        save(out, "live-old-writer-control", {"schema_at_write": 13, "http": 201, "response": permitted,
             "before": before_write, "after": after_write, "test_only_marker": True})
        # Accepted via the real API; block its actual dispatcher rather than hand-inserting a row.
        expected = int(sql("SELECT coalesce(max(id),0)+1 FROM coreb_invocations"))
        with hold_dispatch(dsn, expected):
            pending = must(api, "editor", "POST", p+"/conversations", request, 201)
            assert pending["invocation_id"] == expected, pending
            ledger = must(api, "editor", "GET", p+f"/invocations/{expected}")
            assert ledger["state"] == "accepted", ledger
            assert len(calls) == sends_before
            sessions = role_sessions(sql)
            assert sessions > 0
            sql("ALTER ROLE v12_writer NOLOGIN; REVOKE CONNECT ON DATABASE postgres FROM v12_writer;")
            killed = sql("SELECT pg_terminate_backend(pid,5000) FROM pg_stat_activity WHERE usename='v12_writer'")
            assert killed.splitlines() == ["t"] * sessions and role_sessions(sql) == 0
            revoked_before = count(sql)
            result, response = api.request("editor", "POST", p+"/materials", {"name": "old writer must fail", "body": "ordinary"})
            assert result >= 400 and count(sql) == revoked_before and role_sessions(sql) == 0 and len(calls) == sends_before
            save(out, "old-writer-role-fence", {"old_process_alive_during_probe": live.proc.poll() is None,
                 "sessions_before": sessions, "sessions_after": role_sessions(sql), "write_http": result,
                 "response": response, "business_counts_unchanged": True, "new_model_sends": len(calls)-sends_before,
                 "pending_invocation": {"invocation_id": expected, "state": ledger["state"],
                                        "conversation_state": pending["state"]},
                 "comparison_with_cutover": "database layer only"})
            live.kill()

    before_start = count(sql)
    state_sql = f"SELECT state FROM coreb_invocations WHERE id={expected}"
    current = sql(state_sql)
    assert current == "accepted"
    denied = start_rejected(old, env)  # A connectable role isolates the schema failure from the login fence.
    assert denied["exit_code"] != 0 and "unsupported AEGIS schema version 13 (want 12)" in denied["stderr"]
    assert not denied["listening"] and "listening on" not in denied["stderr"]
    assert before_start == count(sql) and sql(state_sql) == current and len(calls) == sends_before
    denied.update(base_commit=BASE, binary_sha256=hashlib.sha256(old.read_bytes()).hexdigest(),
                  schema=13, test_only_marker=True, ordinary_accepted_id=expected,
                  state_before=current, state_after=sql(state_sql), new_model_sends=len(calls)-sends_before,
                  counts_before=before_start, counts_after=count(sql),
                  scheduler_and_resume="startup exited before either call site")
    save(out, "cold-legacy-start", denied)
    save(out, "receiver", calls)
    print("PASS V04 candidate cold-start rejection and database-role fence; marker alone failed live-writer protection")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("server", "model", "out"):
        parser.add_argument("--"+key, type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    with TemporaryDirectory(prefix="b12-v04-", dir="/tmp") as folder, ExitStack() as stack:
        tmp = Path(folder)
        old = build_old(tmp)
        dsn, sql, _ = stack.enter_context(database(tmp))
        _, env, tokens = environment(tmp, dsn, old)
        protocol, _ = frozen_inputs()
        model = tmp/"fixture.gguf"
        shutil.copyfile(args.model, model)
        native = stack.enter_context(local_server(args.server.resolve(), model))

        def fixture_reply(_wire):
            draft = {"status": "complete", "summary": "The supported format is plain text.", "citations": [1]}
            return json.dumps({"model": ALIAS, "choices": [{"finish_reason": "stop", "message": {"content": json.dumps(draft)}}]}).encode()

        endpoint, calls, gate, _ = stack.enter_context(recording_relay(native, fixture_reply))
        gate["mode"] = "fixture"
        capacity = write_contract(tmp/"capacity.json", endpoint, args.server.resolve(), model,
                                  reserve=protocol["profile"]["output_reserve"])
        env.update(AEGIS_BLOB_DIR=str(tmp/"blobs"), AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID=ALIAS,
                   AEGIS_MODEL_CAPACITY_FILE=str(capacity), AEGIS_WORKERS="1")
        for key in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY"):
            env.pop(key, None)
        exercise(args.out, old, env, dsn, sql, tokens, calls)


if __name__ == "__main__":
    main()
