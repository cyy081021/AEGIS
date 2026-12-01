"""Upgrade a real v1 database through v3 and read its historical v1 restore."""
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import tarfile
import tempfile

from acceptance import EXPECTED_CURRENT_SCHEMA, ROOT, database, run, service
from http_fixture import Client, must

BASE = "dcb09c431448db5de4b6d18de8ade5804df2d987"


def check(value, expected):
    if value != expected:
        raise AssertionError((value, expected))


def historical_binary(tmp):
    archive = tmp / "baseline.tar"
    run(["git", "archive", "--format=tar", "--output", archive, BASE], cwd=ROOT)
    src = tmp / "old-source"
    src.mkdir()
    with tarfile.open(archive) as files:
        files.extractall(src, filter="data")
    binary = tmp / "aegis-old"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=src)
    return binary


def history(sql, v2=False):
    rows = {}
    for table, order in [("projects","id"), ("members","project_id,actor"), ("materials","id"),
                         ("evidence","id"), ("jobs","id"), ("audit_events","id")]:
        value = "to_jsonb(r)"
        if v2 and table == "jobs":
            value += " - ARRAY['managed_actor','managed_actor_generation','managed_generation','managed_run_id','managed_step_key'] - 'revision' - 'request_actor' - 'request_key'"
        rows[table] = json.loads(sql(f"SELECT json_agg({value} ORDER BY {order}) FROM {table} r"))
    return rows


def exercise(tmp, dsn, sql):
    old = historical_binary(tmp)
    new = tmp / "aegis"
    run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
    pg = Path(os.getenv("PGBIN") or run(["pg_config","--bindir"]).stdout.strip())
    tokens = {k:secrets.token_urlsafe(32) for k in ("owner","editor","viewer")}
    file = tmp / "identities.json"
    file.write_text(json.dumps({k:hashlib.sha256(v.encode()).hexdigest() for k,v in tokens.items()}))
    env = dict(os.environ, AEGIS_WORKERS="0", AEGIS_ADDR="127.0.0.1:0", AEGIS_DSN=dsn,
               AEGIS_IDENTITIES=str(file))

    def rejected(command, config, marker):
        proc = subprocess.run(command,env=config,text=True,capture_output=True,timeout=8)
        if proc.returncode==0 or marker not in proc.stderr:
            raise AssertionError((proc.returncode, proc.stderr, marker))

    run([old,"init"],env=env)
    with service(old,env) as url:
        api=Client(url,tokens)
        p="/"+str(must(api,"owner","POST","",{"name":"historical"},201)["id"])
        for person in ("editor","viewer"):
            must(api,"owner","PUT",p+"/members",{"member":person,"role":person},204)
        m=must(api,"editor","POST",p+"/materials",{"name":"legacy","body":"old immutable body"},201)["id"]
        must(api,"editor","POST",p+"/evidence",{"material_id":m,"note":"source note"},201)
        jobs=[]
        for state in ("queued","running","succeeded"):
            jid=must(api,"editor","POST",p+"/jobs",{"material_id":m},201)["id"]
            path=f"{p}/jobs/{jid}"
            if state!="queued":
                must(api,"editor","POST",path+"/claim")
            if state=="succeeded":
                must(api,"editor","POST",path+"/complete",{"attempt":1},204)
            jobs.append(jid)

    before=history(sql)
    check([j["state"] for j in before["jobs"]],["queued","running","succeeded"])
    backup=tmp/"pre-upgrade.dump"
    run([pg/"pg_dump","-Fc","-f",backup,dsn])
    rejected([new,"serve"],env,"unsupported AEGIS schema version 1")
    sql("CREATE TABLE collision(id int); CREATE INDEX jobs_scan_idx ON collision(id)")
    rejected([new,"migrate"],env,"jobs_scan_idx")
    check(sql("SELECT version FROM aegis_version"),"1")
    check(sql("SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name IN ('revision','request_actor','request_key')"),"0")
    check(sql("SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('artifacts','artifact_versions','graph_nodes','findings')"),"0")
    check(history(sql),before)
    sql("DROP TABLE collision")
    run([new,"migrate"],env=env)
    run([new,"init"],env=env)
    check(sql("SELECT version FROM aegis_version"),str(EXPECTED_CURRENT_SCHEMA))
    check(history(sql,v2=True),before)
    check(sql("SELECT count(*) FROM jobs WHERE revision=0 AND request_key IS NULL AND request_actor IS NULL"),"3")
    with service(new,env) as url:
        api=Client(url,tokens)
        for legacy in before["jobs"]:
            job=must(api,"viewer","GET",f"{p}/jobs/{legacy['id']}")
            check((job["state"],job["attempt"],job["result"]), (legacy["state"],legacy["attempt"],legacy["result"] or ""))
        must(api,"viewer","POST",f"{p}/jobs/{jobs[0]}/claim",expected=403)
        must(api,"editor","POST",f"{p}/jobs/{jobs[0]}/claim")
        new_id=must(api,"editor","POST",p+"/jobs",{"material_id":m},201)["id"]
        if new_id<=max(jobs):raise AssertionError("sequence failed to advance")
    print(f"PASS legacy v1 API data, rollback on late DDL failure, v1-to-v{EXPECTED_CURRENT_SCHEMA} upgrade/replay, migrated roles and new writes")

    sql("CREATE DATABASE restored")
    restored=dsn.replace("dbname=postgres","dbname=restored")
    run([pg/"pg_restore","--exit-on-error","--dbname",restored,backup])
    def restored_sql(statement):
        return run([pg/"psql","-XAt","-v","ON_ERROR_STOP=1",restored,"-c",statement]).stdout.strip()
    check(restored_sql("SELECT version FROM aegis_version"),"1")
    check(history(restored_sql),before)
    with service(old,dict(env,AEGIS_DSN=restored)) as url:
        api=Client(url,tokens)
        snapshot=must(api,"viewer","GET",p)
        check(snapshot["materials"][0]["body"],"old immutable body")
        check(must(api,"viewer","GET",f"{p}/jobs/{jobs[-1]}")["result"],before["jobs"][-1]["result"])
    print("PASS separate v1 backup restore including old service, evidence, jobs, roles and audit history")

    sql("ALTER TABLE jobs DROP CONSTRAINT jobs_project_id_material_id_fkey")
    rejected([new,"serve"],env,f"schema version {EXPECTED_CURRENT_SCHEMA} is incomplete")
    sql("ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check; UPDATE aegis_version SET version=99")
    for cmd in ("serve","migrate"):
        rejected([new,cmd],env,"unsupported AEGIS schema version 99")
    check(sql("SELECT version FROM aegis_version"),"99")
    print("PASS unsupported schema refused without mutation")


if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-migration-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            exercise(tmp,dsn,sql)
