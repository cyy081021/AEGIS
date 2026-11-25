"""Authenticated loopback reads, repeated against an independently populated schema 5 database."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
import platform
import tempfile
import time

from acceptance import database, run, service
from agent_v040 import create_fixture, permission, request, start, wait
from http_fixture import Client, must
from platform_benchmark import summary_ms
from research_acceptance import BODY
import runtime_v030 as local


def measure(out):
    with tempfile.TemporaryDirectory(prefix="aegis-public-read-", dir="/tmp") as directory:
        tmp = Path(directory)
        with database(tmp) as (dsn, sql, _):
            binary, env, tokens = local.setup(tmp, dsn)
            records = {"backend":"v0.4.1 / schema 5", "go":run(["go","version"]).stdout.strip(),
                       "postgres":sql("SHOW server_version"), "kernel":platform.release(), "cpus":os.cpu_count(),
                       "samples_per_cell":24,"rounds":3, "latency_unit":"ms","percentile":"nearest rank",
                       "scope":"Go loopback HTTP, Bearer validation, PostgreSQL and JSON decoding. Local fixtures; new HTTP opener per request. Setup and warmup excluded.", "cells":[]}
            with service(binary,env) as base:
                api = Client(base,tokens)
                global_api = Client(base.removesuffix("/projects"),tokens)
                p,m,a,j = create_fixture(api)
                for key in ("words@1","model.invoke@1"):
                    permission(api,p,key)
                sid = start(api,p,request(j,[{"kind":"material","id":m}],"benchmark-session"))
                assert wait(api,p,sid)["state"] == "succeeded"
                local.grant(api,p)
                eid = local.start(api,p,local.request(a,"benchmark-file",expected_sha256=hashlib.sha256(BODY).hexdigest()))
                assert local.terminal(api,p,eid)["state"] == "succeeded"
                for i in range(51):
                    must(api,"editor","POST",p+"/materials",{"name":f"query-{i}","body":"ordinary documentation"},201)
                endpoints=[("projects",global_api,"/projects"),("identity",global_api,"/identity"),
                           ("system",global_api,"/system/status"),("features",global_api,"/feature-status"),
                           ("workflows",global_api,"/workflow-catalog"),("materials",api,p+"/materials?limit=25"),
                           ("jobs",api,p+"/jobs"),("sessions",api,p+"/agent-sessions"),("executions",api,p+"/executions")]
                for key,client,path in endpoints:
                    reference=must(client,"viewer","GET",path)
                    if key=="identity": assert reference["actor"]=="viewer"
                    elif key=="system": assert reference["database"]=="ready"
                    else: assert len(reference["items"])>0
                    if key=="materials": assert len(reference["items"])==25 and reference["next_after"] is not None
                    if key=="sessions": assert reference["items"][0]["id"]==sid
                    if key=="executions": assert reference["items"][0]["id"]==eid
                    def sample(_):
                        then=time.perf_counter()
                        result=must(client,"viewer","GET",path)
                        elapsed=time.perf_counter()-then
                        assert result==reference
                        return elapsed
                    for workers in (1,4):
                        for cycle in range(1,4):
                            with ThreadPoolExecutor(max_workers=workers) as pool:
                                begin=time.perf_counter()
                                times=list(pool.map(sample,range(24)))
                                duration=time.perf_counter()-begin
                            records["cells"].append(dict(route=key,concurrency=workers,round=cycle,
                                **summary_ms(times),rps=round(24/duration,2),samples_ms=[round(v*1000,4) for v in times]))
            out.parent.mkdir(parents=True,exist_ok=True)
            out.write_text(json.dumps(records,indent=2)+"\n")
            print(f"PASS {len(records['cells'])} measured cells, 1296 authenticated responses matched expected snapshots")
if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--output",required=True,type=Path)
    measure(parser.parse_args().output)
