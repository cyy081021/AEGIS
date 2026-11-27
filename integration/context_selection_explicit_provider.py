"""Verify the opt-in Selector route through the real application with loopback replies."""
import argparse
import hashlib
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_local_model import local_server
from context_selection import FIX, begin, control, publication, selection_manifest
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import manifest, project, request
from core_c3_packets import read, write
from core_c3_retrieval import seed_index
from core_c3_run import wait
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment


PROTOCOL = "deepseek-chat-completions-json-object@1"
SETTING = "AEGIS_SELECTOR_PROVIDER_PROTOCOL"


def sha(data):
    return hashlib.sha256(data.encode()).hexdigest()


def reply(payload, options):
    mode = payload["response_format"]
    if mode != {"type": "json_object"}:
        assert mode["type"] == "json_schema" and mode["json_schema"]["strict"] is True
    fixture = dict(payload, response_format={"json_schema": {"name": "context_selection"}})
    case = options["case"]
    original = json.loads(control(fixture, dict(
        invalid_reference=case == "foreign_handle", omit_mandatory=False,
        one_only=case == "partial", insufficient=False,
    )))
    msg = original["choices"][0]["message"]
    plan = json.loads(msg["content"])
    if case == "partial":
        plan["coverage"] = dict(status="partial", covered=["one edition limit"],
                                missing=["other edition limit"], conflicts=[])
    if mode == {"type": "json_object"} or case == "strict_marker":
        plan["type"] = "json_object"
    if case == "contract_alias":
        plan["type"] = plan.pop("contract")
    if case == "foreign_marker":
        plan["type"] = "unexpected"
    if case == "unknown_field":
        plan["surprise"] = True
    msg["content"] = json.dumps(plan, ensure_ascii=False, separators=(",", ":"))
    return json.dumps(original, ensure_ascii=False, separators=(",", ":")).encode()


