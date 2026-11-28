"""Exercise the joint service with archived replies and explicitly confirmed controls."""

import argparse
import json
import time
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, service
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c3_flash import persist
from core_r1_faults import build_fixtures, execute, prepare_run
from core_r1_slices import upload
from counter_prompt_b051 import fixture_sources
from counter_research_b04 import prepare_check
from export_check_faults_b03 import ACTIVE
from http_fixture import Client, must
from provider_budget_b052 import publish
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, environment, freeze, seed, sha, start, wait
from research_acceptance import node
from runtime_v030 import grant, raw, terminal
from stderr_fixture_b052 import INPUT, STDERR, build_counter_with_stderr
from export_field_feedback import SAMPLES


def archive():
    path = ROOT / "docs/verification/b052-sol-2048/live-counter-known-observation-v3-2048.json"
    return json.loads(path.read_text(encoding="utf-8"))


def verify_review(api, project, manifest, snapshot, origin, deployment):
    turn, _ = start(api, project, manifest, snapshot, "archived-action")
    row = wait(api, project, turn)
    check_wire(row, deployment)
    assert row["state"] == "succeeded"
    assert row["contracts"]["profile_ref"]["version"] == 3
    assert row["result_schema_ref"]["version"] == 1
    original_wire = json.loads(origin["request_body_utf8"])["messages"]
    def sources(messages):
        return [(source["citation_index"], source["role"], source["content"])
                for message in messages[-5:-1] for source in [json.loads(message["content"])]]
    assert sources(row["effective_messages"]) == sources(original_wire)
    actual = row["provider_outcome"]["draft"]
    expected = json.loads(json.loads(origin["provider_response_utf8"])["choices"][0]["message"]["content"])
    assert actual == expected
    rec = actual["recommendation"]
    assert rec["action"] == "request_evidence" and "compare_boundary" in rec["rationale"]
    assert row["action_review"] == {"status":"pending","model_action":"request_evidence",
                                   "rationale":rec["rationale"],"source_indices":rec["source_indices"]}
    view_path = f"{project}/invocations/{row['id']}"
    must(api,"viewer","GET",view_path,expected=404)
    return row


def verify_research_pause(api, program, deployment, rationale):
    project, plan, finding = prepare_check(api, program, deployment)
    plan.update(context_evidence="experiment-evidence@1", context_presentation="research-view-compact@1")
    route = project + "/research-checks"
    created = must(api, "editor", "POST", route, plan, 202)
    path = f"{route}/{created['id']}"
    deadline = time.monotonic() + 20
    while True:
        run = must(api, "editor", "GET", path)
        if run["state"] not in ACTIVE:
            break
        assert time.monotonic() < deadline, run
        time.sleep(.1)
    assert run["state"] == "needs_evidence" and run["reason"] == "model_requested_evidence", run
    assert not run["actions"] and len(run["invocations"]) == 1
    proposal = run["invocations"][0]
    assert proposal["state"] == "succeeded" and proposal["suggested_action"] == "request_evidence"
    assert proposal["rationale"] == rationale
    row = must(api, "editor", "GET", f"{project}/invocations/{proposal['id']}")
    check_wire(row, deployment)
    assert "research-view-compact@1" in row["effective_messages_utf8"]
    assert row["action_review"]["rationale"] == rationale
    assert row["action_review"]["model_action"] == "request_evidence"
    assert must(api, "viewer", "GET", f"{project}/findings/{finding}")["status"] == "candidate"
    return {"run": run, "invocation": row, "finding_status": "candidate"}


def prepare_local_controls(tmp, env, confirmation):
    programs, registry = build_fixtures(tmp)
    if confirmation:
        counter = build_counter_with_stderr(tmp)
        programs["b-counter"] = counter.read_bytes()
        registry["b-counter"] = {"path":str(counter),"sha256":sha(programs["b-counter"])}
    selected = {key:registry[key] for key in ("a-export-v2", "b-counter")}
    selected["b-elf-structure"] = selected["b-counter"]
    register = tmp/"local-fixtures.json"
    persist(register,selected)
    env.update(AEGIS_R1_FIXTURES=str(register), AEGIS_WORKERS="1", AEGIS_EXPORT_CHECK="1")
    return programs


