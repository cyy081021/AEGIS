"""Deterministic faults on the durable Job/step boundary, isolated PostgreSQL only."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
from acceptance import ROOT,database,service
from core_a_acceptance import until
from core_a_fixtures import (DEFINITION,await_run,grant_scheduler,launch,publish)
from research_acceptance import check,prepare,environment
from http_fixture import Client,must

def exercise(tmp,dsn,sql):
    exe,env,tokens=environment(tmp,dsn)
    live=dict(env,AEGIS_WORKERS="2")
    with service(exe,env) as base:
        api=Client(base,tokens);p,m,_=prepare(api);grant_scheduler(api,p)
        # One binding, same checked source. The unnamed owner and unknown inputs are never inferred.
        definition=dict(DEFINITION,key="fault-check",steps=DEFINITION["steps"][:2])
        frozen=publish(api,p,"publish-fault",definition)
        check(publish(api,p,"publish-fault",definition),frozen)
        must(api,"owner","POST",p+"/workflow-definitions",dict(definition,key="other",request_key="publish-fault"),409)
        invalid=dict(definition,key="cycle",request_key="invalid")
        invalid["steps"]=[dict(definition["steps"][0],needs=[{"step":"verify","port":"verified_material"}]),definition["steps"][1]]
        must(api,"owner","POST",p+"/workflow-definitions",invalid,400)
        ids={}
        for key in ("retryable","permanent","unknown","revoked"):
            ids[key]=int(must(api,"editor","POST",p+"/workflow-runs",launch(frozen,m,key),202)["id"])
        # Seed an expired pure step with its old fencing token while the
        # coordinator is disabled, then let the real coordinator take over.
    # Keep the other queued managed Jobs inert while the coordinator recovers
    # the synthetic pure step below.
    sql("""CREATE FUNCTION stop_fixture_claim() RETURNS trigger LANGUAGE plpgsql AS $$
           BEGIN RETURN NULL; END $$;
           CREATE TRIGGER stop_fixture_claim BEFORE UPDATE ON jobs FOR EACH ROW
             WHEN (NEW.managed_run_id IS NOT NULL AND NEW.state='running') EXECUTE FUNCTION stop_fixture_claim()""")
    with service(exe,dict(env,AEGIS_WORKERS="1")):
        until(sql,"SELECT count(*) FROM jobs WHERE managed_run_id IS NOT NULL","4",45)
    sql("DROP TRIGGER stop_fixture_claim ON jobs")
    with service(exe,env) as base:
        api=Client(base,tokens)
        pure=publish(api,p,"publish-lease-fence",dict(DEFINITION,key="lease-fence",steps=[
            {"key":"import","kind":"material.import_ref@1","needs":[],"outputs":["material_ref"]}
        ]))
        fenced=int(must(api,"editor","POST",p+"/workflow-runs",launch(pure,m,"expired-pure"),202)["id"])
        active=int(must(api,"editor","POST",p+"/workflow-runs",launch(pure,m,"active-pure"),202)["id"])
    for run_id,lease in ((fenced,"clock_timestamp()-interval '1 second'"),(active,"clock_timestamp()+interval '120 seconds'")):
        sql(f"""UPDATE workflow_runs SET state='running' WHERE id={run_id};
             UPDATE workflow_steps SET state='running',current_attempt=1,lease_until={lease} WHERE run_id={run_id} AND step_key='import';
             INSERT INTO workflow_step_attempts(project_id,run_id,step_key,attempt,state,actor,actor_generation,step_generation)
               SELECT project_id,id,'import',1,'running','@aegis.scheduler',actor_generation,1 FROM workflow_runs WHERE id={run_id}""")
    testenv=dict(os.environ,AEGIS_FIXTURE_DSN=dsn,AEGIS_FIXTURE_PROJECT=p[1:],
                 AEGIS_FIXTURE_EXPIRED_RUN=str(fenced),AEGIS_FIXTURE_ACTIVE_RUN=str(active))
    subprocess.run(["go","test","-tags","integration","-run","^TestCoreCheckpointFenceIntegration$","./internal/workflow"],
                   cwd=ROOT,env=testenv,check=True)
    history=sql(f"SELECT attempt||':'||state||':'||coalesce(error_code,'')||':'||step_generation FROM workflow_step_attempts WHERE run_id={fenced} AND step_key='import' ORDER BY attempt")
    check(history,"1:failed:lease_expired:1\n2:succeeded::2")
    check(sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={fenced} AND step_key='import' AND attempt=1"),"0")
    check(sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={fenced} AND step_key='import' AND attempt=2"),"1")
    check(sql(f"SELECT current_attempt||':'||generation||':'||state FROM workflow_steps WHERE run_id={fenced} AND step_key='import'"),"2:2:succeeded")
    # Skip worker claims *inside the disposable DB*. Wait for binding, then kill service.
    # Make both terminal receipts through the existing v1 Job API before
    # corrupting the result of the already-finished checksum in this isolated DB.
    with service(exe,env) as base:
        api=Client(base,tokens)
        for case,op in (("retryable","fail"),("permanent","complete")):
            job=sql(f"SELECT id FROM jobs WHERE managed_run_id={ids[case]}")
            path=p+f"/jobs/{job}"
            lease=must(api,"editor","POST",path+"/claim")
            must(api,"editor","POST",path+"/"+op,{"attempt":lease["attempt"]},204)
    sql(f"UPDATE jobs SET result='sha256:{'0'*64}' WHERE managed_run_id={ids['permanent']}")
    # Remove only the optional receipt link while keeping a real job/step binding.
    # A deliberately inconsistent fixture must never be replayed as new work.
    sql("ALTER TABLE workflow_step_attempts DISABLE TRIGGER retain_workflow_step_attempt")
    try:
        sql(f"UPDATE workflow_step_attempts SET job_id=NULL,job_attempt=NULL WHERE run_id={ids['unknown']} AND step_key='verify'")
    finally: sql("ALTER TABLE workflow_step_attempts ENABLE TRIGGER retain_workflow_step_attempt")
    with service(exe,live) as base:
        api=Client(base,tokens)
        def result(k,expected,cause):
            r=await_run(api,p,ids[k],[expected])
            check(r["block_reason"],cause)
            return p+f"/workflow-runs/{ids[k]}/actions",r["revision"]
        def action(state,rev):
            return {"action":state,"expected_revision":rev,"request_key":state+"-fixture","reason":"Review fixed document input"}
        path,rev=result("permanent","failed","integrity_mismatch")
        must(api,"owner","POST",path,action("retry",rev),409)
        path,rev=result("unknown","blocked","outcome_unknown")
        must(api,"owner","POST",path,action("resume",rev),409)
        path,rev=result("retryable","failed","job_failed")
        again=must(api,"owner","POST",path,action("retry",rev))
        check(must(api,"owner","POST",path,action("retry",rev)),again)
        await_run(api,p,ids["retryable"],["succeeded"])
        check(sql(f"SELECT count(*) FROM jobs WHERE managed_run_id={ids['retryable']}"),"2")
        check(sql(f"SELECT count(*) FROM jobs WHERE managed_run_id={ids['unknown']}"),"1")
    with service(exe,env) as base:
        api=Client(base,tokens)
        denied=must(api,"editor","POST",p+"/workflow-runs",launch(frozen,m,"aba"),202)
        denied_id=int(denied["id"])
        # Seed a real queued managed Job under the current membership epoch;
        # the next coordinator run sees the revoked generation and must retire it.
        sql(f"UPDATE workflow_runs SET state='running' WHERE id={denied_id}")
        sql(f"UPDATE workflow_steps SET state='running',current_attempt=1 WHERE run_id={denied_id} AND step_key='verify'")
        stale_job=int(sql(f"""INSERT INTO jobs(project_id,material_id,state,request_key,request_actor,managed_run_id,managed_step_key,managed_actor,managed_actor_generation,managed_generation)
          SELECT project_id,material_id,'queued','@core/{denied_id}/verify/1/1','@aegis.scheduler',id,'verify',actor,actor_generation,1 FROM workflow_runs WHERE id={denied_id} RETURNING id""").splitlines()[0])
        sql(f"""INSERT INTO workflow_step_attempts(project_id,run_id,step_key,attempt,state,actor,actor_generation,step_generation,job_id)
          SELECT project_id,id,'verify',1,'running','@aegis.scheduler',actor_generation,1,{stale_job} FROM workflow_runs WHERE id={denied_id}""")
        must(api,"owner","PUT",p+"/members",{"member":"editor","role":"viewer"},204)
        must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
        must(api,"editor","POST",p+"/workflow-runs",launch(frozen,m,"aba"),403)
    with service(exe,live) as base:
        api=Client(base,tokens)
        blocked=await_run(api,p,denied["id"],["blocked"])
        check(blocked["block_reason"],"membership_changed")
        check(sql(f"SELECT count(*) FROM jobs WHERE managed_run_id={int(denied['id'])} AND state='cancelled'"),"1")
        must(api,"owner","POST",p+f"/workflow-runs/{denied['id']}/actions",action("resume",blocked["revision"]),409)
        check(sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={int(denied['id'])}"),"0")
        full=publish(api,p,"gate-definition")
        rid=must(api,"editor","POST",p+"/workflow-runs",launch(full,m,"returned-gate"),202)["id"]
        first=await_run(api,p,rid,["waiting_review"])
        gate=p+f"/workflow-runs/{rid}/steps/review/decisions"
        decision={"decision":"return","rationale":"Clarify the text format","request_key":"return","expected_revision":first["revision"]}
        must(api,"owner","POST",gate,dict(decision,review_id="99"),409)
        returned=must(api,"owner","POST",gate,decision,201)
        check(must(api,"owner","POST",gate,decision,201),returned)
        blocked=await_run(api,p,rid,["blocked"])
        must(api,"owner","POST",p+f"/workflow-runs/{rid}/actions",action("resume",blocked["revision"]))
        second=await_run(api,p,rid,["waiting_review"])
        accepted=dict(decision,decision="accept",rationale="Checked original document",request_key="accept",expected_revision=second["revision"])
        must(api,"owner","POST",gate,decision,201)
        must(api,"owner","POST",gate,accepted,201)
        await_run(api,p,rid,["succeeded"])
        step=next(s for s in must(api,"viewer","GET",p+f"/workflow-runs/{rid}/steps")["items"] if s["step_key"]=="review")
        check([(d["decision"],d["actor"]) for d in step["decisions"]],[("return","owner"),("accept","owner")])
        check(step["attempt_count"],2)
        assert step["checkpoint"]["outputs"]["gate_decision"]["decision"]=="accept"
    print("PASS invalid definition, publish and action idempotency, retryable Job, permanent checksum failure, unknown receipt blocks replay, expired pure-step token fenced with lease_expired history, revoked/regranted actor cannot resume",flush=True)

if __name__=="__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-wf-faults-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_):exercise(tmp,dsn,sql)
