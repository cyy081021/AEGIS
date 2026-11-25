"""Sustained, measurable archive workload; every checkpoint remains readable during the run."""
import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import tempfile
import time

from acceptance import database, run, service
from agent_v040 import configuration, create_fixture, permission, read, request, start, wait
from endurance_v030 import memory, write_checkpoint
from http_fixture import Client, must
from research_acceptance import check, environment
from runtime_v030 import running_service


def children(pid):
    seen=set()
    for path in Path(f"/proc/{pid}/task").glob("*/children"):
        try:seen.update(path.read_text().split())
        except FileNotFoundError:pass
    return sorted(seen)


def sample(sql,proc,n,time_elapsed,counts,scratch):
    persisted=json.loads(sql("SELECT json_object_agg(state,n) FROM (SELECT state,count(*) n FROM agent_sessions GROUP BY state)t"))
    check({k:persisted.get(k,0) for k in counts},counts)
    details=sql("""SELECT
      (SELECT count(*) FROM agent_sessions WHERE finished_at IS NULL),
      (SELECT count(*) FROM agent_model_invocations WHERE finished_at IS NULL),
      (SELECT count(*) FROM agent_tool_executions WHERE finished_at IS NULL),
      (SELECT count(*) FROM agent_sessions s JOIN agent_model_invocations i ON i.session_id=s.id
         JOIN agent_tool_executions t ON t.session_id=s.id
         WHERE i.state<>s.state OR t.state<>'succeeded' OR (s.draft IS NULL)<>(s.state<>'succeeded')),
      (SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend'),
      (SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND state LIKE 'idle in transaction%'
          AND clock_timestamp()-state_change>interval '2 seconds')""")
    sessions,invocations,tools,bad,conns,idle=map(int,details.split("|"))
    kids=children(proc.pid)
    temporary=list(scratch.iterdir())
    check((sessions,invocations,tools,bad,idle,kids,temporary),(0,0,0,0,0,[],[]))
    if conns>12:raise AssertionError(("DB pool bound",conns))
    return {"elapsed_s":round(time_elapsed,3),"executions":n,"rss_kib":memory(proc.pid),
        "service_fds":len(list(Path(f"/proc/{proc.pid}/fd").iterdir())),"db_connections":conns,
        "idle_transactions":idle,"children":len(kids),"temporary_files":len(temporary),"open_sessions":sessions,
        "open_invocations":invocations,"open_tools":tools,"inconsistent":bad}


def soak(tmp,dsn,sql,seconds,out,result):
    binary,env,tokens=environment(tmp,dsn)
    scratch=tmp/"runtime-temporary"
    scratch.mkdir(mode=0o700)
    env=dict(env,AEGIS_AGENT_FIXTURES="1",TMPDIR=str(scratch))
    with running_service(binary,env) as (url,proc):
        api=Client(url,tokens);p,mat,_,job=create_fixture(api)
        permission(api,p,"model.invoke@1");permission(api,p,"words@1")
        configuration(api,p,"refusal","mock-refuse");configuration(api,p,"wait","mock-wait")
        counts={"succeeded":0,"refused":0,"cancelled":0}
        result.update(state="running",counters=counts,samples=[],service_pid=proc.pid,
            started_utc=datetime.now(timezone.utc).isoformat(),service_sha256=hashlib.sha256(binary.read_bytes()).hexdigest())
        tick=time.monotonic();next_sample=tick
        while True:
            cycle=sum(counts.values())
            profile,state=(("material-analysis","succeeded"),("refusal","refused"),("wait","cancelled"))[cycle%3]
            q=request(job,[{"kind":"material","id":mat}],f"archive-soak-{cycle}",profile,20000)
            sid=start(api,p,q)
            if state=="cancelled":
                active=wait(api,p,sid,"invoking")
                check(active["invocation"]["state"],"running")
                must(api,"editor","POST",p+f"/agent-sessions/{sid}/cancel",{"revision":active["revision"]},204)
            row=wait(api,p,sid)
            check((row["state"],row["invocation"]["state"],row["tool_execution"]["state"],row["work_unit_state"]),
                  (state,state,"succeeded","queued"))
            check(row["draft"] is not None,state=="succeeded")
            if cycle%10==0:check(start(api,p,q),sid)
            counts[state]+=1
            now=time.monotonic();elapsed=now-tick
            if now>=next_sample or elapsed>=seconds:
                s=sample(sql,proc,sum(counts.values()),elapsed,counts,scratch)
                if result["samples"]:
                    first=result["samples"][0]
                    if s["rss_kib"]>first["rss_kib"]+131072 or s["service_fds"]>first["service_fds"]+16:
                        raise AssertionError(("resource budget",s))
                    if elapsed-result["samples"][-1]["elapsed_s"]>120:raise AssertionError("missed heartbeat")
                result["samples"].append(s);result["elapsed_s"]=s["elapsed_s"]
                write_checkpoint(out,result);next_sample=now+30
            if elapsed>=seconds:break
            time.sleep(min(5,seconds-elapsed))
    with service(binary,env) as url:
        api=Client(url,tokens);check(read(api,p,sid),row);check(start(api,p,q),sid)
    check(sql("SELECT count(*) FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND datname=current_database() AND backend_type='client backend'"),"0")
    result["final_restart_and_replay"]="passed"


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--seconds",type=int,required=True)
    parser.add_argument("--output",type=Path,required=True)
    args=parser.parse_args()
    if args.seconds<1 or args.output.exists():parser.error("positive duration and unused output path required")
    result={"requested_seconds":args.seconds,"state":"starting","controller_pid":os.getpid(),
        "source_commit":run(["git","rev-parse","HEAD"]).stdout.strip(),
        "boot_id":Path("/proc/sys/kernel/random/boot_id").read_text().strip(),
        "controller_start_ticks":Path("/proc/self/stat").read_text().rsplit(")",1)[1].split()[19]}
    write_checkpoint(args.output,result)
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-archive-soak-",dir="/tmp") as folder:
            tmp=Path(folder)
            with database(tmp) as (dsn,sql,_):soak(tmp,dsn,sql,args.seconds,args.output,result)
        check(tmp.exists(),False)
        result["temporary_directory_removed"]=True
        result.update(state="passed",completed_utc=datetime.now(timezone.utc).isoformat())
    except BaseException as exc:
        result.update(state="failed",error=repr(exc));raise
    finally:write_checkpoint(args.output,result)
