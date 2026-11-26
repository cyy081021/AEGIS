"""Measure authenticated G8 search, selected-source freeze and exact readback.

Uses the A.3 capacity fixture (byte-identical background, one real embedding per
unique body). Each trial restarts the Go process and PostgreSQL. OS and encoder
caches are retained. No model generation, Tensor inference besides embedding,
or external service. Failures stay in traces and in measured request counts.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import gzip
import json
import math
import os
from pathlib import Path
import platform
import tempfile
import time

from acceptance import database, run
from core_a3_encoder_fixture import encoder
from core_c1_joint import pin
from context_core_a_resources import tracked_service
from http_fixture import Client, must
from runtime_v030 import setup

BODIES = ["How do calendar reminders export a meeting as an ICS file?",
          "A drawing tablet adjusts brush stroke opacity and blends watercolor pigments."]
CLOCK_TICKS = os.sysconf("SC_CLK_TCK")


def now():
    return datetime.now(timezone.utc).isoformat()


def measure(callback):
    start = time.perf_counter()
    result = callback()
    return result, (time.perf_counter() - start) * 1000


def distribution(values):
    ordered = sorted(values)
    return {"count": len(ordered), **{f"p{p}_ms": ordered[math.ceil(p * len(ordered) / 100) - 1]
                                     if ordered else None for p in (50, 95, 99)}}


def counters(pid, sql):
    proc = Path(f"/proc/{pid}")
    stat = (proc/"stat").read_text().split()
    rss = next(x for x in (proc/"status").read_text().splitlines() if x.startswith("VmHWM:"))
    pg = sql("SELECT blks_read,blks_hit,tup_returned FROM pg_stat_database WHERE datname=current_database()")
    return {"go_ticks": int(stat[13]) + int(stat[14]), "go_peak_rss_kib": int(rss.split()[1]),
            "pg": dict(zip(("blks_read","blks_hit","tup_returned"),map(int,pg.split("|"))))}


def one(api, typed, project, mid, size, index):
    start = time.perf_counter()
    root = f"/{project}"
    sample = {"index": index, "correct": False}
    try:
        req = {"query": BODIES[0], "strategy": "g8", "budget": 2048}
        search, sample["search_ms"] = measure(lambda: must(api,"owner","POST",root+"/semantic-searches",req,201))
        sample["search_id"] = search["id"]
        sample["policy"] = search["policy"]
        sample["ranked"] = [[hit["material_id"],hit["selected"],hit["reason"]] for hit in search["items"]]
        selected = [hit for hit in search["items"] if hit["selected"]]
        assert search["policy"] == "g8-parallel-passages-v1" and search["indexed_materials"] == size
        assert search["unindexed_materials"] == 0 and search["used"] <= search["budget"]
        assert len(selected) == 1 and selected[0]["material_id"] == mid
        src = pin("material", mid, "manual", BODIES[0].encode())
        hit = selected[0]
        assert hit["content"] == BODIES[0] and hit["sha256"] == src["original_sha256"]
        assert (hit["range_start"], hit["range_end"]) == (0, len(BODIES[0].encode()))
        req = {"contract_version":2,"search_id":int(search["id"]),"sources":[dict(src,origin="selected")]}
        frozen, sample["freeze_ms"] = measure(lambda: must(typed,"owner","POST",root+"/fixed-context-snapshots",req,201))
        sample["snapshot_id"] = frozen["id"]
        live, sample["read_ms"] = measure(lambda: must(typed,"owner","GET",root+f"/fixed-context-snapshots/{frozen['id']}"))
        assert live == frozen and int(live["search_id"]) == int(search["id"])
        kept = live["fixed_sources"]
        assert len(kept)==1 and kept[0]["id"] == str(mid) and kept[0]["version"] == 1
        assert kept[0]["content"] == BODIES[0] and kept[0]["original_sha256"] == src["original_sha256"]
        sample.update(correct=True, input_source_digest=kept[0]["original_sha256"], snapshot_digest=live["digest"])
    except Exception as err:
        sample["error"] = f"{type(err).__name__}: {err}"
    sample["end_to_end_ms"] = (time.perf_counter()-start)*1000
    return sample


def exercise(tmp, dsn, sql, restart, url, out, sizes, concurrencies, trials, count, completed):
    binary,env,tokens = setup(tmp,dsn)
    env["AEGIS_EMBEDDING_URL"] = url
    with tracked_service(binary,env) as (base,_):
        api = Client(base,tokens)
        p = must(api,"owner","POST","",{"name":"C.3 growing ordinary source collection"},201)["id"]
        mids = []
        for i,body in enumerate(BODIES):
            mid=must(api,"owner","POST",f"/{p}/materials",{"name":f"Handbook {i}","body":body},201)["id"]
            must(api,"owner","POST",f"/{p}/semantic-index",dict(material_id=mid,family=str(i),edition="1",language="en",current=True))
            mids.append(mid)

    out.mkdir(parents=True,exist_ok=True)
    raw_path=out/"requests.jsonl.gz"
    report = {"started":now(),"fixture":"One exact answer; one byte-identical distractor repeated. One real MiniLM window per material.",
              "bodies":BODIES,"query":BODIES[0],"budget":2048,"strategy":"g8","scale_unit":"material with exactly one indexed text block",
              "cold_definition":"first sequence after Go and PostgreSQL restart; OS file caches and resident encoder retained",
              "warm_definition":"all subsequent requests in that cell; no first-run probe in warm percentiles",
              "percentiles":"nearest rank over HTTP wall latency including queueing; throughput is completed request sequences per wall second",
              "environment":{"os":platform.platform(),"go":run(["go","version"]).stdout.strip(),"postgres":sql("SHOW server_version"),
                             "cpu":next(l.split(":",1)[1].strip() for l in Path("/proc/cpuinfo").read_text().splitlines() if l.startswith("model name")),
                             "clock_ticks":CLOCK_TICKS,"encoder":"existing local multilingual MiniLM, Windows stdio/loopback HTTP fixture",
                             "process_accounting":"Go CPU ticks / peak RSS and project-isolated PostgreSQL cumulative counters. Encoder CPU is outside these counters."},
              "cells":[]}
    previous=2
    total_bad=0
    with gzip.open(raw_path,"wt",encoding="utf8") as traces:
        for size in sizes:
            sql(f"""WITH copies AS (INSERT INTO materials(project_id,name,body)
                  SELECT m.project_id,'Training copy '||i,m.body FROM materials m,
                  generate_series({previous+1},{size}) i WHERE m.id={mids[1]} RETURNING id)
                  INSERT INTO semantic_materials SELECT s.project_id,c.id,s.model,s.family,s.edition,s.language,
                  s.current_edition,s.digest,s.windows FROM copies c,semantic_materials s WHERE s.material_id={mids[1]}""")
            sql("ANALYZE materials; ANALYZE semantic_materials; ANALYZE context_search_chunks")
            assert sql(f"SELECT count(*) FROM semantic_materials WHERE project_id={p} AND jsonb_array_length(windows)=1") == str(size)
            assert sql(f"SELECT count(*) FROM context_search_chunks WHERE project_id={p}") == str(size)
            previous=size
            for parallel in concurrencies:
                for trial in range(1,trials+1):
                    if (size, parallel, trial) in completed:
                        continue
                    restart()
                    with tracked_service(binary,env) as (base,pid):
                        api=Client(base,tokens)
                        typed=Client(base.replace("/v1/projects","/v2/projects"),tokens)
                        prefix=dict(size=size,concurrency=parallel,trial=trial)
                        cold=one(api,typed,p,mids[0],size,-1)
                        traces.write(json.dumps(dict(prefix,phase="cold",**cold))+"\n")
                        before=counters(pid,sql)
                        start=time.perf_counter()
                        with ThreadPoolExecutor(max_workers=parallel) as pool:
                            rows=list(pool.map(lambda i: one(api,typed,p,mids[0],size,i),range(count)))
                        wall=time.perf_counter()-start
                        after=counters(pid,sql)
                        for row in rows:
                            traces.write(json.dumps(dict(prefix,phase="warm",**row))+"\n")
                        failures=sum(not row["correct"] for row in rows)
                        total_bad+=failures+int(not cold["correct"])
                        cell=dict(prefix,cold=cold,warm_requests=len(rows),successful_sequences=len(rows)-failures,
                            seconds=wall,completed_per_s=len(rows)/wall,correct_per_s=(len(rows)-failures)/wall,
                            go_peak_rss_kib=after["go_peak_rss_kib"],go_cpu_seconds=(after["go_ticks"]-before["go_ticks"])/CLOCK_TICKS,
                            pg_counter_delta={key:after["pg"][key]-before["pg"][key] for key in before["pg"]},
                            warm={key:distribution([r[key] for r in rows if key in r])
                                    for key in ("end_to_end_ms","search_ms","freeze_ms","read_ms")})
                        report["cells"].append(cell)
                        (out/"summary.json").write_text(json.dumps(report,indent=2)+"\n")
                        traces.flush()
                        print(size,parallel,trial,"warm",len(rows),"bad",failures,"cold",cold["correct"],"s",round(wall,3),flush=True)
    report.update(finished=now(),total_failures=total_bad)
    (out/"summary.json").write_text(json.dumps(report,indent=2)+"\n")
    assert total_bad==0,(total_bad,"failed samples retained")


if __name__=="__main__":
    ap=argparse.ArgumentParser()
    ap.add_argument("--out",type=Path,required=True)
    ap.add_argument("--smoke",action="store_true")
    ap.add_argument("--skip-completed", type=Path, help="Prior summary whose completed trials were recovered separately")
    args=ap.parse_args()
    for name in ("requests.jsonl.gz", "summary.json"):
        if (args.out / name).exists():
            ap.error(f"refusing to overwrite {args.out / name}")
    completed = set()
    if args.skip_completed:
        prior = json.loads(args.skip_completed.read_text())
        for c in prior["cells"]:
            if c["warm_requests"] != 100:
                ap.error("prior run includes smoke or truncated cells")
            completed.add((c["size"], c["concurrency"], c["trial"]))
    with tempfile.TemporaryDirectory(prefix="c3-cap-",dir="/tmp") as folder,database(Path(folder)) as (dsn,sql,restart),encoder() as url:
        exercise(Path(folder),dsn,sql,restart,url,args.out,([100] if args.smoke else [100,1000,10000]),
                 ([1] if args.smoke else [1,4,8]),1 if args.smoke else 3,2 if args.smoke else 100,completed)
