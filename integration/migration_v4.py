"""Upgrade a populated ab2c7a7 database. Restore pre-upgrade dump and v4 DB/file bundle independently."""
import concurrent.futures
import hashlib
import http.client
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
from urllib.parse import urlsplit

from acceptance import EXPECTED_CURRENT_SCHEMA, ROOT, database, run, service
from http_fixture import Client, must
from research_acceptance import check, prepare, node, environment
from runtime_v030 import raw
sys.path.insert(0,str(ROOT/"ops"))
import blob_backup

BASE = "ab2c7a7"
TABLES = ("projects","materials","members","evidence","jobs","audit_events","artifacts","artifact_versions",
          "graph_nodes","graph_node_versions","graph_edges","observation_evidence","findings","finding_reviews","goal_acceptances")


def history(sql):
    # v4 adds nullable evidence_set_version to two old tables; compare all v3 fields.
    return {table:json.loads(sql(f"""SELECT coalesce(jsonb_agg(v ORDER BY v),'[]')
 FROM (SELECT to_jsonb(r) - ARRAY['managed_actor','managed_actor_generation','managed_generation','managed_run_id','managed_step_key'] - 'evidence_set_version' AS v FROM {table} r) t""")) for table in TABLES}


def reviewed_fixture(api):
    p,m,a=prepare(api)
    g=node(api,p,a,"goal","goal","Check manual")
    c=node(api,p,a,"conclusion","conclusion","Manual identifies the format")
    obs=node(api,p,a,"observation","obs","Manual has a format line")
    edge=must(api,"editor","POST",p+f"/graphs/exploration/nodes/{obs['id']}/edges",{
        "from_version":1,"to_node_id":c["id"],"to_version":1,"kind":"supports"},201)
    e=must(api,"editor","POST",p+"/evidence",{"material_id":m,"note":"line 2"},201)["id"]
    link=must(api,"editor","POST",p+"/evidence-links",{"evidence_id":e,"observation_id":obs["id"],"observation_version":1},201)["id"]
    f=must(api,"editor","POST",p+"/findings",{"goal_id":g["id"],"goal_version":1,
                                             "conclusion_id":c["id"],"conclusion_version":1},201)["id"]
    path=p+f"/findings/{f}"
    review=must(api,"owner","POST",path+"/reviews",{"revision":1,"status":"confirmed","link_id":link,"rationale":"Verified line"},201)
    must(api,"owner","POST",path+"/acceptances",{"revision":2,"review_id":review["id"],"rationale":"Approved manual"},201)
    job=must(api,"editor","POST",p+"/jobs",{"material_id":m},201)["id"]
    attempt=must(api,"editor","POST",p+f"/jobs/{job}/claim")["attempt"]
    must(api,"editor","POST",p+f"/jobs/{job}/complete",{"attempt":attempt},204)
    ids=[p,p+f"/artifacts/{a}/versions/1",path,path+"/reviews",path+"/acceptances",p+f"/jobs/{job}",p+"/audit"]
    check(must(api,"viewer","GET",path+"/reviews")["items"][0]["edge_id"],edge["id"])
    return p,m,ids


def compare_old(old,new):
    if isinstance(old,dict):
        for k,v in old.items():
            compare_old(v,new[k])
    elif isinstance(old,list):
        check(len(new),len(old))
        for x,y in zip(old,new):compare_old(x,y)
    else:check(new,old)


def wait_lock(sql,granted):
    end=time.monotonic()+8
    while time.monotonic()<end:
        count=sql(f"""SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted={str(granted).lower()}
 AND classid={blob_backup.LOCK>>32} AND objid={blob_backup.LOCK & 0xffffffff}""")
        if int(count):return
        time.sleep(.025)
    raise AssertionError(("missing blob maintenance lock",granted))


