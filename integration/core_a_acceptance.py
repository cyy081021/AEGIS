"""Real HTTP/PG/Blob tests for WF-01 and CX-01. Kills the service at transaction boundaries."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
from pathlib import Path
import tempfile
import time

from acceptance import database, service
from core_a_fixtures import (DEFINITION, await_run, context_request, grant_scheduler, launch,
                             material_ref, publish, validate)
from http_fixture import Client, must
from migration_v4 import reviewed_fixture
from research_acceptance import BODY, check, node
import runtime_v030 as local

def repeated(fn):
    with ThreadPoolExecutor(16) as pool:
        return list(pool.map(lambda _: fn(),range(16)))

def verify_items(api,p,snapshot,expected):
    result=must(api,"editor","GET",p+f"/context-snapshots/{snapshot}/items?limit=50")["items"]
    selected={str(r["source_ref"]["id"]):r for r in result if r.get("content")}
    for mid,body in expected.items():
        r=selected[str(mid)]
        start,end=r["range_start"],r["range_end"]
        check(body.encode()[start:end].decode(),r["content"])
        check(hashlib.sha256(r["content"].encode()).hexdigest(),r["derived_sha256"])
        check(hashlib.sha256(body.encode()).hexdigest(),r["original_sha256"])
    return selected

def until(sql,query,expected,seconds=25):
    end=time.monotonic()+seconds
    while time.monotonic()<end:
        if sql(query)==expected: return
        time.sleep(.03)
    raise AssertionError(("timed out",query,sql(query)))

def exercise(tmp,dsn,sql,restart):
    exe,env,tokens=local.setup(tmp,dsn)
    boot=dict(env,AEGIS_WORKERS="3")
    with service(exe,env) as base:
        api=Client(base,tokens)
        p,material,paths=reviewed_fixture(api)
        other,foreign,other_paths=reviewed_fixture(api)
        foreign_review=must(api,"viewer","GET",next(u for u in other_paths if u.endswith("/reviews")))["items"][0]["id"]
        grant_scheduler(api,p)
        # An immutable old judgment must survive both successful and returned gates.
        judgments=[u for u in paths if "/findings/" in u]
        artifact=int(sql(f"SELECT min(id) FROM artifacts WHERE project_id={int(p[1:])} AND material_id={int(material)}"))
        goal=node(api,p,artifact,"goal","unreviewed-document","Check the line ending")
        claim=node(api,p,artifact,"conclusion","unreviewed-answer","The handbook describes LF")
        finding=must(api,"editor","POST",p+"/findings",{"goal_id":goal["id"],"goal_version":1,
                     "conclusion_id":claim["id"],"conclusion_version":1},201)["id"]
        candidate=p+f"/findings/{finding}"
        judgments += [candidate,candidate+"/reviews",candidate+"/acceptances"]
        check(must(api,"viewer","GET",candidate)["status"],"candidate")
        check(must(api,"viewer","GET",candidate+"/acceptances")["items"],[])
        before=[must(api,"viewer","GET",u) for u in judgments]
        finding_ref={"kind":"finding","id":str(finding),"version":must(api,"viewer","GET",candidate)["revision"]}
        receipt=must(api,"editor","POST",p+"/context-snapshots",context_request([finding_ref],"finding-summary"),201)
        rows=must(api,"editor","GET",p+f"/context-snapshots/{receipt['id']}/items")["items"]
        summary=next(x for x in rows if x["source_ref"]==finding_ref)
        assert summary["representation"]=="summary" and summary["range_start"] is None
        assert json.loads(summary["content"])["status"]=="candidate"
        check(hashlib.sha256(summary["content"].encode()).hexdigest(),summary["derived_sha256"])
        print("PASS candidate Finding retrieved by revision as derived summary with no original byte range",flush=True)
        docs=["Widget format release: plain text.\n"+"前言 "*2600,"Widget format erratum: UTF-8 text with LF.\n"+"注 "*500]
        mids=[must(api,"editor","POST",p+"/materials",{"name":name,"body":body},201)["id"]
              for name,body in zip(("release-format","format-erratum"),docs)]
        refs=[material_ref(mid,body) for mid,body in zip(mids,docs)]
        req=context_request(refs,"format-regression","Widget format")
        receipts=repeated(lambda:must(api,"editor","POST",p+"/context-snapshots",req,201))
        for receipt in receipts: validate("snapshotReceipt",receipt)
        check(len({r["id"] for r in receipts}),1)
        snap=receipts[0]["id"]
        selection=verify_items(api,p,snap,dict(zip(mids,docs)))
        assert "plain text" in selection[str(mids[0])]["content"] and "UTF-8" in selection[str(mids[1])]["content"]
        check(receipts[0]["state"],"ready")
        check(sql("SELECT count(*) FROM agent_model_invocations"),"0")
        must(api,"editor","POST",p+"/context-snapshots",dict(req,query="different"),409)
        # The digest and foreign ID are valid and this identity belongs to both projects.
        must(api,"editor","POST",p+"/context-snapshots",context_request([material_ref(foreign,BODY.decode())],"foreign"),404)
        check(sql("SELECT count(*) FROM context_snapshots WHERE request_key='foreign'"),"0")
        must(api,"outside","GET",p+f"/context-snapshots/{snap}",expected=403)
        must(api,"editor","GET",other+f"/context-snapshots/{snap}",expected=404)
        # Previous snapshot policy remains private to its preparing membership generation.
        sql(f"DELETE FROM members WHERE project_id={int(p[1:])} AND actor='editor'")
        must(api,"editor","GET",p+f"/context-snapshots/{snap}",expected=403)
        must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
        must(api,"editor","GET",p+f"/context-snapshots/{snap}",expected=403)
        must(api,"editor","POST",p+"/context-snapshots",req,403)
        print("PASS format + erratum both included with valid ranges; concurrent snapshot replay, project isolation and membership ABA",flush=True)
        streamed=b"Widget manual format for a normal release.\n"*420000
        assert len(streamed)>=16*1024*1024
        item=json.loads(local.raw(api,"editor","POST",p+f"/artifact-streams?material_id={material}&name=source&filename=source.txt",streamed))
        areq=context_request([{"kind":"artifact","id":str(item["id"]),"version":1}],"large-source")
        receipt=must(api,"editor","POST",p+"/context-snapshots",areq,201)
        verify_items(api,p,receipt["id"],{item["id"]:streamed.decode()})
        mixed=json.loads(local.raw(api,"editor","POST",p+f"/artifact-streams?material_id={material}&name=binary-tail&filename=mixed.bin",b"a"*65536+b"\xff"))
        mixed_request=context_request([{"kind":"artifact","id":str(mixed["id"]),"version":1}],"binary-tail")
        rejected=must(api,"editor","POST",p+"/context-snapshots",mixed_request,409)
        check(rejected["reason"],"required_source_unreadable")
        key=item["storage_key"]
        disk=Path(env["AEGIS_BLOB_DIR"])/key[:2]/(key+".blob")
        with disk.open("r+b") as f: f.seek(-1,2);f.write(b"!")
        status,_=api.request("editor","POST",p+"/context-snapshots",dict(areq,request_key="corrupt-large"))
        assert status>=400
        check(sql("SELECT count(*) FROM context_snapshots WHERE request_key='corrupt-large'"),"0")
        with disk.open("r+b") as f: f.seek(-1,2);f.write(streamed[-1:])
        print(f"PASS {len(streamed)}-byte UTF-8 Blob: cited prefix matches original, tail corruption rejected and no snapshot persisted",flush=True)
        # Install a failing audit trigger in the disposable DB.
        sql("""CREATE FUNCTION core_a_deny() RETURNS trigger LANGUAGE plpgsql AS $$
              BEGIN RAISE EXCEPTION 'fixture rejects audit'; END $$;
              CREATE TRIGGER core_a_deny BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION core_a_deny()""")
        try:
            must(api,"owner","POST",p+"/workflow-definitions",dict(DEFINITION,request_key="denied"),500)
            must(api,"editor","POST",p+"/context-snapshots",dict(req,request_key="audit-denied"),500)
            check(sql("SELECT (SELECT count(*) FROM workflow_definitions)+(SELECT count(*) FROM context_snapshots WHERE request_key='audit-denied')"),"0")
        finally: sql("DROP TRIGGER core_a_deny ON audit_events")
        defn=publish(api,p)
        fixed=must(api,"owner","GET",p+f"/workflow-definitions/{defn['id']}/versions/1")
        payload=launch(defn,material,"concurrent-1")
        admitted=repeated(lambda:must(api,"editor","POST",p+"/workflow-runs",payload,202))
        for row in admitted:validate("runAccepted",row)
        check(len({r["id"] for r in admitted}),1)
        rid=admitted[0]["id"]
        must(api,"editor","POST",p+"/workflow-runs",dict(payload,material_id=str(mids[0])),409)
        must(api,"viewer","POST",p+"/workflow-runs",payload,403)
        v2=must(api,"owner","POST",p+f"/workflow-definitions/{defn['id']}/versions",
                dict(DEFINITION,request_key="version-two",expected_revision=defn["revision"]),201)
        check(v2["version"],2)
        check(fixed["digest"],must(api,"viewer","GET",p+f"/workflow-definitions/{defn['id']}/versions/1")["digest"])
    restart()
    # Terminate the service while a specific transaction is parked in the disposable DB.
    for label,table,event,clause in (
            ("binding","jobs","UPDATE","NEW.managed_run_id IS NOT NULL AND NEW.state='running'"),
            ("completed_job","workflow_checkpoints","INSERT","NEW.step_key='verify'"),
            ("opening_gate","workflow_runs","UPDATE","NEW.state='waiting_review' AND OLD.state='running'")):
        sql(f"""CREATE FUNCTION hold_{label}() RETURNS trigger LANGUAGE plpgsql AS $$
            BEGIN PERFORM pg_sleep(30); RETURN NEW; END $$;
            CREATE TRIGGER hold_{label} BEFORE {event} ON {table} FOR EACH ROW WHEN ({clause}) EXECUTE FUNCTION hold_{label}()""")
        try:
            with service(exe,boot):
                until(sql,"SELECT count(*)>0 FROM pg_stat_activity WHERE wait_event='PgSleep'","t")
                print("OBSERVED recoverable crash boundary "+label,flush=True)
        finally:
            # The service has exited. Abort only its parked PostgreSQL session
            # to finish disconnect cleanup immediately instead of waiting 30 s.
            sql("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=current_database() AND wait_event='PgSleep'")
            sql(f"DROP TRIGGER hold_{label} ON {table}")
        if label=="opening_gate":
            check(sql(f"SELECT count(*) FROM workflow_step_attempts WHERE run_id={int(rid)} AND step_key='review'"),"0")
            check(sql(f"SELECT count(*) FROM workflow_gate_decisions WHERE run_id={int(rid)}"),"0")
    with service(exe,boot) as base:
        api=Client(base,tokens)
        run=await_run(api,p,rid,["waiting_review"])
        check(run["definition_version"],1)
        steps=must(api,"viewer","GET",p+f"/workflow-runs/{rid}/steps")["items"]
        check(len(steps),5)
        assert all(s["checkpoint"] for s in steps if s["step_key"]!="review"),steps
        gate=p+f"/workflow-runs/{rid}/steps/review/decisions"
        proposed=next(s for s in steps if s["step_key"]=="evidence")["checkpoint"]["outputs"]["evidence_proposal"]
        old_review=must(api,"viewer","GET",next(u for u in paths if u.endswith("/reviews")))["items"][0]
        pins=proposed["sources"]
        assert [row["review_id"] for row in pins["review_candidates"]]==[str(old_review["id"])],pins
        assert str(old_review["link_id"]) in [row["link_id"] for row in pins["observation_links"]]
        data={"decision":"accept","expected_revision":run["revision"],"request_key":"signed-by-owner","review_id":str(old_review["id"]),"rationale":"Both document references checked"}
        must(api,"editor","POST",gate,data,403)
        must(api,"owner","POST",gate,dict(data,review_id=str(foreign_review)),409)
        outside=pins["review_candidates"][0]
        assert outside["goal_version"]==1 and outside["conclusion_version"]==1
        must(api,"owner","POST",gate,dict(data,review_id="9000000"),409)
        # An intervening evidence revision invalidates the previously prepared pin.
        fpath=next(u for u in paths if u.endswith("/reviews")).removesuffix("/reviews")
        fid=int(fpath.rsplit("/",1)[-1])
        sql(f"UPDATE findings SET revision=revision+1 WHERE id={fid}")
        try:
            must(api,"owner","POST",gate,data,409)
        finally:
            sql(f"UPDATE findings SET revision=revision-1 WHERE id={fid}")
        must(api,"owner","POST",gate,dict(data,expected_revision=run["revision"]-1),409)
        sql("""CREATE TRIGGER reject_gate_audit BEFORE INSERT ON audit_events FOR EACH ROW
               WHEN (NEW.action='gate.accept') EXECUTE FUNCTION core_a_deny()""")
        try:
            must(api,"owner","POST",gate,data,500)
            check(sql(f"SELECT count(*) FROM workflow_gate_decisions WHERE run_id={int(rid)}"),"0")
            check(sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={int(rid)} AND step_key='review'"),"0")
            check(must(api,"viewer","GET",p+f"/workflow-runs/{rid}")["revision"],run["revision"])
        finally:
            sql("DROP TRIGGER reject_gate_audit ON audit_events")
        print("PASS gate.accept audit failure rolls back decision, checkpoint and run revision",flush=True)
        receipt=must(api,"owner","POST",gate,data,201)
        check(must(api,"owner","POST",gate,data,201),receipt)
        must(api,"owner","POST",gate,dict(data,rationale="different"),409)
        await_run(api,p,rid,["succeeded"])
        decisions=next(s for s in must(api,"viewer","GET",p+f"/workflow-runs/{rid}/steps")["items"] if s["step_key"]=="review")["decisions"]
        check(decisions[0]["review_id"],str(old_review["id"]))
        print("PASS named gate bound to pinned review and exact evidence/goal; stale or unbound reviews rejected",flush=True)
        check(before,[must(api,"viewer","GET",u) for u in judgments])
        check(sql(f"SELECT count(*) FROM jobs WHERE managed_run_id={int(rid)}"),"1")
        check(sql(f"SELECT count(*) FROM workflow_gate_decisions WHERE run_id={int(rid)}"),"1")
    with service(exe,env) as base:
        api=Client(base,tokens)
        await_run(api,p,rid,["succeeded"])
        c=must(api,"editor","POST",p+"/workflow-runs",dict(payload,request_key="cancel"),202)
        action={"action":"cancel","expected_revision":c["revision"],"request_key":"cancel-once","reason":"Owner stopped import"}
        must(api,"editor","POST",p+f"/workflow-runs/{c['id']}/actions",action)
    with service(exe,boot) as base:
        api=Client(base,tokens);await_run(api,p,c["id"],["cancelled"])
    print("PASS v1 fixed through v2 publication, 16 concurrent admissions, durable Job, parallel join, one named gate, audit rollback, cancel, no changes to Finding or Acceptance",flush=True)

if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-core-a-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,restart):exercise(tmp,dsn,sql,restart)
