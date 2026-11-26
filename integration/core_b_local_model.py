"""Three fixed-source turns through a deployment-owned loopback llama.cpp endpoint."""
import argparse
import hashlib
import json
from pathlib import Path
import tempfile
import time
from acceptance import ROOT, database, service
from agent_local_model import local_server
from agent_v040 import permission
from core_b_acceptance import wait
from http_fixture import Client, must
from research_acceptance import environment, prepare


def exercise(tmp,dsn,endpoint):
    binary,env,tokens=environment(tmp,dsn)
    env.update(AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID="aegis-synthetic")
    with service(binary,env) as url:
        api=Client(url,tokens)
        p,mid,_=prepare(api)
        for cap in ("model.invoke@1","words@1"):
            permission(api,p,cap,True)
        base=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
        config=dict(base,provider="local",model="aegis-synthetic",goal="Find the supported format in this manual.",
                    system="Read the supplied manual. Give the supported file format and cite source 1.")
        must(api,"owner","POST",p+"/agent-configs",{"profile":"local-document","config":config},201)
        manifest=must(api,"owner","POST",p+"/agent-manifests",dict(request_key="publish",profile="local-document",version=1),201)
        samples=[]
        refs=[{"kind":"material","id":mid}]
        for trial,question in enumerate(("Which file format does the manual support?",
                                         "Repeat that format and cite the manual.",
                                         "Summarize the documented format in one sentence."),1):
            t=time.perf_counter()
            if trial==1:
                admitted=must(api,"editor","POST",p+"/conversations",dict(request_key="first",message=question,
                    manifest={"id":manifest["id"],"version":1},refs=refs),201)
                cid=admitted["id"]
            else:
                admitted=must(api,"editor","POST",p+f"/conversations/{cid}/messages",dict(request_key=f"turn-{trial}",
                    revision=detail["revision"],content=question,refs=refs),202)
            detail=wait(api,p,cid,trial,{"succeeded","invalid_output","unknown","refused"})
            call=detail["invocations"][-1]
            ledger=must(api,"editor","GET",p+f"/invocations/{call['id']}")
            assert call["model"]=="aegis-synthetic" and call["provider"]=="local"
            assert hashlib.sha256(ledger["effective_messages_utf8"].encode()).hexdigest()==ledger["input_sha256"]
            result=json.loads(detail["messages"][-1]["content"]) if call["state"]=="succeeded" else None
            samples.append(dict(turn=trial,state=call["state"],result=result,input_sha256=ledger["input_sha256"],
                                messages=len(ledger["effective_messages"]),elapsed_s=time.perf_counter()-t))
    return samples


if __name__=="__main__":
    ap=argparse.ArgumentParser()
    for name in ("server","model"):
        ap.add_argument("--"+name,type=Path,required=True)
    args=ap.parse_args()
    recorded=json.loads((ROOT/"docs/benchmarks/v0.4.0/local-model.json").read_bytes())
    for name in ("server","model"):
        with getattr(args,name).open("rb") as source:
            assert hashlib.file_digest(source,"sha256").hexdigest()==recorded[name+"_sha256"]
    with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,_,_),local_server(args.server.resolve(),args.model.resolve()) as endpoint:
        results=exercise(Path(folder),dsn,endpoint)
    report=dict(server_sha256=recorded["server_sha256"],model_sha256=recorded["model_sha256"],turns=results)
    print(json.dumps(report,indent=2),flush=True)
    assert all(r["state"]=="succeeded" and r["result"]["citations"]==[1] and "plain text" in r["result"]["summary"].lower() for r in results)
