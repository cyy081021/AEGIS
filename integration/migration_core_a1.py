"""Upgrade a v6 database created by the Core-A acceptance binary, including snapshots and Blob data."""
import hashlib
import json
import subprocess
import tarfile
import tempfile
from pathlib import Path

from acceptance import ROOT, database, run, service
from core_a_fixtures import context_request
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import check, prepare
import runtime_v030 as local


def exercise(tmp, dsn, sql):
    sql("CREATE DATABASE config_fixture")
    new, env, tokens=local.setup(tmp,dsn.replace("dbname=postgres","dbname=config_fixture"))
    env.update(AEGIS_DSN=dsn)
    src=tmp/"src"
    src.mkdir()
    run(["git","archive","-o",tmp/"baseline.tar","c9d36ba"],cwd=ROOT)
    with tarfile.open(tmp/"baseline.tar") as archive:
        archive.extractall(src,filter="data")
    old=tmp/"core-a"
    run(["go","build","-o",old,"./cmd/aegis"],cwd=src)
    run([old,"migrate"],env=env)
    with service(old,env) as url:
        api=Client(url,tokens)
        p,m,_=prepare(api)
        data=b"Migration fixture blob.\n"*70000
        stream=local.raw(api,"editor","POST",p+f"/artifact-streams?material_id={m}&name=report&filename=manual.txt",data)
        art=json.loads(stream)["id"]
        blobpath=p+f"/artifacts/{art}/versions/1/content"
        req=context_request([],"original","Widget")
        receipt=must(api,"editor","POST",p+"/context-snapshots",req,201)
        path=p+f"/context-snapshots/{receipt['id']}"
        original=must(api,"editor","GET",path+"/items")
    def verify(api):
        check(must(api,"editor","GET",path),receipt)
        check(must(api,"editor","GET",path+"/items"),original)
        check(local.raw(api,"editor","GET",blobpath),data)
    def restore(binary,version,bundle):
        name="restored"+str(version)
        sql("CREATE DATABASE "+name)
        clone=dsn.replace("dbname=postgres","dbname="+name)
        folder=tmp/name
        blob_backup.restore(clone,bundle,folder)
        with service(binary,dict(env,AEGIS_DSN=clone,AEGIS_BLOB_DIR=str(folder))) as url:
            verify(Client(url,tokens))
    blob=Path(env["AEGIS_BLOB_DIR"])
    before=tmp/"pair6"
    check(blob_backup.backup(dsn,blob,before)["schema"],6)
    restore(old,6,before)
    sql("ALTER TABLE aegis_version ADD CONSTRAINT inject_old_only CHECK(version=6)")
    fail=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True)
    assert fail.returncode and "007_context_quality.sql" in fail.stderr,fail.stderr
    check(sql("SELECT version FROM aegis_version"),"6")
    check(sql("SELECT to_regclass('context_material_identity') IS NULL"),"t")
    with service(old,env) as url:
        verify(Client(url,tokens))
    sql("ALTER TABLE aegis_version DROP CONSTRAINT inject_old_only")
    run([new,"migrate"],env=env)
    run([new,"migrate"],env=env)
    check(sql("SELECT count(*) FROM materials m LEFT JOIN context_material_identity i ON(i.project_id,i.material_id)=(m.project_id,m.id) WHERE i.digest IS DISTINCT FROM sha256(convert_to(m.body,'UTF8'))"),"0")
    with service(new,env) as url:
        api=Client(url,tokens)
        verify(api)
        check(must(api,"editor","POST",p+"/context-snapshots",req,201),receipt)
        newreceipt=must(api,"editor","POST",p+"/context-snapshots",dict(req,request_key="after",retrieval_policy_version=3),201)
        newpath=p+f"/context-snapshots/{newreceipt['id']}/items/1/sources"
        sources=must(api,"editor","GET",newpath)
    after=tmp/"pair7"
    check(blob_backup.backup(dsn,blob,after)["schema"],7)
    restore(new,7,after)
    with service(new,dict(env,AEGIS_DSN=dsn.replace("dbname=postgres","dbname=restored7"),AEGIS_BLOB_DIR=str(tmp/"restored7"))) as url:
        check(must(Client(url,tokens),"editor","GET",newpath),sources)
    print(json.dumps({"old":"c9d36ba","migration":"6->7","v6_independent_restore":True,"failed_ddl_rolls_back_index_and_version":True,"old_snapshot_and_idempotency":True,"historical_hash_backfill":True,"v7_restored_aliases":len(sources["items"]),"paired_blob_sha256":hashlib.sha256(data).hexdigest()}))
if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-a1-upgrade-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):exercise(tmp,dsn,sql)
