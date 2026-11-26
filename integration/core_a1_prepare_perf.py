"""Counterbalanced prepare-only HTTP timing on the frozen 10k Core-A corpus."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import gzip
import json
import math
import platform
import random
import subprocess
import tempfile
import time
from pathlib import Path

from acceptance import ROOT
from context_core_a_benchmark_v2 import build_dataset_v2
from context_core_a_resources import (Sampler, build_environment, diff_stats, private_database,
                                      stats_snapshot, tracked_service)

BASE = ROOT / "docs/verification/core-a1"
SIZE = 10000


def quantiles(rows):
    times = sorted(row["ms"] for row in rows)
    return {f"p{q}_ms":times[math.ceil(len(times)*q/100)-1] for q in (50,95,99)}


def run_cell(base, token, project, policy, clients, round_no, inputs):
    from core_a1_ablation import api

    def submit(entry):
        i,q = entry
        start = time.perf_counter_ns()
        result = {"query_id": q["id"], "index": i}
        payload = {"contract_version":1, "request_key":f"perf-{policy}-{clients}-{round_no}-{i}",
                   "query":q["terms"], "purpose":"document_check", "source_refs":[],
                   "retrieval_policy_version":policy, "model_profile_ref":{"key":"mock-doc","version":1}}
        try:
            receipt = api(base, token, "POST", "/"+project+"/context-snapshots", payload, expected=(201,))
            result["ms"] = (time.perf_counter_ns()-start)/1e6
            b = receipt["budget"]
            result.update(id=receipt["id"], selected=receipt["selected_count"],
                          valid=receipt["state"]=="ready" and receipt.get("retrieval_policy_version",1)==policy
                          and b["input_tokens"]+b["output_reserve"]+b["safety_margin"]<=b["window"])
        except Exception as exc:
            result.update(ms=(time.perf_counter_ns()-start)/1e6,valid=False,error=str(exc))
        return result
    start=time.perf_counter()
    with ThreadPoolExecutor(max_workers=clients) as pool:
        samples=list(pool.map(submit,enumerate(inputs)))
    return samples,time.perf_counter()-start


def main(with_sources=False):
    from core_a1_ablation import load_fixture, run_cell as run_read_cell

    out=BASE/("full-read-retest" if with_sources else "prepare-perf")
    out.mkdir(parents=True,exist_ok=True)
    summary={"benchmark":("POST plus all source pages and client provenance validation" if with_sources else "POST through parsed receipt"),
             "materials":SIZE,
             "quantile":"nearest rank, includes failed attempts",
             "order":"rounds rotate 1/2/3, 2/3/1, 3/1/2 at every concurrency; shared immutable corpus",
             "warmth":"one unmeasured request per policy before rounds; OS cache retained",
             "started_utc":datetime.now(timezone.utc).isoformat(),"linux":platform.release(),
             "go":subprocess.check_output(["go","version"],text=True).strip(),
             "cpu":next(line.split(":",1)[1].strip() for line in Path("/proc/cpuinfo").read_text().splitlines()
                        if line.startswith("model name")),"cells":[]}
    docs,edges,questions=build_dataset_v2(SIZE)
    with tempfile.TemporaryDirectory(prefix="aegis-prepare-perf-",dir="/tmp") as root:
        tmp=Path(root)
        with private_database(tmp) as (dsn,sql,_,_,pid_path):
            binary,env,tokens=build_environment(tmp,dsn)
            sql("CREATE EXTENSION pg_stat_statements")
            summary["postgres"]=sql("SHOW server_version")
            with tracked_service(binary,env) as (base,pid):
                token=tokens["owner"]
                project,idmap,documents,counts=load_fixture(sql,token,base,SIZE,docs,edges)
                summary["fixture_counts"]=counts
                for policy in (1,2,3):
                    warm,_=run_cell(base,token,project,policy,1,0,questions[:1])
                    assert all(row["valid"] for row in warm),warm
                for clients in (1,4,8):
                    for r in (1,2,3):
                        seq=[questions[i%len(questions)] for i in range(100)]
                        random.Random(90210+SIZE+clients*100+r).shuffle(seq)
                        for policy in [(r+i-1)%3+1 for i in range(3)]:
                            stats=stats_snapshot(sql)
                            sampler=Sampler({"go":pid,"pg":int(pid_path.read_text().splitlines()[0])})
                            sampler.start()
                            try:
                                if with_sources:
                                    batch,elapsed=run_read_cell(base,token,project,SIZE,policy,clients,r,seq,idmap,documents)
                                    rows=[{"query_id":x["query_id"],"key":x["request_key"],"ms":x["post_and_sources_ms"],
                                           "post_ms":x["post_ms"],"source_pages":x.get("alias_pages"),
                                           "valid":x["state"]=="ready" and not any(x.get(k,0) for k in (
                                               "budget_violation","project_leaks","wrong_source_or_version",
                                               "alias_unmapped_count","forbidden_cross_project_hits"))} for x in batch]
                                else:
                                    rows,elapsed=run_cell(base,token,project,policy,clients,r,seq)
                            finally:
                                resources=sampler.finish()
                            raw_file=f"c{clients}-r{r}-p{policy}.json.gz"
                            (out/raw_file).write_bytes(gzip.compress(json.dumps(rows,separators=(",",":")).encode(),mtime=0))
                            cell={"concurrency":clients,"round":r,"policy":policy,"count":len(rows),
                                  "failed":sum(not row["valid"] for row in rows),"elapsed_s":elapsed,
                                  "qps":len(rows)/elapsed,**quantiles(rows),"resources":resources,
                                  "pg":diff_stats(stats,stats_snapshot(sql)),"samples":raw_file}
                            summary["cells"].append(cell)
                            summary["complete"]=len(summary["cells"])==27
                            summary["last_cell_utc"]=datetime.now(timezone.utc).isoformat()
                            target=out/"summary.json"
                            scratch=target.with_suffix(".tmp")
                            scratch.write_text(json.dumps(summary,indent=2)+"\n")
                            scratch.replace(target)
                            print(f"C{clients} R{r} P{policy} {len(rows)} requests; errors={cell['failed']}",flush=True)


def summarize(out):
    summary=json.loads((out/"summary.json").read_bytes())
    if not summary["complete"] or len(summary["cells"])!=27:
        raise ValueError("All 27 cells are needed for the pooled results")
    policies=[]
    for policy in (1,2,3):
        cells=[c for c in summary["cells"] if c["policy"]==policy]
        samples=[row for c in cells for row in json.loads(gzip.decompress((out/c["samples"]).read_bytes()))]
        assert len(samples)==900
        policies.append({"policy":policy, "requests":len(samples), "failures":sum(not x["valid"] for x in samples),
            **quantiles(samples),"throughput_qps":len(samples)/sum(c["elapsed_s"] for c in cells),
            "peak_go_rss_mib":max(c["resources"]["go"]["peak_rss_bytes_sum"] for c in cells)/2**20,
            "peak_pg_tree_rss_mib":max(c["resources"]["pg"]["peak_rss_bytes_sum"] for c in cells)/2**20,
            "pg_per_request":{key:sum(c["pg"][key] for c in cells)/len(samples) for key in (
                "sql_calls","total_exec_time_ms","shared_blks_hit","shared_blks_read")}})
    result={"target":summary["benchmark"],"policies":policies,"method":"nearest-rank pooled latencies; requests / total cell wall time; maximum per-cell sampled RSS"}
    (out/"pooled.json").write_text(json.dumps(result,indent=2)+"\n")


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--with-sources",action="store_true")
    parser.add_argument("--summarize-only",action="store_true")
    args=parser.parse_args()
    if not args.summarize_only:
        main(args.with_sources)
    summarize(BASE/("full-read-retest" if args.with_sources else "prepare-perf"))