def exercise(app, tokens, sql, relay, options):
    def clients():
        origin = app.start()
        return Client(origin, tokens), Client(origin.replace("/v1/projects", "/v2/projects"), tokens)

    api, typed = clients()
    p = project(api, "Explicit Selector provider")
    strict = selection_manifest(api, p)
    target = manifest(api, p, "selector-target", "document-review")
    cfg = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    cfg.update(provider="local", model="aegis-synthetic", budget=64000,
               goal="Select traceable manual excerpts.", system="Return a manual selection.")
    profile = "context-selector-opt-in"
    must(api, "owner", "POST", p+"/agent-configs", dict(profile=profile, config=cfg), 201)
    manifest_route = p+"/agent-manifests"
    opt_req = dict(profile=profile, version=1, contract_version=2, result_profile="context-selection",
                   request_key="explicit-selector", provider_protocol=PROTOCOL)
    assert api.request("owner", "POST", manifest_route, opt_req)[0] == 400
    assert not relay[1]
    app.kill()
    app.env[SETTING] = PROTOCOL
    api, typed = clients()
    assert api.request("owner", "POST", manifest_route, dict(opt_req, provider_protocol="other"))[0] == 400
    assert api.request("owner", "POST", manifest_route, dict(opt_req, result_profile="document-review"))[0] == 400
    assert api.request("owner", "POST", manifest_route,
                       dict(opt_req, request_key="different-pin", profile=strict["profile"]))[0] == 409
    chosen = must(api, "owner", "POST", manifest_route, opt_req, 201)
    assert must(api, "owner", "POST", manifest_route, opt_req, 201) == chosen
    assert chosen["contracts"]["provider_protocol_ref"]["key"]+"@1" == PROTOCOL
    assert chosen["contracts"]["profile_ref"]["version"] == 2
    assert chosen["contracts"]["result_schema_ref"] == strict["contracts"]["result_schema_ref"]
    assert strict["contracts"]["provider_protocol_ref"]["key"] == "local-chat-json"

    q = next(row for row in read(FIX/"questions.json") if row["id"] == "en04")
    docs = [row for row in read(FIX/"documents.json") if row["family"] == q["family"]]
    seed_index(api, p, docs)
    search = request(typed, p, q, "g8")["response"]
    evidence = {"manifest": chosen, "strict_manifest": strict, "tests": {}}
    relay[2]["mode"] = "fixture"

    def run(case, pin, state, status, limit=3500, changed=None):
        options["case"] = case
        before = len(relay[1])
        _, turn = begin(typed, p, pin, target, q, search, case, limit=limit)
        ledger = wait(api, p, turn)
        assert ledger["state"] == state, ledger["state"]
        assert len(relay[1]) == before+1
        wire = relay[1][-1]
        request_body = json.loads(wire["request_utf8"])
        assert sha(wire["request_utf8"]) == ledger["wire_request_sha256"] == wire["request_sha256"]
        assert request_body["messages"] == ledger["effective_messages"]
        assert ledger["raw_result"] == wire["response_utf8"]
        model_content = json.loads(wire["response_utf8"])["choices"][0]["message"]["content"]
        if pin == chosen:
            assert request_body["response_format"] == {"type": "json_object"}
            assert ledger["selector_wire_request"] == wire["request_utf8"]
            validated = ledger["selector_wire_result"]
            assert validated["http_status"] == 200
            assert validated["assistant_content_sha256"] == sha(model_content)
            assert validated["status"] == ("valid" if state=="succeeded" else "invalid_output")
            assert ("change" in validated) == changed
            if changed:
                assert validated["change"]["removed_path"] == "/type"
                assert validated["change"]["before_sha256"] == sha(model_content)
                assert validated["change"]["removed_value"] == "json_object"
                messages = must(api, "editor", "GET", p+"/conversations/"+str(turn["id"])+"/messages")
                assistant = next(m["content"] for m in messages["items"] if m["role"] == "assistant")
                assert sha(assistant) == validated["change"]["after_sha256"]
                assert json.loads(assistant) == {k: v for k, v in json.loads(model_content).items() if k != "type"}
        else:
            assert request_body["response_format"]["type"] == "json_schema"
            assert "selector_wire_request" not in ledger and "selector_wire_result" not in ledger
        if case == "partial":
            publish_route = p+"/context-selections/"+str(turn["id"])
            sql("""CREATE FUNCTION deny_explicit_publication() RETURNS trigger LANGUAGE plpgsql AS $$
              BEGIN IF NEW.action='context.selection.published' THEN RAISE EXCEPTION 'fixture audit failure'; END IF;
              RETURN NEW; END $$;
              CREATE TRIGGER deny_explicit_publication BEFORE INSERT ON audit_events
              FOR EACH ROW EXECUTE FUNCTION deny_explicit_publication()""")
            prior_snapshots = sql("SELECT count(*) FROM fixed_context_snapshots")
            assert typed.request("editor", "POST", publish_route+"/publish", {})[0] == 500
            assert sql("SELECT count(*) FROM fixed_context_snapshots") == prior_snapshots
            retryable = must(typed, "editor", "GET", publish_route)
            assert retryable["status"] == "selection_ready"
            sql("DROP TRIGGER deny_explicit_publication ON audit_events; DROP FUNCTION deny_explicit_publication()")
            evidence["tests"]["publication_audit_rollback"] = retryable
        result = publication(typed, p, turn, status)
        evidence["tests"][case] = dict(invocation=ledger, wire=wire, result=result)
        return turn, result

    turn, partial = run("partial", chosen, "succeeded", "published", changed=True)
    assert partial["plan"]["coverage"]["status"] == "partial"
    assert partial["snapshot_id"] and len(partial["plan"]["selected"]) == 1
    other = project(api, "Unrelated Selector project")
    assert api.request("editor", "GET", other+"/invocations/"+str(turn["invocation_id"]))[0] == 404
    run("contract_alias", chosen, "invalid_output", "invalid_output", changed=False)
    run("foreign_marker", chosen, "invalid_output", "invalid_output", changed=False)
    run("unknown_field", chosen, "invalid_output", "invalid_output", changed=False)
    run("foreign_handle", chosen, "succeeded", "invalid_reference", changed=True)
    run("target_capacity", chosen, "succeeded", "budget_exceeded", limit=5, changed=True)
    run("strict_ok", strict, "succeeded", "published")
    run("strict_marker", strict, "invalid_output", "invalid_output")

    before = len(relay[1])
    options["case"] = "cancelled"
    relay[2]["mode"] = "pause_fixture"
    _, turn = begin(typed, p, chosen, target, q, search, "cancelled")
    assert relay[2]["entered"].wait(15)
    try:
        route = p+"/conversations/"+str(turn["id"])
        rev = must(api, "editor", "GET", route)["revision"]
        must(api, "editor", "POST", route+"/actions", dict(action="stop", expected_revision=rev,
                                                          request_key="stop-explicit"), 200)
    finally:
        relay[2]["release"].set()
    ledger = wait(api, p, turn)
    assert ledger["state"] == "unknown"
    assert "selector_wire_request" in ledger and "selector_wire_result" not in ledger and "raw_result" not in ledger
    assert len(relay[1]) == before+1
    evidence["tests"]["cancelled_late_reply"] = ledger

    app.kill()
    app.env.pop(SETTING)
    api, typed = clients()
    relay[2]["mode"] = "fixture"
    before = len(relay[1])
    _, turn = begin(typed, p, chosen, target, q, search, "explicit-disabled")
    ledger = wait(api, p, turn)
    assert ledger["state"] == "input_rejected" and ledger["capacity_status"] == "unsupported_result_contract"
    assert len(relay[1]) == before and "selector_wire_request" not in ledger
    evidence["tests"]["disabled_no_fallback"] = ledger
    old = evidence["tests"]["partial"]["invocation"]
    assert must(api, "editor", "GET", p+"/invocations/"+str(old["id"])) == old
    app.kill()
    app.env[SETTING] = PROTOCOL
    api, typed = clients()
    relay[2]["entered"].clear()
    relay[2]["release"].clear()
    relay[2]["mode"] = "pause_fixture"
    options["case"] = "revoked"
    _, turn = begin(typed, p, chosen, target, q, search, "explicit-revoked")
    assert relay[2]["entered"].wait(15)
    try:
        sql(f"DELETE FROM members WHERE project_id={int(p[1:])} AND actor='editor'")
        must(api, "owner", "PUT", p+"/members", dict(member="editor", role="editor"), 204)
    finally:
        relay[2]["release"].set()
    revoked = ""
    deadline = time.monotonic()+15
    while time.monotonic() < deadline:
        revoked = sql(f"SELECT state,selector_wire_request IS NOT NULL,selector_wire_result IS NULL,"
                      f"raw_result IS NULL FROM coreb_invocations WHERE id={int(turn['invocation_id'])}")
        if revoked == "revoked|t|t|t":
            break
        time.sleep(.05)
    assert revoked == "revoked|t|t|t", revoked
    assert api.request("editor", "GET", p+"/invocations/"+str(turn["invocation_id"]))[0] == 404
    evidence["tests"]["revoked_late_reply"] = dict(state="revoked", request_preserved=True, result_discarded=True)
    assert sql("SELECT count(*) FROM coreb_invocations WHERE selector_wire_request IS NOT NULL") == "8"
    return evidence


