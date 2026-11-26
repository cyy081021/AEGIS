"""Measure authenticated G7 reads at growing duplicate-heavy material counts.

Fixture loading copies a real embedding only between byte-identical bodies. The
latency excludes fixture creation and includes real query encoding and audit.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
import gzip
import json
import math
import os
from pathlib import Path
import platform
import tempfile
import time

from acceptance import ROOT, database
from core_a3_encoder_fixture import encoder
from http_fixture import Client, must
import runtime_v030 as local


def benchmark(tmp, dsn, sql, url, count, output):
    binary, env, tokens = local.setup(tmp, dsn)
    env["AEGIS_EMBEDDING_URL"] = url
    data = {"samples_per_round": count, "cpu": platform.machine(), "kernel": platform.release(),
            "postgres": sql("SHOW server_version"), "clock_ticks": os.sysconf("SC_CLK_TCK"),
            "dataset": "one exact answer plus repeated byte-identical unrelated documents", "cells": []}
    with local.running_service(binary, env) as (origin, proc), gzip.open(output.with_suffix(".traces.jsonl.gz"), "wt",encoding="utf-8") as trace:
        api = Client(origin, tokens)
        project = must(api, "owner", "POST", "", {"name":"Capacity"}, 201)["id"]
        root = "/" + str(project)
        bodies = ["How do calendar reminders export a meeting as an ICS file?",
                  "A drawing tablet adjusts brush stroke opacity and blends watercolor pigments."]
        mids = []
        for n, body in enumerate(bodies):
            mid = must(api,"owner","POST",root+"/materials",{"name":"Handbook "+str(n),"body":body},201)["id"]
            must(api,"owner","POST",root+"/semantic-index",dict(material_id=mid,family=str(n),edition="1",language="en",current=True))
            mids.append(mid)
        def one(index):
            start = time.perf_counter()
            try:
                ans = must(api,"owner","POST",root+"/semantic-searches",{"query":bodies[0]},201)
                selected = [r["material_id"] for r in ans["items"] if r["selected"]]
                return dict(i=index,ms=(time.perf_counter()-start)*1000,selected=selected,
                            candidates=[(h["material_id"],h["reason"]) for h in ans["items"]],indexed=ans["indexed_materials"],used=ans["used"],correct=selected==mids[:1] and ans["indexed_materials"]==size)
            except Exception as exc:
                return dict(i=index,ms=(time.perf_counter()-start)*1000,error=str(exc),correct=False)

        def ticks():
            fields=Path(f"/proc/{proc.pid}/stat").read_text().split()
            return int(fields[13])+int(fields[14])
        def db_reads():
            return [int(x) for x in sql("SELECT blks_read,blks_hit,tup_returned FROM pg_stat_database WHERE datname=current_database()").split("|")]
        previous=2
        for size in (100,1000,10000):
            # A private disposable fixture uses the normal DB triggers for every material.
            sql(f"""WITH copies AS (INSERT INTO materials(project_id,name,body)
                  SELECT m.project_id,'Training copy '||i,m.body FROM materials m,
                  generate_series({previous+1},{size}) i WHERE m.id={mids[1]} RETURNING id)
                  INSERT INTO semantic_materials SELECT s.project_id,c.id,s.model,s.family,s.edition,s.language,
                  s.current_edition,s.digest,s.windows FROM copies c,semantic_materials s WHERE s.material_id={mids[1]}""")
            sql("ANALYZE materials; ANALYZE semantic_materials; ANALYZE context_search_chunks")
            previous=size
            cold=one(-1)
            for concurrency in (1,4,8):
                for trial in range(3):
                    pg_start=db_reads()
                    t0=time.perf_counter()
                    cpu=ticks()
                    with ThreadPoolExecutor(concurrency) as workers:
                        samples=list(workers.map(one,range(count)))
                    wall=time.perf_counter()-t0
                    times=sorted(r["ms"] for r in samples)
                    rss=next(x for x in Path(f"/proc/{proc.pid}/status").read_text().splitlines() if x.startswith("VmHWM:"))
                    cell=dict(size=size,concurrency=concurrency,trial=trial+1,first_after_load=cold,
                              go_cpu_ticks=ticks()-cpu,go_process_peak_kib=int(rss.split()[1]),
                              wall_s=wall,ops_per_s=count/wall,samples=samples,
                              **{f"p{k}_ms":times[math.ceil(k*len(times)/100)-1] for k in (50,95,99)})
                    cell["database_counter_delta"]=[end-start for start,end in zip(pg_start,db_reads())]
                    for sample in samples:
                        record=dict(size=size,concurrency=concurrency,trial=trial+1,**sample)
                        trace.write(json.dumps(record)+"\n")
                        sample.pop("candidates",None)
                    data["cells"].append(cell)
                    output.write_text(json.dumps(data,indent=2)+"\n")
                print("finished",size,concurrency,flush=True)
    assert all(r["correct"] for c in data["cells"] for r in c["samples"])


if __name__=="__main__":
    ap=argparse.ArgumentParser()
    ap.add_argument("--samples",type=int,default=100)
    ap.add_argument("--out",type=Path,required=True)
    args=ap.parse_args()
    if args.samples<1:
        ap.error("--samples must be positive")
    with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,sql,_),encoder() as url:
        benchmark(Path(folder),dsn,sql,url,args.samples,args.out)
