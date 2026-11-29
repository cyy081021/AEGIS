"""Independent P12 context-consumer regression across the v13/v14 cutover."""
import argparse
import base64
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from agent_local_model import local_server
from b12_aud016_feedback_catalog import digest, exercise, prepare, reply as feedback_reply
from b12_aud016_pair import OLD, build, hold_settlement, ledger, old_serve_must_reject, pending_receipt
from b12_aud017_cutover import historical_state
from b12_reference_baseline import frozen_inputs, save
from b12_signed_dispatch import create, pin_snapshot, prepare_manifests, reply as document_reply, wait_for
from core_c1_joint import recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from document_feedback import record
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment

CANDIDATE = "69ceb595bf55393a99670b3d103b3d3633d983a1"


def reply(wire):
    last = wire["messages"][-1]["content"]
    try:
        item = json.loads(last)
    except json.JSONDecodeError:
        item = {}
    if isinstance(item, dict) and "candidates" in item:
        return feedback_reply(wire)
    return document_reply(wire)


def read_views(api, project, turn, wire, *, published, status):
    route = f"{project}/invocations/{turn['invocation_id']}"
    path = f"{project}/conversations/{turn['id']}"
    private = must(api, "editor", "GET", route)
    messages = must(api, "editor", "GET", path + "/messages")["items"]
    detail = must(api, "editor", "GET", path)
    has_draft = "draft" in private.get("provider_outcome", {})
    assert private["state"] == status and has_draft == published
    for view in (messages, detail["messages"]):
        assert [m["role"] for m in view] == (["user", "assistant"] if published else ["user"])
    assert private["effective_messages"] == json.loads(wire["request_utf8"])["messages"]
    assert private["wire_request_sha256"] == digest(wire["request_utf8"].encode())
    raw = must(api, "editor", "GET", route + "/output")
    actual = base64.b64decode(raw["content_base64"], validate=True)
    assert actual == wire["response_utf8"].encode() and raw["sha256"] == digest(actual)
    assert raw["source_kind"] == "provider_envelope" and private["output_receipt"]["sha256"] == raw["sha256"]
    for actor, expected in (("viewer", 404), ("outside", 403)):
        must(api, actor, "GET", route, expected=expected)
        must(api, actor, "GET", route + "/output", expected=expected)
        must(api, actor, "GET", path + "/messages", expected=expected)
    return dict(private=private, messages=messages, detail=detail, raw=raw)


def summary_denial(api, path, key, calls, sql, *, reason=None):
    before = sql("SELECT count(*) FROM coreb_history_summaries"), len(calls)
    error = must(api, "editor", "POST", path + "/history-summaries",
                 dict(request_key=key, through_seq=2), 409)
    if reason:
        assert error.get("reason") == reason, error
    assert before == (sql("SELECT count(*) FROM coreb_history_summaries"), len(calls))
    return error


def ordinary_derived(api, project, manifests, ordinary, source_turn, summary, question, calls):
    source = f"{project}/conversations/{source_turn['id']}"
    assert must(api, "editor", "GET", f"{source}/history-summaries/{summary['version']}") == summary
    offset = len(calls)
    turn = create(api, project, manifests, "ordinary", ordinary, "p12-derived-target", question)
    target_record = record(api, project, turn, calls, offset)
    target = f"{project}/conversations/{turn['id']}"
    route = target + "/history-grants"
    grant = must(api, "editor", "POST", route, dict(request_key="p12-grant", source_conversation_id=source_turn["id"],
                 summary_version=summary["version"], summary_sha256=summary["sha256"]), 201)
    item = f"{route}/{grant['id']}"
    assert must(api, "editor", "GET", item)["summary"] == summary
    offset = len(calls)
    append = must(api, "editor", "POST", target+"/messages", dict(request_key="p12-import",
                  revision=must(api, "editor", "GET", target)["revision"], content=question,
                  context_snapshot_id=ordinary["id"], history_grant_id=grant["id"]), 202)
    delivery = record(api, project, append, calls, offset)
    assert delivery["ledger"]["state"] == "succeeded"
    delivered = [json.loads(m["content"]) for m in delivery["ledger"]["effective_messages"]
                 if m["role"] == "user" and '"history_summary"' in m["content"]]
    assert len(delivered) == 1 and delivered[0]["content"] == summary["content"]
    assert delivered[0]["summary_sha256"] == summary["sha256"]
    derived = must(api, "editor", "POST", target + "/history-summaries",
                   dict(request_key="p12-derived-summary", through_seq=4), 201)
    assert derived["parents"][-1]["prior_import"]["grant_id"] == grant["id"]
    assert must(api, "editor", "GET", f"{target}/history-summaries/{derived['version']}") == derived
    assert must(api, "editor", "DELETE", item)["revoked"]
    rejected = {}
    for url in (item, f"{target}/history-summaries/{derived['version']}",
                f"{project}/invocations/{append['invocation_id']}/output"):
        code, detail = api.request("editor", "GET", url)
        assert code in (403, 404), (url, code)
        rejected[url] = dict(status=code, error=detail)
    assert must(api, "editor", "GET", f"{source}/history-summaries/{summary['version']}") == summary
    return dict(original_summary=summary, derived=derived, target=target_record, delivery=delivery, rejected=rejected)


