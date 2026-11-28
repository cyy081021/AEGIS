"""Capture a real nonempty stderr member from the existing fixed local counter."""

import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from core_a_fixtures import grant_scheduler
from core_c3_flash import persist
from core_r1_faults import execute, prepare_run
from core_r1_slices import assert_output_provenance, upload
from http_fixture import Client, must
from research_acceptance import environment, prepare
from runtime_v030 import grant, raw, terminal
from provider_runtime_b01 import sha


STDERR = b"B05.2 synthetic counter diagnostic: input processed\n"
INPUT = b"red\nblue\nblue\n"
TOOL = "b-counter"


def build_counter_with_stderr(tmp):
    source = ROOT / "internal/r1fixture/testdata/b_counter.go"
    code = source.read_text()
    hook = "_ = json.NewEncoder(os.Stdout).Encode(counts)"
    assert code.count(hook) == 1
    overlay_source = tmp / "counter-stderr.go"
    overlay_source.write_text(code.replace(hook, hook + "\n\tfmt.Fprint(os.Stderr, " + json.dumps(STDERR.decode()) + ")"))
    overlay = tmp / "overlay.json"
    persist(overlay, {"Replace":{str(source):str(overlay_source)}})
    executable = tmp / "counter-stderr"
    run(["go","build","-overlay",overlay,"-trimpath","-ldflags=-s -w -buildid=","-o",executable,source],
        env=dict(os.environ,CGO_ENABLED="0",GOFLAGS=""))
    return executable


def exercise(tmp, dsn, sql):
    executable = build_counter_with_stderr(tmp)
    program = executable.read_bytes()
    registry = tmp / "fixture-registry.json"
    persist(registry, {TOOL:{"path":str(executable),"sha256":sha(program)}})
    binary, env, tokens = environment(tmp,dsn)
    blob_dir = tmp / "blobs"
    blob_dir.mkdir(mode=0o700)
    env = {key:value for key,value in env.items() if "API_KEY" not in key.upper()}
    for name in ("AEGIS_MODEL_ENDPOINT","AEGIS_MODEL_ID","AEGIS_MODEL_CAPACITY_FILE",
                 "AEGIS_CLOUD_PROVIDER_FILE","AEGIS_EXPORT_CHECK"):
        env.pop(name,None)
    env.update(AEGIS_R1_FIXTURES=str(registry),AEGIS_BLOB_DIR=str(blob_dir),AEGIS_WORKERS="1")
    with service(binary,env) as url:
        api=Client(url,tokens)
        project, material, _ = prepare(api)
        grant_scheduler(api,project)
        grant(api,project)
        must(api,"owner","PUT",project+"/research-tool-grants",
             {"tool":TOOL,"actor":"editor","enabled":True},204)
        definition=must(api,"owner","POST",project+"/workflow-definitions",{
            "contract_version":2,"key":"counter-stderr-control","request_key":"counter-stderr-definition",
            "steps":[{"key":"pin","kind":"source.bind@2","needs":[],"outputs":["fixed_sources"]}],
        },201)
        protocol=(ROOT/"internal/execution/protocols/counter.json").read_bytes()
        bindings=[upload(api,project,material,role,name,body) for role,name,body in (
            ("program","counter-stderr-program",program),("protocol","counter-protocol",protocol),
            ("fixture-input","counter-stderr-input",INPUT),
        )]
        bound=prepare_run(api,project,definition,bindings,"counter-stderr-bound")
        eid=execute(api,project,TOOL,bound,"counter-stderr-execution")
        final=terminal(api,project,eid)
        receipt=must(api,"editor","GET",f"{project}/research-executions/{eid}")
        assert final["state"]==receipt["state"]=="succeeded" and receipt["exit_code"]==0
        assert_output_provenance(receipt,TOOL)
        source=next(x for x in receipt["input_members"] if x["role"]=="fixture-input")
        outputs={}
        for member in [source]+receipt["output_members"]:
            path=f"{project}/artifacts/{member['artifact_id']}/versions/{member['artifact_version']}/content"
            data=raw(api,"editor","GET",path)
            assert len(data)==member["byte_length"] and sha(data)==member["sha256"]
            outputs[member["role"]]={"member":member,"content_utf8":data.decode(),
                                     "range":{"start":0,"end":len(data)}}
        assert outputs["fixture-input"]["content_utf8"].encode()==INPUT
        assert outputs["stderr"]["content_utf8"].encode()==STDERR
        assert json.loads(outputs["stdout"]["content_utf8"])=={"red":1,"blue":2}
        assert sql("SELECT count(*) FROM coreb_invocations")=="0"
        version=run(["go","version"]).stdout.strip()
        return {"kind":"synthetic_fixture_actual_local_execution","base_schema":int(sql("SELECT version FROM aegis_version")),
                "project":project,"workflow_run":bound,"execution_id":eid,"go_version":version,
                "program_sha256":sha(program),"input_output":outputs,"execution_receipt":receipt,
                "terminal":final,"external_model_calls":0,"new_execution_count":1}


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    args=parser.parse_args()
    with TemporaryDirectory(prefix="b052-pg-",dir="/tmp") as pg, TemporaryDirectory(
            prefix="b052-stderr-",dir="/tmp") as tmp:
        with database(Path(pg)) as (dsn,sql,_):
            persist(args.out,exercise(Path(tmp),dsn,sql))
    print("PASS real fixed counter, nonempty stderr and exact Execution member provenance")