def execute_control(api, project, tool, program, expected_input, confirmation):
    grant_scheduler(api,project)
    grant(api,project)
    material = must(api,"editor","POST",project+"/materials",
                    {"name":"Controlled fixed objective","body":"Read the pinned input and output and report observed facts."},201)
    objective = material["id"]
    counter = tool == "b-counter"
    input_role = "fixture-input" if counter else "test-input"
    protocol = (ROOT/"internal/execution/protocols"/("counter.json" if counter else "export.json")).read_bytes()
    bindings = [upload(api,project,objective,role,role,body) for role,body in (
        ("program",program),("protocol",protocol),(input_role,expected_input),
    )]
    definition = must(api,"owner","POST",project+"/workflow-definitions",{
        "contract_version":2,"key":"selected-fixed-control","request_key":"b053-selected-definition",
        "steps":[{"key":"pin","kind":"source.bind@2","needs":[],"outputs":["fixed_sources"]}],
    },201)
    run_id=prepare_run(api,project,definition,bindings,"b053-selected-input")
    request={"tool":tool,"run_id":str(run_id),"request_key":"b053-selected-execution","timeout_ms":10000}
    must(api,"editor","POST",project+"/research-executions",request,403)
    must(api,"owner","PUT",project+"/research-tool-grants",
         {"tool":tool,"actor":"editor","enabled":True},204)
    eid=execute(api,project,tool,run_id,request["request_key"])
    state=terminal(api,project,eid)
    assert state["state"]=="succeeded" and state["exit_code"]==0
    receipt=must(api,"editor","GET",f"{project}/research-executions/{eid}")
    actual={}
    for member in receipt["output_members"]:
        path=f"{project}/artifacts/{member['artifact_id']}/versions/{member['artifact_version']}/content"
        data=raw(api,"editor","GET",path)
        assert sha(data)==member["sha256"] and len(data)==member["byte_length"]
        actual[member["role"]]=(member,data)
    stdout,data=actual["stdout"]
    expected_stdout={"blue":2,"red":1} if counter else [{"public_id":"paper","count":7}]
    assert json.loads(data)==expected_stdout
    assert actual["stderr"][1]==(STDERR if counter else b"")
    observed=f"Recorded process exit code {state['exit_code']}; stdout bytes {len(data)}."
    observation=node(api,project,stdout["artifact_id"],"observation","b053-receipt",observed)
    link={"observation_id":observation["id"],"observation_version":1,"evidence_id":receipt["evidence_id"]}
    linked=must(api,"editor","POST",project+"/evidence-links",link,201)["id"]
    evidence=must(api,"editor","POST",f"{project}/research-executions/{eid}/output-evidence",
                  dict(link,link_id=linked,output_role="stdout",output_ordinal=0,byte_start=0,byte_end=len(data)),201)
    input_ref=next(item for item in receipt["input_members"] if item["role"]==input_role)
    assert sha(expected_input)==input_ref["sha256"]
    fixed=[
        pin("execution_output",stdout["artifact_id"],"stdout",data),
        pin("observation",observation["id"],"process-receipt",observed.encode()),
        pin("material",objective,"objective",b"Read the pinned input and output and report observed facts."),
        pin("artifact",input_ref["artifact_id"],"actual-input",expected_input,version=input_ref["artifact_version"]),
    ]
    if counter:
        err_member,err_body=actual["stderr"]
        fixed.append(pin("execution_output",err_member["artifact_id"],"stderr",err_body,version=err_member["artifact_version"]))
    typed=Client(api.base.replace("/v1/projects","/v2/projects"),api.tokens)
    snapshot=freeze(typed,project,fixed)
    return snapshot,{"operator_scope_confirmation":confirmation,"grant_actor":"owner",
                     "execution_actor":"editor","invocation_from_model":False,"execution":receipt,
                     "evidence":evidence,"stdout_utf8":data.decode(),"stderr_utf8":actual["stderr"][1].decode()}


def final_fixture(counter):
    observation=("Input and stdout establish blue=2 and red=1 for this run." if counter else
                 "For this input the output retains public_id and count and omits internal_note.")
    return {"schema_version":1,"judgment":"observed_conformance",
            "hypothesis":"The observation supports only the selected fixed sample.",
            "observations":[{"text":observation,"source_indices":[1,4]}],
            "conditions":["Execution exit status is recorded separately."],
            "unresolved":["The other fixed sample was not used."],
            "recommendation":{"action":"finish","rationale":"Close the isolated engineering observation.",
                              "source_indices":[1,4]}}


