"""Single-client C.1 platform benchmark on disposable PostgreSQL and a pinned native model."""
import argparse
import hashlib
from datetime import datetime, timezone
import json
import math
import os
from pathlib import Path
import platform
import subprocess
import tempfile
import time

from acceptance import ROOT
from agent_local_model import local_server
from agent_v040 import permission
from context_core_a_resources import Sampler, private_database, tracked_service
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_slices import upload
from http_fixture import Client, must
from research_acceptance import BODY, environment, prepare

BLOCKS = 3
REPETITIONS = 4
CASES = ("required_fits", "optional_overflow", "required_overflow", "optional_metadata_omitted")
QUESTION = "Which format does source 1 say the manual supports? Cite source 1."


def summary(values, latency=True):
    xs = sorted(values)
    out = {"n": len(xs)}
    for p in (50, 95, 99):
        out[f"p{p}"] = xs[math.ceil(p*len(xs)/100)-1]
    if latency:
        out["operations_per_active_second"] = 1_000_000*len(xs)/sum(xs)
    return out


def insert_stats(sql):
    stmt = """SELECT coalesce(json_agg(s),'[]') FROM (
      SELECT CASE WHEN starts_with(query,'INSERT INTO coreb_invocations(') THEN 'invocation' ELSE 'binding' END AS kind,
        sum(calls) AS calls,sum(total_exec_time) AS ms,sum(wal_bytes) AS wal_bytes,sum(shared_blks_hit) AS block_hits
      FROM pg_stat_statements WHERE dbid=(SELECT oid FROM pg_database WHERE datname=current_database())
        AND (starts_with(query,'INSERT INTO coreb_invocations(') OR starts_with(query,'INSERT INTO fixed_context_invocations('))
      GROUP BY kind) s"""
    return {v["kind"]:v for v in json.loads(sql(stmt))}


def measured(f):
    started = time.perf_counter_ns()
    result = f()
    return result, (time.perf_counter_ns()-started)/1_000


def child_pid(exe):
    path=Path(f"/proc/self/task/{os.getpid()}/children")
    for value in path.read_text().split():
        try:
            if Path(f"/proc/{value}/exe").samefile(exe): return int(value)
        except FileNotFoundError:
            pass
    raise RuntimeError("native server process not found among fixture children")


def verify_ranges(messages, plan, originals):
    """Match actual message text to original half-open byte ranges, hashes and renumbered citations."""
    selected={}
    for message in messages:
        if message["role"] != "user":
            continue
        try:
            part=json.loads(message["content"])
        except ValueError:
            continue
        if isinstance(part,dict) and "snapshot_ordinal" in part:
            assert part["snapshot_ordinal"] not in selected
            selected[part["snapshot_ordinal"]]=part
    for index, choice in enumerate(plan,1):
        if choice["status"]=="omitted_optional_budget":
            assert index not in selected and not choice.get("citation_index") and not choice["required"]
            continue
        source=selected[index]
        assert source["role"]==choice["role"] and source["citation_index"]==choice["citation_index"]
        if choice["representation"]=="metadata":
            assert "content" not in source and "range" not in source
            continue
        data=originals[source["role"]]
        before=choice["original_range"]
        span=choice["retained_range"]
        assert before["start"]==span["start"] and span["end"]<=before["end"]
        content=data[span["start"]:span["end"]]
        assert content==source["content"].encode() and source["range"]==span
        assert source["excerpt_sha256"]==choice["retained_excerpt_sha256"]==hashlib.sha256(content).hexdigest()
        assert choice["original_excerpt_sha256"]==hashlib.sha256(data[before["start"]:before["end"]]).hexdigest()
        assert source["original_sha256"]==hashlib.sha256(data).hexdigest()
        assert choice["retained_excerpt_bytes"]==len(content)
        if choice["required"]: assert span==before


