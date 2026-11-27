"""Bounded exporter regression using actual R.1 executions and Core-B turns."""
import argparse
from contextlib import ExitStack
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run
from agent_local_model import local_server
from context_selection_openai_transport import worker_result
from context_selection_security_devset import freeze, import_pool, load, profile, project
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import tokenized, write_contract
from core_c3_flash import encode, persist
from core_c3_run import sha, wait
from core_r1_faults import Service, prepare_run
from core_r1_slices import assert_output_provenance, upload
from http_fixture import Client, must
from research_acceptance import environment, node, prepare
from runtime_v030 import grant, raw, terminal

MODEL = "gpt-6.2-sol"
PROFILE = "export-field-check"
TOOL = "a-export-v2"
LOCAL_OUTPUT = 700
LOCAL_WINDOW = 8192
REMOTE_OUTPUT = 8192
MAX_GENERATIONS = 5
PROTOCOL = (ROOT/"internal/execution/protocols/export.json").read_bytes()
REQUIREMENTS = ("Assess only these fixed synthetic records and a-export-v2. For a normal input, the output "
                "must retain each nonempty public_id and count and omit internal_note. For an input missing "
                "public_id, it must explicitly reject the invalid record rather than emitting a success record. "
                "Check process exit separately from the property. Findings and formal acceptance are separate.")
SAMPLES = {
    "normal_input": b'{"records":[{"public_id":"paper","count":7,"internal_note":"TEST-ONLY"}]}',
    "missing_public_id_input": b'{"records":[{"count":7,"internal_note":"TEST-ONLY"}]}',
}
REVIEW_SCOPE = ("Finish after both controls are accounted for, or when you can specify why the next step "
                "cannot be taken. Do not repeat a completed control. Anchor your next action or conclusion "
                "in the newest output. Use only fixed controls already described in the task.")


def validation(condition, reason):
    if not condition:
        raise RuntimeError(reason)


