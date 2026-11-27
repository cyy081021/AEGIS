"""Exercise the new selection lifecycle through real Go HTTP and PostgreSQL."""
import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_local_model import local_server
from core_a3_encoder_fixture import encoder
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import freeze, manifest, project, request
from core_c3_packets import read, write
from core_c3_retrieval import seed_index
from core_c3_run import wait
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment

ROOT=Path(__file__).resolve().parents[1]
FIX=ROOT/"integration/fixtures/core_c_final_holdout"
LIMIT=3500


def selection_manifest(api,p):
    config=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
    config.update(provider="local",model="aegis-synthetic",budget=64000,
                  goal="Select traceable fixed passages for the stated question.",
                  system="Produce a context selection plan and preserve the applicable document scope.")
    must(api,"owner","POST",p+"/agent-configs",dict(profile="context-selector",config=config),201)
    return must(api,"owner","POST",p+"/agent-manifests",dict(profile="context-selector",
                version=1,request_key="selector-manifest",contract_version=2,result_profile="context-selection"),201)


def control(payload, options):
    messages=payload["messages"]
    if payload["response_format"]["json_schema"]["name"]=="document_review":
        message=dict(status="complete",summary="Eight before and five after.",citations=[1,2])
        return json.dumps(dict(model="aegis-synthetic",choices=[
            dict(finish_reason="stop",message=dict(content=json.dumps(message)))])).encode()
    projection=json.loads(messages[-1]["content"])
    sources=[json.loads(msg["content"]) for msg in messages[1:-1]]
    assert payload["response_format"]["json_schema"]["name"]=="context_selection"
    handles={x["role"] for x in sources}
    assert handles=={x["span_handle"] for x in projection["presented_spans"]}
    choose=[x["role"] for x in sources if "rack" in x["content"].lower() and
            ("eight" in x["content"].lower() or "five" in x["content"].lower())]
    assert len(choose)==2,choose
    if options["invalid_reference"]:
        choose=["span-99"]
    if options["omit_mandatory"]:
        choose=choose[1:]
    if options["one_only"]:
        choose=choose[:1]
    plan=dict(contract="context-selection@1",decision="selection_ready",read_requests=[],
              selected=[dict(span_handle=h,priority=1,bundle="editions",covers=["rack capacity"],
                             role="supporting") for h in choose],
              coverage=dict(status="sufficient",covered=["both layout limits"],missing=[],conflicts=[]))
    if options["insufficient"]:
        plan["coverage"]=dict(status="insufficient",covered=[],missing=["cause of the change"],conflicts=[])
    return json.dumps(dict(model="aegis-synthetic",choices=[
        dict(finish_reason="stop",message=dict(content=json.dumps(plan)))])).encode()


def begin(typed,p,selector,target,q,search,key,limit=LIMIT,mandatory=None):
    req=dict(request_key=key,message=q["query"],manifest={"id":selector["id"],"version":selector["version"]},
             context_selection={"search_id":int(search["id"]),"target_manifest_id":target["id"],
                                "final_input_tokens":limit})
    if mandatory:
        req["context_selection"]["required_snapshot_id"]=mandatory["id"]
    return req,must(typed,"editor","POST",p+"/context-selections",req,201)


def publication(typed,p,turn,desired):
    route=p+"/context-selections/"+str(turn["id"])
    got=must(typed,"editor","POST",route+"/publish",{})
    assert got["status"]==desired,got
    assert must(typed,"editor","GET",route)==got
    return got


