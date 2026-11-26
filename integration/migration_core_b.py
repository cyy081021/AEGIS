"""Exercise the independent component migration on a real populated Core-A.2 database."""
import hashlib
import json
from pathlib import Path
import subprocess
import tarfile
import tempfile

from acceptance import ROOT,database,run,service
from http_fixture import Client,must
from migration_v4 import blob_backup
from research_acceptance import prepare
import runtime_v030 as local

BASE="66d1f49c43fb706676fa4c20cdbfa2976b8c4cf1"
MARKER="coreb_schema_marker"
COLLISION="coreb_invocations_page"

def exercise(tmp,dsn,sql):
    sql("CREATE DATABASE setup_only")
    binary,env,tokens=local.setup(tmp,dsn.replace("dbname=postgres","dbname=setup_only"))
    env["AEGIS_DSN"]=dsn
    archive=tmp/"baseline.tar"
    run(["git","archive","-o",archive,BASE,"go.mod","go.sum","cmd","internal"],cwd=ROOT)
    src=tmp/"src"
    src.mkdir()
    with tarfile.open(archive) as f:
        f.extractall(src,filter="data")
    old=tmp/"v8"
    run(["go","build","-o",old,"./cmd/aegis"],cwd=src)
    run([old,"migrate"],env=env)
    content=b"Independent component migration and Blob restore.\n"*30000
    with service(old,env) as url:
        api=Client(url,tokens)
        p,mid,_=prepare(api)
        obj=json.loads(local.raw(api,"editor","POST",p+f"/artifact-streams?material_id={mid}&name=bundle&filename=doc.txt",content))
        blob=p+f"/artifacts/{obj['id']}/versions/1/content"
        previous=must(api,"editor","GET",p+f"/materials/{mid}")
    def verify(exe,settings):
        with service(exe,settings) as url:
            api=Client(url,tokens)
            assert must(api,"editor","GET",p+f"/materials/{mid}")==previous
            assert local.raw(api,"editor","GET",blob)==content
    def restore(exe,label):
        bundle=tmp/("bundle"+label)
        assert blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)["schema"]==(8 if label=="before" else 9)
        name="restored_"+label
        sql("CREATE DATABASE "+name)
        other=dsn.replace("dbname=postgres","dbname="+name)
        blob_backup.restore(other,bundle,tmp/name)
        verify(exe,dict(env,AEGIS_DSN=other,AEGIS_BLOB_DIR=str(tmp/name)))
        return other
    restore(old,"before")
    sql("CREATE TABLE "+COLLISION+"(fixture integer)")
    # Inject a late failing DDL through a standard event trigger, transaction-bound.
    sql("""CREATE FUNCTION dual_fixture_ddl() RETURNS event_trigger LANGUAGE plpgsql AS $$
        BEGIN IF to_regclass('coreb_schema_marker') IS NOT NULL THEN RAISE EXCEPTION 'fixture migration failure'; END IF; END $$;
        CREATE EVENT TRIGGER dual_fixture_interrupt ON ddl_command_end EXECUTE FUNCTION dual_fixture_ddl();""")
    fail=subprocess.run([binary,"migrate"],env=env,capture_output=True,text=True)
    assert fail.returncode, fail.stderr
    assert sql("SELECT to_regclass('"+MARKER+"') IS NULL")=="t"
    sql("DROP EVENT TRIGGER dual_fixture_interrupt; DROP FUNCTION dual_fixture_ddl(); DROP TABLE "+COLLISION)
    verify(old,env)
    for _ in range(2):
        run([binary,"migrate"],env=env)
    assert sql("SELECT version FROM "+MARKER)=="1"
    verify(binary,env)
    other=restore(binary,"after")
    assert blob_backup.once(other,"SELECT version FROM "+MARKER)=="1"
    print(json.dumps({"baseline":BASE,"component":MARKER,"base_schema":9,"component_version":1,
        "failed_migration_rolled_back":True,"old_and_new_bundles_read_back":True,
        "old_material_equal":True,"blob_sha256":hashlib.sha256(content).hexdigest()}))

if __name__=="__main__":
    with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,sql,_):
        exercise(Path(folder),dsn,sql)
