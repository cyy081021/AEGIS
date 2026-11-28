"""Exercise A07 selection and B05.3 diagnostics in one disposable product service."""
import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from agent_local_model import local_server
from context_history_a07 import HELD, NEW_DOCUMENT, OLD_DOCUMENT, OLD_GOAL, OLD_LINE, NEW_GOAL, synthetic_reply
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c3_flash import persist
from http_fixture import Client, must
from provider_budget_b052 import publish
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture, seed as provider_seed, sha, start, wait
from research_product_b053 import execute_control, final_fixture, prepare_local_controls, verify_research_pause
from runtime_v030 import raw
from stderr_fixture_b052 import INPUT
from workbench_browser_v06 import exercise


def seed_history(api, seed):
    p = "/" + seed["project"]
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    material = must(api, "owner", "GET", f"{p}/materials/{seed['material']}")
    artifact = json.loads(raw(api, "owner", "POST", f"{p}/artifact-streams?material_id={material['id']}&name=inventory&filename=inventory.txt", OLD_DOCUMENT))
    item = f"{p}/artifacts/{artifact['id']}"
    raw(api, "owner", "POST", item + "/streams?expected_revision=1&filename=inventory.txt", NEW_DOCUMENT)

    def freeze(sources):
        return must(typed, "owner", "POST", p + "/fixed-context-snapshots", {"contract_version":2,"sources":sources}, 201)

    old = freeze([pin("artifact",artifact["id"],"inventory-v1",OLD_DOCUMENT,span=(len(HELD),len(OLD_DOCUMENT))),
                  {"kind":"artifact","id":str(artifact["id"]),"version":1,"role":"inventory-locator","origin":"explicit",
                   "representation":"metadata","original_sha256":sha(OLD_DOCUMENT)}])
    new = freeze([pin("artifact",artifact["id"],"inventory-v2",NEW_DOCUMENT,version=2)])
    current = freeze([pin("material",material["id"],"current-objective",material["body"].encode())])
    cfg = must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
    manifests = []
    for tag, goal in [("b06-old",OLD_GOAL),("b06-new",NEW_GOAL)]:
        must(api,"owner","POST",p+"/agent-configs",{"profile":tag,"config":dict(
            cfg,provider="local",model="aegis-synthetic",budget=64000,goal=goal)},201)
        manifests.append(must(api,"owner","POST",p+"/agent-manifests",{"request_key":tag,"profile":tag,"version":1,
            "contract_version":2,"result_profile":"archive-draft"},201))

    def accepted(turn):
        url=f"{p}/invocations/{turn['invocation_id']}"
        deadline=time.monotonic()+15
        while time.monotonic()<deadline:
            row=must(api,"owner","GET",url)
            if row["state"]=="succeeded":
                return row["id"]
            assert row["state"] in ("accepted","running"),row["state"]
            time.sleep(.05)
        raise TimeoutError("history fixture did not complete")

    def begin(tag,manifest,snapshot,message):
        return must(api,"owner","POST",p+"/conversations",{"request_key":tag,"manifest":{"id":manifest["id"],"version":1},
            "context_snapshot_id":snapshot["id"],"message":message},201)

    src=begin("b06-history",manifests[0],old,"Record the superseded inventory text.")
    first=accepted(src)
    source_path=f"{p}/conversations/{src['id']}"
    revision=must(api,"owner","GET",source_path)["revision"]
    second=accepted(must(api,"owner","POST",source_path+"/messages",{"request_key":"second-archive","revision":revision,
        "context_snapshot_id":new["id"],"content":"Record the updated inventory text."},202))
    dest=begin("b06-current",manifests[1],current,"Read the current task only.")
    accepted(dest)
    seed.update(source=src["id"],destination=dest["id"],snapshot=current["id"],past1=first,past2=second,
        range_start=len(HELD),range_end=len(HELD)+len(OLD_LINE),source_v1_excerpt=OLD_LINE.decode().strip(),
        old_goal=OLD_GOAL,new_goal=NEW_GOAL)


