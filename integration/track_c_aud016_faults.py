"""AUD-016 signed Runtime faults, using only the B12 deterministic receiver."""

import argparse
import base64
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack, contextmanager
from datetime import datetime
import os
from pathlib import Path
import select
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, run
from b12_aud016_pair import OLD, build, fixture_env, hold_settlement, ledger, old_serve_must_reject, pending_receipt, receiver
from b12_authorization import KEY
from b12_reference_baseline import frozen_inputs, save, setup_reference
from b12_signed_dispatch import create, pin_snapshot, prepare_manifests, set_grant, wait_for
from core_c1_joint import pin
from core_c1_tokenizer import sha
from core_r1_faults import Service
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment


def eventual(predicate, detail, seconds=12):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if predicate():
            return
        time.sleep(.04)
    raise AssertionError(detail)


@contextmanager
def reject_audit(sql, action):
    assert action in {"coreb.invocation.result_use_receipt", "coreb.invocation.succeeded"}
    sql(f"""CREATE FUNCTION aud016_audit_error() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
        IF NEW.action='{action}' THEN RAISE EXCEPTION 'AUD016 isolated audit failure'; END IF;
        RETURN NEW;
      END $$;
      CREATE TRIGGER aud016_audit_error BEFORE INSERT ON audit_events
        FOR EACH ROW EXECUTE FUNCTION aud016_audit_error()""")
    try:
        yield
    finally:
        sql("DROP TRIGGER aud016_audit_error ON audit_events; DROP FUNCTION aud016_audit_error()")


def signed_inputs(api, root, source, expiry=None):
    root.mkdir()
    p, artifact, release, statement = setup_reference(api, root, source, expires_at=expiry)
    manifests = prepare_manifests(api, p)
    for key in (manifests["signed"]["effective"]["capability"], "model.invoke@1", KEY):
        set_grant(api, p, key, True)
    reference = pin("artifact", artifact, "reference", source)
    ordinary = pin_snapshot(api, p, reference)
    reference["signed_reference"] = dict(contract_version=1, release_id=str(release), version=statement["version"], revision=1)
    return p, release, manifests, pin_snapshot(api, p, reference), ordinary


def start_signed(api, root, source, question, calls, reply, label, expiry=None):
    reply.clear()
    p, release, manifests, snap, ordinary = signed_inputs(api, root / label, source, expiry)
    before = len(calls)
    accepted = create(api, p, manifests, "signed", snap, label, question)
    eventual(lambda: len(calls) > before, f"{label}: request was not received")
    invocation, conversation = accepted["invocation_id"], accepted["id"]
    assert len(calls) == before + 1 and calls[-1]["invocation_id"] == str(invocation)
    return p, release, invocation, conversation, before, manifests, ordinary


def assert_views(api, project, invocation, conversation, published):
    route = f"{project}/invocations/{invocation}"
    private = must(api, "editor", "GET", route)
    signed_use = private["signed_result_use"]
    formal = private.get("provider_outcome", {}).get("draft")
    messages = must(api, "editor", "GET", f"{project}/conversations/{conversation}/messages")["items"]
    assert (formal is not None) == published
    assert any(x["role"] == "assistant" for x in messages) == published
    assert (signed_use.get("decision") == "published") == published
    must(api, "viewer", "GET", route, expected=404)
    must(api, "outside", "GET", route, expected=403)
    events = must(api, "viewer", "GET", f"{project}/events?sort=-id&limit=100")["items"]
    assert all(e["object_id"] == 0 for e in events if e["action"].startswith("coreb.invocation."))
    assert all("result_use" not in e["action"] for e in events)
    return dict(private=private, messages=messages, events=events)


def audit_fault(app, api, sql, root, source, question, calls, reply, tokens, output, boundary):
    p, _, inv, conv, before, _, _ = start_signed(api, root, source, question, calls, reply, "fault-" + boundary)
    action = "coreb.invocation.result_use_receipt" if boundary == "t1" else "coreb.invocation.succeeded"
    with reject_audit(sql, action):
        log = root / "pg.log"
        marker = len(log.read_bytes())
        reply.set()
        eventual(lambda: b"AUD016 isolated audit failure" in log.read_bytes()[marker:], action)
        initial = ledger(sql, inv)
        assert initial["invocation"]["state"] == "running" and not initial["assistant"] and initial["publication"] is None
        assert bool(initial["receipt"]) == (boundary == "t2")
        view = assert_views(api, p, inv, conv, False)
        app.kill()
    after_api = Client(app.start(), tokens)
    after_view = wait_for(after_api, p, inv)
    assert after_view["state"] == ("unknown" if boundary == "t1" else "succeeded")
    final = ledger(sql, inv)
    assert final["receipt"] == initial["receipt"]
    assert len(calls) == before + 1, "signed recovery sent another HTTP request"
    save(output, "audit-fault-" + boundary, dict(action=action, before=initial, after=final, view=view,
         final_views=assert_views(after_api, p, inv, conv, boundary == "t2"), receiver=calls[-1], additional_sends=0))
    return after_api


