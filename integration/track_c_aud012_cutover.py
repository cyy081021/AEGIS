"""Run the ordinary Runtime R02 boundary matrix across an isolated v12/v13 cutover."""
import argparse
from contextlib import ExitStack, contextmanager
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import threading
from tempfile import TemporaryDirectory
import urllib.request

from acceptance import database, run, service
from agent_local_model import local_server
from b12_deployment_fence import ordinary_request
from b12_reference_baseline import save
from core_a_fixtures import await_run, grant_scheduler, launch, publish
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import BODY, environment, prepare
from track_c01 import definition as context_definition, gate_passed, watch
from track_c02 import analysis_payload, approve, begin, deploy, hold_dispatch, submit, trace
from track_c021_atomic import checkpoint_gate, witness
from track_c021_lifecycle import barrier, clear_barrier

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "ops"))
import blob_backup

TERMINAL = {"succeeded", "input_rejected", "revoked", "cancelled", "unknown",
            "invalid_output", "provider_error", "timed_out", "refused"}
PREFIX = "AUD012 "


def label(payload):
    return payload["messages"][-1]["content"].split(maxsplit=2)[1].removesuffix(".")


@contextmanager
def independent_receiver():
    records = []
    handoff_pending, arrived, cutover = (threading.Event() for _ in range(3))
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    class Receiver(BaseHTTPRequestHandler):
        def do_POST(self):
            assert self.path == "/ordinary-receiver"
            body = self.rfile.read(int(self.headers["Content-Length"]))
            name = label(json.loads(body))
            record = {"case": name, "request_utf8": body.decode(), "responded": False}
            records.append(record)
            if name == "delivered_waiting":
                arrived.set()
                assert cutover.wait(45), "receiver hold expired"
            draft = ({"summary": "The reference and recorded sample differ.", "citations": [1, 2]}
                     if name == "committed" else
                     {"status": "complete", "summary": "The supported format is plain text.", "citations": [1]})
            response = json.dumps({"model": ALIAS, "choices": [{"finish_reason": "stop", "message": {
                "content": json.dumps(draft)}}]}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(response)))
            self.end_headers()
            self.wfile.write(response)
            record.update(responded=True, response_utf8=response.decode(), response_sha256=hashlib.sha256(response).hexdigest())

        def log_message(self, *_args):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Receiver) as receiver:
        thread = threading.Thread(target=receiver.serve_forever, daemon=True)
        thread.start()

        def forward(payload):
            if label(payload) == "delivery_unconfirmed":
                # The service request reaches the fixture relay after the checkpoint.
                # Stop before the next HTTP hop, which is the independent receiver.
                handoff_pending.set()
                assert cutover.wait(45), "relay hold expired"
                return 502, b"{}", {"X-AEGIS-Provider-Outcome": "transport_unknown"}
            encoded = json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode()
            request = urllib.request.Request(f"http://127.0.0.1:{receiver.server_port}/ordinary-receiver",
                                             encoded, headers={"Content-Type": "application/json"})
            with opener.open(request, timeout=50) as reply:
                return reply.read()

        try:
            yield forward, records, handoff_pending, arrived, cutover
        finally:
            cutover.set()
            receiver.shutdown()
            thread.join()


def invoke(api, project, payload, name):
    return must(api, "editor", "POST", project+"/conversations",
                dict(payload, request_key=name, message=PREFIX+name+". Read the supplied manual."), 201)


def durable(sql, invocation):
    return json.loads(sql(f"""SELECT jsonb_build_object(
        'invocation', (SELECT jsonb_build_object('state',state,'actor_generation',actor_generation,
            'model_generation',model_generation,'grant_generation',grant_generation,
            'input_sha256',input_sha256,'wire_request_sha256',wire_request_sha256)
            FROM coreb_invocations WHERE id={invocation}),
        'receipt', (SELECT jsonb_build_object('receipt',receipt,'storage',storage,'sha256',encode(sha256,'hex'))
            FROM corec2_invocation_outputs WHERE invocation_id={invocation}),
        'audit', (SELECT coalesce(jsonb_agg(action ORDER BY id),'[]'::jsonb) FROM audit_events
            WHERE object_id={invocation} AND action LIKE 'coreb.invocation.%')
    )"""))


def assert_pending(ledger, state, dispatched):
    assert ledger["invocation"]["state"] == state and ledger["receipt"] is None, ledger
    assert ("coreb.invocation.dispatch" in ledger["audit"]) == dispatched, ledger
    assert bool(ledger["invocation"]["wire_request_sha256"]) == dispatched, ledger


