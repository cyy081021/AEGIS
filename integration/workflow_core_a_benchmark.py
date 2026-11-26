"""Benchmark the actual Core-A admission, WorkUnit claims and durable checkpoints."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
import math
from pathlib import Path
import platform
import tempfile
import threading
import time

from acceptance import database, run, service
from core_a_fixtures import await_run, grant_scheduler, launch, publish
from http_fixture import Client, must
from research_acceptance import environment, prepare

def percentiles(values):
    if not values: return None
    values=sorted(values)
    return {f"p{n}":values[math.ceil(len(values)*n/100)-1] for n in (50,95,99)}

def topology(size):
    steps=[{"key":"import","kind":"material.import_ref@1","needs":[],"outputs":["material_ref"]}]
    for i in range(1,size):
        steps.append({"key":f"verify-{i:02}","kind":"document.checksum@1","needs":[{"step":"import","port":"material_ref"}],"outputs":["verified_material"]})
    return {"contract_version":1,"key":f"benchmark-{size}","steps":steps}

def exercise(tmp,dsn,sql,restart,out):
    binary,env,tokens=environment(tmp,dsn)
    sql("ALTER SYSTEM SET track_commit_timestamp=on")
    restart()
    sql("""CREATE TABLE bench_job_log(run_id bigint, job_id bigint, state text, at timestamptz DEFAULT clock_timestamp());
           CREATE FUNCTION observe_work() RETURNS trigger LANGUAGE plpgsql AS $$
           BEGIN IF NEW.managed_run_id IS NOT NULL THEN
             INSERT INTO bench_job_log(run_id,job_id,state) VALUES(NEW.managed_run_id,NEW.id,NEW.state);
           END IF; RETURN NEW; END $$;
           CREATE TRIGGER bench_job_log AFTER INSERT OR UPDATE OF state ON jobs FOR EACH ROW EXECUTE FUNCTION observe_work()""")
    result={"environment":{"os":platform.platform(),"cpu":next((s.split(":",1)[1].strip() for s in Path("/proc/cpuinfo").read_text().splitlines() if s.startswith("model name")),"unknown"),
           "go":run(["go","version"]).stdout.strip(),"postgres":sql("SHOW server_version"),"workers":8,"fsync":sql("SHOW fsync")},
           "method":"One project, fixed material, real HTTP requests and PG. Each cell has 3 rounds, with one workflow per concurrent client per round. Queue latency = first claim minus committed Job insert; checkpoint latency = row creation to actual transaction commit via pg_xact_commit_timestamp. Requests include polling in observed total. Lock wait is sampled count, not cumulative lock time. Percentiles use nearest rank in ms.",
           "samples":[],"rounds":[],"cells":[]}
    out.parent.mkdir(parents=True,exist_ok=True)
    def save():
        out.write_text(json.dumps(result,indent=2)+"\n")
    with service(binary,dict(env,AEGIS_WORKERS="8")) as base:
        api=Client(base,tokens);p,m,_=prepare(api);grant_scheduler(api,p)
        for size in (1,8,32):
            definition=publish(api,p,"publish-"+str(size),topology(size))
            for concurrency in (1,4,8):
                samples=[]; all_claim=[]; all_commits=[]; elapsed=0
                for rep in range(3):
                    lock_counts=[]
                    done=threading.Event()
                    def monitor():
                        while not done.is_set():
                            lock_counts.append(int(sql("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'")))
                            done.wait(.05)
                    watcher=threading.Thread(target=monitor);watcher.start()
                    def task(i):
                        payload=launch(definition,m,f"s{size}-c{concurrency}-r{rep}-i{i}")
                        started=time.perf_counter_ns()
                        accepted=must(api,"editor","POST",p+"/workflow-runs",payload,202)
                        admitted=time.perf_counter_ns()
                        rid=accepted["id"]
                        await_run(api,p,rid,["succeeded"],90)
                        return {"run_id":int(rid),"admission_ms":(admitted-started)/1e6,"observed_ms":(time.perf_counter_ns()-started)/1e6}
                    started=time.perf_counter()
                    try:
                        with ThreadPoolExecutor(concurrency) as pool: batch=list(pool.map(task,range(concurrency)))
                    finally:
                        done.set();watcher.join()
                    duration=time.perf_counter()-started
                    elapsed+=duration
                    for row in batch:
                        rid=row['run_id']
                        cps=json.loads(sql(f"""SELECT jsonb_agg(jsonb_build_object('step',step_key,'attempt',attempt,
                            'commit_ms',extract(epoch FROM (pg_xact_commit_timestamp(xmin)-created_at))*1000) ORDER BY step_key) FROM workflow_checkpoints WHERE run_id={rid}"""))
                        claims=json.loads(sql(f"""SELECT coalesce(jsonb_agg(jsonb_build_object('job_id',job_id,'claim_ms',ms,'claim_count',claim_count) ORDER BY job_id),'[]') FROM
                            (SELECT job_id,count(*) FILTER(WHERE state='running') claim_count,extract(epoch FROM (min(at) FILTER(WHERE state='running')-
                            min(pg_xact_commit_timestamp(xmin)) FILTER(WHERE state='queued')))*1000 ms FROM bench_job_log WHERE run_id={rid} GROUP BY job_id) t"""))
                        assert len(cps)==size and len({c['step'] for c in cps})==size and all(x["attempt"]==1 for x in cps),cps
                        assert len(claims)==size-1 and all(x["claim_count"]==1 and x["claim_ms"] is not None and x["claim_ms"]>=0 for x in claims),claims
                        all_claim.extend(q["claim_ms"] for q in claims)
                        all_commits.extend(q["commit_ms"] for q in cps)
                        row.update(size=size,concurrency=concurrency,round=rep+1,checkpoints=cps,claims=claims)
                    samples.extend(batch);result["samples"].extend(batch)
                    result["rounds"].append(dict(size=size,concurrency=concurrency,round=rep+1,duration_s=duration,waiting_sessions_per_sample=lock_counts))
                    save()
                result["cells"].append(dict(steps=size,concurrency=concurrency,runs=len(samples),
                    admission_ms=percentiles([s["admission_ms"] for s in samples]),observed_ms=percentiles([s["observed_ms"] for s in samples]),
                    admission_to_claim_ms=percentiles(all_claim),checkpoint_commit_ms=percentiles(all_commits),runs_per_second=len(samples)/elapsed))
                print("PASS",size,concurrency,len(samples),flush=True)
                save()
if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--out",required=True,type=Path)
    args=parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="aegis-workflow-bench-",dir="/tmp") as directory:
        tmp=Path(directory)
        with database(tmp) as (dsn,sql,restart):exercise(tmp,dsn,sql,restart,args.out)