def replay_capture(dsn, invocation, conflict=False):
    env = dict(os.environ, AEGIS_AUD017_FIXTURE_DSN=dsn, AEGIS_AUD017_FIXTURE_INVOCATION=str(invocation),
               AEGIS_AUD017_FIXTURE_CONFLICT="1" if conflict else "0")
    result = run(["go", "test", "-tags", "integration,aegis_b12_fixture", "-count=1", "-run",
                  "^TestAUD017SignedReceiptReplayFence$", "./internal/coreb"], cwd=ROOT, env=env)
    return result.stdout


def receipt_conflict(app, api, sql, dsn, root, source, question, calls, reply, tokens, output):
    p, _, inv, conv, before, _, _ = start_signed(api, root, source, question, calls, reply, "duplicate-and-conflict")
    with reject_audit(sql, "coreb.invocation.succeeded"):
        reply.set()
        eventual(lambda: bool(ledger(sql, inv)["receipt"]), "real T1 fixture unavailable")
        initial = ledger(sql, inv)
        assert initial["invocation"]["state"] == "running" and not initial["assistant"] and initial["publication"] is None
        app.kill()
        actions = "coreb.invocation.result_use_receipt", "coreb.invocation.result_use_receipt_conflict"
        same = replay_capture(dsn, inv)
        assert ledger(sql, inv) == initial
        distinct = replay_capture(dsn, inv, True)
        assert ledger(sql, inv) == initial
        for action in actions:
            assert sql(f"SELECT count(*) FROM audit_events WHERE project_id={int(p[1:])} AND object_id={int(inv)} AND action='{action}'") == "1"
    after_api = Client(app.start(), tokens)
    assert wait_for(after_api, p, inv)["state"] == "provider_error"
    final = ledger(sql, inv)
    assert final["publication"]["reason"] == "receipt_identity_conflict" and final["receipt"] == initial["receipt"]
    assert len(calls) == before + 1
    views = assert_views(after_api, p, inv, conv, False)
    app.kill()
    repeated = replay_capture(dsn, inv)
    assert ledger(sql, inv) == final
    save(output, "duplicate-and-conflict", dict(before=initial, after=final, views=views, receiver=calls[-1],
         replay_of_same_receipt=same, conflicting_local_fixture=distinct, repeat_after_terminal=repeated, additional_sends=0))
    return Client(app.start(), tokens)


def authority_order(api, sql, root, source, question, calls, reply, output, change, first):
    label = change + "-" + first
    p, release, inv, conv, before, manifests, ordinary = start_signed(api, root, source, question, calls, reply, label)
    route = (f"{p}/skill-releases/{release}/withdraw" if change == "withdraw" else f"{p}/skill-trust-keys/quartz-reference/revoke")
    if first == "change":
        if change == "grant":
            set_grant(api, p, KEY, False)
            set_grant(api, p, KEY, True)
        else:
            must(api, "owner", "POST", route, dict(revision=1, reason="isolated AUD-016 ordering"), 204)
    reply.set()
    finished = wait_for(api, p, inv)
    if first == "publication":
        assert finished["state"] == "succeeded"
        recorded = ledger(sql, inv)
        must(api, "owner", "POST", route, dict(revision=1, reason="isolated AUD-016 ordering"), 204)
        assert ledger(sql, inv) == recorded
    else:
        assert finished["state"] == ("revoked" if change == "grant" else "completed")
    final = ledger(sql, inv)
    assert len(calls) == before + 1 and final["receipt"]["signed_http"]["http_status"] == 200
    assert final["publication"]["validation"] == "valid" and bool(final["assistant"]) == (first == "publication")
    view = assert_views(api, p, inv, conv, first == "publication")
    ordinary_call = create(api, p, manifests, "ordinary", ordinary, label+"-ordinary", question)
    assert wait_for(api, p, ordinary_call["invocation_id"])["state"] == "succeeded"
    assert len(calls) == before + 2
    save(output, label, dict(final=final, view=view, receiver=calls[-2], ordinary_receiver=calls[-1]))


@contextmanager
def advisory_gate(dsn, numbers):
    expression = ",".join(str(int(n)) for n in numbers)
    with subprocess.Popen([blob_backup.program("psql"), "-XAtq", "-v", "ON_ERROR_STOP=1", dsn],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1) as client:
        try:
            client.stdin.write(f"SELECT 'ready' FROM pg_advisory_lock({expression});\n")
            client.stdin.flush()
            assert select.select([client.stdout], [], [], 10)[0]
            assert client.stdout.readline().strip() == "ready"
            yield
        finally:
            client.terminate()
            client.wait(timeout=10)