def observe_old_exit(app, sql):
    _, host, port = app.url.split(":")
    with socket.socket() as conn:
        conn.settimeout(.25)
        listening = conn.connect_ex((host.lstrip("/"), int(port.split("/")[0]))) == 0
    assert app.proc.poll() is not None and not listening
    witness(sql, "SELECT count(*) FROM pg_stat_activity WHERE application_name='tc_aud012_old'", lambda n: n == "0")
    return {"pid": app.proc.pid, "exit_status": app.proc.returncode, "listening_after_exit": listening,
            "old_database_sessions": 0}


def recover_fixed_inputs(api, route):
    path = route + "/fixed-inputs"
    view = must(api, "editor", "GET", path)
    for actor, status in (("viewer", 404), ("owner", 404), ("outside", 403)):
        must(api, actor, "GET", path, expected=status)
    return view


def seed_earlier_workflows(api):
    project, material, artifact = prepare(api)
    grant_scheduler(api, project)
    versions = {}
    v1 = publish(api, project)
    r1 = must(api, "editor", "POST", project+"/workflow-runs", launch(v1, material, "cutover-v1"), 202)
    await_run(api, project, r1["id"], {"waiting_review"})
    versions[1] = (v1, project+f"/workflow-runs/{r1['id']}")

    v2 = must(api, "owner", "POST", project+"/workflow-definitions", {
        "contract_version": 2, "key": "reference-binding", "request_key": "cutover-definition-v2",
        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
    }, 201)
    r2 = must(api, "editor", "POST", project+"/workflow-runs", {
        "contract_version": 2, "definition_id": v2["id"], "version": v2["version"], "request_key": "cutover-v2",
        "input_bindings": [{"kind": "artifact", "role": "reference", "id": str(artifact),
                            "version": 1, "sha256": hashlib.sha256(BODY).hexdigest()}],
    }, 202)
    await_run(api, project, r2["id"], {"succeeded"})
    versions[2] = (v2, project+f"/workflow-runs/{r2['id']}")

    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    snapshot = must(typed, "editor", "POST", project+"/fixed-context-snapshots",
                    {"contract_version": 2, "sources": [pin("artifact", artifact, "reference", BODY)]}, 201)
    v3 = context_definition(api, project)
    route, _ = gate_passed(api, project, v3, snapshot, "cutover-v3")
    versions[3] = (v3, route)
    uris = {}
    for version, (definition, run_uri) in versions.items():
        uri = project+f"/workflow-definitions/{definition['id']}/versions/{definition['version']}"
        uris[version] = (uri, run_uri, run_uri+"/steps")
    return uris


def earlier_workflow_history(api, uris):
    return {version: {uri: must(api, "viewer", "GET", uri) for uri in paths} for version, paths in uris.items()}


def reconcile_rollback(tmp, sql, dsn, blobs, submissions, prior, after, received):
    post_bundle = tmp / "v13-after-use"
    post_manifest = blob_backup.backup(dsn, blobs, post_bundle)
    bundles = ((12, tmp / "v12-before-upgrade", prior), (13, post_bundle, after))
    count = len(received)
    restored = {}
    for schema, directory, expected in bundles:
        database_name = f"tc_v{schema}_isolated_restore"
        sql(f"CREATE DATABASE {database_name}")
        target = dsn.replace("dbname=postgres", f"dbname={database_name}")
        target_blobs = tmp / f"restored-v{schema}-blobs"
        manifest = blob_backup.restore(target, directory, target_blobs)
        assert manifest["schema"] == schema
        assert blob_backup.once(target, "SELECT version FROM aegis_version") == str(schema)
        assert target_blobs.is_dir()
        def restored_sql(statement):
            return blob_backup.once(target, statement)
        actual = {name: durable(restored_sql, row["invocation_id"]) for name, row in submissions.items()}
        assert actual == expected
        restored[str(schema)] = {"manifest": manifest, "ledgers": actual, "service_started": False}
    assert restored["13"]["manifest"] == post_manifest
    accepted = after["accepted"]["invocation"]
    assert prior["accepted"]["invocation"]["state"] == "accepted"
    assert accepted["state"] == "succeeded"
    assert [row["case"] for row in received].count("accepted") == 1
    assert len(received) == count
    return {"restored": restored, "matched_invocation_id": submissions["accepted"]["invocation_id"],
            "v13_dispatch_sha256": accepted["wire_request_sha256"], "additional_sends": 0}