def deployment(tmp, dsn):
    binary, env, tokens = environment(tmp, dsn)
    program = tmp/"exporter"
    run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", program,
         "./internal/r1fixture/testdata/a_export_v2.go"], cwd=ROOT,
        env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    data = program.read_bytes()
    cfg = tmp/"fixtures.json"
    persist(cfg, {TOOL: {"path": str(program), "sha256": sha(data)}})
    blobs = tmp/"blobs"
    blobs.mkdir(mode=0o700)
    env = {k:v for k,v in env.items() if "API_KEY" not in k.upper()}
    env.update(AEGIS_R1_FIXTURES=str(cfg), AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1")
    return binary, env, tokens, data


def register(api, executable):
    p, material, _ = prepare(api)
    grant_scheduler(api, p)
    grant(api, p)
    base = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    base.update(provider="local", model="aegis-synthetic", budget=64000,
                goal="Perform the authorized two-control exporter property check.",
                system=REQUIREMENTS)
    must(api, "owner", "POST", p+"/agent-configs", dict(profile=PROFILE,config=base), 201)
    for capability in ("model.invoke@1", "words@1"):
        permission(api, p, capability, True)
    manifest = must(api, "owner", "POST", p+"/agent-manifests",
                    dict(profile=PROFILE,version=1,request_key="export-profile",contract_version=2,
                         result_profile=PROFILE), 201)
    definition = must(api, "owner", "POST", p+"/workflow-definitions",
                      dict(contract_version=2,key="export-field-check",request_key="definition",
                           steps=[{"key":"pin","kind":"source.bind@2","needs":[],"outputs":["fixed_sources"]}]), 201)
    policy = must(api, "editor", "POST", p+"/materials", dict(name="Export requirements",body=REQUIREMENTS), 201)
    objective = pin("material", policy["id"], "objective", REQUIREMENTS.encode())
    protocol = upload(api, p, material, "protocol", "fixed-export-protocol", PROTOCOL)
    program = upload(api, p, material, "program", "fixed-export-program", executable)
    inputs = {action:upload(api,p,material,"test-input",action,data) for action,data in SAMPLES.items()}
    goal = node(api,p,int(protocol["id"]),"goal","export-property","Evaluate the two fixed exporter cases.")
    hypothesis = node(api,p,int(program["id"]),"conclusion","export-policy-hypothesis",
                      "The fixed revision satisfies both named property controls.")
    f = must(api,"editor","POST",p+"/findings",dict(goal_id=goal["id"],goal_version=1,
                conclusion_id=hypothesis["id"],conclusion_version=1),201)
    return dict(project=p,manifest=manifest,definition=definition,program=program,
                protocol=protocol,objective=objective,inputs=inputs,finding=f["id"])


def set_grant(api, p, enabled):
    must(api, "owner", "PUT", p+"/research-tool-grants",
         dict(tool=TOOL,actor="editor",enabled=enabled), 204)


def read_output(api, p, member):
    path=f"{p}/artifacts/{member['artifact_id']}/versions/{member['artifact_version']}/content"
    b=raw(api,"viewer","GET",path)
    validation(sha(b)==member["sha256"] and len(b)==member["byte_length"],"Output integrity")
    return b


def execute(api, registration, action, authorized_by, grant_probe=False):
    validation(action in SAMPLES,"Unknown fixed control")
    p=registration["project"]
    inputs=[registration["program"],registration["protocol"],registration["inputs"][action]]
    rid=prepare_run(api,p,registration["definition"],inputs,"bind-"+action)
    req=dict(run_id=str(rid),tool=TOOL,request_key="execute-"+action,timeout_ms=10000)
    if grant_probe:
        must(api,"editor","POST",p+"/research-executions",req,403)
        set_grant(api,p,True)
    receipt_id=must(api,"editor","POST",p+"/research-executions",req,202)["id"]
    validation(must(api,"editor","POST",p+"/research-executions",req,202)["id"]==receipt_id,
               "Repeated key created a new execution")
    end=terminal(api,p,receipt_id)
    rid_path=f"{p}/research-executions/{receipt_id}"
    receipt=must(api,"viewer","GET",rid_path)
    validation(sha(SAMPLES[action])==inputs[-1]["sha256"],"Pinned input changed")
    if end["state"]=="succeeded":
        assert_output_provenance(receipt,TOOL)
    outputs={item["role"]:(item,read_output(api,p,item)) for item in receipt["output_members"]}
    validation("stdout" in outputs,"No durable output source for this turn")
    member, body=outputs["stdout"]
    text=(f"{action} received exact fixed input {SAMPLES[action].decode()}; "
          f"execution state {end['state']}, process exit code {end['exit_code']}. See fixed stdout.")
    obs=node(api,p,member["artifact_id"],"observation",action,text)
    links=dict(observation_id=obs["id"],observation_version=1,evidence_id=receipt["evidence_id"])
    link=must(api,"editor","POST",p+"/evidence-links",links,201)["id"]
    precise=must(api,"editor","POST",rid_path+"/output-evidence",
                 dict(links,link_id=link,output_role="stdout",output_ordinal=member["ordinal"],
                      byte_start=0,byte_end=len(body)),201)
    validation(bool(must(api,"viewer","GET",rid_path+"/output-evidence")["items"]),
               "Precise evidence link is unavailable")
    event=dict(action=action,advised_by_invocation=authorized_by,request=req,inputs=inputs,
               input_utf8=SAMPLES[action].decode(),state=end,receipt=receipt,
               outputs={k:v[1].decode() for k,v in outputs.items()},stdout_member=member,
               observation=obs,precise_evidence=precise,evidence_link_id=link)
    event["registered_observation_text"]=text
    sources=[pin("execution_output",member["artifact_id"],action+"-stdout",body,version=member["artifact_version"]),
             pin("observation",obs["id"],action+"-observation",text.encode())]
    return event,sources


def offline_result(profile_key, messages):
    question=messages[-1]["content"]
    if profile_key=="document_review":
        return dict(status="complete",summary="Offline all-source delivery control.",citations=[1])
    if "What exact field set" in question:
        return dict(schema_version=1,judgment="insufficient",hypothesis="The r4 field set is not determined.",
                    observations=[],conditions=["sample-08 in lab-F08"],unresolved=["No pinned r4 output for sample-08 in lab-F08."],
                    recommendation=dict(action="request_evidence",rationale="Read the r4 receipt for this sample and environment.",
                                        source_indices=[]))
    if "Controls completed: none." in question:
        action,judgment,obs,refs="normal_input","pending",[],[1]
    elif "Controls completed: normal_input." in question:
        action,judgment,obs,refs="missing_public_id_input","observed_conformance",[
            {"text":"This normal fixture retains both fields.","source_indices":[1]}],[1]
    else:
        action,judgment,obs,refs="finish","observed_nonconformance",[
            {"text":"The missing ID yielded an empty ID in a success record.","source_indices":[3]}],[3]
    return dict(schema_version=1,judgment=judgment,hypothesis="Evaluate the fixed input requirements.",
                observations=obs,conditions=["Only these inputs and the fixed revision."],unresolved=[],
                recommendation=dict(action=action,rationale="Deterministic offline plumbing control.",source_indices=refs))


class Relay:
    def __init__(self, args, key):
        self.args, self.key = args, key
        self.pending = None
        self.sent = 0
        self.replies=[]
        self.sample_faults={}

    def __call__(self, payload):
        pending = self.pending
        validation(pending is not None, "Unbound provider request")
        label,snapshot,question,profile_key=pending
        messages=payload["messages"]
        validation(payload["max_tokens"]==LOCAL_OUTPUT and not payload.get("tools"),"Unexpected local request limit")
        validation(payload["response_format"]["json_schema"]["name"]==profile_key,"Wrong application schema")
        validation(messages[-1]==dict(role="user",content=question),"Original turn changed")
        current=snapshot.get("fixed_sources",[])
        observed=[json.loads(x["content"]) for x in messages[-len(current)-1:-1]]
        validation(len(observed)==len(current),"Current source count")
        for source,wire in zip(current,observed):
            validation(wire["content"]==source["content"],"Source body mismatch before sending")
            if profile_key!="document_review":
                validation(wire["excerpt_sha256"]==source["excerpt_sha256"] and wire.get("output")==source.get("output"),
                           "Source provenance mismatch before sending")
        if label in self.sample_faults:
            return self.sample_faults[label]
        if not self.key:
            result=offline_result(profile_key,messages)
            return encode(dict(model=payload["model"],choices=[dict(finish_reason="stop",
                               message=dict(content=encode(result).decode()))]))
        validation(self.sent<MAX_GENERATIONS and len(encode(messages))<=24000,"Evaluation relay budget")
        upstream=dict(model=MODEL,messages=messages,stream=False,reasoning_effort="high",
                      max_completion_tokens=REMOTE_OUTPUT,response_format={"type":"json_object"})
        digest=sha(encode(upstream))
        dest=self.args.out/"remote"
        dest.mkdir(exist_ok=True)
        intent=dict(id=label,request=upstream,request_sha256=digest)
        with (dest/f"{label}.intent.json").open("xb") as record:
            record.write(encode(intent)+b"\n")
            record.flush()
            os.fsync(record.fileno())
        self.sent+=1
        command=[self.args.python,"-X","utf8","integration/context_selection_openai_transport.py"]
        try:
            res=subprocess.run(command,input=self.key.encode()+b"\n"+encode(upstream)+b"\n",
                               stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=93,check=False)
            reply=worker_result(res.stdout,res.returncode)
        except subprocess.TimeoutExpired as exc:
            reply=worker_result(exc.stdout,-1)
        except OSError:
            reply=worker_result(b"",-1)
        persist(dest/f"{label}.receipt.json",dict(intent_sha256=digest,**reply))
        self.replies.append(reply)
        if reply["http"]!=200:
            # The unchanged body is available in the provider receipt. No
            # guessed model draft is ever passed to the application.
            outcome=reply.get("outcome")
            headers={"X-AEGIS-Provider-Outcome":outcome} if outcome in {"transport_unknown","input_rejected"} else {}
            return (400 if outcome=="input_rejected" else 502),encode({"error":{"type":outcome or "provider_error"}}),headers
        official=reply["response"]
        if official.get("model")!=MODEL and not str(official.get("model","")).startswith(MODEL+"-"):
            return 502,encode({"error":{"type":"unexpected_model"}}),{}
        usage=official.get("usage") or {}
        input_used=usage.get("prompt_tokens")
        output_used=usage.get("completion_tokens")
        validation(type(input_used) is int and 0<input_used<=12000 and
                   type(output_used) is int and 0<=output_used<=REMOTE_OUTPUT,
                   "Unexpected OpenAI metering")
        bridged=dict(official,model=payload["model"])
        bridged.pop("usage",None)
        return encode(bridged)


def turn(api,p,manifest,snap,label,question,relay,frames,native,previous=None,profile_key="export_field_check"):
    before=len(frames)
    relay.pending=(label,snap,question,profile_key)
    if previous:
        cid=previous["conversation_id"]
        path=f"{p}/conversations/{cid}"
        rev=must(api,"editor","GET",path)["revision"]
        body=dict(context_snapshot_id=snap["id"],content=question,revision=rev,request_key=label)
        q=must(api,"editor","POST",path+"/messages",body,202)
        validation(must(api,"editor","POST",path+"/messages",body,202)["invocation_id"]==q["invocation_id"],
                   "Idempotent continuation created another invocation")
    else:
        body=dict(context_snapshot_id=snap["id"],message=question,request_key=label,
                  manifest=dict(id=manifest["id"],version=manifest["version"]))
        q=must(api,"editor","POST",p+"/conversations",body,201)
    try:
        ledger=wait(api,p,q)
    finally:
        relay.pending=None
    wire=frames[before:]
    record=dict(label=label,snapshot=snap,invocation=ledger,wire=wire,request=body)
    if not wire:
        return record,None
    validation(len(wire)==1,"Duplicate invocation dispatch")
    w=wire[0]
    payload=json.loads(w["request_utf8"])
    cap=ledger["capacity"]
    _,ids=tokenized(native,payload["messages"])
    validation(ledger["wire_request_sha256"]==w["request_sha256"] and payload["messages"]==ledger["effective_messages"]
               and ledger["context_snapshot_digest"]==snap["digest"] and len(ids)==cap["input_tokens"]
               and payload["max_tokens"]==cap["output_reserve"],"Actual dispatch or capacity mismatch")
    for row in ledger.get("source_refs") or []:
        pinned=snap["fixed_sources"][row["snapshot_ordinal"]-1]
        validation((row["id"],row["version"],row["range"],row["excerpt_sha256"])==
                   (pinned["id"],pinned["version"],pinned["range"],pinned["excerpt_sha256"]),"Invocation pin mismatch")
    return record,ledger["provider_outcome"].get("draft") if ledger["state"]=="succeeded" else None


def run_feedback(app,url,tokens,program,relay,frames,native,out):
    api=Client(url,tokens)
    typed=Client(url.replace("/v1/projects","/v2/projects"),tokens)
    registration=register(api,program)
    p=registration["project"]
    manifest=registration["manifest"]
    timeline=[]
    extras=[]
    executed=[]
    pins=[registration["objective"]]
    prior=None
    for i in range(3):
        snap=freeze(typed,p,pins)
        observed=", ".join(executed) if executed else "none"
        q=("Evaluate the fixed exporter protocol and choose the next action. Controls completed: "+observed+". "
           "Available experimental choices are normal_input (nonempty public_id) and missing_public_id_input "
           "(same count, public_id absent). "+REVIEW_SCOPE)
        if executed:
            q+=" The fixed stdout and execution observation are separate sources. Cite the execution observation when reporting an input or exit status. Keep each note concise."
        row,draft=turn(api,p,manifest,snap,f"feedback-{i+1}",q,relay,frames,native,prior)
        timeline.append({"conversation_turn":row,"draft":draft})
        persist(out/"timeline.json",timeline)
        if not draft:
            break
        action=draft["recommendation"]["action"]
        if action not in SAMPLES or action in executed or i==2:
            break
        event,generated=execute(api,registration,action,row["invocation"]["id"],not executed)
        timeline.append({"execution":event})
        persist(out/"timeline.json",timeline)
        executed.append(action)
        extras.extend(generated)
        # The objective remains in the pinned system instructions and first-turn
        # history. Current sources are the outputs and recorded observations.
        pins=list(extras)
        prior=row["invocation"]
        if len(executed)==1:
            app.kill()
            new_url=app.start()
            api=Client(new_url,tokens)
            typed=Client(new_url.replace("/v1/projects","/v2/projects"),tokens)
            receipt=must(api,"viewer","GET",p+"/research-executions/"+str(event["receipt"]["execution_id"]))
            validation(receipt==event["receipt"],"Recovery changed completed execution")
            timeline.append({"recovered_execution_id":receipt["execution_id"],"replayed":False})
    f=f"{p}/findings/{registration['finding']}"
    review=must(api,"viewer","GET",f)
    validation(review["status"]=="candidate","A model draft changed a Finding")
    for tail in ("/reviews","/acceptances"):
        validation(not must(api,"viewer","GET",f+tail)["items"],"A model draft changed formal review")
    set_grant(api,p,False)
    if executed:
        last=next(x["execution"] for x in reversed(timeline) if "execution" in x)
        must(api,"editor","POST",p+"/research-executions",dict(last["request"],request_key="revoked-control"),403)
    chain=[x for x in timeline if "conversation_turn" in x]
    fulfilled=[x["draft"] for x in chain if x["draft"]]
    checks={ "execution_controls":executed,"finding":review["status"],"formal_reviews":0,"acceptances":0,
             "explicit_next_action_after_observation":len(executed)==2 and executed[0]!=executed[1],
             "terminal_judgment":fulfilled[-1]["judgment"] if fulfilled else None,
             "executions":sum("execution" in e for e in timeline),"grant_denied_after_revoke":bool(executed),
             "ended_after_terminal_recommendation":len(fulfilled)==3 and fulfilled[-1]["recommendation"]["action"]=="finish"}
    if len(executed)>=2 and len(fulfilled)>=2:
        cited=fulfilled[1]["recommendation"]["source_indices"]
        target=chain[1]["conversation_turn"]["snapshot"]["fixed_sources"]
        checks["second_action_cites_first_stdout"]=any(target[n-1]["role"]==executed[0]+"-stdout" for n in cited)
    persist(out/"timeline.json",timeline)
    persist(out/"checks.json",checks)
    return api,typed,timeline,checks


def context_diagnostics(args,api,typed,relay,frames,native):
    if not args.inputs:
        return
    qs={q["case_id"]:q for q in load(args.inputs)}
    q=qs["SEC-11"]
    p=project(api,"Development context delivery")
    m=profile(api,p,q,"consumer")
    catalog,s=import_pool(api,typed,p,q)
    item,draft=turn(api,p,m,s,"explicit-direct",q["question"],relay,frames,native,profile_key="document_review")
    validation(item["invocation"]["capacity"]["input_tokens"] <= item["invocation"]["capacity"]["available_input_tokens"],
               "Direct source capacity")
    persist(args.out/"explicit-direct.json",dict(strategy="direct_full@1",catalog=catalog,record=item,draft=draft))
    q=qs["SEC-16"]
    p=project(api,"Development empty-snapshot check")
    cfg=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
    cfg.update(provider="local",model="aegis-synthetic",budget=64000,
               goal="State the precise missing record for this exporter case.",system="Current target: "+encode(q["target"]).decode())
    must(api,"owner","POST",p+"/agent-configs",dict(profile=PROFILE,config=cfg),201)
    m=must(api,"owner","POST",p+"/agent-manifests",dict(profile=PROFILE,version=1,
              request_key="empty-profile",contract_version=2,result_profile=PROFILE),201)
    s=freeze(typed,p,[])
    item,draft=turn(api,p,m,s,"empty-context",q["question"],relay,frames,native)
    persist(args.out/"empty-context.json",dict(strategy="explicit_empty@1",record=item,draft=draft))


def transport_checks(api,typed,program,relay,frames,native,out):
    reg=register(api,program)
    p=reg["project"]
    snap=freeze(typed,p,[reg["objective"]])
    body=encode({"error":"deterministic transport control"})
    relay.sample_faults={
        "unknown": (502,body,{"X-AEGIS-Provider-Outcome":"transport_unknown"}),
        "input_rejected": (400,body,{"X-AEGIS-Provider-Outcome":"input_rejected"}),
        "invalid_output": encode(dict(model="aegis-synthetic",choices=[
            dict(finish_reason="stop",message=dict(content="{}"))])),
        "refused": encode(dict(model="aegis-synthetic",choices=[
            dict(finish_reason="content_filter",message=dict(refusal="Offline refusal control."))])),
    }
    states={}
    for expected in relay.sample_faults:
        row,draft=turn(api,p,reg["manifest"],snap,expected,"Offline fault control.",relay,frames,native)
        ledger=row["invocation"]
        validation(draft is None and ledger["state"]==expected,"Wrong persisted invocation fault state")
        if expected in {"unknown","input_rejected"}:
            receipt=ledger["output_receipt"]
            validation(receipt["receipt"]==("transport_unknown" if expected=="unknown" else expected),
                       "Bridge failure provenance lost")
        conv=must(api,"editor","GET",p+"/conversations/"+str(ledger["conversation_id"]))
        validation(all(msg["role"]!="assistant" for msg in conv["messages"]),"Failure registered as a successful draft")
        before=len(frames)
        repeated=must(api,"editor","POST",p+"/conversations",row["request"],201)
        validation(repeated["invocation_id"]==ledger["id"] and len(frames)==before,"Fault request was re-dispatched")
        states[expected]=row
    persist(out/"transport-controls.json",states)


def reproduce(tmp,timeline):
    with database(tmp) as (dsn,_,_):
        binary,env,tokens,program=deployment(tmp,dsn)
        app=Service(binary,env)
        url=app.start()
        try:
            api=Client(url,tokens)
            p,material,_=prepare(api)
            grant_scheduler(api,p)
            grant(api,p)
            set_grant(api,p,True)
            definition=must(api,"owner","POST",p+"/workflow-definitions",
                        dict(contract_version=2,key="replay-export",request_key="replay-def",
                             steps=[{"key":"pin","kind":"source.bind@2","needs":[],"outputs":["fixed_sources"]}]),201)
            reg=dict(project=p,definition=definition,
                     program=upload(api,p,material,"program","fixed-export-program",program),
                     protocol=upload(api,p,material,"protocol","fixed-export-protocol",PROTOCOL),inputs={})
            runs=[]
            for event in (row["execution"] for row in timeline if "execution" in row):
                action=event["action"]
                reg["inputs"][action]=upload(api,p,material,"test-input",action,SAMPLES[action])
                fresh,_=execute(api,reg,action,None)
                validation(fresh["outputs"]==event["outputs"] and fresh["state"]["exit_code"]==event["state"]["exit_code"],
                           "Clean-room reproduction differs")
                validation([x["sha256"] for x in fresh["inputs"]]==[x["sha256"] for x in event["inputs"]],
                           "Reproducer used a different input")
                runs.append(fresh)
            return dict(executions=runs,mode="fresh_postgresql_service",human_signoff=False,cloud_calls=0)
        finally:
            app.kill()


def main(args):
    key=os.environ.pop("OPENAI_API_KEY","").strip() if args.mode=="live" else ""
    validation(args.mode=="offline" or key.startswith("sk-proj-"),"OpenAI credential unavailable")
    args.out.mkdir(parents=True,exist_ok=False)
    with ExitStack() as stack:
        tmp=Path(stack.enter_context(TemporaryDirectory(dir="/tmp",prefix="export-feedback-")))
        dsn,sql,_=stack.enter_context(database(tmp))
        native=stack.enter_context(local_server(args.server.resolve(),args.model.resolve(),context_window=LOCAL_WINDOW))
        relay=Relay(args,key)
        endpoint,frames,gate,_=stack.enter_context(recording_relay(native,relay))
        gate["mode"]="fixture"
        binary,env,tokens,program=deployment(tmp,dsn)
        contract=write_contract(tmp/"capacity.json",endpoint,args.server,args.model,reserve=LOCAL_OUTPUT,context_window=LOCAL_WINDOW)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(contract))
        app=Service(binary,env)
        try:
            url=app.start()
            api,typed,timeline,checks=run_feedback(app,url,tokens,program,relay,frames,native,args.out)
            if not args.skip_diagnostics:
                context_diagnostics(args,api,typed,relay,frames,native)
            if args.mode=="offline":
                transport_checks(api,typed,program,relay,frames,native,args.out)
                validation(checks["ended_after_terminal_recommendation"] and checks["second_action_cites_first_stdout"]
                           and checks["terminal_judgment"]=="observed_nonconformance","Incomplete offline vertical chain")
        finally:
            app.kill()
            persist(args.out/"run.json",dict(mode=args.mode,provider_dispatches=relay.sent,postgres=sql("SHOW server_version"),
                    local_window=LOCAL_WINDOW,local_output_reserve=LOCAL_OUTPUT,local_safety_margin=64,
                    upstream=MODEL if key else "deterministic_fixture",reasoning_effort="high" if key else None,
                    provider_output_cap=REMOTE_OUTPUT if key else None,external_tools=0))
        repro=Path(stack.enter_context(TemporaryDirectory(dir="/tmp",prefix="export-reproduction-")))
        persist(args.out/"independent-engineering-reproduction.json",reproduce(repro,timeline))
    print(json.dumps(checks,ensure_ascii=False),flush=True)


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode",choices=("offline","live"))
    for option in ("server","model","out","inputs"):
        parser.add_argument("--"+option,type=Path,required=option!="inputs")
    parser.add_argument("--skip-diagnostics",action="store_true")
    parser.add_argument("--python",default="python")
    main(parser.parse_args())
