"""Execute the sealed C.3 comparison on the production API and captured loopback provider."""
import argparse
import gzip
import hashlib
import json
import os
from pathlib import Path
import tempfile
import time

from acceptance import ROOT, database, run
from agent_local_model import local_server
from agent_v040 import permission
from core_a3_encoder_fixture import encoder
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import tokenized, write_contract
from core_c2_joint import observe
from core_c2_quality import create, append, fixture_response
from core_c3_retrieval import seed_index, retrieve
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment

ARMS = ("T0","T1","T2","T3","T4")
CONTROL = "Document-session record."
SYSTEM = ("Answer the question using the supplied documents. Include each requested value and its edition. "
          "Distinguish contradictory records. If the documents cannot establish the answer, say so. "
          "Cite only the numbered current sources that support your answer.")
FIXTURES = ROOT/"integration/fixtures/core_c3"


def sha(data):
    return hashlib.sha256(data).hexdigest()


def sealed_inputs(folder):
    seal = json.loads((folder / "SEALED.json").read_bytes())
    values = []
    for name in ("documents.json", "questions.json", "gold.json"):
        data = (folder / name).read_bytes()
        if sha(data) != seal["files"][name]:
            raise ValueError(f"sealed fixture digest mismatch: {name}")
        values.append(json.loads(data))
    return values


def save(path, value):
    path.parent.mkdir(parents=True,exist_ok=True)
    raw=(json.dumps(value,ensure_ascii=False,indent=2)+"\n").encode()
    temp=path.with_name(path.name+".tmp")
    temp.write_bytes(gzip.compress(raw,mtime=0) if path.suffix==".gz" else raw)
    temp.replace(path)


def assembly_probe(tmp, binary):
    """Time the whole existing assembler in an evaluation-only Go build overlay."""
    original=ROOT/"internal/coreb/input.go"
    src=original.read_text()
    unique="\tmsgs := []agentruntime.Message{{Role:"
    assert src.count(unique)==1
    imports='import (\n\t"fmt"\n\t"os"\n\t"time"'
    instrumentation='''    begin := time.Now()
    defer func(){
        ns:=time.Since(begin).Nanoseconds()
        f,err:=os.OpenFile(os.Getenv("AEGIS_C3_ASSEMBLY_LOG"),os.O_APPEND|os.O_CREATE|os.O_WRONLY,0600)
        if err!=nil {panic(err)}
        _,err=fmt.Fprintf(f,"%d %d %d %d\\n",p,conversation,userSeq,ns)
        if closeErr:=f.Close();err!=nil||closeErr!=nil {panic("C3 timing write failed")}
    }()
'''
    instrumented=src.replace('import (',imports,1).replace(unique,instrumentation+unique)
    dest=tmp/"timed.go"
    dest.write_text(instrumented)
    overlay=tmp/"overlay.json"
    overlay.write_text(json.dumps({"Replace":{str(original):str(dest)}}))
    run(["go","build","-overlay",overlay,"-o",binary,"./cmd/aegis"],cwd=ROOT)
    return dict(path="internal/coreb/input.go",source_sha=sha(src.encode()),overlay_sha=sha(instrumented.encode()),
                method="deferred monotonic elapsed around prepareMessages; timing file I/O occurs after stop")


def wait(api,p,turn):
    deadline=time.monotonic()+100
    while True:
        led=must(api,"editor","GET",p+"/invocations/"+str(turn["invocation_id"]))
        if led["state"] not in ("accepted","running"):return led
        if time.monotonic()>deadline:raise TimeoutError("no terminal invocation at observation deadline")
        time.sleep(.045)


def snapshot(typed,p,pins,search_id=None):
    body={"contract_version":2,"sources":pins}
    if search_id is not None:body["search_id"]=int(search_id)
    start=time.perf_counter()
    snap=must(typed,"editor","POST",p+"/fixed-context-snapshots",body,201)
    return snap,{"ms":1000*(time.perf_counter()-start),"request":body,"id":snap["id"],"digest":snap["digest"]}


def seed_history(api,p,man,snap,q,key,history):
    cid=None
    parents=[]
    for i,text in enumerate(history):
        if cid is None:
            turn=create(api,p,man,snap,key+"-h0",text)
            cid=turn["id"]
        else:
            turn=append(api,p,cid,snap,key+"-h"+str(i),text)
        ledger=wait(api,p,turn)
        if ledger["state"]!="succeeded":raise RuntimeError(("history_fixture_failed",ledger["state"]))
        parents.append({"id":ledger["id"],"seq":ledger["user_seq"],"input_sha256":ledger["input_sha256"],
                        "actual_source":ledger["effective_messages"][-2],"question":text,
                        "draft":ledger["provider_outcome"]["draft"]})
    return cid,parents


