"""Run deterministic executions for real elapsed time. A JSON checkpoint survives each sample."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import tempfile
import time
from datetime import datetime, timezone

from acceptance import database, run
from http_fixture import Client, must
from research_acceptance import prepare, check
from runtime_v030 import setup, running_service, grant, request, start, terminal, raw, children


def write_checkpoint(path, result):
    tmp = path.with_suffix(".partial")
    tmp.write_text(json.dumps(result, indent=2) + "\n")
    os.replace(tmp, path)


def memory(pid):
    fields = dict(line.split(":", 1) for line in Path(f"/proc/{pid}/status").read_text().splitlines())
    return int(fields["VmRSS"].split()[0])


def run_soak(tmp, dsn, sql, result, output):
    binary, env, tokens = setup(tmp, dsn)
    body = b"Widget release notes and example data\n" * 18000
    expected = hashlib.sha256(body).hexdigest()
    with running_service(binary, env) as (url, proc):
        api = Client(url, tokens)
        p, material, _ = prepare(api)
        grant(api, p)
        artifact = json.loads(raw(api, "editor", "POST", p + f"/artifact-streams?material_id={material}&name=soak&filename=notes.txt", body))["id"]
        tool = Path(env["AEGIS_CHECKSUM_PATH"])
        tick = time.monotonic()
        next_sample = tick
        counters = {"succeeded": 0, "failed": 0, "cancelled": 0}
        result.update(service_pid=proc.pid, python_pid=os.getpid(), service_sha256=hashlib.sha256(binary.read_bytes()).hexdigest(),
                      tool_sha256=env["AEGIS_CHECKSUM_SHA256"], counters=counters, samples=[], state="running",
                      started_utc=datetime.now(timezone.utc).isoformat())
        while True:
            cycle = sum(counters.values())
            mode = ("succeeded", "failed", "cancelled")[cycle % 3]
            req = request(artifact, f"soak-{cycle}", expected_sha256="0"*64 if mode=="failed" else expected,
                          pace_ms=25 if mode=="cancelled" else 0)
            eid = start(api, p, req)
            if mode == "cancelled":
                must(api, "owner", "POST", f"{p}/executions/{eid}/cancel", expected=204)
            rec = terminal(api,p,eid)
            check(rec["state"],mode)
            if mode != "cancelled":
                check(rec["stdout"], expected+"\n")
                check(rec["exit_code"], int(mode=="failed"))
            elif rec["evidence_id"] is not None:
                raise AssertionError("cancelled execution published evidence")
            counters[mode] += 1
            now = time.monotonic()
            elapsed = now-tick
            if now >= next_sample or elapsed >= result["requested_seconds"]:
                pg = sql("""SELECT count(*), count(*) FILTER (WHERE state LIKE 'idle in transaction%' AND clock_timestamp()-state_change>interval '2 seconds')
 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend'""")
                connections, idle_tx = map(int, pg.split("|"))
                open_runs = int(sql("SELECT count(*) FROM executions WHERE finished_at IS NULL"))
                counts = json.loads(sql("SELECT json_object_agg(state,n) FROM (SELECT state,count(*) n FROM executions GROUP BY state) t"))
                check({k: counts.get(k,0) for k in counters},counters)
                sample = dict(elapsed_s=round(elapsed,3), executions=sum(counters.values()), rss_kib=memory(proc.pid),
                              service_fds=len(list(Path(f"/proc/{proc.pid}/fd").iterdir())), db_connections=connections,
                              idle_transactions=idle_tx, children=len(children(tool)), open_executions=open_runs,
                              stage_entries=len(list(Path(env["AEGIS_STAGE_DIR"]).iterdir())),
                              blob_temporaries=len(list(Path(env["AEGIS_BLOB_DIR"]).rglob(".aegis-blob-tmp-*"))))
                check((idle_tx,sample["children"],open_runs,sample["stage_entries"],sample["blob_temporaries"]), (0,0,0,0,0))
                if connections>12:
                    raise AssertionError(("DB pool exceeded",sample))
                if result["samples"]:
                    first = result["samples"][0]
                    if sample["rss_kib"]>first["rss_kib"]+131072 or sample["service_fds"]>first["service_fds"]+16:
                        raise AssertionError(("resource growth beyond test tolerance",sample))
                result["samples"].append(sample)
                result["elapsed_s"]=round(elapsed,3)
                write_checkpoint(output,result)
                next_sample=now+30
            if elapsed >= result["requested_seconds"]:
                break
            time.sleep(min(3, result["requested_seconds"]-elapsed))
    check(children(tool),[])
    check(list(Path(env["AEGIS_STAGE_DIR"]).iterdir()),[])
    check(sql("SELECT count(*) FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND datname=current_database() AND backend_type='client backend'"),"0")
    result.update(state="passed", completed_utc=datetime.now(timezone.utc).isoformat())


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("--seconds",type=int,required=True)
    parser.add_argument("--output",type=Path,required=True)
    args=parser.parse_args()
    if args.seconds<=0 or args.output.exists():
        parser.error("positive duration and a new result filename required")
    result={"requested_seconds":args.seconds,"state":"starting","controller_pid":os.getpid(),
            "boot_id":Path("/proc/sys/kernel/random/boot_id").read_text().strip(),
            "controller_start_ticks":Path("/proc/self/stat").read_text().rsplit(")",1)[1].split()[19],
            "source_commit":run(["git","rev-parse","HEAD"]).stdout.strip()}
    write_checkpoint(args.output,result)
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-soak-", dir="/tmp") as folder:
            tmp=Path(folder)
            with database(tmp) as (dsn,sql,_):
                run_soak(tmp,dsn,sql,result,args.output)
    except BaseException as exc:
        result.update(state="failed",error=repr(exc))
        raise
    finally:
        write_checkpoint(args.output,result)


if __name__=="__main__":
    main()
