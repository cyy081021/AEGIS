"""Repeated component and authenticated HTTP timings. Fresh registrations use cloned empty v5 schemas."""
import argparse
import json
import os
from pathlib import Path
import platform
import tempfile
import time

from acceptance import ROOT, database, run, service
from agent_v040 import create_fixture, permission, request, start, wait
from http_fixture import Client
from platform_benchmark import summary_ms
from research_acceptance import check, environment


def benchmark(rounds,n):
    result={"rounds":[],"unit":"raw samples in seconds; per-round nearest-rank percentiles in ms",
            "environment":{"kernel":platform.release(),"logical_cpus":os.cpu_count(),"python":platform.python_version(),
                           "cpu":next((s.split(":",1)[1].strip() for s in Path("/proc/cpuinfo").read_text().splitlines() if s.startswith("model name")),"unknown"),
                           "go":run(["go","version"]).stdout.strip(),"source_commit":run(["git","rev-parse","HEAD"],cwd=ROOT).stdout.strip()}}
    with tempfile.TemporaryDirectory(prefix="aegis-agentbench-",dir=os.getenv("AEGIS_TEST_TMPDIR","/tmp")) as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            binary,env,tokens=environment(tmp,dsn)
            result["environment"].update(postgres=sql("SHOW server_version"),filesystem=run(["findmnt","-T",tmp,"-no","FSTYPE"]).stdout.strip())
            helper=tmp/"bench"
            run(["go","build","-o",helper,"./integration/agentbench"],cwd=ROOT)
            sql("CREATE DATABASE bench_template")
            seed=dsn.replace("dbname=postgres","dbname=bench_template")
            run([binary,"migrate"],env=dict(env,AEGIS_DSN=seed))
            with service(binary,env) as url:
                api=Client(url,tokens);p,mat,_,job=create_fixture(api)
                permission(api,p,"words@1");permission(api,p,"model.invoke@1")
                for batch in range(rounds):
                    names=[f"registration_{batch}_{i}" for i in range(n)]
                    for name in names:sql(f"CREATE DATABASE {name} TEMPLATE bench_template")
                    args={"DSN":dsn,"Project":int(p[1:]),"Material":mat,
                          "Fresh":[dsn.replace("dbname=postgres","dbname="+name) for name in names]}
                    data=json.loads(run([helper],input=json.dumps(args)).stdout)
                    for name in names:sql(f"DROP DATABASE {name}")
                    admission=[];total=[]
                    for i in range(n):
                        q=request(job,[{"kind":"material","id":mat}],f"bench-{batch}-{i}")
                        tick=time.perf_counter();sid=start(api,p,q);admission.append(time.perf_counter()-tick)
                        r=wait(api,p,sid);total.append(time.perf_counter()-tick)
                        check((r["state"],r["draft"]["citations"],r["work_unit_state"]),("succeeded",[1],"queued"))
                    data.update(session_http_commit=admission,session_observed_complete=total)
                    result["rounds"].append({"raw_s":data,"summary":{key:dict(summary_ms(v),per_second=len(v)/sum(v)) for key,v in data.items()}})
        result["correctness"]="passed"
    return result


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--rounds",type=int,default=3);parser.add_argument("--samples",type=int,default=10)
    args=parser.parse_args()
    if min(args.rounds,args.samples)<1:parser.error("positive rounds and samples required")
    print(json.dumps(benchmark(args.rounds,args.samples),indent=2))
