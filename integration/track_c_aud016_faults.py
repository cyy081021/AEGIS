"""AUD-016 signed Runtime faults, using only the B12 deterministic receiver."""

import argparse
from contextlib import contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database, run
from b12_aud016_pair import OLD, build, fixture_env, ledger, old_serve_must_reject, receiver
from b12_authorization import KEY
from b12_reference_baseline import frozen_inputs, save, setup_reference
from b12_signed_dispatch import create, pin_snapshot, prepare_manifests, set_grant, wait_for
from core_c1_joint import pin
from core_c1_tokenizer import sha
from core_r1_faults import Service
from http_fixture import Client, must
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


def signed_inputs(api, root, source):
    root.mkdir()
    p, artifact, release, statement = setup_reference(api, root, source)
    manifests = prepare_manifests(api, p)
    for key in (manifests["signed"]["effective"]["capability"], "model.invoke@1", KEY):
        set_grant(api, p, key, True)
    reference = pin("artifact", artifact, "reference", source)
    ordinary = pin_snapshot(api, p, reference)
    reference["signed_reference"] = dict(contract_version=1, release_id=str(release), version=statement["version"], revision=1)
    return p, release, manifests, pin_snapshot(api, p, reference), ordinary


def start_signed(api, root, source, question, calls, reply, label):
    reply.clear()
    p, release, manifests, snap, ordinary = signed_inputs(api, root / label, source)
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


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate-commit", required=True)
    parser.add_argument("--approved-schema", type=int, required=True)
    parser.add_argument("--out", type=Path, required=True)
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
                for boundary in ("t1", "t2"):
                    api = audit_fault(app, api, sql, root, source, protocol["question"], calls, reply, tokens, args.out, boundary)
                for change, first in (("withdraw", "change"), ("withdraw", "publication"),
                                      ("key", "change"), ("key", "publication"), ("grant", "change")):
                    authority_order(api, sql, root, source, protocol["question"], calls, reply, args.out, change, first)
            finally:
                app.kill()
            save(args.out, "source", dict(candidate=args.candidate_commit, old_commit=OLD, old_sha256=sha(old.read_bytes()),
                 candidate_sha256=sha(new.read_bytes()), schema=args.approved_schema, receiver_count=len(calls), paid_requests=0))
    print("PASS AUD-016 T1/T2 audit atomicity, local recovery, authority ordering, historical privacy")


if __name__ == "__main__":
    main()