def exercise(tmp,dsn,sql):
    # Build the current binary/config in a separate empty DB, leaving the upgrade target pristine.
    sql("CREATE DATABASE build_fixture")
    new,env,tokens=environment(tmp,dsn.replace("dbname=postgres","dbname=build_fixture"))
    env["AEGIS_DSN"]=dsn
    src=tmp/"historical";src.mkdir()
    archive=tmp/"historical.tar"
    run(["git","archive","--format=tar","--output",archive,BASE],cwd=ROOT)
    with tarfile.open(archive) as f:
        f.extractall(src,filter="data")
    old=tmp/"aegis-v020"
    run(["go","build","-o",old,"./cmd/aegis"],cwd=src)
    check(run([old,"version"]).stdout.strip(),"0.2.0")
    run([old,"migrate"],env=env)
    with service(old,env) as url:
        api=Client(url,tokens);p,m,paths=reviewed_fixture(api)
        old_reads=[must(api,"viewer","GET",x) for x in paths]
    before=history(sql)
    dump=tmp/"pre-v4.dump"
    run([blob_backup.program("pg_dump"),"-Fc","-f",dump,dsn])
    sql("CREATE TABLE collision(id int); CREATE INDEX executions_recovery ON collision(id)")
    blocked=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True)
    assert blocked.returncode!=0 and "executions_recovery" in blocked.stderr
    check(sql("SELECT version FROM aegis_version"),"3")
    check(sql("SELECT to_regclass('artifact_blob_versions') IS NULL AND to_regclass('executions') IS NULL"),"t")
    check(history(sql),before)
    sql("DROP TABLE collision")
    sql("CREATE DATABASE restored_v3")
    old_dsn=dsn.replace("dbname=postgres","dbname=restored_v3")
    run([blob_backup.program("pg_restore"),"--single-transaction","--exit-on-error","--dbname",old_dsn,dump])
    with service(old,dict(env,AEGIS_DSN=old_dsn)) as url:
        api=Client(url,tokens)
        check([must(api,"viewer","GET",x) for x in paths],old_reads)
    run([new,"migrate"],env=env)
    run([new,"migrate"],env=env)
    check(sql("SELECT version FROM aegis_version"),str(EXPECTED_CURRENT_SCHEMA))
    check(history(sql),before)
    root=tmp/"source-blobs";root.mkdir(mode=0o700)
    env["AEGIS_BLOB_DIR"]=str(root)
    bundle=tmp/"bundle"
    body=b"normal widget manual\n"*160000
    with service(new,env) as url:
        api=Client(url,tokens)
        compare_old(old_reads,[must(api,"viewer","GET",x) for x in paths])
        dest=urlsplit(url)
        conn=http.client.HTTPConnection(dest.hostname,dest.port,timeout=15)
        conn.putrequest("POST",dest.path+p+f"/artifact-streams?material_id={m}&name=paired&filename=manual.txt")
        conn.putheader("Authorization","Bearer "+tokens["editor"]);conn.putheader("Content-Length",str(len(body)));conn.endheaders()
        conn.send(body[:65536])
        wait_lock(sql,True)
        with concurrent.futures.ThreadPoolExecutor(1) as pool:
            future=pool.submit(blob_backup.backup,dsn,root,bundle)
            try:
                wait_lock(sql,False)
            finally:
                conn.send(body[65536:])
                response=conn.getresponse()
                answer=json.loads(response.read())
                conn.close()
            check(response.status,201)
            manifest=future.result(timeout=60)
        check(manifest["objects"],[{"key":hashlib.sha256(body).hexdigest(),"size":len(body)}])
        raw_path=p+f"/artifacts/{answer['id']}/versions/1/content"
    sql("CREATE DATABASE restored_v4")
    restored_dsn=dsn.replace("dbname=postgres","dbname=restored_v4")
    recovered=tmp/"restored-blobs"
    blob_backup.restore(restored_dsn,bundle,recovered)
    with service(new,dict(env,AEGIS_DSN=restored_dsn,AEGIS_BLOB_DIR=str(recovered))) as url:
        api=Client(url,tokens)
        check(raw(api,"viewer","GET",raw_path),body)
        compare_old(old_reads[1:-1],[must(api,"viewer","GET",x) for x in paths[1:-1]])

    # Deterministically overlap two restores against one empty database. Hold
    # the first at blob-copy entry; a correct maintenance lock keeps the second
    # from reaching its own copy until the first commits, then its empty-DB check
    # rejects it before publishing the losing target.
    sql("CREATE DATABASE restore_race")
    race_dsn=dsn.replace("dbname=postgres","dbname=restore_race")
    winning_dir=tmp/"restore-race-winner"
    losing_dir=tmp/"restore-race-loser"
    first_copy=threading.Event();release_first=threading.Event();second_copy=threading.Event()
    copy_state=threading.Lock();copy_calls=0
    original_copy=blob_backup.checked_copy
    def gated_copy(source,destination,objects):
        nonlocal copy_calls
        with copy_state:
            copy_calls+=1
            call=copy_calls
        if call==1:
            first_copy.set()
            if not release_first.wait(45):
                raise TimeoutError("race fixture did not release first restore")
        else:
            second_copy.set()
        return original_copy(source,destination,objects)
    blob_backup.checked_copy=gated_copy
    early_second_copy=False
    try:
        with concurrent.futures.ThreadPoolExecutor(2) as pool:
            first=pool.submit(blob_backup.restore,race_dsn,bundle,winning_dir)
            if not first_copy.wait(15):
                release_first.set()
                raise AssertionError("first restore did not reach the controlled copy point")
            second=pool.submit(blob_backup.restore,race_dsn,bundle,losing_dir)
            try:
                wait_lock(lambda q: blob_backup.once(race_dsn,q),False)
                early_second_copy=second_copy.is_set()
            finally:
                release_first.set()
            first.result(timeout=90)
            try:
                second.result(timeout=30)
            except ValueError as err:
                check("empty dedicated database" in str(err),True)
            else:
                raise AssertionError("second restore unexpectedly committed")
    finally:
        release_first.set()
        blob_backup.checked_copy=original_copy
    check(early_second_copy,False)
    check(winning_dir.is_dir(),True)
    check(losing_dir.exists(),False)
    check(blob_backup.once(race_dsn,"SELECT storage_id FROM artifact_blob_store_identity WHERE singleton"),manifest["storage_id"])
    key=manifest["objects"][0]["key"]
    blob_backup.object_path(bundle/"blobs",key).write_bytes(b"damaged backup")
    sql("CREATE DATABASE refused_v4")
    try:
        blob_backup.restore(dsn.replace("dbname=postgres","dbname=refused_v4"),bundle,tmp/"refused-blobs")
    except ValueError as err:
        assert "integrity" in str(err)
    else:
        raise AssertionError("corrupt bundle accepted")
    check((tmp/"refused-blobs").exists(),False)
    # A valid dump paired with an incomplete manifest must not commit database rows.
    incomplete=dict(manifest,objects=[])
    (bundle/"manifest.json").write_text(json.dumps(incomplete))
    refused_dsn=dsn.replace("dbname=postgres","dbname=refused_v4")
    try:
        blob_backup.restore(refused_dsn,bundle,tmp/"unpublished-store")
    except subprocess.CalledProcessError:
        pass
    else:
        raise AssertionError("incomplete inventory committed")
    check(blob_backup.once(refused_dsn,"SELECT to_regclass('aegis_version') IS NULL"),"t")
    check((tmp/"unpublished-store").exists(),False)
    print("PASS ab2c7a7 populated v3, failed v4 DDL rolls back, independent pre-upgrade restore readable by old binary")
    print(f"PASS v3-to-v{EXPECTED_CURRENT_SCHEMA} full historical row projection, legacy API and review acceptance preserved")
    print("PASS bundle blocked on active upload, restore pair committed, competing restore published no losing directory, corrupted backup refused")


if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-v4-migration-",dir=os.getenv("AEGIS_TEST_TMPDIR", "/tmp")) as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):
            exercise(tmp,dsn,sql)