def exercise(tmp, dsn, sql, postmaster, endpoint, server, model):
    result = {"started_utc":datetime.now(timezone.utc).isoformat(),
              "single_client":True,"blocks":BLOCKS,"repetitions_per_case_per_block":REPETITIONS,
              "methods":{
                  "freeze_us":"Monotonic HTTP POST through first response and JSON decode; fresh snapshot, immutable source membership and audit committed. Each request uses a distinct same-size UTF-8 byte range. Disk reads verify the complete 1.3 MB object.",
                  "selection_us":"Go production prepareTurn only; source binding and manifest resolution before timer. Includes DB question/history read, selection, exact template/tokenizer call(s), serialization, hashing and budget decision. No invocation INSERT or generation in this measurement.",
                  "admission_us":"Public POST /conversations through full reply; includes fixed-source verification, PG history, exact token budget, invocation/binding INSERT, audit and COMMIT. Background model generation can overlap this interval.",
                  "terminal_us":"Same public POST start through terminal HTTP ledger read; includes native generation on accepted requests and polling at 35ms.",
                  "insert_us":"PostgreSQL pg_stat_statements total_exec_time per-call delta on the actual production invocation INSERT and FK binding INSERT; both must have exactly one call. Excludes parse/plan, network, other SQL and transaction COMMIT.",
                  "rss":"Visible /proc process-tree VmRSS sum sampled during each block every ~2 ms plus sampling time. Shared pages may be counted repeatedly. PG includes fixture introspection. Go test harness allocated bytes/live heap reported per prepareTurn. Per-statement PG RSS cannot be isolated.",
                  "stats":"Nearest rank. Operations per active second = n / cumulative duration of this measured operation, not concurrent service capacity. Warm filesystem caches; no cache reset. First measurements retained. Budget cases rotated every repetition. Short runs support no trend inference."
              }}
    conf=write_contract(tmp/"deployment.json",endpoint,server,model,reserve=128,margin=64)
    deployment=json.loads(conf.read_bytes())
    result["environment"]={"os":platform.platform(),"cpu":next(x.split(":",1)[1].strip() for x in Path("/proc/cpuinfo").read_text().splitlines() if x.startswith("model name")),
                           "go":subprocess.check_output(["go","version"],text=True).strip(),
                           "postgres":sql("SHOW server_version"),"go_max_procs_env":os.getenv("GOMAXPROCS"),
                           "llama_threads":4,"llama_slots":1,
                           "deployment":{k:v for k,v in deployment.items() if k!="model_path"}}
    exe,env,tokens=environment(tmp,dsn)
    sql("CREATE EXTENSION pg_stat_statements")
    blobdir=tmp/"blobs"
    blobdir.mkdir(mode=0o700)
    env.update(AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID=ALIAS,AEGIS_MODEL_CAPACITY_FILE=str(conf),AEGIS_BLOB_DIR=str(blobdir))
    with tracked_service(exe,env) as (url,pid):
        roots={"service":pid,"postgres":int(postmaster.read_text().splitlines()[0]),"native_model":child_pid(server)}
        api=Client(url,tokens)
        v2=Client(url.replace("/v1/projects","/v2/projects"),tokens)
        p,mid,_=prepare(api)
        def material(name,body):
            return must(api,"editor","POST",p+"/materials",{"name":name,"body":body.decode()},201)["id"]
        def freeze(sources, optional=()):
            return must(v2,"editor","POST",p+"/fixed-context-snapshots",
                        dict(contract_version=2,sources=sources,optional_source_roles=list(optional)),201)
        for key in ("model.invoke@1","words@1"):
            permission(api,p,key,True)
        base=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
        cfg=dict(base,provider="local",model=ALIAS,budget=64000,system="Use source 1 to identify the format and cite it.",
                 goal="Identify the document format.")
        must(api,"owner","POST",p+"/agent-configs",dict(profile="c1-bench",config=cfg),201)
        manifest=must(api,"owner","POST",p+"/agent-manifests",dict(contract_version=2,result_profile="archive-draft",
                      profile="c1-bench",version=1,request_key="publish"),201)
        large=(b"Reading note for the workbench.\n"*42000)
        doc_data=large[:2048]
        brief=material("Short manual",doc_data)
        disk=upload(api,p,mid,"disk","disk-manual",large)["id"]
        doc=pin("material",mid,"manual",BODY)
        long=b" x"*4500
        extra=pin("material",material("Large appendix",long),"appendix",long)
        near=BODY + b" x"*3495
        near_pin=pin("material",material("Capacity boundary manual",near),"manual",near)
        meta={k:v for k,v in extra.items() if k not in ("range","excerpt_sha256")}
        meta.update(role="metadata",representation="metadata")
        snapshots={CASES[0]:freeze([doc]),CASES[1]:freeze([doc,extra],["appendix"]),CASES[2]:freeze([doc,extra]),CASES[3]:freeze([near_pin,meta],["metadata"])}
        freeze_rows, http_rows, resource_rows = [], [], []
        result["input_bytes"]={"disk_artifact":len(large),"postgres_material_body":len(doc_data),"optional_or_required_appendix":len(long)}
        conversation_id=None
        for block in range(BLOCKS):
            for operation in ("freeze","admission"):
                watcher=Sampler(roots)
                watcher.start()
                try:
                    for rep in range(REPETITIONS):
                        if operation=="freeze":
                            paths=[("material",brief,doc_data),("artifact",disk,large)]
                            if (rep+block)%2:paths.reverse()
                            for kind,ident,data in paths:
                                start=block*REPETITIONS+rep
                                item=pin(kind,ident,"section",data,span=(start,start+80))
                                snap,us=measured(lambda:freeze([item]))
                                assert snap["fixed_sources"][0]["content"].encode()==data[start:start+80]
                                freeze_rows.append({"block":block+1,"trial":rep+1,"case":kind,"id":snap["id"],"duration_us":us})
                            continue
                        for j in range(len(CASES)):
                            case=CASES[(j+rep+block)%len(CASES)]
                            before=insert_stats(sql)
                            req=dict(manifest={"id":manifest["id"],"version":1}, context_snapshot_id=snapshots[case]["id"],
                                     message=QUESTION,request_key=f"bench-{block}-{rep}-{case}")
                            start=time.perf_counter_ns()
                            turn,admit_us=measured(lambda:must(api,"editor","POST",p+"/conversations",req,201))
                            expected={"input_rejected"} if case=="required_overflow" else {"succeeded","invalid_output"}
                            ledger=completion(api,p,turn,expected)
                            terminal_us=(time.perf_counter_ns()-start)/1000
                            after=insert_stats(sql)
                            delta={}
                            for kind in ("invocation","binding"):
                                d={k:after[kind][k]-before.get(kind,{}).get(k,0) for k in ("calls","ms","wal_bytes","block_hits")}
                                assert d["calls"]==1,(kind,d)
                                delta[kind]=d
                            budget=ledger["budget_plan"]
                            required=near if case=="optional_metadata_omitted" else BODY
                            assert budget[0]["required"] and budget[0]["retained_excerpt_bytes"]==len(required)
                            verify_ranges(ledger["effective_messages"], budget, {"manual":required,"appendix":long})
                            if case=="optional_overflow":
                                assert len(budget)==2 and not budget[1]["required"] and 0<budget[1]["retained_excerpt_bytes"]<len(long) and budget[1]["status"]=="shortened_optional_budget"
                            if case=="optional_metadata_omitted":
                                assert len(budget)==2 and budget[1]["status"]=="omitted_optional_budget"
                            if case=="required_overflow":
                                assert ledger["capacity_status"]=="budget_exceeded" and not ledger.get("wire_request_sha256")
                                assert budget[1]["required"] and budget[1]["retained_excerpt_bytes"]==len(long)
                            else:
                                assert ledger["provider_prompt_tokens"]==ledger["capacity"]["input_tokens"] and ledger["wire_request_sha256"]
                                conversation_id=turn["id"]
                            http_rows.append(dict(block=block+1,trial=rep+1,case=case,admission_us=admit_us,terminal_us=terminal_us,
                                                  pg_insert=delta,invocation_id=ledger["id"],state=ledger["state"],input_tokens=ledger["capacity"]["input_tokens"],
                                                  wire_sha256=ledger.get("wire_request_sha256"),budget_plan=budget,
                                                  invalid_raw=ledger.get("raw_result") if ledger["state"]=="invalid_output" else None))
                finally:
                    resource_rows.append(dict(block=block+1,stage=operation,processes=watcher.finish()))
        assert len(set(r["id"] for r in freeze_rows))==len(freeze_rows)
        assert sql("SELECT count(*) FROM coreb_invocations")==str(len(http_rows))
        assert sql("SELECT count(*) FROM fixed_context_invocations")==str(len(http_rows))
        plan={"DSN":dsn,"Config":str(conf),"Endpoint":endpoint,"Output":str(tmp/"select.json"),"Project":int(p[1:]),
              "Manifest":manifest["id"],"Conversation":conversation_id,"Blocks":BLOCKS,"Repetitions":REPETITIONS,
              "Cases":[{"Name":name,"Snapshot":snapshots[name]["id"],"ExpectedState":"input_rejected" if name=="required_overflow" else "accepted"} for name in CASES]}
        target=tmp/"select-plan.json"
        target.write_text(json.dumps(plan),encoding="utf-8")
        subprocess.run(["go","test","-run","^TestNativeBudgetSelectionBenchmark$","-count=1","./internal/coreb"],
                       cwd=ROOT,env=dict(os.environ,AEGIS_C1_SELECTION_BENCH=str(target)),check=True)
        select_rows=json.loads((tmp/"select.json").read_bytes())
        assert len(select_rows)==len(http_rows)
        result.update(freeze_trials=freeze_rows,selection_trials=select_rows,admission_trials=http_rows,block_resources=resource_rows)
        result["summary"]={
            "freeze_us":{k:summary([r["duration_us"] for r in freeze_rows if r["case"]==k]) for k in ("material","artifact")},
            "selection_us":{k:summary([r["duration_us"] for r in select_rows if r["case"]==k]) for k in CASES},
            "selection_allocated_bytes":{k:summary([r["allocated_bytes"] for r in select_rows if r["case"]==k],False) for k in CASES},
            "http_admission_us":{k:summary([r["admission_us"] for r in http_rows if r["case"]==k]) for k in CASES},
            "http_terminal_us":{k:summary([r["terminal_us"] for r in http_rows if r["case"]==k]) for k in CASES},
            "terminal_outcomes":{k:{state:sum(r["case"]==k and r["state"]==state for r in http_rows) for state in ("succeeded","invalid_output","input_rejected")} for k in CASES},
            "pg_insert_us":{k:summary([r["pg_insert"][k]["ms"]*1000 for r in http_rows]) for k in ("invocation","binding")},
        }
    # Separate, untimed real receiver observation. The platform timing above uses
    # the direct model endpoint exactly as in the earlier whole-span benchmark.
    with recording_relay(endpoint) as (relay,calls,_,_), tracked_service(exe,dict(env,AEGIS_MODEL_ENDPOINT=relay)) as (url,_):
        api=Client(url,tokens)
        v2=Client(url.replace("/v1/projects","/v2/projects"),tokens)
        prefix=b"Experiment appendix: "
        # The halfway byte is inside this 4-byte code point. Nonzero original start.
        unicode_full=prefix+long[:4498]+bytes.fromhex("f09f9782")+long[4502:]
        uid=material("Unicode appendix",unicode_full)
        unicode_pin=pin("material",uid,"appendix",unicode_full,span=(len(prefix),len(unicode_full)))
        partial=freeze([doc,unicode_pin],["appendix"])
        receiver=[]
        for case,snapshot,originals in (("unicode_partial",partial,{"manual":BODY,"appendix":unicode_full}),
                                      ("whole_metadata_omitted",snapshots[CASES[3]],{"manual":near})):
            req=dict(manifest={"id":manifest["id"],"version":1},context_snapshot_id=snapshot["id"],message=QUESTION,request_key="wire-"+case)
            before=len(calls)
            turn=must(api,"editor","POST",p+"/conversations",req,201)
            ledger=completion(api,p,turn,{"succeeded","invalid_output"})
            assert len(calls)==before+1
            raw=calls[-1]
            wire=json.loads(raw["request_utf8"])
            assert json.loads(raw["response_utf8"])["usage"]["prompt_tokens"]==ledger["capacity"]["input_tokens"]
            assert raw["request_sha256"]==ledger["wire_request_sha256"]
            assert wire["messages"]==ledger["effective_messages"]
            verify_ranges(wire["messages"],ledger["budget_plan"],originals)
            if case=="unicode_partial": assert ledger["budget_plan"][1]["status"]=="shortened_optional_budget"
            else: assert ledger["budget_plan"][1]["status"]=="omitted_optional_budget"
            receiver.append(dict(case=case,state=ledger["state"],wire=raw,budget_plan=ledger["budget_plan"],snapshot_digest=snapshot["digest"]))
        result["untimed_wire_probes"]=receiver
        return result


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    for flag in ("server","model","out"):parser.add_argument("--"+flag,type=Path,required=True)
    args=parser.parse_args()
    server,model=args.server.resolve(),args.model.resolve()
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, private_database(Path(folder)) as (dsn,sql,_,_,pid), local_server(server,model) as chat:
        out=exercise(Path(folder),dsn,sql,pid,chat,server,model)
    args.out.parent.mkdir(parents=True,exist_ok=True)
    args.out.write_text(json.dumps(out,indent=2,ensure_ascii=False)+"\n",encoding="utf-8")
    print("PASS 3 blocks, 24 fresh snapshots, 48 budget selections, 48 real admissions and both PG INSERT counters; exact clipped Unicode/omitted-metadata wire probes")