def crosses_expiry(api, sql, dsn, root, source, question, calls, reply, output):
    expiry = datetime.fromisoformat(sql("SELECT (clock_timestamp()+interval '5 seconds')::text"))
    p, _, inv, conv, before, _, _ = start_signed(api, root, source, question, calls, reply, "expiry-in-t2", expiry)
    with ExitStack() as stack:
        with hold_settlement(dsn, conv):
            reply.set()
            initial = pending_receipt(sql, inv, "inline")
            stack.enter_context(advisory_gate(dsn, (p[1:],)))
        eventual(lambda: sql("""SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database()
             AND wait_event='advisory' AND query='SELECT pg_advisory_xact_lock($1)')""") == "t", "T2 is not waiting for the audit cursor")
        before_expiry = datetime.fromisoformat(sql("SELECT clock_timestamp()::text"))
        assert before_expiry < expiry, (before_expiry, expiry)
        eventual(lambda: datetime.fromisoformat(sql("SELECT clock_timestamp()::text")) >= expiry, "expiry not reached")
    assert wait_for(api, p, inv)["state"] == "completed"
    final = ledger(sql, inv)
    assert final["publication"]["reason"] == "signed_reference_expired"
    assert datetime.fromisoformat(final["publication"]["decided_at"]) >= expiry
    assert final["receipt"] == initial["receipt"] and not final["assistant"] and len(calls) == before + 1
    save(output, "expiry-in-t2", dict(expiry=expiry.isoformat(), waiting_at=before_expiry.isoformat(), before=initial,
         after=final, views=assert_views(api, p, inv, conv, False), receiver=calls[-1]))


def late_receipt(api, sql, dsn, root, source, question, calls, reply, output):
    p, _, inv, conv, before, _, _ = start_signed(api, root, source, question, calls, reply, "late-after-stop")
    path = f"{p}/conversations/{conv}"
    revision = must(api, "editor", "GET", path)["revision"]
    sql("""CREATE FUNCTION aud016_stop_gate() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN IF NEW.action='coreb.conversation.stop' THEN PERFORM pg_advisory_xact_lock(617017,1); END IF;
      RETURN NEW; END $$;
      CREATE TRIGGER aud016_stop_gate BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION aud016_stop_gate()""")
    try:
        with ThreadPoolExecutor(max_workers=1) as thread:
            with advisory_gate(dsn, (617017, 1)):
                stop = thread.submit(must, api, "editor", "POST", path+"/actions",
                                     dict(action="stop", expected_revision=revision, request_key="stop-while-response"))
                eventual(lambda: sql("""SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database()
                    AND wait_event='advisory' AND query LIKE 'INSERT INTO audit_events%')""") == "t", "Stop not fenced")
                reply.set()
                eventual(lambda: sql("""SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database()
                    AND wait_event_type='Lock' AND query LIKE '%FOR UPDATE OF i%' AND query LIKE '%result_use_contract%')""") == "t",
                    "actual late HTTP response was not waiting at T1")
            assert stop.result(timeout=12)["state"] == "closed"
    finally:
        sql("DROP TRIGGER aud016_stop_gate ON audit_events; DROP FUNCTION aud016_stop_gate()")
    eventual(lambda: bool(ledger(sql, inv)["receipt"]), "matching late receipt missing")
    final = ledger(sql, inv)
    assert final["invocation"]["state"] == "unknown" and final["publication"] is None and not final["assistant"]
    assert len(calls) == before + 1
    save(output, "late-after-stop", dict(final=final, receiver=calls[-1], views=assert_views(api, p, inv, conv, False)))


def consumer_capacity(api, sql, root, source, question, calls, reply, output):
    p, release, inv, conv, before, manifests, ordinary = start_signed(api, root, source, question, calls, reply, "consumer-capacity")
    must(api, "owner", "POST", f"{p}/skill-releases/{release}/withdraw", dict(revision=1, reason="isolated capacity fixture"), 204)
    reply.set()
    assert wait_for(api, p, inv)["state"] == "completed"
    view = assert_views(api, p, inv, conv, False)
    receipt_path = f"{p}/invocations/{inv}/output"
    raw = must(api, "editor", "GET", receipt_path)
    assert raw["representation"] == "original"
    assert sha(base64.b64decode(raw["content_base64"], validate=True)) == raw["sha256"] == calls[-1]["response_sha256"]
    must(api, "viewer", "GET", receipt_path, expected=404)
    must(api, "outside", "GET", receipt_path, expected=403)
    assert sql(f"SELECT count(*) FROM workflow_step_results WHERE invocation_id={int(inv)}") == "0"
    assert any(e["action"] == "coreb.invocation.completed" and e["object_id"] == 0 for e in view["events"])

    reply.clear()
    running = [create(api, p, manifests, "ordinary", ordinary, f"capacity-ordinary-{i}", question)
               for i in (1, 2)]
    eventual(lambda: len(calls) == before+3, "Both project slots should be available after signed completion")
    for call in running:
        row = ledger(sql, call["invocation_id"])
        assert row["invocation"]["state"] == "running" and row["invocation"]["result_use_contract"] is None
    reply.set()
    ordinary_views = [wait_for(api, p, call["invocation_id"]) for call in running]
    assert all(item["state"] == "succeeded" and "signed_result_use" not in item for item in ordinary_views)
    assert len(calls) == before + 3
    save(output, "consumer-capacity", dict(signed=ledger(sql, inv), views=view, signed_receipt=raw,
         ordinary=ordinary_views, receiver=calls[before:], project_slots_reused=2))


