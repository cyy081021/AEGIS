"""Companion compatibility test for offline component 4→5."""
import argparse
from pathlib import Path
import tempfile

from acceptance import ROOT, database, run, service
from core_c2_joint import rejection
from core_c31 import freeze
from core_c1_joint import pin
from core_c3_run import save
from http_fixture import Client, must
from migration_core_c0 import build_revision
from migration_core_c1 import readback, restored_env, setup_old
from migration_v4 import blob_backup

BASE = "d49fde93eb7b72daddb2e80535fa423439a0630d"


def exercise(tmp,dsn,sql):
    _,env,tokens,history=setup_old(tmp,dsn)
    old=build_revision(tmp,BASE)
    new=tmp/"aegis-feedback"
    run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
    run([old,"migrate"],env=env)
    assert sql("SELECT version FROM fixed_context_schema")=="4"
    p=history["project"]
    with service(old,env) as url:
        editor=Client(url,tokens)
        typed=Client(url.replace("/v1/projects","/v2/projects"),tokens)
        doc=must(editor,"editor","GET",p+"/materials/"+str(history["material"]))
        snap=freeze(typed,p,[pin("material",history["material"],"preserved",doc["body"].encode())])
        route=p+"/fixed-context-snapshots/"+str(snap["id"])
        busy=rejection(new,"migrate",env,"disconnect")
    before=tmp/"before"
    pre=blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),before)
    readback(old,restored_env(tmp,"feedback_before",env,before,sql),tokens,history)
    sql("""CREATE FUNCTION interrupt_feedback() RETURNS event_trigger LANGUAGE plpgsql AS $$
      BEGIN IF EXISTS (SELECT FROM fixed_context_schema WHERE version=5) THEN
      RAISE EXCEPTION 'injected feedback DDL failure'; END IF; END $$;
      CREATE EVENT TRIGGER interrupt_feedback ON ddl_command_end WHEN TAG IN ('ALTER TABLE') EXECUTE FUNCTION interrupt_feedback()""")
    failure=rejection(new,"migrate",env,"injected feedback DDL failure")
    assert sql("SELECT version FROM fixed_context_schema")=="4"
    assert sql("SELECT to_regclass('coreb_document_feedback') IS NULL")=="t"
    sql("DROP EVENT TRIGGER interrupt_feedback; DROP FUNCTION interrupt_feedback()")
    with service(old,env) as url:
        assert must(Client(url,tokens),"editor","GET",route)==snap
    for _ in range(2):run([new,"migrate"],env=env)
    assert sql("SELECT version FROM fixed_context_schema")=="5"
    assert sql("SELECT version FROM aegis_version")=="9"
    fenced={mode:rejection(old,mode,env,"fixed context schema") for mode in ("serve","migrate")}
    readback(new,env,tokens,history)
    bundle=tmp/"after"
    post=blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)
    restored=restored_env(tmp,"feedback_after",env,bundle,sql)
    readback(new,restored,tokens,history)
    with service(new,restored) as url:
        assert must(Client(url,tokens),"editor","GET",route)==snap
    return dict(base=BASE,versions=[4,5],schema=9,pre_objects=len(pre["objects"]),post_objects=len(post["objects"]),
                busy=busy,rolled_back=failure,fenced=fenced,fixed_snapshot=snap)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out",type=Path,required=True)
    args=p.parse_args()
    if args.out.exists():raise SystemExit("Use a new evidence path.")
    with tempfile.TemporaryDirectory(dir="/tmp",prefix="feedback-migration-") as folder:
        with database(Path(folder)) as (dsn,sql,_):
            save(args.out,exercise(Path(folder),dsn,sql))
    print("PASS populated component 4→5, injected failure rollback and two independent DB/Blob restores")
