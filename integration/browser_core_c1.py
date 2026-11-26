"""Inspect the budget of a real local model request through the production workbench."""
import argparse
import os
from pathlib import Path
import tempfile
import time

from agent_local_model import local_server
from core_c1_joint import pin
from core_c1_tokenizer import write_contract
from http_fixture import Client, must
from workbench_browser_v06 import exercise


def seed_budget(api,seed):
    p="/"+seed["project"]
    doc=must(api,"owner","GET",p+"/materials/"+str(seed["material"]))
    typed=Client(api.base.replace("/v1/projects","/v2/projects"),api.tokens)
    fixed=must(typed,"owner","POST",p+"/fixed-context-snapshots",dict(contract_version=2,
                 sources=[pin("material",doc["id"],"manual",doc["body"].encode())]),201)
    base=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
    config=dict(base,provider="local",model="aegis-synthetic")
    must(api,"owner","POST",p+"/agent-configs",dict(profile="budget-inspector",config=config),201)
    manifest=must(api,"owner","POST",p+"/agent-manifests",dict(request_key="publish",profile="budget-inspector",
                  version=1,contract_version=2,result_profile="archive-draft"),201)
    turn=must(api,"owner","POST",p+"/conversations",dict(request_key="inspect",manifest={"id":manifest["id"],"version":1},
              message="Quote the documented file format and cite source 1.",context_snapshot_id=fixed["id"]),201)
    path=p+"/invocations/"+str(turn["invocation_id"])
    limit=time.monotonic()+40
    while True:
        row=must(api,"owner","GET",path)
        if row.get("provider_prompt_tokens") is not None: break
        assert time.monotonic()<limit,row
        time.sleep(.05)
    assert row["input_evidence"]=="response_recorded" and row["provider_prompt_tokens"]==row["capacity"]["input_tokens"]
    seed.update(invocation=turn["invocation_id"],input_sha256=row["input_sha256"],input_tokens=row["provider_prompt_tokens"])


if __name__=="__main__":
    p=argparse.ArgumentParser()
    for key in ("server","model","out"):p.add_argument("--"+key,type=Path,required=True)
    p.add_argument("--windows-browser",action="store_true")
    args=p.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as tmp, local_server(args.server.resolve(),args.model.resolve()) as ep:
        contract=write_contract(Path(tmp)/"deployment.json",ep,args.server,args.model)
        os.environ.update(AEGIS_MODEL_ENDPOINT=ep,AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(contract))
        exercise(args.out,args.windows_browser,extra_script="e2e/capacity.mjs",after_seed=seed_budget)
