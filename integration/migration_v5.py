"""Upgrade an actual e846c25 project, including real v4 execution/permissions and an external artifact."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile

from acceptance import EXPECTED_CURRENT_SCHEMA, ROOT, database, run, service
from agent_v040 import permission, request, start, wait
from http_fixture import Client, must
from migration_v4 import reviewed_fixture, compare_old, blob_backup
from research_acceptance import check, environment
import runtime_v030 as execution


def exercise(tmp,dsn,sql):
    sql("CREATE DATABASE bootstrap_fixture")
    new,env,tokens=environment(tmp,dsn.replace("dbname=postgres","dbname=bootstrap_fixture"))
    env["AEGIS_DSN"]=dsn
    src=tmp/"v030";src.mkdir()
    archive=tmp/"src.tar"
    run(["git","archive","-o",archive,"e846c25"],cwd=ROOT)
    with tarfile.open(archive) as f:f.extractall(src,filter="data")
    old,tool=tmp/"old-aegis",tmp/"old-checksum"
    for target,pkg in ((old,"aegis"),(tool,"aegis-checksum")):
        run(["go","build","-o",target,"./cmd/"+pkg],cwd=src)
    blob=tmp/"original-blobs";blob.mkdir(mode=0o700)
    env.update(AEGIS_BLOB_DIR=str(blob),AEGIS_CHECKSUM_PATH=str(tool),
               AEGIS_CHECKSUM_SHA256=hashlib.sha256(tool.read_bytes()).hexdigest())
    check(run([old,"version"]).stdout.strip(),"0.3.0")
    run([old,"migrate"],env=env)
    with service(old,env) as url:
        api=Client(url,tokens)
        p,material,paths=reviewed_fixture(api)
        body=b"Widget release manual\n"*95000
        item=json.loads(execution.raw(api,"editor","POST",p+f"/artifact-streams?material_id={material}&name=archive&filename=manual.txt",body))
        execution.grant(api,p)
        ex=execution.start(api,p,execution.request(item["id"],"historical",expected_sha256=hashlib.sha256(body).hexdigest()))
        check(execution.terminal(api,p,ex)["state"],"succeeded")
        paths.append(p+f"/executions/{ex}")
        original=[must(api,"viewer","GET",x) for x in paths]
    tables=sql("""SELECT string_agg(quote_ident(relname),',' ORDER BY relname) FROM pg_class
 WHERE relnamespace=current_schema()::regnamespace AND relkind='r' AND relname<>'aegis_version'""").split(",")
    columns = {t: sql(f"SELECT string_agg(quote_ident(attname),\x27,\x27 ORDER BY attnum) FROM pg_attribute WHERE attrelid=\x27{t}\x27::regclass AND attnum>0 AND NOT attisdropped") for t in tables}
    def history():
        return {t:sql(f"SELECT md5(coalesce(jsonb_agg(to_jsonb(q) ORDER BY to_jsonb(q))::text,'')) FROM (SELECT {columns[t]} FROM {t}) q") for t in tables}
    before=history()
    bundle=tmp/"pre-v5"
    check(blob_backup.backup(dsn,blob,bundle)["schema"],4)
    sql("CREATE TABLE collision(id int); CREATE INDEX agent_sessions_active ON collision(id)")
    failure=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True)
    assert failure.returncode and "agent_sessions_active" in failure.stderr,failure.stderr
    check(sql("SELECT version FROM aegis_version"),"4")
    check(sql("SELECT to_regclass('agent_sessions') IS NULL AND to_regclass('agent_profiles') IS NULL"),"t")
    check(history(),before)
    sql("DROP TABLE collision")
    sql("CREATE DATABASE pre_upgrade")
    pre=dsn.replace("dbname=postgres","dbname=pre_upgrade")
    restore=tmp/"v4-restore"
    blob_backup.restore(pre,bundle,restore)
    with service(old,dict(env,AEGIS_DSN=pre,AEGIS_BLOB_DIR=str(restore))) as url:
        api=Client(url,tokens)
        check([must(api,"viewer","GET",x) for x in paths],original)
        check(execution.raw(api,"viewer","GET",p+f"/artifacts/{item['id']}/versions/1/content"),body)
    run([new,"migrate"],env=env)
    run([new,"migrate"],env=env)
    check(sql("SELECT version FROM aegis_version"),str(EXPECTED_CURRENT_SCHEMA))
    check(history(),before)
    sql("ALTER TABLE members DISABLE TRIGGER invalidate_agent_capability_role")
    guarded=subprocess.run([new,"serve"],env=env,capture_output=True,text=True,timeout=8)
    assert guarded.returncode and "incomplete" in guarded.stderr,guarded.stderr
    sql("ALTER TABLE members ENABLE TRIGGER invalidate_agent_capability_role")
    with service(new,env) as url:
        api=Client(url,tokens)
        compare_old(original,[must(api,"viewer","GET",x) for x in paths])
        job=must(api,"editor","POST",p+"/jobs",{"material_id":material},201)["id"]
        permission(api,p,"model.invoke@1");permission(api,p,"words@1")
        key=request(job,[{"kind":"artifact","id":item["id"],"version":1}],"v5")
        sid=start(api,p,key)
        result=wait(api,p,sid)
        check(result["state"],"succeeded")
    latest=tmp/"post-v5"
    check(blob_backup.backup(dsn,blob,latest)["schema"],EXPECTED_CURRENT_SCHEMA)
    sql("CREATE DATABASE post_upgrade")
    post=dsn.replace("dbname=postgres","dbname=post_upgrade")
    fresh=tmp/"v5-restore"
    blob_backup.restore(post,latest,fresh)
    with service(new,dict(env,AEGIS_DSN=post,AEGIS_BLOB_DIR=str(fresh))) as url:
        api=Client(url,tokens)
        check(must(api,"viewer","GET",p+f"/agent-sessions/{sid}"),result)
        check(start(api,p,key),sid)
        check(execution.raw(api,"viewer","GET",p+f"/artifacts/{item['id']}/versions/1/content"),body)
    print(f"PASS e846c25 v4 real execution/legacy review/file, {len(tables)} historical tables compared, late DDL rollback")
    print(f"PASS missing role-revocation guard blocks startup; separate v4 restore with old binary; v{EXPECTED_CURRENT_SCHEMA} paired restore with exact archive snapshot, invocation and draft")


if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-v5-",dir=os.getenv("AEGIS_TEST_TMPDIR","/tmp")) as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):exercise(tmp,dsn,sql)
