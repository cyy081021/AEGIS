"""Exercise an actual component-3 database through failure, cutover and paired restore."""
import argparse
from pathlib import Path
import tempfile

from acceptance import ROOT, database, run, service
from core_c2_joint import rejection
from core_c3_run import save
from http_fixture import Client, must
from migration_core_c0 import build_revision
from migration_core_c1 import readback, restored_env, setup_old
from migration_v4 import blob_backup

BASE = "35290e5c9756a2bee8111e3881f860cdf7abf30d"


def exercise(tmp, dsn, sql):
    _, env, tokens, history = setup_old(tmp,dsn)
    old = build_revision(tmp,BASE)
    new = tmp/"aegis-c31"
    run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
    run([old,"migrate"],env=env)
    p=history["project"]
    with service(old,env) as origin:
        api=Client(origin,tokens)
        before=must(api,"editor","GET",p+"/materials/"+str(history["material"]))
        busy=rejection(new,"migrate",env,"disconnect")
    assert sql("SELECT version FROM fixed_context_schema")=="3"
    pair=tmp/"before"
    pre=blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),pair)
    original=restored_env(tmp,"c31_before",env,pair,sql)
    readback(old,original,tokens,history)
    sql("""CREATE FUNCTION stop_c31() RETURNS event_trigger LANGUAGE plpgsql AS $$
      BEGIN IF EXISTS (SELECT FROM fixed_context_schema WHERE version=4) THEN
      RAISE EXCEPTION 'injected C31 version failure'; END IF; END $$;
      CREATE EVENT TRIGGER stop_c31 ON ddl_command_end WHEN TAG IN ('ALTER TABLE') EXECUTE FUNCTION stop_c31()""")
    failed=rejection(new,"migrate",env,"injected C31 version failure")
    assert sql("SELECT version FROM fixed_context_schema")=="3"
    assert sql("SELECT to_regprocedure('aegis_c31_require_document_profile()') IS NULL")=="t"
    sql("DROP EVENT TRIGGER stop_c31; DROP FUNCTION stop_c31()")
    readback(old,env,tokens,history)
    for _ in range(2): run([new,"migrate"],env=env)
    assert sql("SELECT version FROM fixed_context_schema")=="4"
    assert sql("SELECT version FROM aegis_version")=="9"
    fenced={mode:rejection(old,mode,env,"fixed context schema") for mode in ("serve","migrate")}
    readback(new,env,tokens,history)
    bundle=tmp/"after"
    post=blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)
    result=restored_env(tmp,"c31_after",env,bundle,sql)
    readback(new,result,tokens,history)
    with service(new,result) as origin:
        assert must(Client(origin,tokens),"editor","GET",p+"/materials/"+str(history["material"]))==before
    return dict(legacy=BASE,component=[3,4],schema=9,active_writer_rejected=busy,
                injected_failure=failed,old_writer_rejected=fenced,paired_restore=True,
                pre_objects=len(pre["objects"]),post_objects=len(post["objects"]))


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out",type=Path,required=True)
    args=p.parse_args()
    if args.out.exists():raise SystemExit("Use a new evidence path.")
    with tempfile.TemporaryDirectory(prefix="c31-migration-",dir="/tmp") as folder:
        with database(Path(folder)) as (dsn,sql,_):
            save(args.out,exercise(Path(folder),dsn,sql))
    print("PASS schema 3 to 4, injected rollback, old writer and independent paired restore")