def experiment(tmp, env, tokens, sql, dsn, old_path, new_path, relay_calls, receiver, evidence):
    _, received, relay_waiting, arrived, cutover = receiver
    old = Service(old_path, dict(env, AEGIS_DSN=dsn+" application_name=tc_aud012_old"))
    submissions = {}
    projects = {}
    prior = {}
    try:
        api = Client(old.start(), tokens)
        legacy_uris = seed_earlier_workflows(api)
        legacy_workflows = earlier_workflow_history(api, legacy_uris)
        project, definition, manifest, snaps = deploy(api)
        snap = snaps["mismatch"]
        route = begin(api, project, definition, snap, "aud012-committed")
        approve(api, route, "aud012-committed-gate")
        e = submit(api, route, analysis_payload(api, route, manifest, snap, "aud012-committed-result",
                                                PREFIX+"committed. Summarize the count comparison."))
        assert completion(api, project, e, TERMINAL)["state"] == "succeeded"
        watch(api, route, {"succeeded"})
        committed = trace(api, sql, project, route, relay_calls[0], e)
        committed_fixed = recover_fixed_inputs(api, route)
        submissions["committed"] = e
        projects["committed"] = project
        prior["committed"] = durable(sql, e["invocation_id"])
        assert len(received) == 1 and received[0]["case"] == "committed"

        names = ("accepted", "delivery_unconfirmed", "delivered_waiting", "received_uncommitted")
        payloads = {}
        for name in names:
            p, _, aid = prepare(api)
            projects[name] = p
            payloads[name] = ordinary_request(api, p, aid, BODY)

        def turn(name, state, dispatched):
            turn = submissions[name] = invoke(api, projects[name], payloads[name], name)
            if dispatched:
                witness(sql, f"SELECT coalesce(wire_request_sha256,'') FROM coreb_invocations WHERE id={int(turn['invocation_id'])}", bool)
            row = prior[name] = durable(sql, turn["invocation_id"])
            assert_pending(row, state, dispatched)
            return turn

        sequence = sql("SELECT last_value::text || ':' || is_called::text FROM coreb_invocations_id_seq")
        number, used = sequence.split(":")
        expected = int(number) + int(used == "true")
        with hold_dispatch(dsn, expected), checkpoint_gate(dsn):
            a = turn("accepted", "accepted", False)
            assert a["invocation_id"] == expected, (a, expected)
            turn("delivery_unconfirmed", "running", True)
            assert relay_waiting.wait(12)
            turn("delivered_waiting", "running", True)
            assert arrived.wait(12)
            barrier(sql, "coreb.invocation.succeeded")
            d = turn("received_uncommitted", "running", True)
            blocked = witness(sql, """SELECT pid FROM pg_stat_activity WHERE datname=current_database()
                AND query LIKE 'INSERT INTO audit_events%' AND wait_event='advisory' LIMIT 1""", bool)
            row = durable(sql, d["invocation_id"])
            assert_pending(row, "running", True)
            receiver_index = {x["case"]: x for x in received}
            assert set(receiver_index) == {"committed", "delivered_waiting", "received_uncommitted"}
            assert receiver_index["received_uncommitted"]["responded"]
            assert not receiver_index["delivered_waiting"]["responded"]
            evidence["before_cutover"] = {"ledgers": prior, "receiver": [dict(x) for x in received],
                                           "pg_pid_blocked_before_commit": int(blocked)}
            old.kill()
        evidence["retirement"] = observe_old_exit(old, sql)
        cutover.set()
        clear_barrier(sql)
    finally:
        old.kill()
        cutover.set()

    before_migration = {key: durable(sql, val["invocation_id"]) for key, val in submissions.items()}
    assert before_migration == prior
    assert sql("SELECT version FROM aegis_version") == "12"
    blobs = Path(env["AEGIS_BLOB_DIR"])
    v12_manifest = blob_backup.backup(dsn, blobs, tmp / "v12-before-upgrade")
    evidence["preupgrade_pair"] = v12_manifest
    try:
        migrated = run([new_path, "migrate"], env=env)
    except subprocess.CalledProcessError as exc:
        evidence["migration_failure"] = {
            "exit": exc.returncode, "stderr": exc.stderr,
            "schema_after": int(sql("SELECT version FROM aegis_version")),
            "ledgers_unchanged": {key: durable(sql, val["invocation_id"])
                                  for key, val in submissions.items()} == before_migration,
        }
        raise
    assert sql("SELECT version FROM aegis_version") == "13"
    evidence["migration"] = {"from": 12, "to": 13, "stdout": migrated.stdout, "stderr": migrated.stderr}
    assert {key: durable(sql, val["invocation_id"]) for key, val in submissions.items()} == before_migration

    startup = subprocess.run([new_path, "serve"], env=dict(env, AEGIS_MODEL_CAPACITY_FILE=str(tmp/"missing.json")),
                             capture_output=True, text=True, timeout=20)
    assert startup.returncode != 0 and "load local model capacity" in startup.stderr, startup
    assert "listening on " not in startup.stderr
    assert {key: durable(sql, val["invocation_id"]) for key, val in submissions.items()} == before_migration
    assert len(relay_calls) == 4 and len(received) == 3
    evidence["cutover_interrupted"] = {"exit": startup.returncode, "stderr": startup.stderr,
                                       "receiver_count": len(received), "ledgers_unchanged": True}

    with service(new_path, env) as url:
        api = Client(url, tokens)
        after_workflows = earlier_workflow_history(api, legacy_uris)
        assert after_workflows == legacy_workflows
        evidence["workflow_v1_v2_v3"] = {"before": legacy_workflows, "after": after_workflows, "exact_readback": True}
        for name, submit_receipt in submissions.items():
            terminal = completion(api, projects[name], submit_receipt, TERMINAL)
            target = "succeeded" if name in {"accepted", "committed"} else "unknown"
            assert terminal["state"] == target, (name, terminal)
        reread = trace(api, sql, projects["committed"], route, relay_calls[0], submissions["committed"])
        for part in ("run", "public_steps", "private", "checkpoints", "ledger", "lifecycle"):
            assert committed[part] == reread[part], part
        assert recover_fixed_inputs(api, route) == committed_fixed
        after = {key: durable(sql, val["invocation_id"]) for key, val in submissions.items()}
        for key in ("delivery_unconfirmed", "delivered_waiting", "received_uncommitted"):
            assert after[key]["receipt"] is None
            assert after[key]["invocation"]["wire_request_sha256"] == prior[key]["invocation"]["wire_request_sha256"]
        assert after["committed"] == prior["committed"]
        assert len(relay_calls) == 5 and len(received) == 4
        assert [row["case"] for row in received].count("accepted") == 1
        assert after["accepted"]["receipt"]["receipt"] == "complete"
        evidence["after_cutover"] = {"ledgers": after, "committed_workflow": reread, "private_fixed_inputs": committed_fixed,
                                      "new_sends": 1, "replayed_uncertain_sends": 0}
    evidence["rollback_reconciliation"] = reconcile_rollback(tmp, sql, dsn, blobs, submissions, prior, after, received)
    assert evidence["rollback_reconciliation"]["restored"]["12"]["manifest"] == v12_manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("old", "new", "server", "model", "out"):
        parser.add_argument("--"+key, type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    evidence = {"paid_requests": 0}
    try:
        with ExitStack() as stack:
            tmp = Path(stack.enter_context(TemporaryDirectory(prefix="track-c-aud012-", dir="/tmp")))
            dsn, sql, _ = stack.enter_context(database(tmp))
            old, new = args.old.resolve(), args.new.resolve()
            _, env, tokens = environment(tmp, dsn, old)
            for key in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY",
                        "AEGIS_EXPORT_CHECK", "AEGIS_R1_FIXTURES"):
                env.pop(key, None)
            model = tmp / args.model.name
            shutil.copyfile(args.model, model)
            native = stack.enter_context(local_server(args.server.resolve(), model))
            receiver = stack.enter_context(independent_receiver())
            endpoint, calls, gate, _ = stack.enter_context(recording_relay(native, receiver[0]))
            gate["mode"] = "fixture"
            config = write_contract(tmp/"capacity.json", endpoint, args.server.resolve(), model)
            env.update(AEGIS_BLOB_DIR=str(tmp/"blobs"), AEGIS_WORKERS="2", AEGIS_MODEL_ENDPOINT=endpoint,
                       AEGIS_MODEL_ID=ALIAS, AEGIS_MODEL_CAPACITY_FILE=str(config))
            evidence.update(exact_binary_sha256={k: hashlib.sha256(p.read_bytes()).hexdigest()
                                                for k, p in (("v12", old), ("v13", new))},
                            relay_requests=calls, receiver_requests=receiver[1])
            experiment(tmp, env, tokens, sql, dsn, old, new, calls, receiver, evidence)
            evidence["completed"] = True
    finally:
        save(args.out, "runtime-cutover", evidence)
    print("PASS ordinary Runtime R02 across real v12->v13 migration")


if __name__ == "__main__":
    main()