def exercise(args,app,origin,tokens,sql,relay,options):
    api=Client(origin,tokens); typed=Client(origin.replace("/v1/projects","/v2/projects"),tokens)
    p=project(api,"Selection control")
    selector=selection_manifest(api,p)
    target=manifest(api,p,"selector-target","document-review")
    q=next(q for q in read(FIX/"questions.json") if q["id"]=="en04")
    docs=[d for d in read(FIX/"documents.json") if d["family"]==q["family"]]
    table=seed_index(api,p,docs)
    search=request(typed,p,q,"g8")["response"]
    gold_ids={r["material_id"] for k,r in table.items() if k in ("en04-old-layout","en04-new-layout")}
    assert len(gold_ids)==2
    ranked={x["material_id"]:x for x in search["items"] if x.get("candidate_rank")}
    assert gold_ids<=ranked.keys()
    assert any(not ranked[i]["selected"] for i in gold_ids), search
    baseline=freeze(typed,p,[pin("material",i,f"direct-{n}", table[key]["body"].encode())
                             for n,(key,r) in enumerate(table.items(),1) if (i:=r["material_id"]) in ranked])
    required_key="en04-old-layout"
    mandatory=freeze(typed,p,[pin("material",table[required_key]["material_id"],"mandatory",
                                 table[required_key]["body"].encode())])
    relay[2]["mode"]="fixture"
    evidence={"static_search":search,"direct":baseline,"required":mandatory,"tests":{}}
    def run(key,desired,limit=LIMIT,required=None):
        offset=len(relay[1])
        req,turn=begin(typed,p,selector,target,q,search,key,limit,required)
        ledger=wait(api,p,turn)
        got=publication(typed,p,turn,desired)
        assert must(typed,"editor","POST",p+"/context-selections",req,201)=={
            **turn,"revision":must(api,"editor","GET",p+"/conversations/"+str(turn["id"]))["revision"]}
        wire=relay[1][offset:]
        assert len(wire)==1, wire
        assert json.loads(wire[0]["request_utf8"])["messages"]==ledger["effective_messages"]
        assert wire[0]["request_sha256"]==ledger["wire_request_sha256"]
        ev=dict(request=req,invocation=ledger,wire=wire[0],selection=got)
        evidence["tests"][key]=ev
        if desired=="published":
            snap=must(typed,"editor","GET",p+"/fixed-context-snapshots/"+str(got["snapshot_id"]))
            exact={s["role"]:s for s in snap["fixed_sources"]}
            assert set(exact)=={s["span_handle"] for s in got["plan"]["selected"]}
            assert {int(s["id"]) for s in exact.values()}==gold_ids
            msgs={src["role"]:src for msg in ledger["effective_messages"][1:-1]
                  if (src:=json.loads(msg["content"]))}
            for handle,src in exact.items():
                assert all(msgs[handle][field]==src[field] for field in
                           ("content","id","version","range","original_sha256","excerpt_sha256"))
            assert snap["digest"]==got["snapshot_sha256"]
            ev["snapshot"]=snap
        else:
            assert not got.get("snapshot_id")
        write(args.out,evidence)
        print(key,desired,flush=True)
        return turn
    turn=run("pair","published",required=mandatory)
    published=evidence["tests"]["pair"]["selection"]
    final_turn=must(api,"editor","POST",p+"/conversations",{
        "request_key":"consume-selection","manifest":{"id":target["id"],"version":target["version"]},
        "context_snapshot_id":published["snapshot_id"],"message":q["query"]},201)
    final=wait(api,p,final_turn)
    assert final["state"]=="succeeded"
    assert final["capacity"]["messages_sha256"]==published["final_capacity"]["messages_sha256"]
    assert final["capacity"]["token_ids_sha256"]==published["final_capacity"]["token_ids_sha256"]
    evidence["tests"]["final_consumption"]=final
    other=project(api,"Other project")
    other_selector=selection_manifest(api,other)
    other_target=manifest(api,other,"selector-target","document-review")
    cross=typed.request("editor","POST",other+"/context-selections",{
        "request_key":"cross-project","manifest":{"id":other_selector["id"],"version":other_selector["version"]},
        "message":q["query"],"context_selection":{"search_id":int(search["id"]),
        "target_manifest_id":other_target["id"],"final_input_tokens":LIMIT}})
    assert cross[0]==404,cross
    evidence["tests"]["cross_project"]={"http":cross[0],"body":cross[1]}
    options["invalid_reference"]=True
    run("foreign-handle","invalid_reference")
    options["invalid_reference"]=False
    options["omit_mandatory"]=True
    run("omit-mandatory","mandatory_source_omitted",required=mandatory)
    options["omit_mandatory"]=False
    options["insufficient"]=True
    run("insufficient-with-body","published")
    options["insufficient"]=False
    run("final-budget","budget_exceeded",limit=5)
    run("mandatory-final-budget","budget_exceeded",limit=5,required=mandatory)
    protected=table[required_key]["material_id"]
    wrong=pin("material",protected,"wrong-material-version",table[required_key]["body"].encode(),version=2)
    status,reply=typed.request("editor","POST",p+"/fixed-context-snapshots",
                              dict(contract_version=2,sources=[wrong]))
    assert status==400,(status,reply)
    evidence["tests"]["wrong_material_version"]={"http":status,"body":reply}
    _, damaged=begin(typed,p,selector,target,q,search,"damage-before-publish")
    wait(api,p,damaged)
    sql(f"""ALTER TABLE materials DISABLE TRIGGER retain_material;
         UPDATE materials SET body=body || ' damaged bytes' WHERE project_id={int(p[1:])} AND id={protected};
         ALTER TABLE materials ENABLE TRIGGER retain_material;""")
    evidence["tests"]["damaged_source"]=publication(typed,p,damaged,"source_unavailable")
    sql(f"""ALTER TABLE materials DISABLE TRIGGER retain_material;
         UPDATE materials SET body=left(body,length(body)-length(' damaged bytes')) WHERE project_id={int(p[1:])} AND id={protected};
         ALTER TABLE materials ENABLE TRIGGER retain_material;""")
    relay[2]["mode"]="invalid"
    run("bad-output","invalid_output")
    relay[2]["mode"]="refusal"
    run("refusal","refused")
    relay[2]["mode"]="fixture"
    options["one_only"]=True
    _, audited=begin(typed,p,selector,target,q,search,"audit")
    wait(api,p,audited)
    sql("""CREATE FUNCTION deny_selector_audit() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN IF NEW.action='context.selection.published' THEN RAISE EXCEPTION 'fixture audit refusal'; END IF;
      RETURN NEW; END $$;
      CREATE TRIGGER deny_selector_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION deny_selector_audit()""")
    before=sql("SELECT count(*) FROM fixed_context_snapshots")
    route=p+"/context-selections/"+str(audited["id"])
    assert typed.request("editor","POST",route+"/publish",{})[0]==500
    assert sql("SELECT count(*) FROM fixed_context_snapshots")==before
    assert must(typed,"editor","GET",route)["status"]=="selection_ready"
    sql("DROP TRIGGER deny_selector_audit ON audit_events; DROP FUNCTION deny_selector_audit()")
    evidence["tests"]["audit_recovery"]=publication(typed,p,audited,"published")
    options["one_only"]=False
    relay[2]["mode"]="pause_fixture"
    _, restarted=begin(typed,p,selector,target,q,search,"restart-running")
    assert relay[2]["entered"].wait(15)
    prior=len(relay[1])
    app.kill()
    relay[2]["release"].set()
    api.base=app.start()
    typed.base=api.base.replace("/v1/projects","/v2/projects")
    evidence["tests"]["after_restart"]=publication(typed,p,restarted,"unknown")
    assert len(relay[1])==prior
    relay[2]["entered"].clear()
    relay[2]["release"].clear()
    _,during=begin(typed,p,selector,target,q,search,"cancel-running")
    assert relay[2]["entered"].wait(15)
    route=p+"/conversations/"+str(during["id"])
    status=must(api,"editor","GET",route)
    must(api,"editor","POST",route+"/actions",{"action":"stop","expected_revision":status["revision"],"request_key":"stop-running"},200)
    relay[2]["release"].set()
    evidence["tests"]["cancel_running"]=publication(typed,p,during,"unknown")
    relay[2]["mode"]="fixture"
    _, cancelled=begin(typed,p,selector,target,q,search,"cancel")
    wait(api,p,cancelled)
    route=p+"/conversations/"+str(cancelled["id"])
    conv=must(api,"editor","GET",route)
    must(api,"editor","POST",route+"/actions",{"action":"stop","expected_revision":conv["revision"],"request_key":"stop-selector"},200)
    evidence["tests"]["cancelled"]=publication(typed,p,cancelled,"cancelled")
    _,revoke=begin(typed,p,selector,target,q,search,"revoke")
    wait(api,p,revoke)
    sql(f"DELETE FROM members WHERE project_id={int(p[1:])} AND actor='editor'")
    must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
    status,body=typed.request("editor","POST",p+"/context-selections/"+str(revoke["id"])+"/publish",{})
    assert status==403,(status,body)
    evidence["tests"]["revoke"]=dict(status=status,response=body)
    if args.native:
        p=project(api,"Selection native model")
        selector=selection_manifest(api,p)
        target=manifest(api,p,"selector-target","document-review")
        seed_index(api,p,docs)
        search=request(typed,p,q,"g8")["response"]
        relay[2]["mode"]="native"
        before=len(relay[1])
        req,call=begin(typed,p,selector,target,q,search,"native")
        ledger=wait(api,p,call)
        result=must(typed,"editor","POST",p+"/context-selections/"+str(call["id"])+"/publish",{})
        evidence["native"]=dict(input=req,search=search,wire=relay[1][before:],ledger=ledger,result=result)
        if result.get("snapshot_id"):
            evidence["native"]["snapshot"]=must(typed,"editor","GET",p+"/fixed-context-snapshots/"+str(result["snapshot_id"]))
        print("native",result["status"],flush=True)
    write(args.out,evidence)


def main(args):
    options=dict(invalid_reference=False,omit_mandatory=False,insufficient=False,one_only=False)
    with TemporaryDirectory(dir="/tmp",prefix="selection-") as d:
        tmp=Path(d)
        with (database(tmp) as (dsn,sql,_),encoder() as embed,
              local_server(args.server.resolve(),args.model.resolve()) as native,
              recording_relay(native,lambda data:control(data,options)) as relay):
            binary,env,tokens=environment(tmp,dsn)
            for key in tuple(env):
                if "API_KEY" in key.upper():
                    env.pop(key)
            capacity=write_contract(tmp/"capacity.json",relay[0],args.server,args.model,reserve=700)
            env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",
                       AEGIS_MODEL_CAPACITY_FILE=str(capacity),AEGIS_EMBEDDING_URL=embed)
            app=Service(binary,env)
            try:
                exercise(args,app,app.start(),tokens,sql,relay,options)
            finally:
                app.kill()


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for name in ("server","model","out"):
        parser.add_argument("--"+name,type=Path,required=True)
    parser.add_argument("--native",action="store_true")
    main(parser.parse_args())
