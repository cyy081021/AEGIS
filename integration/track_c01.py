"""Track-C01 real PostgreSQL/Blob acceptance with a deterministic loopback receiver."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, run
from core_a_fixtures import grant_scheduler, launch, publish
from core_c1_joint import pin
from core_r1_faults import Service
from http_fixture import Client, must
from migration_v4 import blob_backup
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture, hold_invocation, received, sha
from research_acceptance import BODY, environment, prepare
from runtime_v030 import raw

OTHER = b"Generated sample inventory. Count: twelve.\n"


def definition(api, p):
    return must(api, "owner", "POST", p+"/workflow-definitions", dict(
        contract_version=3, key="ordinary-mixed-sources", request_key="publish-mixed-v3", steps=[
            dict(key="check",kind="context.bind_snapshot@1",needs=[],outputs=["context_binding"]),
            dict(key="approve",kind="human.confirm_inputs@1",needs=[dict(step="check",port="context_binding")],
                 outputs=["gate_decision"]),
        ]), 201)


def start(api,p,d,snapshot,key,expected=202):
    return must(api,"editor","POST",p+"/workflow-runs",dict(
        contract_version=3,definition_id=d["id"],version=d["version"],
        request_key=key,context_snapshot_id=str(snapshot["id"])),expected)


def watch(api,route,states,actor="editor"):
    deadline=time.monotonic()+16
    while time.monotonic()<deadline:
        view=must(api,actor,"GET",route)
        if view["state"] in states:
            return view
        time.sleep(.04)
    raise AssertionError((route,states,view))


def submit_gate(api, route, rev, tag, decision="accept", actor="owner", expected=201):
    return must(api,actor,"POST",route+"/steps/approve/decisions",dict(
        request_key=tag,expected_revision=rev,decision=decision,rationale="Inspected the fixed ordinary inputs."),expected)


def user_options(man,snapshot,rev,key,evidence=None):
    body=dict(request_key=key, expected_revision=rev, manifest={"id":man["id"],"version":man["version"]},
        context_snapshot_id=snapshot["id"], message=f"Synthetic provider control {key}. Summarize the fixed sources.")
    if evidence is not None:
        body["evidence_id"]=str(evidence)
    return body


def gate_passed(api,p,d,snapshot,key):
    receipt=start(api,p,d,snapshot,key)
    route=p+f"/workflow-runs/{receipt['id']}"
    gated=watch(api,route,{"waiting_review"})
    submit_gate(api,route,gated["revision"],key+"-confirm")
    return route,watch(api,route,{"succeeded"})


def turn(api,p,receipt,state):
    return watch(api,p+f"/invocations/{receipt['invocation_id']}",{state})


def sources(api,p,mat,artifact_id,actor="editor"):
    typed=Client(api.base.replace("/v1/projects","/v2/projects"),api.tokens)
    resource=p+"/fixed-context-snapshots"
    material=pin("material",mat,"manual",BODY)
    fixture=pin("artifact",artifact_id,"inventory-fixture",OTHER)
    return [must(typed,actor,"POST",resource,dict(contract_version=2,sources=parts),201)
            for parts in ([material],[material,fixture])]


def migrate(tmp,dsn,sql,old):
    _,env,tokens=environment(tmp,dsn,old)
    for key in ("AEGIS_CLOUD_PROVIDER_FILE","AEGIS_MODEL_ENDPOINT","AEGIS_MODEL_ID","AEGIS_MODEL_CAPACITY_FILE",
                "AEGIS_EXPORT_CHECK","AEGIS_R1_FIXTURES","OPENAI_API_KEY","DEEPSEEK_API_KEY"):
        env.pop(key,None)
    blobs=tmp/"blobs"
    blobs.mkdir(mode=0o700)
    env["AEGIS_BLOB_DIR"]=str(blobs)
    new=tmp/"aegis-v11"
    run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
    old_app=Service(old,env)
    try:
        api=Client(old_app.start(),tokens)
        p,mat,_=prepare(api)
        d=publish(api,p)
        old_run=must(api,"editor","POST",p+"/workflow-runs",launch(d,mat,"legacy-run"),202)
        route=p+f"/workflow-runs/{old_run['id']}"
        historical=must(api,"viewer","GET",route)
        man=must(api,"owner","POST",p+"/agent-manifests",dict(
            profile="document-review",version=1,request_key="legacy-manifest"),201)
        uploaded=json.loads(raw(api,"editor","POST",f"{p}/artifact-streams?material_id={mat}&name=inventory&filename=fixture.txt",OTHER))
        refused=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True)
        assert refused.returncode!=0 and "offline schema upgrade" in refused.stderr
    finally:
        old_app.kill()
    sql("CREATE TABLE workflow_invocation_links (injected_failure integer)")
    failed=subprocess.run([new,"migrate"],env=env,capture_output=True,text=True)
    assert failed.returncode!=0 and "workflow_invocation_links" in failed.stderr, failed.stderr
    assert sql("SELECT version FROM aegis_version")=="10"
    assert sql("SELECT to_regclass('workflow_context_runs') IS NULL")=="t"
    sql("DROP TABLE workflow_invocation_links")
    run([new,"migrate"],env=env)
    run([new,"migrate"],env=env)
    assert sql("SELECT version FROM aegis_version")=="11"
    refused=subprocess.run([old,"serve"],env=env,capture_output=True,text=True,timeout=10)
    assert refused.returncode!=0 and "unsupported AEGIS schema version 11" in refused.stderr
    return new,env,tokens,p,mat,uploaded["id"],route,historical,man


def exercise(tmp,dsn,sql,old,proxy,cert,frames,release):
    new,env,tokens,p,mat,art,legacy_uri,legacy,legacy_man=migrate(tmp,dsn,sql,old)
    deploy=dict(DEPLOYMENTS["openai"],timeout_seconds=25)
    config=tmp/"provider.json"
    config.write_text(json.dumps(dict(version=1,providers=[deploy])))
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config),OPENAI_API_KEY=FIXTURE_KEY,HTTPS_PROXY=proxy,
               NO_PROXY="127.0.0.1,localhost",SSL_CERT_FILE=str(cert))
    app=Service(new,env)
    evidence={"migration":{"from":10,"to":11,"rollback":True,"writer_fence":True},"runs":{}}
    try:
        api=Client(app.start(),tokens)
        assert must(api,"viewer","GET",legacy_uri)==legacy
        assert must(api,"viewer","GET",p+f"/agent-manifests/{legacy_man['id']}")==legacy_man
        single,mixed=sources(api,p,mat,art)
        d=definition(api,p)
        object_sha=sha(OTHER)
        object_path=Path(env["AEGIS_BLOB_DIR"])/object_sha[:2]/(object_sha+".blob")
        object_path.write_bytes(bytes([OTHER[0]^1])+OTHER[1:])
        try:
            start(api,p,d,mixed,"integrity-rejection",500)
        finally:
            object_path.write_bytes(OTHER)
        for cap in ("words@1","model.invoke@1"):
            must(api,"owner","PUT",p+"/agent-capability-grants",dict(actor="editor",key=cap,enabled=True),204)
        cfg=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
        cfg.update(provider="openai",model=deploy["model"],budget=16000,assembly_version=1)
        must(api,"owner","POST",p+"/agent-configs",dict(profile="ordinary-track",config=cfg),201)
        man=must(api,"owner","POST",p+"/agent-manifests",dict(profile="ordinary-track",version=1,
            request_key="track-manifest",contract_version=2,result_profile="archive-draft",provider_protocol=deploy["protocol"]),201)
        ev=must(api,"editor","POST",p+"/evidence",dict(material_id=mat,note="Manual reference selected by the test operator."),201)
        other=must(api,"outside","POST","",dict(name="Separate fixture project"),201)
        q="/"+str(other["id"])
        qm=must(api,"outside","POST",q+"/materials",dict(name="Isolated source",body="Unrelated document."),201)
        foreign=must(api,"outside","POST",q+"/evidence",dict(material_id=qm["id"],note="Isolated evidence"),201)
        must(api,"owner","PUT",p+"/members",dict(member="outside",role="editor"),204)
        sql("ALTER TABLE audit_events ADD CONSTRAINT track_fault CHECK(action<>'run.start') NOT VALID")
        start(api,p,d,mixed,"start-rollback",400)
        assert sql("SELECT count(*) FROM workflow_context_runs")=="0"
        sql("ALTER TABLE audit_events DROP CONSTRAINT track_fault")
        with ThreadPoolExecutor(max_workers=8) as pool:
            starts=list(pool.map(lambda _:start(api,p,d,mixed,"same-run"),range(16)))
        assert all(x==starts[0] for x in starts)
        rid=starts[0]["id"]
        route=p+f"/workflow-runs/{rid}"
        start(api,p,d,single,"same-run",409)
        must(api,"viewer","GET",route+"/invocation",expected=404)
        must(api,"outside","GET",route+"/invocation",expected=404)
        assert not frames
        sql("ALTER TABLE audit_events ADD CONSTRAINT track_fault CHECK(action<>'workflow.checkpoint') NOT VALID")
        grant_scheduler(api,p)
        app.kill()
        env["AEGIS_WORKERS"]="2"
        api=Client(app.start(),tokens)
        deadline=time.monotonic()+8
        while sql(f"SELECT state FROM workflow_steps WHERE run_id={rid} AND step_key='check'")!="running":
            assert time.monotonic()<deadline
            time.sleep(.05)
        assert sql(f"SELECT count(*) FROM workflow_checkpoints WHERE run_id={rid}")=="0"
        sql("ALTER TABLE audit_events DROP CONSTRAINT track_fault")
        sql(f"UPDATE workflow_steps SET lease_until=clock_timestamp()-interval '1 second' WHERE run_id={rid} AND step_key='check'")
        app.kill()
        api=Client(app.start(),tokens)
        gate=watch(api,route,{"waiting_review"})
        assert gate["contract_version"]==3
        steps=must(api,"viewer","GET",route+"/steps")["items"]
        checked=next(x for x in steps if x["step_key"]=="check")
        assert [a["state"] for a in checked["attempts"]]==["failed","succeeded"]
        assert checked["checkpoint"]["outputs"]["context_binding"]["source_count"]==2
        before=user_options(man,mixed,gate["revision"],"too-early")
        must(api,"editor","POST",route+"/invocation",before,409)
        submit_gate(api,route,gate["revision"],"viewer-denied",actor="viewer",expected=403)
        submit_gate(api,route,gate["revision"],"confirm")
        ready=watch(api,route,{"succeeded"})
        request=user_options(man,mixed,ready["revision"],"ok",ev["id"])
        must(api,"editor","POST",route+"/invocation",dict(request,evidence_id=str(foreign["id"])),404)
        must(api,"editor","POST",route+"/invocation",dict(request,context_snapshot_id=single["id"]),409)
        sql("ALTER TABLE audit_events ADD CONSTRAINT track_fault CHECK(action<>'workflow.draft.link') NOT VALID")
        prior=sql("SELECT count(*) FROM coreb_invocations")
        status,_=api.request("editor","POST",route+"/invocation",request)
        assert status>=400 and sql("SELECT count(*) FROM coreb_invocations")==prior
        assert not frames and must(api,"editor","GET",route+"/invocation")["invocation"] is None
        sql("ALTER TABLE audit_events DROP CONSTRAINT track_fault")
        with ThreadPoolExecutor(max_workers=8) as pool:
            drafts=list(pool.map(lambda _:must(api,"editor","POST",route+"/invocation",request,201),range(16)))
        assert len({x["invocation_id"] for x in drafts})==1
        ledger=turn(api,p,drafts[0],"succeeded")
        assert sum(f["mode"]=="ok" for f in frames)==1
        assert ledger["wire_request_sha256"]==next(f["sha256"] for f in frames if f["mode"]=="ok")
        wire=ledger["provider_dispatch"]["request_body_utf8"]
        assert "Supported format: plain text." in wire and "Count: twelve." in wire
        msg=must(api,"editor","GET",p+f"/conversations/{drafts[0]['id']}")
        assert [x["role"] for x in msg["messages"]]==["user","assistant"]
        must(api,"editor","POST",route+"/invocation",dict(request,request_key="another"),409)
        linked=must(api,"editor","GET",route+"/invocation")
        assert str(linked["invocation"]["evidence_id"])==str(ev["id"]) and linked["run_state"]=="succeeded"
        settled_steps=must(api,"viewer","GET",route+"/steps")["items"]
        evidence["runs"]["mixed"]={"steps":settled_steps,"link":linked,"input_sha256":ledger["input_sha256"],
            "wire_request_sha256":ledger["wire_request_sha256"],"roles":[x["role"] for x in msg["messages"]],
            "wire_request_utf8":wire,"messages":msg["messages"],"provider_receipt":ledger["provider_dispatch"]["receipt"],
            "concurrent_starts":16,"concurrent_links":16,"provider_calls":1}

        queued=start(api,p,d,single,"cancel-run")
        stop_run=p+f"/workflow-runs/{queued['id']}"
        pending=watch(api,stop_run,{"waiting_review"})
        submit_gate(api,stop_run,pending["revision"],"return-once",decision="return")
        returned=watch(api,stop_run,{"blocked"})
        must(api,"editor","POST",stop_run+"/actions",dict(action="resume",expected_revision=returned["revision"],
            request_key="resume-review",reason="Operator reopens the named gate"))
        pending=watch(api,stop_run,{"waiting_review"})
        must(api,"editor","POST",stop_run+"/actions",dict(action="cancel",expected_revision=pending["revision"],
            request_key="cancel-review",reason="Fixture cancellation"))
        evidence["runs"]["cancelled_workflow"]=watch(api,stop_run,{"cancelled"})
        submit_gate(api,stop_run,pending["revision"],"late-review",expected=409)

        # Accepted after commit is safe to recover when the dispatch lock never admitted a send.
        recover_run,recover_view=gate_passed(api,p,d,mixed,"recover")
        upcoming=int(sql("SELECT last_value+1 FROM coreb_invocations_id_seq"))
        with hold_invocation(dsn,upcoming):
            accepted=must(api,"editor","POST",recover_run+"/invocation",
                user_options(man,mixed,recover_view["revision"],"missing"),201)
            assert int(accepted["invocation_id"])==upcoming
            turn(api,p,accepted,"accepted")
            assert not any(f["mode"]=="missing" for f in frames)
            app.kill()
        api=Client(app.start(),tokens)
        turn(api,p,accepted,"succeeded")
        assert sum(f["mode"]=="missing" for f in frames)==1
        evidence["runs"]["accepted_recovery"]=must(api,"editor","GET",recover_run+"/invocation")

        for case,final in (("invalid","invalid_output"),("error","provider_error"),("cancel","unknown"),("restart","unknown")):
            case_run,case_view=gate_passed(api,p,d,mixed,"provider-"+case+"-run")
            call_request=user_options(man,mixed,case_view["revision"],case)
            release.clear()
            call=must(api,"editor","POST",case_run+"/invocation",call_request,201)
            received(frames,case)
            if case=="cancel":
                must(api,"editor","POST",p+f"/conversations/{call['id']}/actions",dict(action="stop",
                    expected_revision=call["revision"],request_key="stop-active"))
                release.set()
            if case=="restart":
                app.kill()
                release.set()
                api=Client(app.start(),tokens)
            turn(api,p,call,final)
            attached=must(api,"editor","GET",case_run+"/invocation")
            assert attached["run_state"]=="succeeded" and attached["invocation"]["state"]==final
            assert sum(f["mode"]==case for f in frames)==1
            if final=="unknown":
                messages=must(api,"editor","GET",p+f"/conversations/{call['id']}")["messages"]
                assert [m["role"] for m in messages]==["user"]
            evidence["runs"][case]=attached

        inflight,confirmed=gate_passed(api,p,d,mixed,"revoke-provider-grant")
        release.clear()
        revoked_call=must(api,"editor","POST",inflight+"/invocation",
            user_options(man,mixed,confirmed["revision"],"revoke"),201)
        received(frames,"revoke")
        must(api,"owner","PUT",p+"/agent-capability-grants",
            dict(actor="editor",key="model.invoke@1",enabled=False),204)
        release.set()
        turn(api,p,revoked_call,"revoked")
        evidence["runs"]["grant_revoked"]=must(api,"editor","GET",inflight+"/invocation")
        assert [m["role"] for m in must(api,"editor","GET",p+f"/conversations/{revoked_call['id']}")["messages"]]==["user"]

        revoked=start(api,p,d,single,"revoked-before-confirm")
        revoked_run=p+f"/workflow-runs/{revoked['id']}"
        awaiting=watch(api,revoked_run,{"waiting_review"})
        must(api,"owner","PUT",p+"/members",dict(member="editor",role="viewer"),204)
        blocked=watch(api,revoked_run,{"blocked"},actor="owner")
        assert blocked["block_reason"]=="membership_changed"
        submit_gate(api,revoked_run,awaiting["revision"],"after-revoke",expected=403)
        must(api,"owner","PUT",p+"/members",dict(member="editor",role="editor"),204)
        must(api,"editor","GET",revoked_run+"/invocation",expected=404)
        for table in ("findings","goal_acceptances","executions"):
            assert sql(f"SELECT count(*) FROM {table}")=="0"
        evidence["runs"]["revoked"]=blocked
    finally:
        app.kill()
    bundle=tmp/"backup"
    root=Path(env["AEGIS_BLOB_DIR"])
    backup=blob_backup.backup(dsn,root,bundle)
    sql("CREATE DATABASE track_c01_restore")
    restore_dsn=dsn.replace("dbname=postgres","dbname=track_c01_restore")
    target=tmp/"restore-blobs"
    assert blob_backup.restore(restore_dsn,bundle,target)==backup and backup["schema"]==11
    restored=Service(new,dict(env,AEGIS_DSN=restore_dsn,AEGIS_BLOB_DIR=str(target),AEGIS_WORKERS="0"))
    prior=len(frames)
    try:
        api=Client(restored.start(),tokens)
        assert must(api,"viewer","GET",route+"/steps")["items"]==settled_steps
        assert raw(api,"editor","GET",p+f"/artifacts/{art}/versions/1/content")==OTHER
        assert sql("SELECT count(*) FROM workflow_invocation_links")==blob_backup.once(restore_dsn,"SELECT count(*) FROM workflow_invocation_links")
        assert blob_backup.once(restore_dsn,"SELECT count(*) FROM coreb_invocations WHERE state='unknown'")=="2"
        assert len(frames)==prior
    finally:
        restored.kill()
    evidence.update(restored={"db_sha256":backup["db_sha256"],"objects":len(backup["objects"]),"additional_calls":0},
                    fixture_frames=frames)
    return evidence


def reply(_body,wire,mode):
    if mode in ("ok","missing","cancel","restart"):
        draft=dict(summary="The fixture states plain text and a count of twelve.",citations=[1,2])
        return dict(model=wire["model"],choices=[dict(finish_reason="stop",message=dict(content=json.dumps(draft)))])
    return None


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("--baseline",type=Path,required=True)
    parser.add_argument("--out",type=Path,required=True)
    args=parser.parse_args()
    with TemporaryDirectory(prefix="track-c01-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_), cloud_fixture(tmp,respond=reply) as (proxy,cert,frames,release):
            result=exercise(tmp,dsn,sql,args.baseline.resolve(),proxy,cert,frames,release)
    args.out.write_text(json.dumps(result,indent=2,ensure_ascii=False)+"\n",encoding="utf-8")
    print("PASS Track-C01 mixed fixed input, gated draft, replay, authorization, recovery and independent pair restore")


if __name__=="__main__":
    main()
