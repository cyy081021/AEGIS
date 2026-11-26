"""Upgrade and independently restore a v7 service fixture with immutable v3 snapshots and Blob data."""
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
from research_acceptance import prepare
import runtime_v030 as local

BASE = "88dcca74ac6c4ad87cbd4ebd92296d96f52939ca"


def exercise(tmp, dsn, sql):
    sql("CREATE DATABASE setup_fixture")
    new, env, tokens = local.setup(tmp, dsn.replace("dbname=postgres","dbname=setup_fixture"))
    env.update(AEGIS_DSN=dsn)
    src = tmp/"src"
    src.mkdir()
    tar = tmp/"base.tar"
    run(["git","archive","-o",tar,BASE,"go.mod","go.sum","cmd","internal"],cwd=ROOT)
    with tarfile.open(tar) as f:
        f.extractall(src,filter="data")
    old = tmp/"v7"
    run(["go","build","-o",old,"./cmd/aegis"],cwd=src)
    run([old,"migrate"],env=env)
    content = b"Evidence fixture\n"*90000
    with service(old,env) as url:
        api=Client(url,tokens)
        p,m,_=prepare(api)
        streamed=local.raw(api,"editor","POST",p+f"/artifact-streams?material_id={m}&name=transfer-manual&filename=en.txt",content)
        blobpath=p+f"/artifacts/{json.loads(streamed)['id']}/versions/1/content"
        req=dict(context_request([],"replay","Widget"),retrieval_policy_version=3)
        receipt=must(api,"editor","POST",p+"/context-snapshots",req,201)
        snapshot=p+f"/context-snapshots/{receipt['id']}"
        items=must(api,"editor","GET",snapshot+"/items")
        assert items["items"]
        sourcepath=snapshot+"/items/1/sources"
        sources=must(api,"editor","GET",sourcepath)
    def verify(binary,env):
        with service(binary,env) as url:
            api=Client(url,tokens)
            assert must(api,"editor","GET",snapshot)==receipt
            assert must(api,"editor","GET",snapshot+"/items")==items
            assert must(api,"editor","GET",sourcepath)==sources
            assert local.raw(api,"editor","GET",blobpath)==content
            assert must(api,"editor","POST",p+"/context-snapshots",req,201)==receipt
    def restore(binary,version):
        bundle=tmp/f"backup{version}"
        assert blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)["schema"]==version
        name=f"restored{version}"
        sql("CREATE DATABASE "+name)
        other=dsn.replace("dbname=postgres","dbname="+name)
        blob_backup.restore(other,bundle,tmp/name)
        verify(binary,dict(env,AEGIS_DSN=other,AEGIS_BLOB_DIR=str(tmp/name)))
    restore(old,7)
    sql("ALTER TABLE aegis_version ADD CONSTRAINT simulate_failure CHECK(version=7)")
    fail=subprocess.run([new,"migrate"],env=env,text=True,capture_output=True)
    assert fail.returncode and "008_multilingual" in fail.stderr
    assert sql("SELECT version FROM aegis_version")=="7"
    assert sql("SELECT to_regclass('context_search_chunks') IS NULL")=="t"
    verify(old,env)
    sql("ALTER TABLE aegis_version DROP CONSTRAINT simulate_failure")
    run([new,"migrate"],env=env)
    run([new,"migrate"],env=env)
    assert sql("SELECT count(*) FROM context_material_chunks c LEFT JOIN context_search_chunks s USING(project_id,material_id,start_char) WHERE s.words IS NULL")=="0"
    with service(new,env) as url:
        api=Client(url,tokens)
        for v in (4,5):
            r=must(api,"editor","POST",p+"/context-snapshots",dict(req,request_key=f"new-{v}",retrieval_policy_version=v),201)
            assert r["retrieval_policy_version"]==v and r["selected_count"]>0
    verify(new,env)
    restore(new,9)
    print(json.dumps(dict(baseline=BASE,schema="7->9",rollback=True,restored=[7,9],historical_snapshot=True,
          historical_sources=True,idempotent_replay=True,chunk_backfill=True,blob_sha256=hashlib.sha256(content).hexdigest())))

if __name__=="__main__":
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, database(Path(folder)) as (dsn,sql,_):
        exercise(Path(folder),dsn,sql)