def main(args):
    rationale="The existing compare_boundary control can check the outstanding frequency requirement."
    deployment=dict(DEPLOYMENTS["openai"],max_input_bytes=32768,provider_max_generation_tokens=2048)

    def reply(_body,wire,mode):
        if mode=="research-pause":
            draft={"schema_version":1,"judgment":"pending","hypothesis":"Bounded frequency check.","observations":[],
                   "conditions":[],"unresolved":["No boundary receipt."],
                   "recommendation":{"action":"request_evidence","rationale":rationale,"source_indices":[1]}}
        else:
            assert mode=="browser-receipt"
            draft=final_fixture(True)
        return {"model":wire["model"],"choices":[{"finish_reason":"stop","message":{"content":json.dumps(draft)}}],
                "usage":{"prompt_tokens":100,"completion_tokens":40,"completion_tokens_details":{"reasoning_tokens":12}}}

    with TemporaryDirectory(prefix="aegis-b06-browser-",dir="/tmp") as folder:
        tmp=Path(folder)
        env={}
        programs=prepare_local_controls(tmp,env,True)
        config=tmp/"cloud.json"
        persist(config,{"version":1,"providers":[deployment]})
        with local_server(args.server.resolve(),args.model.resolve()) as native, \
                recording_relay(native,synthetic_reply) as (endpoint,frames,gate,_), \
                cloud_fixture(tmp,reply,request_mode=lambda message: "browser-receipt" if "control browser-receipt." in message
                              else "research-pause") as (proxy,cert,cloud_frames,_):
            gate["mode"]="fixture"
            capacity=write_contract(tmp/"capacity.json",endpoint,args.server,args.model)
            env.update(AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(capacity),
                AEGIS_CLOUD_PROVIDER_FILE=str(config),OPENAI_API_KEY=FIXTURE_KEY,HTTPS_PROXY=proxy,SSL_CERT_FILE=str(cert),
                NO_PROXY="127.0.0.1,localhost")

            def seed(api,data):
                seed_history(api,data)
                pause=verify_research_pause(api,programs["b-counter"],deployment,rationale)
                data.update(research_project=pause["run"]["project_id"],research_run=pause["run"]["id"],
                            research_invocation=pause["invocation"]["id"])
                project,_,_=provider_seed(api,"openai","The fixed browser counter receipt.","counter-comparison")
                base=must(api,"owner","GET",project+"/agent-configs/provider-test")["config"]
                manifest=publish(api,project,"browser-receipt-v3",base,deployment["protocol"])
                fixture={"mode":"explicit fixed local operator test, no model action"}
                snapshot=execute_control(api,project,"b-counter",programs["b-counter"],INPUT,fixture,lambda:None)
                turn,_=start(api,project,manifest,snapshot,"browser-receipt")
                record=wait(api,project,turn)
                assert record["state"]=="succeeded"
                fixture["invocation"]=record
                data.update(receipt_project=project[1:],receipt_invocation=record["id"],
                            receipt_execution=fixture["execution_id"],receipt_observation=fixture["observation"]["id"],
                            receipt_stderr=fixture["stderr_utf8"])
                persist(args.out/"browser-fixture-execution.json",fixture)

            exercise(args.out,args.windows_browser,extra_script="e2e/product-b06.mjs",after_seed=seed,service_env=env)
            assert len(frames)==4 and len(cloud_frames)==2, (len(frames),len(cloud_frames))
            persist(args.out/"browser-transport.json",{"local_provider_requests":len(frames),"tls_fixture_requests":len(cloud_frames),"vendor_calls":0})


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for arg in ("server","model","out"):
        parser.add_argument("--"+arg,type=Path,required=True)
    parser.add_argument("--windows-browser",action="store_true")
    main(parser.parse_args())