def exercise(tmp,dsn,sql,confirmation):
    origin=archive()
    binary,env,tokens=environment(tmp,dsn)
    blobs=tmp/"blobs"
    blobs.mkdir(mode=0o700)
    deployment=dict(DEPLOYMENTS["openai"],max_input_bytes=32768,provider_max_generation_tokens=2048)
    config=tmp/"provider.json"
    persist(config,{"version":1,"providers":[deployment]})
    env.update(AEGIS_BLOB_DIR=str(blobs))
    programs=prepare_local_controls(tmp,env,confirmation)
    rationale = "The existing compare_boundary control can check the outstanding frequency requirement."

    def request_mode(question):
        if question.startswith("Review only the study of the pinned synthetic color counter."):
            return "research-pause"
        return question.split(" control ", 1)[1].split(".", 1)[0]

    def reply(_payload,wire,mode):
        if mode=="archived-action":
            return json.loads(origin["provider_response_utf8"])
        if mode=="research-pause":
            value = {"schema_version":1,"judgment":"pending","hypothesis":"Bounded frequency check.",
                     "observations":[],"conditions":[],"unresolved":["No boundary receipt."],
                     "recommendation":{"action":"request_evidence","rationale":rationale,"source_indices":[1]}}
        else:
            assert confirmation and mode in ("export-final","counter-final")
            value=final_fixture(mode=="counter-final")
        return {"model":wire["model"],"choices":[{"finish_reason":"stop",
                 "message":{"content":json.dumps(value)}}]}

    with cloud_fixture(tmp,reply,request_mode=request_mode) as (proxy,cert,frames,_):
        env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config),HTTPS_PROXY=proxy,SSL_CERT_FILE=str(cert),
                   OPENAI_API_KEY=FIXTURE_KEY,NO_PROXY="127.0.0.1,localhost")
        env.pop("DEEPSEEK_API_KEY",None)
        with service(binary,env) as url:
            api=Client(url,tokens)
            project,_,_=seed(api,"openai","Synthetic counter archive.","counter-comparison")
            base=must(api,"owner","GET",project+"/agent-configs/provider-test")["config"]
            manifest=publish(api,project,"b053-counter-v3",base,deployment["protocol"])
            evidence=dict(fixture_sources(api,project,{"observed-known":origin}))["observed-known"]
            reviewed=verify_review(api,project,manifest,evidence,origin,deployment)
            assert reviewed["wire_request_sha256"]==frames[-1]["sha256"]
            pause = verify_research_pause(api, programs["b-counter"], deployment, rationale)
            assert pause["invocation"]["wire_request_sha256"] == frames[-1]["sha256"]
            assert sql("SELECT count(*) FROM executions")=="0"
            products={}
            if confirmation:
                export_project,export_manifest,_=seed(api,"openai","Synthetic exporter archive.","export-field-check")
                for tag,p,m,tool,operand in [
                    ("export-final",export_project,export_manifest,"a-export-v2",SAMPLES["normal_input"]),
                    ("counter-final",project,manifest,"b-counter",INPUT),
                ]:
                    snap,receipt=execute_control(api,p,tool,programs[tool],operand,confirmation)
                    turn,_=start(api,p,m,snap,tag)
                    row=wait(api,p,turn)
                    check_wire(row,deployment)
                    assert row["wire_request_sha256"]==frames[-1]["sha256"]
                    assert row["state"]=="succeeded" and "action_review" not in row
                    assert row["provider_outcome"]["draft"]==final_fixture(tool=="b-counter")
                    if tool=="b-counter":
                        source=next(s for s in row["source_refs"] if s["role"]=="stderr")
                        sent=next(json.loads(msg["content"]) for msg in row["effective_messages"][1:-1]
                                  if '"role":"stderr"' in msg["content"])
                        assert sent["content"].encode()==STDERR and source["excerpt_sha256"]==sha(STDERR)
                        assert source["output"]["role"]=="stderr"
                        assert str(source["output"]["execution_id"])==str(receipt["execution"]["execution_id"])
                    products[tag]={"operator_execution":receipt,"final_fixture_draft_ledger":row}
            assert int(sql("SELECT count(*) FROM executions"))==len(products)
            assert len(frames)==2+len(products)
    return {"mode":"formal service, actual database and local deterministic Provider; no external generation",
            "archived_action_review":reviewed,"formal_research_pause":pause,"products":products,
            "provider_fixture_requests":len(frames),"external_model_calls":0,"physical_executions":len(products)}


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    parser.add_argument("--confirmation",help="Record the actual operator confirmation before allowing the two fixed tools.")
    args=parser.parse_args()
    if args.confirmation is not None and not args.confirmation.strip():
        parser.error("confirmation must identify explicit operator scope")
    if args.out.exists():
        parser.error("choose a new output path to retain previous evidence")
    with TemporaryDirectory(prefix="b053-pg-",dir="/tmp") as pg, TemporaryDirectory(
            prefix="b053-app-",dir="/tmp") as app:
        with database(Path(pg)) as (dsn,sql,_):
            result=exercise(Path(app),dsn,sql,args.confirmation)
            persist(args.out,result)
    print("PASS archived action review over formal service and explicit local controls:",
          result["physical_executions"])