def final_request(api,p,man,snap,cid,key,question,summary):
    if cid is None:
        body={"request_key":key,"manifest":{"id":man["id"],"version":man["version"]},
              "message":question,"context_snapshot_id":snap["id"]}
        method,path,code="POST",p+"/conversations",201
    else:
        path=f"{p}/conversations/{cid}"
        rev=must(api,"editor","GET",path)["revision"]
        body=dict(request_key=key,revision=rev,context_snapshot_id=snap["id"],content=question)
        if summary:body["history_summary_version"]=summary["version"]
        method,path,code="POST",path+"/messages",202
    start=time.perf_counter()
    status,turn=api.request("editor",method,path,body)
    ms=1000*(time.perf_counter()-start)
    return (turn if status==code else None),dict(method=method,path=path,body=body,status=status,response=turn,ms=ms)


def execute_arm(api, typed, p, man, control, q, arm, catalog, keys, trace, relay, native, assemblylog, pid):
    endpoint,calls,gate,timings=relay
    row=dict(id=q["id"],arm=arm,history=[],cost={},wire=None,ledger=None,native=None,integrity_errors=[])
    key=q["id"]+"-"+arm
    start=time.perf_counter()
    before=observe(pid)
    try:
        auto=arm in ("T3","T4")
        if auto and trace["errors"]: raise ValueError(("retrieval_failed",trace["errors"]))
        selected=trace["selected"] if auto else keys
        pins=trace["pins"] if auto else [pin("material",catalog[k]["material_id"],f"source-{i}",catalog[k]["body"].encode())
                                         for i,k in enumerate(keys,1)]
        empty=not pins
        if empty:pins=[control["pin"]]
        snap,info=snapshot(typed,p,pins,trace["response"]["id"] if auto and not empty else None)
        row.update(selected_keys=selected,control_only=empty,snapshot=snap,snapshot_request=info)
        row["cost"]["snapshot_ms"]=info["ms"]
        gate["mode"]="fixture"
        h=q["history"] if arm!="T0" else []
        cid,parents=seed_history(api,p,man,control["snapshot"],q,key,h)
        row["history"]=parents
        summary=None
        row["cost"]["summary_ms"]=0
        if h and arm in ("T2","T4"):
            tick=time.perf_counter()
            summary=must(api,"editor","POST",f"{p}/conversations/{cid}/history-summaries",
                         dict(request_key=key+"-pack",through_seq=2*len(h)),201)
            row["cost"]["summary_ms"]=1000*(time.perf_counter()-tick)
        row["history_summary"]=summary
        gate["mode"]="native"
        bi,ti=len(calls),len(timings)
        ai=assemblylog.stat().st_size if assemblylog.exists() else 0
        t=time.perf_counter()
        turn,post=final_request(api,p,man,snap,cid,key,q["task"],summary)
        row["api_request"]=post
        if turn:
            row["ledger"]=wait(api,p,turn)
        row["cost"]["final_e2e_ms"]=1000*(time.perf_counter()-t)
        row["cost"]["native_http"]=timings[ti:]
        with assemblylog.open("rb") as af:
            af.seek(ai)
            row["cost"]["assembler_calls"]=[dict(zip(("project","conversation","user_seq","ns"),map(int,x.split()))) for x in af]
        # Persist all received requests, including unsuccessful provider responses.
        wires=calls[bi:]
        row["provider_calls"]=wires
        if wires:
            wire=wires[0]
            row["wire"]=wire
            led=row["ledger"] or {}
            msg=json.loads(wire["request_utf8"])["messages"]
            prompt,ids=tokenized(native,msg)
            envelope=json.loads(wire["response_utf8"]) if wire.get("response_utf8") else {}
            row["native"]=dict(independent_input_tokens=len(ids),rendered_sha256=sha(prompt.encode()),
                               usage=envelope.get("usage"),timings=envelope.get("timings"))
            cap=led.get("capacity") or {}
            checks=dict(one_call=len(wires)==1, wire_sha=wire["request_sha256"]==led.get("wire_request_sha256"),
                input_ledger=msg==led.get("effective_messages"),
                ledger_sha=sha(led.get("effective_messages_utf8","").encode())==led.get("input_sha256"),
                token_count=len(ids)==cap.get("input_tokens"),template=sha(prompt.encode())==cap.get("rendered_sha256"),
                within_budget=len(ids)<=cap.get("available_input_tokens",-1),
                provider_usage=(envelope.get("usage") or {}).get("prompt_tokens")==len(ids))
            row["integrity_errors"]=[k for k,v in checks.items() if not v]
        row["status"]=row["ledger"]["state"] if row["ledger"] else "http_rejected"
    except (RuntimeError,ValueError,KeyError,OSError,AssertionError) as err:
        row.update(status="harness_error",error=str(err))
        if "bi" in locals():row["provider_calls"]=calls[bi:]
    finally:
        gate["mode"]="fixture"
        row["cost"].update(total_with_setup_ms=1000*(time.perf_counter()-start),service_before=before,service_after=observe(pid))
    return row


