"""Core R.1 fixed in-house fixtures through the public HTTP API and PostgreSQL."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import zipfile

from jsonschema import Draft202012Validator
from acceptance import ROOT, database, run, service
from core_a_fixtures import grant_scheduler
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import node, prepare
from runtime_v030 import environment, grant, raw, terminal


def sha(data):
    return hashlib.sha256(data).hexdigest()


def save_json(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n", encoding="utf-8")


def upload(api, project, material, role, name, data):
    path = f"{project}/artifact-streams?material_id={material}&name={name}&filename=fixture.bin"
    result = json.loads(raw(api, "editor", "POST", path, data))
    assert result["sha256"] == sha(data)
    return dict(kind="artifact", role=role, id=str(result["id"]), version=result["version"], sha256=result["sha256"])


def public_property(data, expected, marker="TEST-ONLY"):
    try:
        rows = json.loads(data)
    except (ValueError, UnicodeError):
        return False
    try:
        projected = [{"public_id": v["public_id"], "count": v["count"]} for v in expected]
    except (KeyError, TypeError):
        return False
    return (isinstance(rows, list) and len(rows) == len(projected)
            and all(isinstance(v, dict) and set(v) == {"public_id", "count"} for v in rows)
            and rows == projected and marker.encode() not in data)


def assert_output_provenance(receipt, tool):
    assert int(receipt["environment_id"]) > 0, receipt
    input_pairs = {(m["role"], m["ordinal"]) for m in receipt["input_members"]}
    derivations = receipt["derivations"]
    for output_role in ("stdout", "stderr"):
        parents = {(d["input_role"], d["input_ordinal"]) for d in derivations if d["output_role"] == output_role}
        assert parents == input_pairs, (tool, output_role, input_pairs, parents)
    parsed = [d for d in derivations if d["output_role"] == "parsed"]
    assert parsed, (tool, derivations)
    if tool == "b-elf-structure":
        assert receipt["engineering_receipt"]["adapter_version"] == "r1@2"
        assert all(d["recipe"] == "b-elf-structure/inspect@2" for d in parsed)
        assert [(d["raw_role"],d["raw_ordinal"]) for d in parsed if "raw_role" in d] == [("stdout",0)]
        parents = {(d["input_role"], d["input_ordinal"]) for d in parsed if "input_role" in d}
        expected = {(m["role"], m["ordinal"]) for m in receipt["input_members"] if m["role"] in ("program", "protocol")}
        assert parents == expected, (tool, expected, parents)
    else:
        assert len(parsed) == 1 and parsed[0]["raw_role"] == "stdout" and parsed[0]["raw_ordinal"] == 0, (tool, parsed)


def assert_input_count_sealed(dsn, project, run_id, program, input_count):
    pg = Path(os.getenv("PGBIN") or run(["pg_config", "--bindir"]).stdout.strip())
    sql = ("INSERT INTO r1_workflow_inputs(project_id,run_id,ordinal,role,artifact_id,artifact_version,sha256,input_count) "
           f"VALUES({int(project)},{int(run_id)},{int(input_count)},'late-extra',{int(program['id'])},{int(program['version'])},"
           f"'{program['sha256']}',{int(input_count)})")
    before = subprocess.run([pg / "psql", dsn, "-XAt", "-v", "ON_ERROR_STOP=1", "-c",
                             f"SELECT count(*) FROM r1_workflow_inputs WHERE project_id={int(project)} AND run_id={int(run_id)}"],
                            capture_output=True, text=True, check=True).stdout.strip()
    attempted = subprocess.run([pg / "psql", dsn, "-XAt", "-v", "ON_ERROR_STOP=1", "-c", sql],
                               capture_output=True, text=True)
    after = subprocess.run([pg / "psql", dsn, "-XAt", "-v", "ON_ERROR_STOP=1", "-c",
                            f"SELECT count(*) FROM r1_workflow_inputs WHERE project_id={int(project)} AND run_id={int(run_id)}"],
                           capture_output=True, text=True, check=True).stdout.strip()
    assert attempted.returncode != 0 and before == after == str(input_count), (before, after, attempted.stderr)


def exercise(tmp, dsn, sql, out):
    binary, env, tokens = environment(tmp, dsn)
    names = {"a-export-v1": "a_export_v1", "a-export-v2": "a_export_v2", "b-counter": "b_counter"}
    registry, programs = {}, {}
    for tool, source in names.items():
        path = tmp / source
        run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", path,
             ROOT / "internal/r1fixture/testdata" / (source + ".go")], env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
        programs[tool] = path.read_bytes()
        registry[tool] = {"path": str(path), "sha256": sha(programs[tool])}
    registry["b-elf-structure"] = registry["b-counter"]
    programs["b-elf-structure"] = programs["b-counter"]
    # Freeze an independent structural reference before any B execution.
    b_path = registry["b-counter"]["path"]
    elf_reference = {
        "program_sha256": registry["b-counter"]["sha256"],
        "header": run(["readelf", "-hW", b_path]).stdout,
        "sections": run(["readelf", "-SW", b_path]).stdout,
        "captured_before_fixture_run": True,
    }
    save_json(out / "elf-reference.json", elf_reference)
    elf_reference_sha256 = sha((out / "elf-reference.json").read_bytes())
    cfg = tmp / "fixtures.json"
    save_json(cfg, registry)
    blob_dir = tmp / "blobs"
    blob_dir.mkdir(mode=0o700)
    env.update(AEGIS_R1_FIXTURES=str(cfg), AEGIS_BLOB_DIR=str(blob_dir), AEGIS_WORKERS="1")
    contract = json.loads((ROOT / "docs/core/contracts/core-r1.v2.schema.json").read_bytes())
    Draft202012Validator.check_schema(contract)
    def validate(route, data):
        Draft202012Validator({"$ref": "#/$defs/" + route, "$defs": contract["$defs"]}).validate(data)
    records = []
    with service(binary, env) as url:
        api = Client(url, tokens)
        projects = {}
        for label in ("A", "B"):
            p,m,_ = prepare(api)
            grant_scheduler(api,p)
            grant(api,p)
            definition = must(api,"owner","POST",p+"/workflow-definitions",
                {"contract_version":2,"key":"controlled-fixture","request_key":"define-r1","steps":[
                 {"key":"pin","kind":"source.bind@2","needs":[],"outputs":["fixed_sources"]}]},201)
            protocol = (ROOT / "internal/execution/protocols" / ("export.json" if label=="A" else "counter.json")).read_bytes()
            projects[label] = (p,m,definition,upload(api,p,m,"protocol","protocol",protocol))
        resources = {}
        for tool in registry:
            if tool == "b-elf-structure":
                resources[tool] = resources["b-counter"]
                continue
            label = "A" if tool.startswith("a-") else "B"
            p,m,_,_ = projects[label]
            resources[tool] = upload(api,p,m,"program",tool,programs[tool])
        # Goals, conclusions and their protocol references are registered before either slice runs.
        objectives = {}
        for label in ("A", "B"):
            p,m,_,protocol_binding = projects[label]
            program_binding = resources["a-export-v1"] if label == "A" else resources["b-counter"]
            goal = node(api,p,int(protocol_binding["id"]),"goal",label.lower()+"-pre-registered-goal",
                        "Assess the bounded " + label + " fixture under its fixed protocol")
            conclusion = node(api,p,int(program_binding["id"]),"conclusion",label.lower()+"-pre-registered-conclusion",
                              ("The old export discloses the synthetic marker and the revision preserves only public fields for the paired sample."
                               if label == "A" else "The pinned ELF counts the listed color records under this protocol; its internal algorithm is undetermined."))
            objectives[label] = {"goal": goal, "conclusion": conclusion,
                                 "protocol": protocol_binding, "program": program_binding}
        fixed_test_inputs = {}
        def prepare_run(label, tool, data, sample):
            p,m,d,pin = projects[label]
            inputs = [resources[tool],pin]
            if data is not None:
                slot=(label,data)
                if slot not in fixed_test_inputs:
                    fixed_test_inputs[slot]=upload(api,p,m,"test-input" if label=="A" else "fixture-input","data-"+sample,data)
                inputs.append(fixed_test_inputs[slot])
            body = dict(contract_version=2,definition_id=d["id"],version=d["version"],request_key=sample,input_bindings=inputs)
            validate("startRun",body)
            accepted = must(api,"editor","POST",p+"/workflow-runs",body,202)
            assert must(api,"editor","POST",p+"/workflow-runs",body,202) == accepted
            run_id = accepted["id"]
            if sample=="a1":
                foreign=resources["b-counter"]
                for bad in ([], [inputs[0],inputs[0]], [dict(inputs[0],sha256="0"*64)], [foreign]):
                    must(api,"editor","POST",p+"/workflow-runs",dict(body,request_key="bad-pins",input_bindings=bad),400)
                must(api,"editor","POST",p+"/workflow-runs",dict(body,input_bindings=list(reversed(inputs))),409)
                must(api,"editor","POST",p+"/workflow-runs",dict(body,material_id=str(m)),400)
                assert sql("SELECT count(*) FROM workflow_runs WHERE request_key='bad-pins'")=="0"
            for _ in range(100):
                actual=must(api,"viewer","GET",f"{p}/workflow-runs/{run_id}")
                if actual["state"]=="succeeded":
                    break
                time.sleep(.10)
            assert actual["state"]=="succeeded" and actual["input_bindings"]==inputs,actual
            if sample == "a1":
                assert_input_count_sealed(dsn, p[1:], run_id, inputs[0], len(inputs))
            return p,run_id,inputs
        def execute(label,tool,data,sample):
            p,rid,inputs=prepare_run(label,tool,data,sample)
            body=dict(run_id=rid,tool=tool,request_key=sample,timeout_ms=10000)
            validate("fixtureExecution",body)
            permissions={"tool":tool,"actor":"editor","enabled":True}
            if sample in ("a1","a2","b1","b2"):
                must(api,"editor","POST",p+"/research-executions",body,403)
                must(api,"owner","PUT",p+"/research-tool-grants",permissions,204)
            eid=must(api,"editor","POST",p+"/research-executions",body,202)["id"]
            assert must(api,"editor","POST",p+"/research-executions",body,202)["id"]==eid
            end=terminal(api,p,eid)
            receipt=must(api,"viewer","GET",f"{p}/research-executions/{eid}")
            assert [(m["role"],str(m["artifact_id"]),m["artifact_version"],m["sha256"]) for m in receipt["input_members"]]==[(i["role"],i["id"],i["version"],i["sha256"]) for i in inputs]
            if end["state"] == "succeeded":
                assert_output_provenance(receipt, tool)
            output={}
            for mbr in receipt["output_members"]:
                content=raw(api,"viewer","GET",f"{p}/artifacts/{mbr['artifact_id']}/versions/{mbr['artifact_version']}/content")
                assert len(content)==mbr["byte_length"] and sha(content)==mbr["sha256"]
                output[mbr["role"]]=content.decode()
            record=dict(sample=sample,project=p,inputs=inputs,test_input=data.decode() if data is not None else None,receipt=receipt,output=output)
            record["process_usage"] = {k:end[k] for k in ("wall_us","startup_us","cpu_us","max_rss_kib")}
            record["environment"] = end["environment"]
            if tool == "b-elf-structure":
                assert end["cpu_us"] > 0 and end["max_rss_kib"] > 0 and end["startup_us"] > 0
            records.append(record)
            return end,record
        base=[{"public_id":"paper","count":7,"internal_note":"TEST-ONLY secret"},{"public_id":"ink","count":0}]
        body=json.dumps({"records":base}).encode()
        first,rec1=execute("A","a-export-v1",body,"a1")
        second,rec2=execute("A","a-export-v2",body,"a2")
        assert first["state"]==second["state"]=="succeeded"
        assert not public_property(rec1["output"]["stdout"].encode(),base)
        assert public_property(rec2["output"]["stdout"].encode(),base)
        rec1["property"]="does_not_conform"
        rec2["property"]="conforms"
        for key,values in (("plain",[{"public_id":"p","count":3}]),("empty",[])):
            _,r=execute("A","a-export-v2",json.dumps({"records":values}).encode(),key)
            assert public_property(r["output"]["stdout"].encode(),values)
        missing_data=json.dumps({"records":[{"count":4,"internal_note":"TEST-ONLY missing public id"}]}).encode()
        _,missing=execute("A","a-export-v2",missing_data,"missing-public-id")
        assert not public_property(missing["output"]["stdout"].encode(),[{"count":4}])
        a_negative_controls=[{
            "case":"missing-public-id-input", "input":missing_data.decode(),
            "raw_stdout":missing["output"]["stdout"], "property_result":"does_not_conform",
            "reason":"required public_id was absent from the fixed test record",
        }]
        for label,raw_output in (("empty-output",b"[]"),("missing-count-output",b'[{"public_id":"paper"}]'),
                                 ("missing-public-id-output",b'[{"count":7}]'),("malformed-output",b"[")):
            conforming=public_property(raw_output,base)
            assert not conforming
            a_negative_controls.append({"case":label,"raw_candidate_output":raw_output.decode(),"property_result":"does_not_conform"})
        _,structure=execute("B","b-elf-structure",None,"b1")
        elf=json.loads(structure["output"]["parsed"])
        assert json.loads(structure["output"]["stdout"]) == elf
        assert elf["class"]=="ELFCLASS64" and not elf["has_symbol_table"] and "little" in elf["byte_order"].lower()
        ref,sections=elf_reference["header"],elf_reference["sections"]
        assert {".text",".rodata"}.issubset({s["name"] for s in elf["sections"]})
        for s in elf["sections"]:
            if s["name"] in (".text",".rodata"):
                match=re.search(r"\]\s+"+re.escape(s["name"])+r"\s+\S+\s+\S+\s+([0-9a-fA-F]+)\s+([0-9a-fA-F]+)",sections)
                assert match and tuple(int(x,16) for x in match.groups())==(s["offset"],s["size"])
        assert "ELF64" in ref and "little endian" in ref and "X86-64" in ref and elf["machine"]=="EM_X86_64"
        b_program=next(x for x in structure["inputs"] if x["role"]=="program")
        b_behavior_records=[]
        for label,data,expected in (("b2","red\nred\nblue\n",{"red":2,"blue":1}),("b3","blue\nred\n",{"red":1,"blue":1}),("b4","",{}),("b5","green\n",None),("b6","blue\nred\nred\n",{"red":2,"blue":1})):
            end,r=execute("B","b-counter",data.encode(),label)
            b_behavior_records.append(r)
            if expected is None:
                assert end["state"]=="failed" and end["exit_code"]!=0 and "parsed" not in r["output"]
            else:
                assert end["state"]=="succeeded" and json.loads(r["output"]["stdout"])==expected==json.loads(r["output"]["parsed"])
        assert len(b_behavior_records)==5
        assert all(next(x for x in rec["inputs"] if x["role"]=="program")["id"]==b_program["id"] and
                   next(x for x in rec["inputs"] if x["role"]=="program")["version"]==b_program["version"]
                   for rec in b_behavior_records)
        for label,rec in (("A",rec1),("A",rec2),("B",structure),("B",records[-1])):
            p,m,_,_=projects[label]
            outrole="parsed" if rec is structure else "stdout"
            capture=next(x for x in rec["receipt"]["output_members"] if x["role"]==outrole)
            obs=node(api,p,capture["artifact_id"],"observation",rec["sample"],"Observed fixed fixture output")
            bound={"observation_id":obs["id"],"observation_version":1,"evidence_id":rec["receipt"]["evidence_id"]}
            link=must(api,"editor","POST",p+"/evidence-links",bound,201)["id"]
            precise=dict(bound,link_id=link,output_role=outrole,output_ordinal=0,byte_start=0,byte_end=capture["byte_length"])
            path=f"{p}/research-executions/{rec['receipt']['execution_id']}/output-evidence"
            rec["evidence_ref"]=must(api,"editor","POST",path,precise,201)
            rec["precise_links"]=must(api,"viewer","GET",path)
            edge_path=f"{p}/graphs/exploration/nodes/{obs['id']}/edges"
            edge=must(api,"editor","POST",edge_path,{
                "from_version":1,"to_version":1,"to_node_id":objectives[label]["conclusion"]["id"],"kind":"supports"
            },201)
            rec["observation_id"]=obs["id"]
            rec["evidence_link_id"]=link
            rec["support_edge_id"]=edge["id"]
        p,m,_,_=projects["A"]
        g=objectives["A"]["goal"]
        conclusion=objectives["A"]["conclusion"]
        fid=must(api,"editor","POST",p+"/findings",{"goal_id":g["id"],"goal_version":1,"conclusion_id":conclusion["id"],"conclusion_version":1},201)["id"]
        def member(r,role):
            return next(x for x in r["inputs"] if x["role"]==role)
        before,after,proto=member(rec1,"program"),member(rec2,"program"),member(rec1,"protocol")
        retest=dict(affected_execution_id=first["id"],retest_execution_id=second["id"],affected_artifact_id=int(before["id"]),affected_artifact_version=before["version"],retested_artifact_id=int(after["id"]),retested_artifact_version=after["version"],protocol_artifact_id=int(proto["id"]),protocol_artifact_version=proto["version"],condition="frozen two-record sample",verdict="conforms",rationale="All public fields preserved; synthetic marker absent.")
        retpath=f"{p}/research/findings/{fid}/retests"
        rec2["retest"]=must(api,"editor","POST",retpath,retest,201)
        assert must(api,"viewer","GET",f"{p}/findings/{fid}")["status"]=="candidate"
        rec2["retest_request"] = retest
        row = next(item for item in must(api,"viewer","GET",retpath)["items"] if item["id"] == rec2["retest"]["id"])
        assert all(row[field] == value for field,value in retest.items()) and row["actor"] == "editor"
        rec2["retest_record"] = row
        set_path=f"{p}/findings/{fid}/evidence-sets"
        set1=must(api,"editor","POST",set_path,{"revision":1,"items":[
            {"link_id":rec1["evidence_link_id"],"edge_id":rec1["support_edge_id"]},
            {"link_id":rec2["evidence_link_id"],"edge_id":rec2["support_edge_id"]},
        ]},201)
        assert (set1["version"],set1["revision"],set1["changed"])==(1,2,True)
        review_id=must(api,"owner","POST",f"{p}/findings/{fid}/reviews",{
            "revision":2,"status":"confirmed","evidence_set_version":1,
            "rationale":"Automated test account owner reviewed the frozen synthetic evidence set; this is not human signoff.",
        },201)["id"]
        reviews=must(api,"viewer","GET",f"{p}/findings/{fid}/reviews")["items"]
        review=next(v for v in reviews if str(v["id"])==str(review_id))
        assert review["actor"]=="owner" and review["actor"]!="editor" and review["evidence_set_version"]==1
        acceptance_id=must(api,"owner","POST",f"{p}/findings/{fid}/acceptances",{
            "revision":3,"review_id":review_id,"rationale":"Automated test account acceptance for the frozen evidence set.",
        },201)["id"]
        accepted=must(api,"viewer","GET",f"{p}/findings/{fid}/acceptances")["items"]
        acceptance=next(v for v in accepted if str(v["id"])==str(acceptance_id))
        assert acceptance["current"] is True
        changed=must(api,"editor","POST",set_path,{"revision":3,"items":[
            {"link_id":rec2["evidence_link_id"],"edge_id":rec2["support_edge_id"]},
        ]},201)
        assert (changed["version"],changed["revision"],changed["changed"])==(2,4,True)
        set_history=must(api,"viewer","GET",set_path)["items"]
        assert [(v["version"],v["current"]) for v in set_history]==[(1,False),(2,True)]
        accepted_after_change=must(api,"viewer","GET",f"{p}/findings/{fid}/acceptances")["items"]
        old_acceptance=next(v for v in accepted_after_change if str(v["id"])==str(acceptance_id))
        assert old_acceptance["current"] is False
        rec2["account_review"]={"reviewer":"owner","author":"editor","both_synthetic_test_accounts":True,
                                 "review_id":review_id,"acceptance_id":acceptance_id,
                                 "initial_evidence_set_version":1,"changed_evidence_set_version":2,
                                 "acceptance_current_after_change":old_acceptance["current"]}
        q=projects["B"][0]
        must(api,"viewer","GET",f"{q}/research-executions/{first['id']}",expected=404)
        must(api,"outside","GET",f"{p}/research-executions/{first['id']}",expected=403)
        must(api,"owner","PUT",p+"/research-tool-grants",{"tool":"a-export-v1","actor":"editor","enabled":False},204)
        must(api,"editor","POST",p+"/research-executions",dict(run_id=str(rec1["receipt"]["run_id"]),tool="a-export-v1",request_key="a1",timeout_ms=10000),403)
    assert sql("SELECT count(*) FROM coreb_invocations")=="0"
    coverage_evidence={
        "A4":{"driver":"integration/core_r1_faults.py","log":"docs/verification/core-r1/fixture-faults.log",
              "cases":["cancel","revoke_regrant","timeout","terminal_audit_failure","hard_kill_recovery","same_id_replay_no_products"]},
        "B4":{"tests":"internal/r1fixture/fixture_test.go",
              "cases":["malformed_elf","unregistered_digest","invalid_tool","oversize_input","timeout_reap","path_replacement_pin"]},
    }
    save_json(out/"slices.json",{"model_invocations":0,"records":records,"a_negative_controls":a_negative_controls,
        "pre_registered":{"projects":{label:{"project":projects[label][0],"protocol":objectives[label]["protocol"],
        "goal_id":objectives[label]["goal"]["id"],"conclusion_id":objectives[label]["conclusion"]["id"]} for label in ("A","B")},
        "elf_reference_sha256":elf_reference_sha256,"elf_program_sha256":elf_reference["program_sha256"]},
        "account_review":{"submitter":"editor","reviewer":"owner","both_synthetic_test_accounts":True,
        "evidence_set_change_invalidated_acceptance":True},"coverage_evidence":coverage_evidence,
        "input_count_sealed":True,"synthetic_identities":True,"independent_human_signoff":None,"internal_algorithm":"undetermined"})
    backup=tmp/"r1-pair"
    blob_backup.backup(dsn,blob_dir,backup)
    sql("CREATE DATABASE r1_restored")
    restored=dsn.replace("dbname=postgres","dbname=r1_restored")
    destination=tmp/"restored-blobs"
    blob_backup.restore(restored,backup,destination)
    verified_objects={}
    with service(binary,dict(env,AEGIS_DSN=restored,AEGIS_BLOB_DIR=str(destination))) as url:
        api=Client(url,tokens)
        for rec in records:
            got=must(api,"viewer","GET",f"{rec['project']}/research-executions/{rec['receipt']['execution_id']}")
            assert got==rec["receipt"]
            if "precise_links" in rec:
                path = f"{rec['project']}/research-executions/{got['execution_id']}/output-evidence"
                assert must(api,"viewer","GET",path) == rec["precise_links"]
            if "retest_record" in rec:
                row = rec["retest_record"]
                path = f"{rec['project']}/research/findings/{row['finding_id']}/retests"
                restored_rows = must(api,"viewer","GET",path)["items"]
                assert [r for r in restored_rows if r["id"] == row["id"]] == [row]
                acceptance_rows = must(api,"viewer","GET",f"{rec['project']}/findings/{row['finding_id']}/acceptances")["items"]
                assert any(r["id"] == rec["account_review"]["acceptance_id"] and r["current"] is False for r in acceptance_rows)
            for input_ref in rec["inputs"]:
                content=raw(api,"viewer","GET",f"{rec['project']}/artifacts/{input_ref['id']}/versions/{input_ref['version']}/content")
                stored_input=next(m for m in got["input_members"] if m["role"]==input_ref["role"] and
                                  str(m["artifact_id"])==str(input_ref["id"]) and m["artifact_version"]==input_ref["version"])
                assert len(content)==stored_input["byte_length"] and sha(content)==input_ref["sha256"]
                verified_objects.setdefault(input_ref["sha256"],content)
            for output_ref in got["output_members"]:
                content=raw(api,"viewer","GET",f"{rec['project']}/artifacts/{output_ref['artifact_id']}/versions/{output_ref['artifact_version']}/content")
                assert len(content)==output_ref["byte_length"] and sha(content)==output_ref["sha256"]
                assert content.decode()==rec["output"][output_ref["role"]]
                verified_objects.setdefault(output_ref["sha256"],content)
    archive=out/"fixture-objects.zip"
    with zipfile.ZipFile(archive,"w",compression=zipfile.ZIP_DEFLATED) as bundle:
        for digest,content in sorted(verified_objects.items()):
            assert sha(content)==digest
            entry = zipfile.ZipInfo(f"objects/{digest}", date_time=(1980,1,1,0,0,0))
            entry.compress_type = zipfile.ZIP_DEFLATED
            entry.external_attr = 0o100644 << 16
            bundle.writestr(entry,content)
    print(f"PASS {len(records)} fixture executions; raw outputs and exact bindings in independent DB/Blob restore; A1 fails/A2 conforms; retest leaves Candidate unchanged; separate test-account acceptance invalidated on evidence change; B invalid nonzero. Independent human signatures: 0.")


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--out",type=Path,required=True)
    out=parser.parse_args().out
    out.mkdir(exist_ok=True,parents=True)
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, database(Path(folder)) as (dsn,sql,_):
        exercise(Path(folder),dsn,sql,out)
