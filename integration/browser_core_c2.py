"""Browser check against a real PostgreSQL service, pinned tokenizer and synthetic history."""
import argparse
import os
from pathlib import Path
import tempfile
import time

from agent_local_model import local_server
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c2_quality import fixture_response
from http_fixture import Client, must
from workbench_browser_v06 import exercise


def seed_summary(api,seed):
    p="/"+seed["project"]
    doc=must(api,"owner","GET",p+"/materials/"+str(seed["material"]))
    typed=Client(api.base.replace("/v1/projects","/v2/projects"),api.tokens)
    snap=must(typed,"owner","POST",p+"/fixed-context-snapshots",{"contract_version":2,
        "sources":[pin("material",doc["id"],"manual",doc["body"].encode())]},201)
    cfg=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
    must(api,"owner","POST",p+"/agent-configs",{"profile":"browser-history","config":dict(
        cfg,provider="local",model="aegis-synthetic",budget=64000)},201)
    man=must(api,"owner","POST",p+"/agent-manifests",dict(request_key="publish",profile="browser-history",
        version=1,contract_version=2,result_profile="archive-draft"),201)
    turn=must(api,"owner","POST",p+"/conversations",dict(request_key="seed",manifest={"id":man["id"],"version":1},
        message="Keep both revisions for review.",context_snapshot_id=snap["id"]),201)
    path=p+"/conversations/"+str(turn["id"])
    def wait(row):
        deadline=time.monotonic()+30
        while time.monotonic()<deadline:
            inv=must(api,"owner","GET",p+"/invocations/"+str(row["invocation_id"]))
            if inv["state"]=="succeeded": return inv
            assert inv["state"] in ("accepted","running"),inv["state"]
            time.sleep(.05)
        raise TimeoutError("browser fixture invocation")
    wait(turn)
    summary=must(api,"owner","POST",path+"/history-summaries",dict(request_key="summary",through_seq=2),201)
    rev=must(api,"owner","GET",path)["revision"]
    inv=wait(must(api,"owner","POST",path+"/messages",dict(request_key="again",revision=rev,
        content="Review the revision.",context_snapshot_id=snap["id"],history_summary_version=summary["version"]),202))
    seed.update(invocation=inv["id"],summary_sha=summary["sha256"],parent=summary["parents"][0]["invocation_id"])
    dest=must(api,"owner","POST",p+"/conversations",dict(request_key="private-target",
        manifest={"id":man["id"],"version":1},message="Read the supplied manual.",context_snapshot_id=snap["id"]),201)
    wait(dest)
    target=p+"/conversations/"+str(dest["id"])
    grant=must(api,"owner","POST",target+"/history-grants",dict(request_key="browser-consent",
        source_conversation_id=turn["id"],summary_version=summary["version"],summary_sha256=summary["sha256"]),201)
    revision=must(api,"owner","GET",target)["revision"]
    used=wait(must(api,"owner","POST",target+"/messages",dict(request_key="use-consent",revision=revision,
        content="Read the explicitly shared history.",context_snapshot_id=snap["id"],history_grant_id=grant["id"]),202))
    seed.update(private_id=used["id"],private_sha=used["input_sha256"],private_grant=grant["id"],destination=dest["id"])



if __name__=="__main__":
    parser=argparse.ArgumentParser()
    for key in ("server","model","out"):parser.add_argument("--"+key,type=Path,required=True)
    parser.add_argument("--windows-browser",action="store_true")
    args=parser.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as tmp, local_server(args.server.resolve(),args.model.resolve()) as native:
        with recording_relay(native,fixture_response) as (ep,_,gate,_):
            gate["mode"]="fixture"
            contract=write_contract(Path(tmp)/"deploy.json",ep,args.server,args.model)
            os.environ.update(AEGIS_MODEL_ENDPOINT=ep,AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(contract))
            exercise(args.out,args.windows_browser,extra_script="e2e/lifecycle.mjs",after_seed=seed_summary)
