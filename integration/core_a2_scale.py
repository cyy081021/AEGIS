"""Regression on the disclosed 10k corpus at identical question/request scheduling."""
import gzip
import json
import tempfile
import time
from pathlib import Path
from acceptance import ROOT
from core_a1_ablation import load_fixture, run_cell
from context_core_a_resources import build_environment, private_database, tracked_service
from context_core_a_benchmark_v2 import build_dataset_v2

OUT = ROOT / "docs/verification/core-a2/scale"
if __name__ == "__main__":
    OUT.mkdir(parents=True,exist_ok=True)
    docs, edges, questions=build_dataset_v2(10000)
    summary={}
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, private_database(Path(folder)) as (dsn,sql,*_):
        binary,env,tokens=build_environment(Path(folder),dsn)
        with tracked_service(binary,env) as (base,_):
            start=time.monotonic()
            project,idmap,byref,counts=load_fixture(sql,tokens["owner"],base,10000,docs,edges)
            summary["fixture"]={**counts,"load_seconds":time.monotonic()-start,
                                "v8_feature_table_and_indexes_bytes":int(sql("SELECT pg_total_relation_size('context_search_chunks')"))}
            for p in (3,4,5):
                rows,wall=run_cell(base,tokens["owner"],project,10000,p,4,1,questions,idmap,byref)
                (OUT/f"p{p}.json.gz").write_bytes(gzip.compress(json.dumps(rows,ensure_ascii=False).encode(),mtime=0))
                summary[str(p)]={"questions":len(rows),"units":sum(r["required_count"] for r in rows),
                                 "omitted":sum(r["required_omitted"] for r in rows),
                                 "errors":sum(r["state"]!="ready" for r in rows),"wall_seconds":wall,
                                 "reference_failures":sum(sum(r.get(k,0) for k in ("wrong_source_or_version","project_leaks","budget_violation","alias_unmapped_count")) for r in rows)}
                (OUT/"summary.json").write_text(json.dumps(summary,indent=2)+"\n")
                print(p,summary[str(p)],flush=True)
