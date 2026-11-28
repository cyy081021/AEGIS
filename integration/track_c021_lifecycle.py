
"""AUD-004 real locks at delivery, result commit and downstream consumption."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import shutil
from tempfile import TemporaryDirectory

from acceptance import database
from agent_local_model import local_server
from core_c1_joint import completion, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment
from track_c01 import watch
from track_c02 import approve, analysis_payload, begin, deploy, fixture_reply, grant, steps, submit, PROMPT, TERMINAL
from track_c021_atomic import checkpoint_gate, witness


def barrier(sql, action):
    assert action in {"run.cancel","coreb.invocation.succeeded"}
    sql(f"""CREATE FUNCTION tc021_commit_gate() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN
        IF NEW.action='{action}' THEN PERFORM pg_advisory_xact_lock(4021022,1); END IF;
        RETURN NEW;
      END $$;
      CREATE TRIGGER tc021_commit_gate BEFORE INSERT ON audit_events
        FOR EACH ROW EXECUTE FUNCTION tc021_commit_gate()""")


def clear_barrier(sql):
    sql("DROP TRIGGER tc021_commit_gate ON audit_events; DROP FUNCTION tc021_commit_gate()")


def prepare(app,api,env,tokens,p,defn,manifest,snap,key,active_workers):
    route=begin(api,p,defn,snap,key)
    approve(api,route,key+"-confirm")
    if not active_workers:
        app.kill()
        env["AEGIS_WORKERS"]="0"
        api=Client(app.start(),tokens)
    payload=analysis_payload(api,route,manifest,snap,key+"-invocation",PROMPT)
    payload.pop("context_snapshot_id")
    return api,route,payload


def restore_workers(app,env,tokens):
    app.kill()
    env["AEGIS_WORKERS"]="2"
    return Client(app.start(),tokens)


def capture(api,sql,route,inv):
    rid=int(route.rsplit("/",1)[1])
    row=sql(f"""SELECT jsonb_build_object(
       'invocation', (SELECT jsonb_build_object('id',id,'state',state,'actor_generation',actor_generation,
            'model_generation',model_generation,'grant_generation',grant_generation,'input_sha256',input_sha256,
            'wire_request_sha256',wire_request_sha256) FROM coreb_invocations WHERE id={inv}),
       'response', (SELECT jsonb_build_object('receipt',receipt,'storage',storage,'sha256',encode(sha256,'hex'))
            FROM corec2_invocation_outputs WHERE invocation_id={inv}),
       'member_and_grants',(SELECT jsonb_build_object('member_generation',e.generation,'model_grant_generation',g.generation,'model_enabled',g.enabled)
            FROM workflow_runs r JOIN project_member_epochs e ON (e.project_id,e.actor)=(r.project_id,r.actor)
            LEFT JOIN agent_capability_grants g ON (g.project_id,g.actor,g.capability_key)=(r.project_id,r.actor,'model.invoke@1')
            WHERE r.id={rid}),
       'binding',(SELECT jsonb_build_object('attempt',attempt,'generation',step_generation,'schema_version',schema_version)
            FROM workflow_step_invocations WHERE run_id={rid} AND invocation_id={inv}),
       'result_records',(SELECT count(*) FROM workflow_step_results WHERE invocation_id={inv}),
       'audit',(SELECT jsonb_agg(jsonb_build_object('id',id,'action',action) ORDER BY id) FROM audit_events WHERE
           (object_id={rid} AND (action LIKE 'workflow.%' OR action='run.cancel' OR action='gate.accept'))
         OR (object_id={inv} AND action LIKE 'coreb.invocation.%'))
    )""")
    return {"run":must(api,"editor","GET",route),"steps":steps(api,route),"database":json.loads(row)}


def cancel_payload(view,key):
    return dict(action="cancel",expected_revision=view["revision"],request_key=key+"-cancel",reason="Controlled completion boundary")


def wait_tx(sql, condition):
    return int(witness(sql,"SELECT pid FROM pg_stat_activity WHERE datname=current_database() AND "+condition+" ORDER BY pid LIMIT 1",bool))


def ordered_late_result(app,api,sql,env,tokens,p,defn,manifest,snap,key,gate,calls,first):
    api,route,payload=prepare(app,api,env,tokens,p,defn,manifest,snap,key,False)
    gate["mode"]="pause_fixture"
    gate["entered"].clear()
    gate["release"].clear()
    prior=len(calls)
    receipt=submit(api,route,payload)
    inv=receipt["invocation_id"]
    assert gate["entered"].wait(10)
    revision=must(api,"editor","GET",route)
    body=cancel_payload(revision,key)
    barrier(sql,"run.cancel" if first=="cancel" else "coreb.invocation.succeeded")
    with checkpoint_gate(env["AEGIS_DSN"]) as unlock, ThreadPoolExecutor(max_workers=1) as pool:
        if first=="cancel":
            cancel=pool.submit(api.request,"editor","POST",route+"/actions",body)
            holder=wait_tx(sql,"query LIKE 'INSERT INTO audit_events%' AND wait_event='advisory'")
            gate["release"].set()
            waiting=wait_tx(sql,f"{holder}=ANY(pg_blocking_pids(pid)) AND query LIKE 'SELECT r.state,s.state,%' AND query LIKE '%FOR SHARE OF r,s%'")
        else:
            gate["release"].set()
            holder=wait_tx(sql,"query LIKE 'INSERT INTO audit_events%' AND wait_event='advisory'")
            cancel=pool.submit(api.request,"editor","POST",route+"/actions",body)
            waiting=wait_tx(sql,f"{holder}=ANY(pg_blocking_pids(pid)) AND query LIKE 'SELECT state,revision,%' AND query LIKE '%workflow_runs%'")
        assert holder!=waiting
        unlock()
        status, reply=cancel.result(timeout=16)
    assert status==200, reply
    clear_barrier(sql)
    assert completion(api,p,receipt,TERMINAL)["state"] == ("cancelled" if first=="cancel" else "succeeded")
    api=restore_workers(app,env,tokens)
    watch(api,route,{"cancelled"})
    trace=capture(api,sql,route,inv)
    assert trace["steps"]["record"]["checkpoint"] is None
    assert trace["database"]["result_records"] == (0 if first=="cancel" else 1)
    assert len(calls)==prior+1
    trace.update(holder_pid=holder,waiting_pid=waiting,first_commit=first,additional_sends_after_restart=0,requests=1)
    return api,trace


def crash_in_flight(app,api,sql,env,tokens,p,defn,manifest,snap,gate,calls):
    key="result-unknown"
    api,route,payload=prepare(app,api,env,tokens,p,defn,manifest,snap,key,True)
    gate["mode"]="pause_fixture"
    gate["entered"].clear()
    gate["release"].clear()
    prior=len(calls)
    receipt=submit(api,route,payload)
    assert gate["entered"].wait(10) and len(calls)==prior+1
    running=sql(f"SELECT state FROM coreb_invocations WHERE id={receipt['invocation_id']}")
    assert running=="running"
    app.kill()
    gate["release"].set()
    api=Client(app.start(),tokens)
    assert completion(api,p,receipt,TERMINAL)["state"]=="unknown"
    watch(api,route,{"blocked"})
    trace=capture(api,sql,route,receipt["invocation_id"])
    assert trace["database"]["result_records"]==0 and trace["steps"]["record"]["checkpoint"] is None
    assert len(calls)==prior+1
    trace.update(before_kill=running,requests=1,additional_sends_after_restart=0)
    return api,trace


def consumer_after_commit(app,api,sql,env,tokens,p,defn,manifest,snap,gate,calls,withdraw):
    key="consumer-withdrawn" if withdraw else "consumer-authorized"
    api,route,payload=prepare(app,api,env,tokens,p,defn,manifest,snap,key,False)
    gate["mode"]="fixture"
    prior=len(calls)
    receipt=submit(api,route,payload)
    assert completion(api,p,receipt,TERMINAL)["state"]=="succeeded"
    before=capture(api,sql,route,receipt["invocation_id"])
    assert before["database"]["result_records"]==1 and before["steps"]["record"]["checkpoint"] is None
    if withdraw:
        grant(api,p,"model.invoke@1",False)
    api=restore_workers(app,env,tokens)
    watch(api,route,{"blocked"} if withdraw else {"succeeded"})
    after=capture(api,sql,route,receipt["invocation_id"])
    assert after["database"]["invocation"]["state"]=="succeeded"
    assert bool(after["steps"]["record"]["checkpoint"])==bool(not withdraw)
    assert len(calls)==prior+1
    if withdraw:
        grant(api,p,"model.invoke@1",True)
    return api,{"before":before,"after":after,"requests":1,"additional_sends_after_restart":0}


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    for key in ("server","model","out"):
        parser.add_argument("--"+key,type=Path,required=True)
    args=parser.parse_args()
    evidence={"external_generations":0}
    try:
        with TemporaryDirectory(prefix="track-c021-lifecycle-",dir="/tmp") as folder:
            tmp=Path(folder)
            model=tmp/args.model.name
            shutil.copyfile(args.model.resolve(),model)
            with database(tmp) as (dsn,sql,_), local_server(args.server.resolve(),model) as native, recording_relay(native,fixture_reply) as (relay,calls,gate,timing):
                binary,env,tokens=environment(tmp,dsn)
                for key in ("AEGIS_CLOUD_PROVIDER_FILE","OPENAI_API_KEY","DEEPSEEK_API_KEY"):
                    env.pop(key,None)
                blobs=tmp/"blobs"
                blobs.mkdir(mode=0o700)
                capacity=write_contract(tmp/"capacity.json",relay,args.server.resolve(),model)
                env.update(AEGIS_BLOB_DIR=str(blobs),AEGIS_MODEL_ENDPOINT=relay,AEGIS_MODEL_ID=ALIAS,
                           AEGIS_MODEL_CAPACITY_FILE=str(capacity),AEGIS_WORKERS="2")
                app=Service(binary,env)
                try:
                    api=Client(app.start(),tokens)
                    p,defn,manifest,snaps=deploy(api)
                    snap=snaps["mismatch"]
                    api,evidence["dispatched_unknown"]=crash_in_flight(app,api,sql,env,tokens,p,defn,manifest,snap,gate,calls)
                    for first in ("cancel","result"):
                        api,evidence[first+"_commits_first"]=ordered_late_result(app,api,sql,env,tokens,p,defn,manifest,snap,
                            first+"-first",gate,calls,first)
                    for withdraw in (False,True):
                        api,evidence["consumer_revoked" if withdraw else "consumer_current"]=consumer_after_commit(
                            app,api,sql,env,tokens,p,defn,manifest,snap,gate,calls,withdraw)
                    assert len(calls)==5
                    evidence["completed"]=True
                finally:
                    gate["release"].set()
                    app.kill()
                    evidence["actual_requests"]=calls
                    evidence["transport_timings"]=timing
    finally:
        args.out.write_text(json.dumps(evidence,indent=2)+"\n",encoding="utf-8")
    print("PASS TC021 async commit, late response, unknown restart, and consumer generation fences")


if __name__=="__main__":
    main()
