"""Repeated small batches. Latency endpoints, per-child usage and successful cleanup are measured separately."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import tempfile
import time

from acceptance import database, run
from http_fixture import Client, must
from platform_benchmark import summary_ms
from research_acceptance import check, prepare
from runtime_v030 import setup, running_service, grant, request, start, terminal, raw, wait_children


def measure(rounds, samples):
    body = b"0123456789abcdef" * (1<<18)
    report = {"environment":{"kernel":platform.release(),"logical_cpus":os.cpu_count(),"python":platform.python_version(),
                              "go":run(["go","version"]).stdout.strip()}, "bytes":len(body),"rounds":[],"samples_per_round":samples}
    with tempfile.TemporaryDirectory(prefix="aegis-exec-bench-",dir=os.getenv("AEGIS_TEST_TMPDIR", "/tmp")) as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            binary,env,tokens=setup(tmp,dsn)
            report["environment"].update(postgres=sql("SHOW server_version"),tool_sha256=env["AEGIS_CHECKSUM_SHA256"],
                                         source_commit=run(["git","rev-parse","HEAD"]).stdout.strip(),
                                         service_sha256=hashlib.sha256(binary.read_bytes()).hexdigest(),
                                         filesystem=run(["findmnt","-T",tmp,"-no","FSTYPE"]).stdout.strip())
            with running_service(binary,env) as (url,_):
                api=Client(url,tokens)
                for batch in range(rounds):
                    project,mat,_=prepare(api)
                    grant(api,project)
                    values=[]
                    for i in range(samples):
                        payload=(batch*samples+i).to_bytes(8,"big")+body[8:]
                        expected=hashlib.sha256(payload).hexdigest()
                        tick=time.perf_counter()
                        row=json.loads(raw(api,"editor","POST",project+f"/artifact-streams?material_id={mat}&name=f{i}&filename=notes.txt",payload))
                        write_s=time.perf_counter()-tick
                        check(row["storage_backend"], "file_sha256")
                        tick=time.perf_counter()
                        data=raw(api,"viewer","GET",project+f"/artifacts/{row['id']}/versions/1/content")
                        read_s=time.perf_counter()-tick
                        check(hashlib.sha256(data).hexdigest(),expected)
                        rec=terminal(api,project,start(api,project,request(row["id"],"run"+str(i),expected_sha256=expected)))
                        check((rec["state"],rec["stdout"]),("succeeded",expected+"\n"))
                        slow=start(api,project,request(row["id"],"cancel"+str(i),pace_ms=25))
                        wait_children(Path(env["AEGIS_CHECKSUM_PATH"]),1)
                        tick=time.perf_counter()
                        must(api,"owner","POST",f"{project}/executions/{slow}/cancel",expected=204)
                        stop=terminal(api,project,slow)
                        check(stop["state"],"cancelled")
                        wait_children(Path(env["AEGIS_CHECKSUM_PATH"]),0)
                        cancel_s=time.perf_counter()-tick
                        check(list(Path(env["AEGIS_STAGE_DIR"]).iterdir()),[])
                        values.append(dict(write_s=write_s,read_s=read_s,startup_us=rec["startup_us"],
                                           child_wall_us=rec["wall_us"],child_cpu_us=rec["cpu_us"],
                                           peak_rss_kib=rec["max_rss_kib"],cancel_s=cancel_s))
                    summary={}
                    for key,scale in (("write_s",1),("read_s",1),("startup_us",1e-6),("child_wall_us",1e-6),
                                      ("child_cpu_us",1e-6),("cancel_s",1)):
                        summary[key]=summary_ms([v[key]*scale for v in values])
                    report["rounds"].append(dict(round=batch+1,values=values,latency_ms=summary,
                       write_mib_s=samples*len(body)/(1<<20)/sum(v["write_s"] for v in values),
                       read_mib_s=samples*len(body)/(1<<20)/sum(v["read_s"] for v in values),
                       max_child_rss_kib=max(v["peak_rss_kib"] for v in values),cleanup="passed"))
    return report


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--rounds",type=int,default=5)
    parser.add_argument("--samples",type=int,default=10)
    args=parser.parse_args()
    if min(args.rounds,args.samples)<1:
        parser.error("positive rounds and samples required")
    print(json.dumps(measure(args.rounds,args.samples),indent=2))