def signed_consumers(api, sql, dsn, fixtures, manifests, ordinary_snapshot, question, calls, gate, out):
    project, signed_source = fixtures[0], fixtures[8]
    signed = pin_snapshot(api, project, signed_source)
    ref = signed_source["signed_reference"]
    offset = len(calls)
    published = create(api, project, manifests, "signed", signed, "p12-signed-published", question)
    result = wait_for(api, project, published["invocation_id"])
    assert len(calls) == offset + 1 and result["signed_result_use"]["decision"] == "published"
    published_view = read_views(api, project, published, calls[offset], published=True, status="succeeded")
    published_db = ledger(sql, published["invocation_id"])
    assert published_db["publication"]["result_sha256"] == digest(published_view["messages"][1]["content"].encode())
    published_path = f"{project}/conversations/{published['id']}"
    history = summary_denial(api, published_path, "p12-signed-summary", calls, sql,
                             reason="signed_reference_history_unsupported")
    missing_summary = must(api, "editor", "GET", published_path + "/history-summaries/1", expected=404)
    revision = must(api, "editor", "GET", published_path)["revision"]
    append = must(api, "editor", "POST", published_path + "/messages", dict(request_key="p12-signed-append",
                  revision=revision, content=question, context_snapshot_id=ordinary_snapshot["id"]), 409)
    assert append.get("reason") == "signed_reference_history_unsupported" and len(calls) == offset + 1
    save(out, "signed-published", dict(view=published_view, postgres=published_db, history=history,
                                      missing_summary=missing_summary, append=append))

    offset = len(calls)
    gate["entered"].clear()
    gate["release"].clear()
    gate["mode"] = "pause_fixture"
    try:
        blocked = create(api, project, manifests, "signed", signed, "p12-signed-not-published", question)
        assert gate["entered"].wait(15), "signed HTTP request did not enter the controlled receiver"
        release_path = f"{project}/skill-releases/{ref['release_id']}/withdraw"
        must(api, "owner", "POST", release_path, dict(revision=ref["revision"], reason="P12 isolated fixture"), 204)
        with hold_settlement(dsn, blocked["id"]):
            gate["release"].set()
            pending = pending_receipt(sql, blocked["invocation_id"], "inline")
            pending_view = read_views(api, project, blocked, calls[offset], published=False, status="running")
            assert "decision" not in pending_view["private"]["signed_result_use"]
            assert pending_view["private"]["output_receipt"]["signed_http"]["http_status"] == 200
    finally:
        gate["release"].set()
        gate["mode"] = "fixture"
    settled = wait_for(api, project, blocked["invocation_id"])
    state = settled["signed_result_use"]
    assert settled["state"] == "completed" and (state["validation"], state["decision"]) == ("valid", "not_published")
    blocked_view = read_views(api, project, blocked, calls[offset], published=False, status="completed")
    settled_db = ledger(sql, blocked["invocation_id"])
    assert settled_db["receipt"] == pending["receipt"]
    assert settled_db["publication"]["message_seq"] is None and settled_db["publication"]["result_sha256"] is None
    assert summary_denial(api, f"{project}/conversations/{blocked['id']}", "p12-unpublished-summary", calls, sql)
    assert ledger(sql, published["invocation_id"]) == published_db
    assert must(api, "editor", "GET", f"{project}/invocations/{published['invocation_id']}") == published_view["private"]
    assert len(calls) == offset + 1
    save(out, "signed-unpublished", dict(t1=pending, t1_view=pending_view, t2=settled_db, t2_view=blocked_view))

    events = must(api, "viewer", "GET", project + "/events?sort=-id&limit=100")["items"]
    ids = ",".join(str(int(t["invocation_id"])) for t in (published, blocked))
    selected = json.loads(sql(f"""SELECT json_agg(json_build_object('id',id,'action',action))
        FROM audit_events WHERE project_id={int(project.strip('/'))} AND object_id IN ({ids})
        AND action LIKE 'coreb.invocation.%'"""))
    public = {e["id"]: e for e in events}
    assert {r["action"] for r in selected} >= {"coreb.invocation.succeeded", "coreb.invocation.completed"}
    for row in selected:
        event = public[row["id"]]
        assert event["object_id"] == 0
        assert event["action"] == ("coreb.invocation.receipt" if "result_use_" in row["action"] else row["action"])
        assert set(event) <= {"project_id", "id", "actor", "action", "object_id", "recorded_at"}
    save(out, "public-projection", dict(private_event_identity=selected, projection=[public[r["id"]] for r in selected]))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("server", "model", "out"):
        parser.add_argument("--" + name, type=Path, required=True)
    parser.add_argument("--candidate-commit", default=CANDIDATE)
    args = parser.parse_args()
    candidate = run(["git", "rev-parse", f"{args.candidate_commit}^{{commit}}"], cwd=ROOT).stdout.strip()
    args.out.mkdir(parents=True, exist_ok=False)
    protocol, body = frozen_inputs()
    question = protocol["question"]
    with TemporaryDirectory(prefix="aegis-p12-", dir="/tmp") as name:
        root = Path(name)
        old, new = build(root, OLD), build(root, candidate)
        save(args.out, "builds", dict(v13_source=OLD, v14_source=candidate,
             v13_sha256=digest(old.read_bytes()), v14_sha256=digest(new.read_bytes()), build_tag="aegis_b12_fixture"))
        pg = root / "pg"
        pg.mkdir()
        with database(pg) as (dsn, sql, _), local_server(args.server.resolve(), args.model.resolve()) as native, \
                recording_relay(native, reply) as (endpoint, calls, gate, _):
            capacity = write_contract(root/"capacity.json", endpoint, args.server.resolve(), args.model.resolve(), reserve=700)
            _, env, tokens = environment(root, dsn, old)
            keep = {"AEGIS_DSN", "AEGIS_IDENTITIES", "AEGIS_ADDR", "AEGIS_WORKERS"}
            env = {k: v for k, v in env.items() if (k in keep or not k.startswith("AEGIS_")) and not k.endswith("_API_KEY")}
            env.update(AEGIS_BLOB_DIR=str(root/"blobs"), AEGIS_SKILL_TRUST_ADMINS="owner", AEGIS_MODEL_ENDPOINT=endpoint,
                       AEGIS_MODEL_CAPACITY_FILE=str(capacity), AEGIS_MODEL_ID=ALIAS, NO_PROXY="localhost,127.0.0.1")
            sql("""CREATE ROLE p12_old LOGIN; CREATE ROLE p12_probe LOGIN;
                GRANT USAGE ON SCHEMA public TO p12_old,p12_probe;
                GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO p12_old;
                GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO p12_old;
                GRANT SELECT ON aegis_version TO p12_probe""")
            gate["mode"] = "fixture"
            old_dsn = dsn.replace(" user=fixture ", " user=p12_old ")
            try:
                with service(old, dict(env, AEGIS_DSN=old_dsn)) as url:
                    api = Client(url, tokens)
                    fixtures = prepare(api, root, body, calls)
                    project, plain = fixtures[0], fixtures[7]
                    manifests = prepare_manifests(api, project)
                    ordinary = pin_snapshot(api, project, plain)
                    offset = len(calls)
                    source_turn = create(api, project, manifests, "ordinary", ordinary, "p12-v13-ordinary", question)
                    old_record = record(api, project, source_turn, calls, offset)
                    source_path = f"{project}/conversations/{source_turn['id']}"
                    summary = must(api, "editor", "POST", source_path + "/history-summaries",
                                   dict(request_key="p12-v13-summary", through_seq=2), 201)
                save(args.out, "signed-envelope", fixtures[-1])
                if len(calls) != 3:
                    raise AssertionError("v13 seed must produce two feedback proposals and one ordinary draft")
                sql("""ALTER ROLE p12_old NOLOGIN;
                    SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename='p12_old'""")
                assert sql("SELECT count(*) FROM pg_stat_activity WHERE usename='p12_old'") == "0"
                assert sql("SELECT rolcanlogin FROM pg_roles WHERE rolname='p12_old'") == "f"
                assert sql("SELECT version FROM aegis_version") == "13"
                before = historical_state(sql)
                run([new, "migrate"], env=env)
                assert sql("SELECT version FROM aegis_version") == "14" and historical_state(sql) == before
                assert sql("SELECT count(*) FROM coreb_signed_result_publications") == "0"
                probe = dsn.replace(" user=fixture ", " user=p12_probe ")
                assert blob_backup.once(probe, "SELECT version FROM aegis_version") == "14"
                old_serve_must_reject(old, dict(env, AEGIS_DSN=probe), 14, args.out, "p12-fence")
                assert historical_state(sql) == before and len(calls) == 3
                save(args.out, "migration", dict(v13_old_writer_connections=0, v13_old_writer_nologin=True, schema=14,
                     history_preserved=True, receiver_count=3, old=old_record, old_summary=summary))
                with service(new, env) as url:
                    api = Client(url, tokens)
                    assert must(api, "editor", "GET", f"{project}/invocations/{source_turn['invocation_id']}") == old_record["ledger"]
                    save(args.out, "feedback", exercise(api, sql, calls, body, fixtures))
                    save(args.out, "ordinary-derived", ordinary_derived(
                        api, project, manifests, ordinary, source_turn, summary, question, calls))
                    signed_consumers(api, sql, dsn, fixtures, manifests, ordinary, question, calls, gate, args.out)
                assert len(calls) == 11 and all(c["mode"] in {"fixture", "pause_fixture"} for c in calls)
                save(args.out, "result", dict(status="passed", schema=14, receiver_requests=11,
                                             real_model_generations=0, candidate=candidate))
            finally:
                save(args.out, "receiver", calls)
    print("PASS AUD-017 P12 v13/v14 cutover, feedback, signed publication and Context history")


if __name__ == "__main__":
    main()
