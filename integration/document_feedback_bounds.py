"""Verify that foreign snapshots and over-window document feedback never dispatch."""
import argparse
from pathlib import Path
import tempfile

from acceptance import database, service
from agent_local_model import local_server
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import freeze, manifest, project
from core_c3_run import save, wait
from document_feedback import begin, fixture, seed
from http_fixture import Client, must
from research_acceptance import environment


def main(a):
    if a.out.exists():raise SystemExit("Use a new evidence path.")
    with tempfile.TemporaryDirectory(dir="/tmp",prefix="feedback-bounds-") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,_,_),local_server(a.server.resolve(),a.model.resolve()) as native,recording_relay(native,fixture) as relay:
            binary,env,tokens=environment(tmp,dsn)
            cap=write_contract(tmp/"capacity.json",relay[0],a.server,a.model,reserve=384)
            env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(cap))
            relay[2]["mode"]="fixture"
            with service(binary,env) as origin:
                api=Client(origin,tokens)
                typed=Client(origin.replace("/v1/projects","/v2/projects"),tokens)
                p=project(api,"Feedback input budget")
                other=project(api,"Isolated document owner")
                foreign,_=seed(api,typed,other,"jade")
                m=manifest(api,p,"bounds","document-feedback")
                sources=[]
                for i in range(3):
                    body=("G M R E J K F E I N "*399)+str(i)
                    mid=must(api,"editor","POST",p+"/materials",{"name":f"Large handout {i}","body":body},201)["id"]
                    sources.append(pin("material",mid,f"source-{i}",body.encode()))
                own=freeze(typed,p,sources)
                req=dict(request_key="foreign",manifest={"id":m["id"],"version":m["version"]},message="Read handouts",
                         context_snapshot_id=own["id"],
                         document_feedback={"mode":"feedback","catalog_snapshot_id":foreign["id"]})
                status,body=api.request("editor","POST",p+"/conversations",req)
                assert status in (403,404)
                assert len(relay[1])==0
                turn=begin(api,p,m,own,own,"window","feedback")
                state=wait(api,p,turn)
                assert (state["state"],state["capacity_status"])==("input_rejected","budget_exceeded")
                assert len(relay[1])==0
                save(a.out,dict(foreign={"status":status,"response":body},over_window=state,provider_calls=0))
    print("PASS foreign catalogue refused and oversized required documents blocked before provider dispatch")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    for key in ("server","model","out"):p.add_argument("--"+key,type=Path,required=True)
    main(p.parse_args())
