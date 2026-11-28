
"""Exercise the authoritative LIM-22 projection against Go, PostgreSQL and Blob."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil
from tempfile import TemporaryDirectory
import urllib.error
import urllib.request

from acceptance import database
from agent_local_model import local_server
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment
from track_c01 import watch
from track_c02 import approve, analysis_payload, begin, deploy, fixture_reply, grant, hold_dispatch, steps, submit, PROMPT, TERMINAL, SUITE


def get(api, actor, uri, expected=200):
    headers = {"Authorization": "Bearer "+api.tokens[actor]} if actor else {}
    request = urllib.request.Request(api.base+uri, headers=headers)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(request, timeout=20)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        body = json.load(response)
        assert response.status == expected, (actor, uri, response.status, body)
        assert response.headers["Cache-Control"] == "no-store"
        return body


def recovery(api, route, stage, actor="editor"):
    view = get(api, actor, route+"/fixed-inputs")
    assert view["contract_version"] == 4 and view["run_id"] == route.split("/")[-1]
    assert view["analysis"]["stage"] == stage, view
    assert view["original_integrity"] == "not_rechecked"
    assert "invocation_id" not in json.dumps(view) and '"content":' not in json.dumps(view)
    return view


def frozen(view, snap):
    assert view["context_snapshot_id"] == str(snap["id"]) and view["snapshot_digest"] == snap["digest"]
    expected = {"reference": SUITE["data"]["reference"], "observed": SUITE["data"]["mismatch"]}
    for index, role in enumerate(expected, 1):
        slot = view["input_slots"][role]
        assert slot["role"] == role and slot["type_ref"] == "context.source_binding@2"
        assert len(slot["members"]) == 1
        member = slot["members"][0]
        content = expected[role].encode()
        sha = hashlib.sha256(content).hexdigest()
        assert member["ordinal"] == index and member["version"] == 1 and member["range"] == {"start": 0, "end": len(content)}
        assert member["original_sha256"] == member["excerpt_sha256"] == sha
        assert member["kind"] == ("material" if index == 1 else "artifact")
    return view["input_slots"]


def counts(sql):
    return sql("""SELECT concat_ws(':',
        (SELECT count(*) FROM workflow_runs),(SELECT sum(revision) FROM workflow_runs),
        (SELECT count(*) FROM workflow_gate_decisions),(SELECT count(*) FROM workflow_step_attempts),
        (SELECT count(*) FROM workflow_checkpoints),(SELECT count(*) FROM coreb_invocations),
        (SELECT count(*) FROM coreb_conversations),(SELECT count(*) FROM executions),
        (SELECT count(*) FROM audit_events))""")


def public_views(api, p, route):
    private_keys = {"snapshot_id","context_snapshot_id","input_slots","input_bindings","invocation_id",
                    "conversation_id","outputs","content","result_ref","effective_messages"}
    def scan(value):
        if isinstance(value, dict):
            assert not private_keys.intersection(value), value
            for part in value.values():
                scan(part)
        elif isinstance(value, list):
            for part in value:
                scan(part)
    scan(get(api,"viewer",route))
    scan(get(api,"viewer",route+"/steps"))
    scan(get(api,"viewer",p+"/workflow-runs"))
    get(api,"viewer",route+"/steps/analyze/invocation",403)
    events = get(api,"viewer",p+"/events?limit=100")["items"]
    audit = get(api,"viewer",p+"/audit")
    for stream in (events,audit):
        hidden=[row for row in stream if row["action"]=="context.freeze" or row["action"].startswith(("coreb.invocation.","coreb.conversation."))]
        assert hidden and all(row["object_id"]==0 for row in hidden),hidden
        assert any(row["action"]=="run.start" and row["object_id"]==int(route.split("/")[-1]) for row in stream)
        assert all(stream[i]["id"]<stream[i+1]["id"] for i in range(len(stream)-1))
    return {"event_rows":len(events),"audit_rows":len(audit),"private_object_projection":0}


def exercise(app, api, sql, env, tokens, calls, gate, evidence):
    p,d,man,snaps=deploy(api)
    snap=snaps["mismatch"]
    route=begin(api,p,d,snap,"restore-complete")
    watch(api,route,{"waiting_review"})
    before=counts(sql)
    view=recovery(api,route,"awaiting_confirmation")
    slots=frozen(view,snap)
    assert recovery(api,route,"awaiting_confirmation")==view
    assert counts(sql)==before and not calls
    evidence["awaiting_confirmation"]=view

    # A viewer can still use public project data and ordinary artifact routes.
    artifact=slots["observed"]["members"][0]
    get(api,"viewer",p+f"/artifacts/{artifact['id']}/versions/{artifact['version']}/range?offset=0&limit=64")
    get(api,"viewer",route+"/fixed-inputs",404)
    get(api,"owner",route+"/fixed-inputs",404)
    get(api,"outside",route+"/fixed-inputs",403)
    get(api,None,route+"/fixed-inputs",401)
    get(api,"editor",route+"/fixed-inputs?overwrite=1",400)
    get(api,"viewer",route+"/steps")

    app.kill()
    api=Client(app.start(),tokens)
    assert recovery(api,route,"awaiting_confirmation")==view
    assert counts(sql)==before and not calls
    approve(api,route,"ready-confirmed")
    ready=recovery(api,route,"awaiting_activation")
    assert ready["input_slots"]==slots and ready["analysis"]["step_state"]=="ready"
    evidence["awaiting_activation"]=ready
    payload=analysis_payload(api,route,man,snap,"restore-activation",PROMPT)
    payload.pop("context_snapshot_id")
    stale=dict(payload,expected_step_revision=payload["expected_step_revision"]-1)
    submit(api,route,stale,409)
    switch=submit(api,route,dict(payload,context_snapshot_id=snaps["match"]["id"]),409)
    assert switch["reason"]=="workflow_snapshot_mismatch" and not calls

    grant(api,p,"model.invoke@1",False)
    assert recovery(api,route,"awaiting_activation")==ready
    submit(api,route,payload,403)
    grant(api,p,"model.invoke@1",True)
    assert not calls
    evidence["binding_read_without_grant"]=True

    # Remove the registered original temporarily. A metadata read still
    # succeeds, while actual admission must fail closed without sending.
    sha=slots["observed"]["members"][0]["original_sha256"]
    blob=Path(env["AEGIS_BLOB_DIR"])/sha[:2]/(sha+".blob")
    moved=blob.with_suffix(".hidden")
    blob.rename(moved)
    try:
        before=counts(sql)
        assert recovery(api,route,"awaiting_activation")==ready
        submit(api,route,payload,500)
        assert counts(sql)==before and not calls
    finally:
        moved.rename(blob)
    evidence["original_missing"]={"metadata":"unchanged","activation_http":500,"sends":0}
    original=blob.read_bytes()
    blob.write_bytes(bytes([original[0]^1])+original[1:])
    try:
        before=counts(sql)
        assert recovery(api,route,"awaiting_activation")==ready
        submit(api,route,payload,500)
        assert counts(sql)==before and not calls
    finally:
        blob.write_bytes(original)
    evidence["original_corrupt"]={"metadata":"unchanged","activation_http":500,"sends":0}

    # Pause the delivery after committed acceptance; a reload cannot dispatch.
    ident=int(sql("SELECT CASE WHEN is_called THEN last_value+1 ELSE last_value END FROM coreb_invocations_id_seq"))
    gate["mode"]="pause_fixture"
    with hold_dispatch(env["AEGIS_DSN"],ident):
        gen=submit(api,route,payload)
        assert gen["invocation_id"]==ident
        before=counts(sql)
        accepted=recovery(api,route,"invocation_pending")
        assert accepted["analysis"]["invocation_state"]=="accepted"
        assert recovery(api,route,"invocation_pending")==accepted and counts(sql)==before and not calls
        assert submit(api,route,dict(payload,context_snapshot_id=snap["id"]))["invocation_id"]==ident
        app.kill()
    evidence["accepted"]=accepted
    api=Client(app.start(),tokens)
    assert gate["entered"].wait(15)
    before=counts(sql)
    running=recovery(api,route,"invocation_pending")
    assert running["analysis"]["invocation_state"]=="running"
    assert recovery(api,route,"invocation_pending")==running and counts(sql)==before and len(calls)==1
    evidence["running"]=running
    gate["release"].set()
    ledger=completion(api,p,gen,TERMINAL)
    assert ledger["state"]=="succeeded"
    watch(api,route,{"succeeded"})
    result=recovery(api,route,"result_committed")
    assert result["analysis"]["result_committed"] and result["analysis"]["invocation_state"]=="succeeded"
    assert get(api,"editor",route+"/steps/analyze/invocation")["archive_checkpoint_outputs"]["archive"]["result_ref"]["invocation_id"]==str(ident)
    evidence["result_committed"]=result
    evidence["public_projection"]=public_views(api,p,route)

    for tag, mode, terminal, stage in (("unknown","fixture","unknown","invocation_unknown"),
                                      ("bad","invalid","invalid_output","unavailable")):
        other=begin(api,p,d,snap,tag+"-recovery")
        approve(api,other,tag+"-approval")
        gate["mode"]=mode
        new=analysis_payload(api,other,man,snap,tag+"-activation",tag+" "+PROMPT)
        new.pop("context_snapshot_id")
        receipt=submit(api,other,new)
        assert completion(api,p,receipt,TERMINAL)["state"]==terminal
        watch(api,other,{"blocked","failed"})
        before=counts(sql)
        first=recovery(api,other,stage)
        assert first["analysis"]["invocation_state"]==terminal and not first["analysis"]["result_committed"]
        assert recovery(api,other,stage)==first and counts(sql)==before and steps(api,other)["record"]["checkpoint"] is None
        evidence[tag]=first
    assert len(calls)==3
    evidence["public_after_unknown_and_failure"]=public_views(api,p,route)

    binding=begin(api,p,d,snap,"invalid-binding")
    watch(api,binding,{"waiting_review"})
    bid=int(binding.split("/")[-1])
    sql("ALTER TABLE workflow_typed_inputs DISABLE TRIGGER retain_workflow_typed_input; "
        f"UPDATE workflow_typed_inputs SET bindings=bindings-'reference' WHERE run_id={bid}; "
        "ALTER TABLE workflow_typed_inputs ENABLE TRIGGER retain_workflow_typed_input")
    invalid=get(api,"editor",binding+"/fixed-inputs",409)
    assert invalid["reason"]=="workflow_binding_invalid" and "input_slots" not in invalid
    evidence["fixed_binding_invalid"]=invalid

    grant(api,p,"model.invoke@1",False)
    revoked=recovery(api,route,"unavailable")
    assert revoked["analysis"]["reason"]=="invocation_access_revoked" and "invocation_state" not in revoked["analysis"]
    assert revoked["input_slots"]==slots
    get(api,"editor",route+"/steps/analyze/invocation",404)
    grant(api,p,"model.invoke@1",True)
    assert recovery(api,route,"unavailable")==revoked
    evidence["grant_withdrawn_and_reissued"]=revoked

    member_run=begin(api,p,d,snap,"member-epoch")
    watch(api,member_run,{"waiting_review"})
    must(api,"owner","PUT",p+"/members",dict(member="editor",role="viewer"),204)
    get(api,"editor",route+"/fixed-inputs",404)
    get(api,"editor",route)
    must(api,"owner","PUT",p+"/members",dict(member="editor",role="editor"),204)
    get(api,"editor",member_run+"/fixed-inputs",404)
    pid=int(p[1:])
    sql(f"DELETE FROM members WHERE project_id={pid} AND actor='editor'")
    get(api,"editor",member_run+"/fixed-inputs",403)
    get(api,"editor",member_run,403)
    must(api,"owner","PUT",p+"/members",dict(member="editor",role="editor"),204)
    get(api,"editor",member_run+"/fixed-inputs",404)
    typed=Client(api.base.replace("/v1/projects","/v2/projects"),tokens)
    new_sources=[pin(slots[role]["members"][0]["kind"],slots[role]["members"][0]["id"],role,SUITE["data"][fixture].encode())
                 for role,fixture in (("reference","reference"),("observed","mismatch"))]
    new_snap=must(typed,"editor","POST",p+"/fixed-context-snapshots",dict(contract_version=2,sources=new_sources),201)
    fresh_route=begin(api,p,d,new_snap,"new-epoch")
    watch(api,fresh_route,{"waiting_review"})
    assert recovery(api,fresh_route,"awaiting_confirmation")["context_snapshot_id"]==str(new_snap["id"])
    evidence["member_epoch"]={"role_change":404,"public_still_readable":200,"new_grant_old_binding":404,
                              "member_removed":403,"readded_old_binding":404,"cross_project":403}

    assert sql("SELECT version FROM aegis_version")=="12"
    evidence["additional_reads_sent"]=0


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    for key in ("server","model","out"):
        parser.add_argument("--"+key,type=Path,required=True)
    args=parser.parse_args()
    evidence={"external_generations":0}
    try:
        with TemporaryDirectory(prefix="track-c021-fixed-",dir="/tmp") as folder:
            tmp=Path(folder)
            model=tmp/args.model.name
            shutil.copyfile(args.model.resolve(),model)
            with database(tmp) as (dsn,sql,_), local_server(args.server.resolve(),model) as native, recording_relay(native,fixture_reply) as (relay,calls,gate,timing):
                binary,env,tokens=environment(tmp,dsn)
                for key in ("AEGIS_CLOUD_PROVIDER_FILE","OPENAI_API_KEY","DEEPSEEK_API_KEY"):
                    env.pop(key,None)
                blobs=tmp/"blobs"
                blobs.mkdir(mode=0o700)
                capacity=write_contract(tmp/"capacity.json",relay,args.server.resolve(),model)
                env.update(AEGIS_BLOB_DIR=str(blobs),AEGIS_MODEL_ENDPOINT=relay,AEGIS_MODEL_ID=ALIAS,
                           AEGIS_MODEL_CAPACITY_FILE=str(capacity),AEGIS_WORKERS="2")
                app=Service(binary,env)
                try:
                    api=Client(app.start(),tokens)
                    exercise(app,api,sql,env,tokens,calls,gate,evidence)
                    evidence["completed"]=True
                finally:
                    gate["release"].set()
                    app.kill()
                    evidence["actual_requests"]=calls
                    evidence["transport_timings"]=timing
    finally:
        args.out.write_text(json.dumps(evidence,indent=2)+"\n",encoding="utf-8")
    print("PASS LIM-22 fixed inputs, six stages, public privacy, authorization, restart and no reads dispatched")


if __name__=="__main__":
    main()