def run_case(tmp,dsn,args,documents,questions,oracle):
    out=args.out
    exe,env,tokens=environment(tmp,dsn)
    probe=assembly_probe(tmp,exe)
    timingfile=tmp/"assemble.log"
    with encoder() as enc, local_server(args.server.resolve(),args.model.resolve()) as native, recording_relay(native,fixture_response) as relay:
        config=write_contract(tmp/"capacity.json",relay[0],args.server,args.model,reserve=384,margin=64)
        env.update(AEGIS_EMBEDDING_URL=enc,AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(config),AEGIS_C3_ASSEMBLY_LOG=str(timingfile))
        app=Service(exe,env)
        try:
            api=Client(app.start(),tokens)
            typed=Client(api.base.replace("/v1/projects","/v2/projects"),tokens)
            p="/"+str(must(api,"owner","POST","",dict(name="Ordinary manual assessment"),201)["id"])
            must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
            for cap in ("model.invoke@1","words@1"):permission(api,p,cap,True)
            base=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
            cfg=dict(base,provider="local",model="aegis-synthetic",budget=64000,system=SYSTEM,goal="Review ordinary document evidence.")
            must(api,"owner","POST",p+"/agent-configs",dict(profile="sealed-review",config=cfg),201)
            man=must(api,"owner","POST",p+"/agent-manifests",dict(profile="sealed-review",version=1,request_key="publish",
                     contract_version=2,result_profile="archive-draft"),201)
            mid=must(api,"owner","POST",p+"/materials",dict(name="Session carrier",body=CONTROL),201)["id"]
            carrier=pin("material",mid,"source-1",CONTROL.encode())
            control=dict(pin=carrier,snapshot=snapshot(typed,p,[carrier])[0])
            catalog=seed_index(api,p,documents)
            other="/"+str(must(api,"owner","POST","",dict(name="Isolated copies"),201)["id"])
            foreign=seed_index(api,other,[dict(documents[0],key="foreign-sentinel")])
            forbidden=api.request("editor","POST",other+"/semantic-searches",{"strategy":"g8","query":questions[0]["query"],"budget":2048})[0]
            assert forbidden in (403,404)
            save(out/"environment.json",dict(contract=json.loads(config.read_bytes()),manifest=man,profile=cfg,probe=probe,
                server_hash=hashlib.file_digest(open(args.server,"rb"),"sha256").hexdigest(),
                control=control,foreign=foreign,foreign_request_status=forbidden))
            save(out/"catalog.json",catalog)
            searches={q["id"]:retrieve(api,p,q,catalog) for q in questions}
            save(out/"searches.json.gz",searches)
            for i,q in enumerate(questions):
                for arm in ARMS[i%5:]+ARMS[:i%5]:
                    row=execute_arm(api,typed,p,man,control,q,arm,catalog,oracle[q["id"]],searches[q["id"]],relay,native,timingfile,app.proc.pid)
                    save(out/"arms"/(q["id"]+"-"+arm+".json.gz"),row)
                    print(q["id"],arm,row["status"],row.get("error",""),row["integrity_errors"],flush=True)
        finally:
            app.kill()


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    for name in ("server","model","out"):parser.add_argument("--"+name,type=Path,required=True)
    parser.add_argument("--development-smoke",action="store_true")
    args=parser.parse_args()
    if args.out.exists() and any(args.out.iterdir()):raise SystemExit("Output directory must be new or empty.")
    if args.development_smoke:
        docs=[dict(key="dev",title="Table folder",body="The table folder stores blue cards.",family="Table",language="en",edition="1",current=True)]
        qs=[dict(id="dev",task="Which cards does the table folder store?",query="Which cards does the table folder store?",history=["Keep notes."])]
        oracle={"dev":["dev"]}
    else:
        docs,qs,gold=sealed_inputs(FIXTURES)
        oracle={k:v["required"] for k,v in gold.items()}
        del gold
    with tempfile.TemporaryDirectory(prefix="c3-quality-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,_,_):run_case(tmp,dsn,args,docs,qs,oracle)
