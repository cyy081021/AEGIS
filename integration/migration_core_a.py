"""Upgrade the actual v0.6 Preview database and restore both database/Blob pairs."""
from pathlib import Path
import base64
import hashlib
import json
import os
import subprocess
import tarfile
import tempfile

from acceptance import ROOT, database, run, service
from agent_v040 import configuration, permission, request, start, wait
from core_a_fixtures import publish, launch, material_ref, context_request, validate
from http_fixture import Client, must
from migration_v4 import reviewed_fixture, blob_backup
from research_acceptance import check, prepare, node
import runtime_v030 as local

BASE="f4ac069"

def exercise(tmp,dsn,sql):
    sql("CREATE DATABASE config_fixture")
    new,env,tokens=local.setup(tmp,dsn.replace("dbname=postgres","dbname=config_fixture"))
    env.update(AEGIS_DSN=dsn,AEGIS_AGENT_FIXTURES="1")
    blob=Path(env["AEGIS_BLOB_DIR"])
    src=tmp/"preview-source"; src.mkdir()
    run(["git","archive","-o",tmp/"preview.tar",BASE],cwd=ROOT)
    with tarfile.open(tmp/"preview.tar") as archive:
        archive.extractall(src,filter="data")
    old=tmp/"aegis-preview"
    run(["go","build","-o",old,"./cmd/aegis"],cwd=src)
    check(run([old,"version"]).stdout.strip(),"0.4.1")
    run([old,"migrate"],env=env)
    body=b"Atlas release manual. Format: text.\n"*52000
    with service(old,env) as url:
        api=Client(url,tokens)
        p,m,paths=reviewed_fixture(api)
        prepare(api)
        raw=local.raw(api,"editor","POST",p+f"/artifact-streams?material_id={m}&name=archive&filename=manual.txt",body)
        artifact=json.loads(raw)["id"]
        content_path=p+f"/artifacts/{artifact}/versions/1/content"
        component=node(api,p,artifact,"component","archive-reader","Document reader")
        second=must(api,"editor","POST",p+f"/artifacts/{artifact}/versions",{"expected_revision":1,"filename":"manual.txt","content_base64":base64.b64encode(b"Updated plain text").decode()},201)
        check(second["version"],2)
        paths += [p+f"/graphs/asset/nodes/{component['id']}",p+f"/artifacts/{artifact}/versions/2"]
        local.grant(api,p)
        ex=local.start(api,p,local.request(artifact,"preview",expected_sha256=hashlib.sha256(body).hexdigest()))
        check(local.terminal(api,p,ex)["state"],"succeeded")
        material=must(api,"viewer","GET",p+f"/materials/{m}")
        job=must(api,"editor","POST",p+"/jobs",{"material_id":m},201)["id"]
        for cap in ("model.invoke@1","words@1"): permission(api,p,cap)
        paths += [p+f"/executions/{ex}",p+f"/materials/{m}",p+"/graphs/exploration/nodes",p+"/graphs/asset/nodes"]
        for name,provider,expected in (("accepted-doc","mock-v1","succeeded"),("refused-doc","mock-refuse","refused")):
            configuration(api,p,name,provider)
            sid=start(api,p,request(job,[{"kind":"material","id":m}],name,profile=name))
            check(wait(api,p,sid)["state"],expected)
            paths += [p+f"/agent-sessions/{sid}",p+f"/agent-sessions/{sid}/context",p+f"/agent-configs/{name}"]
        original=[must(api,"viewer","GET",path) for path in paths]
    check(sql("SELECT version FROM aegis_version"),"5")
    cols=json.loads(sql("""SELECT jsonb_object_agg(table_name,cols) FROM (
        SELECT table_name,string_agg(quote_ident(column_name),',' ORDER BY ordinal_position) cols
        FROM information_schema.columns WHERE table_schema=current_schema() AND table_name<>'aegis_version'
        AND table_name IN (SELECT tablename FROM pg_tables WHERE schemaname=current_schema()) GROUP BY table_name) s"""))
    def history():
        return {t:sql(f"SELECT count(*)||':'||md5(coalesce(jsonb_agg(to_jsonb(q) ORDER BY to_jsonb(q))::text,'')) FROM (SELECT {columns} FROM {t}) q") for t,columns in cols.items()}
    before=history()
    bundle=tmp/"v5-pair"
    check(blob_backup.backup(dsn,blob,bundle)["schema"],5)
    def restore(label,binary,bundle,callback):
        sql("CREATE DATABASE "+label)
        clone=dsn.replace("dbname=postgres","dbname="+label)
        folder=tmp/label
        blob_backup.restore(clone,bundle,folder)
        with service(binary,dict(env,AEGIS_DSN=clone,AEGIS_BLOB_DIR=str(folder))) as url:
            api=Client(url,tokens)
            callback(api)
            check(local.raw(api,"viewer","GET",content_path),body)
    restore("restored5",old,bundle,lambda api:check([must(api,"viewer","GET",x) for x in paths],original))
    # The final statement of the v6 version transition is made to fail.
    sql("ALTER TABLE aegis_version ADD CONSTRAINT old_version_only CHECK(version<=5)")
    failure=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True)
    assert failure.returncode and "006d_version.sql" in failure.stderr,failure.stderr
    check(sql("SELECT version FROM aegis_version"),"5")
    check(sql("SELECT to_regclass('project_member_epochs') IS NULL AND to_regclass('workflow_runs') IS NULL AND to_regclass('context_snapshots') IS NULL"),"t")
    check(history(),before)
    sql("ALTER TABLE aegis_version DROP CONSTRAINT old_version_only")
    run([new,"migrate"],env=env); run([new,"migrate"],env=env)
    check(sql("SELECT version FROM aegis_version"),"9")
    check(history(),before)
    check(sql("SELECT count(*) FROM jobs WHERE managed_run_id IS NOT NULL"),"0")
    check(sql("SELECT (SELECT count(*) FROM members)=(SELECT count(*) FROM project_member_epochs WHERE generation=1 AND present)"),"t")
    denied=subprocess.run([old,"serve"],env=env,capture_output=True,text=True,timeout=8)
    assert denied.returncode and "schema version 9" in denied.stderr
    sql("ALTER TABLE members DISABLE TRIGGER track_member_epoch")
    denied=subprocess.run([new,"serve"],env=env,capture_output=True,text=True,timeout=8)
    assert denied.returncode and "incomplete" in denied.stderr
    sql("ALTER TABLE members ENABLE TRIGGER track_member_epoch")
    check(sql("SELECT count(*) FROM materials m WHERE NOT EXISTS(SELECT FROM context_material_chunks c WHERE c.project_id=m.project_id AND c.material_id=m.id)"),"0")
    with service(new,env) as url:
        api=Client(url,tokens)
        check([must(api,"viewer","GET",x) for x in paths],original)
        definition=publish(api,p)
        rid=must(api,"editor","POST",p+"/workflow-runs",launch(definition,m,"from-preview"),202)["id"]
        snapshot=must(api,"editor","POST",p+"/context-snapshots",context_request([material_ref(m,material["body"])],"from-preview"),201)
        validate("snapshotReceipt",snapshot)
        def read_new(api):
            return [must(api,"editor","GET",x) for x in (p+f"/workflow-runs/{rid}",p+f"/context-snapshots/{snapshot['id']}",p+f"/context-snapshots/{snapshot['id']}/items")]
        expected=read_new(api)
    latest=tmp/"v6-pair"
    check(blob_backup.backup(dsn,blob,latest)["schema"],9)
    restore("restored6",new,latest,lambda api:check(read_new(api),expected))
    print(json.dumps({"baseline":BASE,"from":5,"to":9,"historical_columns_row_digests":before,
         "http_projections":len(paths),"blob_bytes":len(body),"blob_sha256":hashlib.sha256(body).hexdigest(),
         "v5_restore":"passed","final_ddl_rollback":"passed","no_fictional_step_bindings":True,
         "old_binary_rejects_9":True,"guard_removal_rejected":True,"v9_restore":"passed"},sort_keys=True))

if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-core-a-",dir=os.environ.get("AEGIS_TEST_TMPDIR","/tmp")) as folder:
        with database(Path(folder)) as (dsn,sql,_): exercise(Path(folder),dsn,sql)