def bounded_local_exit(api, sql, dsn, root, source, question, calls, reply, output):
    p, _, inv, conv, before, _, _ = start_signed(api, root, source, question, calls, reply, "bounded-t2")
    with hold_settlement(dsn, conv):
        reply.set()
        initial = pending_receipt(sql, inv, "inline")
        # Keep the first T2 statement locked throughout all three 10 s
        # attempts, while the already-committed T1 remains readable.
        time.sleep(35)
        after_initial_attempts = ledger(sql, inv)
        assert after_initial_attempts == initial
    eventual(lambda: ledger(sql, inv)["invocation"]["state"] != "running", "bounded local settlement did not exit", 115)
    final = ledger(sql, inv)
    assert final["invocation"]["state"] == "provider_error" and not final["assistant"]
    assert final["publication"]["reason"] == "settlement_window_elapsed"
    elapsed = (datetime.fromisoformat(final["publication"]["decided_at"]) -
               datetime.fromisoformat(initial["receipt"]["signed_captured_at"])).total_seconds()
    assert 120 <= elapsed < 140 and len(calls) == before + 1
    save(output, "bounded-t2", dict(before=initial, after_initial_attempts=after_initial_attempts, after=final, elapsed_seconds=elapsed,
         receiver=calls[-1], views=assert_views(api, p, inv, conv, False), additional_sends=0))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate-commit", required=True)
    parser.add_argument("--approved-schema", type=int, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--only", choices=("capacity", "expiry", "late", "bounded"))
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    protocol, source = frozen_inputs()
    with TemporaryDirectory(prefix="tc-aud016-faults-", dir="/tmp") as folder:
        root = Path(folder)
        old, new = build(root, OLD), build(root, args.candidate_commit)
        with database(root) as (dsn, sql, _), receiver(root) as (endpoint, capacity, calls, reply):
            _, env, tokens = environment(root, dsn, old)
            assert sql("SELECT version FROM aegis_version") == "13"
            env = fixture_env(env, root / "source-blobs", endpoint, capacity)
            run([new, "migrate"], env=env)
            assert sql("SELECT version FROM aegis_version") == str(args.approved_schema)
            old_serve_must_reject(old, env, args.approved_schema, args.out, "before-t1")
            assert not calls
            app = Service(new, env)
            try:
                api = Client(app.start(), tokens)
                question = protocol["question"]
                if args.only is None:
                    for boundary in ("t1", "t2"):
                        api = audit_fault(app, api, sql, root, source, question, calls, reply, tokens, args.out, boundary)
                    api = receipt_conflict(app, api, sql, dsn, root, source, question, calls, reply, tokens, args.out)
                    for change, first in (("withdraw", "change"), ("withdraw", "publication"),
                                          ("key", "change"), ("key", "publication"), ("grant", "change")):
                        authority_order(api, sql, root, source, question, calls, reply, args.out, change, first)
                if args.only in (None, "expiry"):
                    crosses_expiry(api, sql, dsn, root, source, question, calls, reply, args.out)
                if args.only in (None, "late"):
                    late_receipt(api, sql, dsn, root, source, question, calls, reply, args.out)
                if args.only in (None, "capacity"):
                    consumer_capacity(api, sql, root, source, question, calls, reply, args.out)
                if args.only == "bounded":
                    bounded_local_exit(api, sql, dsn, root, source, question, calls, reply, args.out)
            finally:
                app.kill()
            save(args.out, "source", dict(candidate=args.candidate_commit, old_commit=OLD, old_sha256=sha(old.read_bytes()),
                 candidate_sha256=sha(new.read_bytes()), schema=args.approved_schema, receiver_count=len(calls), paid_requests=0))
    print("PASS AUD-016 T1/T2 audit atomicity, local recovery, authority ordering, historical privacy")


if __name__ == "__main__":
    main()
