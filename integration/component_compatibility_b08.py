"""Exercise B07 trust and dependency contracts against isolated PostgreSQL."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import platform
import statistics
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import service
from agent_v040 import configuration, create_fixture, permission, request, start, wait
from component_trust_b07 import SKILLS, assembly, change, component, manifest, profile, publish_release, ref, setup_signer, signed, version_path
from context_core_a_resources import private_database
from context_history_a08 import pg_snapshot
from http_fixture import Client, must
from research_acceptance import environment
from runtime_v030 import raw


@contextmanager
def hold_artifact_table(dsn):
    pg = Path(os.environ["PGBIN"])
    with subprocess.Popen([pg / "psql", "--dbname", dsn, "-XqAt", "-v", "ON_ERROR_STOP=1"],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as process:
        process.stdin.write("BEGIN; LOCK artifact_versions IN ACCESS EXCLUSIVE MODE;\n\\echo locked\n")
        process.stdin.flush()
        assert next(process.stdout).strip() == "locked"
        try:
            yield
        finally:
            process.stdin.write("ROLLBACK;\n\\q\n")
            process.stdin.flush()
            assert process.wait(timeout=5) == 0


def wait_for_artifact_locks(sql, deadline):
    while time.monotonic() < deadline:
        waiting = sql("""SELECT count(*) FROM pg_stat_activity WHERE pid <> pg_backend_pid()
                         AND datname=current_database() AND wait_event_type='Lock'
                         AND query LIKE '%artifact_versions%'""")
        if int(waiting) == 2:
            return
        time.sleep(0.02)
    raise AssertionError("Both requests must reach artifact reading before the key expires")


def expiry(api, p, material, tmp, dsn, sql):
    skill = p + "/skill-releases"
    keys = p + "/skill-trust-keys"
    artifact = json.loads(raw(api, "owner", "POST",
        f"{p}/artifact-streams?material_id={material}&name=expiry-guide&filename=skill.md", SKILLS[0]))
    private, public = setup_signer(tmp, "expiry-key")
    valid_for = 4
    expires = datetime.now(timezone.utc) + timedelta(seconds=valid_for)
    must(api, "owner", "POST", keys, {"key_id": "expiry-key", "public_key_base64": public,
         "expires_at": expires.isoformat()}, 201)
    statement = signed(tmp, private, p, artifact["id"], 1, SKILLS[0], "expiry-key")
    published = must(api, "owner", "POST", skill, statement, 201)
    route = skill + f"/{published['id']}"
    assert must(api, "viewer", "GET", route)["available_for_use"]
    second = signed(tmp, private, p, artifact["id"], 1, SKILLS[0], "expiry-key", version="2.0.0")
    with ThreadPoolExecutor(2) as pool:
        with hold_artifact_table(dsn):
            delayed_read = pool.submit(api.request, "viewer", "GET", route)
            delayed_publication = pool.submit(api.request,"owner","POST",skill,second)
            remaining = (expires - datetime.now(timezone.utc)).total_seconds()
            wait_for_artifact_locks(sql,time.monotonic() + remaining)
            assert datetime.now(timezone.utc) < expires
            time.sleep(max(0,(expires - datetime.now(timezone.utc)).total_seconds()) + 0.05)
        read_result = delayed_read.result(timeout=15)
        publication_result = delayed_publication.result(timeout=15)
    states = {"overlapping_current_read": read_result[0], "overlapping_publication": publication_result[0]}
    assert read_result[0] == 409 and read_result[1]["reason"] == "skill_release_unavailable", states
    assert "content_base64" not in read_result[1]
    assert publication_result[0] == 409 and publication_result[1]["reason"] == "trust_key_inactive", states
    assert must(api,"owner","POST",skill,second,409)["reason"] == "trust_key_inactive"
    assert must(api,"viewer","GET",route,expected=409)["reason"] == "skill_release_unavailable"
    historical = must(api,"viewer","GET",route+"?history=1")
    assert historical["key_state"] == "expired" and not historical["available_for_use"]
    assert historical["verification"] == "signature_verified"
    assert historical["release"]["sha256"] == statement["sha256"]
    assert len(must(api,"owner","GET",skill)) == 1
    assert not any(e.get("release_id") != published["id"] for e in must(api,"owner","GET",skill+"/events"))
    return dict(states, ttl_seconds=valid_for, both_requests_waited_before_expiration=True,
                history_verification=historical["verification"], history_state=historical["key_state"],
                committed_releases=1, expired_reads_with_content=0)


def measured(api, sql, p, path, method, payload, size, expected_digest, count):
    before = pg_snapshot(sql)
    durations = []
    for _ in range(count):
        t0 = time.perf_counter_ns()
        result = must(api,"viewer",method,path,payload)
        durations.append((time.perf_counter_ns() - t0) / 1e6)
        if method == "GET":
            assert result["reconstruction"] == "verified"
            effective = result["manifest"]["effective"]
        else:
            assert result["grants_issued"] == 0
            effective = result["effective"]
        assert effective["assembly"]["sha256"] == expected_digest
        assert len(effective["assembly"]["components"]) == size
    after = pg_snapshot(sql)
    deltas = []
    for key, row in after.items():
        calls = row["calls"] - before.get(key,{}).get("calls",0)
        if calls:
            deltas.append({"statement": row["query"], "calls": calls})
    lookups = sum(r["calls"] for r in deltas
                  if "SELECT value,assembly_rules,created_by" in r["statement"])
    assert lookups == size * count, (size, lookups)
    return {"operation": "rebuild" if method=="GET" else "preview",
            "components": size, "elapsed_ms": durations, "p50_ms": statistics.median(durations),
            "max_ms": max(durations), "queries_per_request": sum(r["calls"] for r in deltas)/count,
            "component_reads_per_request": lookups/count, "statements": deltas}


def factory(api, p, sql):
    route = p + "/agent-manifests/preview"
    cfg = must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
    prefix = "scale-check"
    for i in range(1,66):
        links = [ref("goal",f"{prefix}-{i-1}")] if i > 1 else []
        component(api,p,"goal",f"{prefix}-{i}","Use the recorded document revision.",requires=links)
    samples = []
    for size in (1,8,32,64):
        name = f"scale-{size}"
        profile(api,p,cfg,name,{"goal":{"key":f"{prefix}-{size}","version":1}})
        row=manifest(api,p,name)
        digest=row["effective"]["assembly"]["sha256"]
        target=f"{p}/agent-manifests/{row['id']}/assembly"
        for operation in ("preview","rebuild"):
            method,path,payload=("POST",route,{"profile":name,"version":1}) if operation=="preview" else ("GET",target,None)
            must(api,"viewer",method,path,payload)
            samples.append(measured(api,sql,p,path,method,payload,size,digest,count=15))
    profile(api,p,cfg,"scale-denied",{"goal":{"key":f"{prefix}-65","version":1}})
    overflow=must(api,"viewer","POST",route,{"profile":"scale-denied","version":1},409)
    assert overflow["reason"]=="component_limit"
    component(api,p,"domain","must-match","ordinary domain v1")
    component(api,p,"domain","must-match","ordinary domain v2",revision=1)
    component(api,p,"goal","requires-v2","Use edition two.",requires=[ref("domain","must-match",2)])
    profile(api,p,cfg,"version-denied",{"domain":{"key":"must-match","version":1},
                                     "goal":{"key":"requires-v2","version":1}})
    mismatch=must(api,"viewer","POST",route,{"profile":"version-denied","version":1},409)
    assert mismatch["reason"]=="component_version_incompatible"
    assert must(api,"owner","GET",p+"/agent-capability-grants")["grants"]==[]
    return {"samples":samples,"overflow":overflow["reason"],"version_mismatch":mismatch["reason"],
            "grants_issued":0,"postgres":sql("SHOW server_version")}


def mcp_authority(api, p, material, job, sql):
    configuration(api,p,"bounded-digest",capability="digest@1")
    permission(api,p,"model.invoke@1")
    permission(api,p,"digest@1")
    original = request(job,[{"kind":"material","id":material}],"mcp-before-release","bounded-digest")
    finished=wait(api,p,start(api,p,original))
    assert finished["tool_execution"]["state"]=="succeeded"
    count=sql("SELECT count(*) FROM agent_tool_executions")
    for version in (2,1):
        publish_release(api,p,"digest",version=version)
    assert must(api,"editor","GET",version_path(p,"digest",2))["authorization"]=="no_execution_binding"
    path=p+"/agent-sessions"
    launches={}
    def check_phase(phase, expected):
        row=dict(original,request_key=phase)
        launches[phase]=api.request("editor","POST",path,row)[0]
        assert launches[phase]==expected, launches
    check_phase("published-inactive",403)
    change(api,p,"digest",1,"enabled")
    check_phase("enabled-stale",403)
    permission(api,p,"digest@1")
    check_phase("new-grant",202)
    row=api.request("editor","POST",path,dict(original,request_key="new-grant"))[1]
    assert wait(api,p,row["id"])["tool_execution"]["state"]=="succeeded"
    change(api,p,"digest",2,"withdrawn")
    check_phase("withdrawn",403)
    assert sql("SELECT count(*) FROM agent_tool_executions")==str(int(count)+1)
    assert must(api,"viewer","GET",f"{path}/{finished['id']}")==finished
    return {"statuses":launches,"baseline_tool":finished["tool_execution"]["state"],
            "new_tool_executions":1,"denied_tool_executions":0,"preserved_history":True}


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",required=True,type=Path)
    args=parser.parse_args()
    if args.out.exists():
        parser.error("choose a new evidence path")
    with TemporaryDirectory(prefix="b08-components-",dir="/tmp") as directory:
        tmp=Path(directory)
        pg=tmp/"pg"
        pg.mkdir()
        with private_database(pg) as (dsn,sql,_,_,_):
            binary,env,tokens=environment(tmp,dsn)
            env={k:v for k,v in env.items() if (not k.startswith("AEGIS_") or
                 k in {"AEGIS_DSN","AEGIS_ADDR","AEGIS_IDENTITIES","AEGIS_WORKERS"}) and
                 not k.upper().endswith("_API_KEY")}
            blobs=tmp/"blobs"
            blobs.mkdir(mode=0o700)
            env.update(AEGIS_BLOB_DIR=str(blobs),AEGIS_AGENT_FIXTURES="1",AEGIS_SKILL_TRUST_ADMINS="owner")
            sql("CREATE EXTENSION pg_stat_statements")
            assert sql("SELECT version FROM aegis_version")=="10"
            with service(binary,env) as session:
                api=Client(session,tokens)
                p,mat,_,job=create_fixture(api)
                result={"schema":10,"cpu_arch":platform.machine()}
                result["expiry"]=expiry(api,p,mat,tmp,dsn,sql)
                result["factory"]=factory(api,p,sql)
                result["mcp_authority"]=mcp_authority(api,p,mat,job,sql)
    args.out.write_text(json.dumps(result,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print("PASS B08 signed skill expiry, dependency query scale, and fixed MCP authorization")


if __name__=="__main__":
    main()