def main(args):
    options = {"case": "strict_ok"}
    with TemporaryDirectory(prefix="selector-provider-", dir="/tmp") as folder:
        temp = Path(folder)
        with (database(temp) as (dsn, sql, _), encoder() as embed,
              local_server(args.server.resolve(), args.model.resolve()) as native,
              recording_relay(native, lambda payload: reply(payload, options)) as relay):
            binary, env, tokens = environment(temp, dsn)
            env = {k: v for k, v in env.items() if "API_KEY" not in k.upper() and k != SETTING}
            capacity = write_contract(temp/"capacity.json", relay[0], args.server, args.model, reserve=700)
            env.update(AEGIS_MODEL_ENDPOINT=relay[0], AEGIS_MODEL_ID="aegis-synthetic",
                       AEGIS_MODEL_CAPACITY_FILE=str(capacity), AEGIS_EMBEDDING_URL=embed)
            app = Service(binary, env)
            try:
                evidence = exercise(app, tokens, sql, relay, options)
                evidence.update(external_calls=0, fixture_requests=len(relay[1]))
                assert all(call["mode"] in ("fixture", "pause_fixture") for call in relay[1])
                write(args.out, evidence)
                print(f"PASS: {len(evidence['tests'])} explicit route controls, {len(relay[1])} loopback fixture replies.")
            finally:
                app.kill()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for option in ("server", "model", "out"):
        parser.add_argument("--"+option, type=Path, required=True)
    main(parser.parse_args())
