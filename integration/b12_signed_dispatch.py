"""AUD-012 isolated signed document admission, old/new recovery and paired restore."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager, ExitStack
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import select
import shutil
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, run
from agent_local_model import local_server
from b12_authorization import KEY, build_old
from b12_reference_baseline import frozen_inputs, save, setup_reference
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_faults import Service
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment
from track_c02 import hold_dispatch

PROTOCOL = "local-chat-json-signed-reference@1"


def reply(_wire):
    draft = dict(status="partial",summary="The threshold is 48 crates. The retention window is unknown.",citations=[1])
    return json.dumps({"model":ALIAS,"choices":[{"finish_reason":"stop","message":{"content":json.dumps(draft)}}]}).encode()


def prepare_manifests(api, p):
    cfg = must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
    cfg.update(provider="local",model=ALIAS,budget=64000,goal="Answer the ordinary inventory question using current reference data.")
    manifests = {}
    for name in ("ordinary","signed"):
        m = dict(profile=f"b12-mode-{name}",version=1,request_key=f"b12-manifest-{name}",
                 contract_version=2,result_profile="document-review")
        must(api,"owner","POST",p+"/agent-configs",dict(profile=m["profile"],config=cfg),201)
        if name == "signed":
            m["provider_protocol"] = PROTOCOL
        manifests[name] = must(api,"owner","POST",p+"/agent-manifests",m,201)
        assert manifests[name]["effective"]["capability"] == cfg["capability"]
    assert manifests["signed"]["contracts"]["signed_reference_grant"] == KEY
    assert manifests["signed"]["contracts"]["result_schema_ref"] == manifests["ordinary"]["contracts"]["result_schema_ref"]
    return manifests


def set_grant(api, p, key, state):
    must(api,"owner","PUT",p+"/agent-capability-grants",dict(actor="editor",key=key,enabled=state),204)


def pin_snapshot(api, p, ref, *, status=201):
    typed = Client(api.base.replace("/v1/projects","/v2/projects"),api.tokens)
    return must(typed,"editor","POST",p+"/fixed-context-snapshots",dict(contract_version=2,sources=[ref]),status)


def create(api, p, manifests, mode, snapshot, token, question, status=201):
    man = manifests[mode]
    return must(api,"editor","POST",p+"/conversations",dict(manifest={"id":man["id"],"version":man["version"]},
                request_key=token,context_snapshot_id=snapshot["id"],message=question),status)


def wait_for(api, p, inv):
    deadline = time.monotonic()+25
    while time.monotonic() < deadline:
        ledger = must(api,"editor","GET",p+f"/invocations/{inv}")
        if ledger["state"] not in ("accepted","running"):
            return ledger
        time.sleep(.05)
    raise AssertionError("Invocation did not reach a terminal state")


def queue(app, api, sql, dsn, p, manifest, snapshot, key, question):
    prediction = int(sql("SELECT last_value + is_called::int FROM coreb_invocations_id_seq"))
    with hold_dispatch(dsn, prediction):
        created = create(api,p,manifest,"signed",snapshot,key,question)
        assert created["invocation_id"] == prediction
        ledger = must(api,"editor","GET",p+f"/invocations/{prediction}")
        assert ledger["state"] == "accepted" and ledger["input_evidence"] == "prepared"
        assert sql(f"SELECT state FROM coreb_invocations WHERE id={prediction}") == "accepted"
        pinned = json.loads(sql(f"""SELECT json_build_object(
          'actor', c.actor,'project',i.project_id,'manifest_id',c.manifest_id,
          'actor_generation',i.actor_generation,'model_generation',i.model_generation,
          'analysis_generation',i.grant_generation,'analysis_capability',m.snapshot->'config'->>'capability',
          'contracts',m.contracts,'source_refs',i.source_refs,'fixed_id',f.snapshot_id)
          FROM coreb_invocations i
          JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
          JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
          JOIN fixed_context_invocations f ON (f.project_id,f.invocation_id)=(i.project_id,i.id)
          WHERE i.id={prediction}"""))
        assert pinned["fixed_id"] == snapshot["id"] and pinned["actor"] == "editor"
        assert pinned["contracts"] == manifest["signed"]["contracts"]
        assert all(pinned[k] > 0 for k in ("actor_generation","model_generation","analysis_generation"))
        assert pinned["source_refs"][0]["signed_reference_grant_generation"] > 0
        assert pinned["source_refs"][0]["signed_reference"] == snapshot["fixed_sources"][0]["signed_reference"]
        app.kill()
    return prediction, {"request":created,"ledger":ledger,"pinned":pinned}


def reject_stale_grant(out, app, api, tokens, sql, dsn, p, manifests, snapshot, question, calls):
    before = len(calls)
    invocation, accepted = queue(app,api,sql,dsn,p,manifests,snapshot,"grant-changed",question)
    with hold_dispatch(dsn, invocation):
        api = Client(app.start(),tokens)
        set_grant(api,p,KEY,False)
        set_grant(api,p,KEY,True)
        app.kill()
    api = Client(app.start(),tokens)
    rejected = wait_for(api,p,invocation)
    audit = sql(f"SELECT action FROM audit_events WHERE object_id={invocation} AND action LIKE 'coreb.invocation.%' ORDER BY id")
    assert rejected["state"]=="input_rejected" and len(calls)==before, rejected
    assert audit == "coreb.invocation.signed_reference_grant_changed"
    fresh = wait_for(api,p,create(api,p,manifests,"signed",snapshot,"grant-renewed",question)["invocation_id"])
    assert fresh["state"]=="succeeded" and len(calls)==before+1, fresh
    assert accepted["pinned"]["source_refs"][0]["signed_reference_grant_generation"] == 1
    assert fresh["source_refs"][0]["signed_reference_grant_generation"] == 3
    assert wait_for(api,p,invocation)==rejected
    event = int(sql(f"SELECT id FROM audit_events WHERE object_id={invocation} AND action='{audit}'"))
    views = {
        "events": must(api,"viewer","GET",p+"/events?limit=100")["items"],
        "audit": must(api,"viewer","GET",p+"/audit"),
    }
    projected = {name: next(row for row in rows if row["id"]==event) for name, rows in views.items()}
    for row in projected.values():
        assert row["object_id"] == 0 and row["action"] == "coreb.invocation.input_rejected"
    save(out,"grant-renewal",{"accepted":accepted,"rejected":rejected,"audit":audit,"fresh":fresh,
                              "stale_sends":0,"fresh_sends":1,"public_projections":projected})
    return api


def reject_withdrawn(tmp, out, app, api, tokens, sql, dsn, body, question, calls):
    p, aid, rid, statement = setup_reference(api,tmp,body)
    manifests = prepare_manifests(api,p)
    for key in {manifests["signed"]["effective"]["capability"],"model.invoke@1",KEY}:
        set_grant(api,p,key,True)
    plain_ref = pin("artifact",aid,"reference",body)
    ref = dict(plain_ref,signed_reference=dict(contract_version=1,release_id=str(rid),version=statement["version"],revision=1))
    snapshot = pin_snapshot(api,p,ref)
    ordinary = pin_snapshot(api,p,plain_ref)
    before = len(calls)
    invocation, accepted = queue(app,api,sql,dsn,p,manifests,snapshot,"withdrawal-before-recovery",question)
    with hold_dispatch(dsn, invocation):
        api = Client(app.start(),tokens)
        must(api,"owner","POST",p+f"/skill-releases/{rid}/withdraw",dict(revision=1,reason="Verify new use is blocked."),204)
        app.kill()
    api = Client(app.start(),tokens)
    rejected = wait_for(api,p,invocation)
    audit = sql(f"SELECT action FROM audit_events WHERE object_id={invocation} AND action LIKE 'coreb.invocation.%' ORDER BY id")
    assert rejected["state"]=="input_rejected" and len(calls)==before, rejected
    assert audit == "coreb.invocation.signed_reference_withdrawn"
    assert pin_snapshot(api,p,plain_ref)==ordinary
    historic = must(api,"editor","GET",p+f"/skill-releases/{rid}?history=1")
    assert not historic["available_for_use"] and historic["verification"]=="signature_verified"
    fresh = wait_for(api,p,create(api,p,manifests,"ordinary",ordinary,"ordinary-after-withdrawal",question)["invocation_id"])
    assert fresh["state"]=="succeeded" and len(calls)==before+1
    save(out,"withdrawal",{"accepted":accepted,"rejected":rejected,"audit":audit,"ordinary":fresh,
                           "historic_release":historic,"signed_sends":0,"ordinary_sends":1})
    return api


@contextmanager
def hold_project_audit(dsn, project):
    psql = Path(os.environ["PGBIN"])/"psql"
    with subprocess.Popen([psql,"-XAtq","-v","ON_ERROR_STOP=1",dsn],stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True) as client:
        try:
            client.stdin.write(f"SELECT pg_advisory_lock({int(project[1:])})\n\\g\nSELECT 'READY';\n")
            client.stdin.flush()
            ready,_,_=select.select([client.stdout],[],[],10)
            assert ready and client.stdout.readline().strip()=="" and client.stdout.readline().strip()=="READY"
            yield client.pid
        finally:
            client.terminate()
            client.wait(timeout=10)


def wait_audit_lock(sql):
    deadline = time.monotonic()+6
    while time.monotonic() < deadline:
        row = sql("""SELECT json_build_object('pid', pid,'wait_event',wait_event,'query',query)
                     FROM pg_stat_activity WHERE datname=current_database()
                     AND wait_event_type='Lock' AND query='SELECT pg_advisory_xact_lock($1)'""")
        if row:
            return json.loads(row)
        time.sleep(.03)
    raise AssertionError("service did not reach the audit lock")


def expires_while_waiting(tmp, out, app, api, tokens, sql, dsn, body, question, calls, phase):
    before = len(calls)
    expiry = datetime.now(timezone.utc)+timedelta(seconds=10)
    project, aid, rid, statement = setup_reference(api,tmp,body,expires_at=expiry)
    rel = dict(contract_version=1,release_id=str(rid),version=statement["version"],revision=1)
    manifests = prepare_manifests(api,project)
    for key in {manifests["signed"]["effective"]["capability"],"model.invoke@1",KEY}:
        set_grant(api,project,key,True)
    snapshot = pin_snapshot(api,project,dict(pin("artifact",aid,"reference",body),signed_reference=rel))
    if phase == "admission":
        mutating_rows = sql("SELECT count(*) FROM coreb_invocations")
        with ThreadPoolExecutor(max_workers=1) as worker:
            with hold_project_audit(dsn,project):
                pending = worker.submit(create,api,project,manifests,"signed",snapshot,"expiring-admission",question,409)
                blocker = wait_audit_lock(sql)
                assert datetime.now(timezone.utc) < expiry
                time.sleep(max(0,(expiry-datetime.now(timezone.utc)).total_seconds())+.08)
            response = pending.result(timeout=6)
        assert response["reason"] == "signed_reference_expired" and sql("SELECT count(*) FROM coreb_invocations") == mutating_rows
        evidence = {"response":response,"rows_unchanged":True}
    else:
        invocation, accepted = queue(app,api,sql,dsn,project,manifests,snapshot,"expiring-dispatch",question)
        with hold_project_audit(dsn,project):
            api = Client(app.start(),tokens)
            blocker = wait_audit_lock(sql)
            assert datetime.now(timezone.utc) < expiry
            time.sleep(max(0,(expiry-datetime.now(timezone.utc)).total_seconds())+.08)
        ledger = wait_for(api,project,invocation)
        audit = sql(f"SELECT action FROM audit_events WHERE object_id={invocation} AND action LIKE 'coreb.invocation.%' ORDER BY id")
        assert ledger["state"] == "input_rejected" and audit == "coreb.invocation.signed_reference_expired", (ledger,audit)
        evidence = {"accepted":accepted,"rejected":ledger,"audit":audit}
    assert len(calls)==before
    save(out,f"expiry-{phase}",dict(expiry=expiry.isoformat(),post_wait=datetime.now(timezone.utc).isoformat(),
                                   postgres_wait=blocker,new_sends=0,**evidence))
    return api


def exercise(tmp, out, app, old, env, tokens, sql, dsn, body, question, calls, gate, schema):
    api = Client(app.start(),tokens)
    p, aid, rid, statement = setup_reference(api,tmp,body)
    plain = pin("artifact",aid,"reference",body)
    rel = dict(contract_version=1,release_id=str(rid),version=statement["version"],revision=1)
    signed = dict(plain,signed_reference=rel)
    manifests = prepare_manifests(api,p)
    for key in {manifests["ordinary"]["effective"]["capability"],"model.invoke@1"}:
        set_grant(api,p,key,True)
    missing = pin_snapshot(api,p,signed,status=403)
    set_grant(api,p,KEY,True)
    ordinary = pin_snapshot(api,p,plain)
    snapshot = pin_snapshot(api,p,signed)
    assert snapshot["digest"] != ordinary["digest"] and snapshot["fixed_sources"][0]["signed_reference"] == rel
    ordinary_marker = create(api,p,manifests,"signed",ordinary,"wrong-shape",question,409)
    signed_without_marker = create(api,p,manifests,"ordinary",snapshot,"wrong-manifest",question,409)
    before = len(calls)
    first = wait_for(api,p,create(api,p,manifests,"ordinary",ordinary,"ordinary-call",question)["invocation_id"])
    assert first["state"]=="succeeded" and len(calls)==before+1, first
    assert json.loads(calls[-1]["request_utf8"])["messages"] == first["effective_messages"]
    ordinary_wire = calls[-1]["request_utf8"]
    save(out,"authority",dict(schema=schema,snapshot=snapshot,ordinary=ordinary,missing=missing,ordinary_marker=ordinary_marker,
                              signed_without_marker=signed_without_marker,manifests=manifests,ordinary_invocation=first))

    before = len(calls)
    if schema == 12:
        inv, accepted = queue(app,api,sql,dsn,p,manifests,snapshot,"legacy-accepted",question)
        save(out,"accepted",accepted)
        legacy = Service(old,env)
        try:
            legacy_api = Client(legacy.start(),tokens)
            old_view = Client(legacy_api.base.replace("/v1/projects","/v2/projects"),tokens)
            compatibility = {
                "signed_read":old_view.request("editor","GET",p+f"/fixed-context-snapshots/{snapshot['id']}"),
                "ordinary_read":must(old_view,"editor","GET",p+f"/fixed-context-snapshots/{ordinary['id']}"),
                "signed_accepted":wait_for(legacy_api,p,inv),
                "old_binary_sha256":hashlib.sha256(old.read_bytes()).hexdigest(),
            }
            assert compatibility["signed_read"][0] == 409
            assert compatibility["ordinary_read"] == ordinary
            assert compatibility["signed_accepted"]["state"] == "input_rejected", compatibility
            assert compatibility["signed_accepted"]["capacity_status"] == "unsupported_result_contract"
            assert len(calls)==before
            compatibility["provider_sends"]=len(calls)-before
            compatibility["audit"]=sql(f"SELECT action FROM audit_events WHERE object_id={inv} AND action LIKE 'coreb.invocation.%' ORDER BY id")
            assert "coreb.invocation.unsupported_result_contract" in compatibility["audit"]
            assert "coreb.invocation.dispatch" not in compatibility["audit"]
        finally:
            legacy.kill()
        save(out,"legacy-recovery",compatibility)
        print("PASS exact legacy rejected the real signed accepted Invocation in the isolated v12 lab")
        return

    twin, accepted = queue(app,api,sql,dsn,p,manifests,snapshot,"new-accepted",question)
    save(out,"accepted",accepted)
    api = Client(app.start(),tokens)
    recovered = wait_for(api,p,twin)
    assert recovered["state"]=="succeeded" and len(calls)==before+1, recovered
    assert recovered["effective_messages"] == first["effective_messages"] == json.loads(calls[-1]["request_utf8"])["messages"]
    assert recovered["wire_request_sha256"] == calls[-1]["request_sha256"]
    assert ordinary_wire == calls[-1]["request_utf8"]
    bound = recovered["source_refs"][0]
    assert bound["signed_reference"] == rel and bound["citation_index"] == 1
    assert bound["signed_reference_grant_generation"] == 1
    save(out,"new-recovery",{"invocation":recovered,"receiver":calls[-1],"wire_matches_ordinary":True})

    idempotent = pin_snapshot(api,p,signed)
    assert idempotent == snapshot and pin_snapshot(api,p,plain) == ordinary
    conversation = p+f"/conversations/{recovered['conversation_id']}"
    history = must(api,"editor","POST",conversation+"/history-summaries",dict(request_key="signed-summary",through_seq=2),409)
    assert history["reason"] == "signed_reference_history_unsupported"
    must(api,"viewer","GET",p+f"/invocations/{twin}",expected=404)
    save(out,"history-negative",{"summary":history,"historical_ledger_preserved":wait_for(api,p,twin)==recovered,
                                "signed_idempotency":idempotent["id"]==snapshot["id"],"ordinary_stable":True})
    api = reject_stale_grant(out,app,api,tokens,sql,dsn,p,manifests,snapshot,question,calls)
    api = expires_while_waiting(tmp,out,app,api,tokens,sql,dsn,body,question,calls,"admission")
    api = expires_while_waiting(tmp,out,app,api,tokens,sql,dsn,body,question,calls,"dispatch")
    api = reject_withdrawn(tmp,out,app,api,tokens,sql,dsn,body,question,calls)

    gate["entered"].clear()
    gate["release"].clear()
    gate["mode"]="pause_fixture"
    interrupted = create(api,p,manifests,"signed",snapshot,"unknown-signed",question)["invocation_id"]
    assert gate["entered"].wait(10)
    sent = len(calls)
    app.kill()
    gate["release"].set()
    gate["mode"]="fixture"
    api = Client(app.start(),tokens)
    unknown = wait_for(api,p,interrupted)
    assert unknown["state"]=="unknown" and len(calls)==sent
    save(out,"unknown",{"invocation":unknown,"sends_after_restart":len(calls)-sent})

    app.kill()
    bundle = tmp/"pair"
    pair = blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)
    sql("CREATE DATABASE b12_recovered")
    restore_dsn = dsn.replace("dbname=postgres","dbname=b12_recovered")
    restore_blobs = tmp/"pair-blob-restore"
    assert blob_backup.restore(restore_dsn,bundle,restore_blobs)==pair
    restored = Service(app.binary,dict(env,AEGIS_DSN=restore_dsn,AEGIS_BLOB_DIR=str(restore_blobs)))
    try:
        restored_api = Client(restored.start(),tokens)
        typed = Client(restored_api.base.replace("/v1/projects","/v2/projects"),tokens)
        assert must(typed,"editor","GET",p+f"/fixed-context-snapshots/{snapshot['id']}")==snapshot
        assert wait_for(restored_api,p,twin)==recovered
        assert wait_for(restored_api,p,interrupted)==unknown
        assert len(calls)==sent
    finally:
        restored.kill()
    save(out,"paired-restore",dict(schema=pair["schema"],snapshot_digest=snapshot["digest"],
                                  exact_invocation_reads=2,sends_after_restore=0))
    print("PASS signed grant, exact legacy accepted stop, new accepted recovery, unknown and paired restore")


def build_lab_v12(tmp, commit):
    # This binary exists solely to present the new local contract at schema 12
    # to the exact old worker. Its migrations are applied to a fresh empty lab.
    source = tmp/"compat-v12-source"
    source.mkdir()
    archive = tmp/"compat-v12-source.tar"
    run(["git","archive","--format=tar","--output",archive,commit,"cmd","internal","go.mod","go.sum"],cwd=ROOT)
    run(["tar","-xf",archive,"-C",source])
    plan = source/"internal/bootstrap/schema.go"
    body = plan.read_text()
    step = ', {"migrations/013_compatibility.sql"}'
    assert body.count(step) == 1
    plan.write_text(body.replace(step,""))
    binary = tmp/"compat-v12-aegis"
    run(["go","build","-tags","aegis_b12_fixture","-o",binary,"./cmd/aegis"],cwd=source)
    return binary


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("server","model","out"):
        parser.add_argument("--"+key,type=Path,required=True)
    args=parser.parse_args()
    args.out.mkdir(parents=True,exist_ok=False)
    protocol, body = frozen_inputs()
    commit = run(["git","rev-parse","HEAD"],cwd=ROOT).stdout.strip()
    with TemporaryDirectory(prefix="b12-signed-dispatch-",dir="/tmp") as folder, ExitStack() as stack:
        tmp=Path(folder)
        old=build_old(tmp)
        binary=tmp/"fixture-aegis"
        run(["go","build","-tags","aegis_b12_fixture","-o",binary,"./cmd/aegis"],cwd=ROOT)
        default_binary=tmp/"default-aegis"
        run(["go","build","-o",default_binary,"./cmd/aegis"],cwd=ROOT)
        lab_v12=build_lab_v12(tmp,commit)
        save(args.out,"source",{"source_commit":commit,"v12_lab_delta":"omit 013 registration from isolated build only",
                                "v13_sha256":hashlib.sha256(binary.read_bytes()).hexdigest(),
                                "v12_lab_sha256":hashlib.sha256(lab_v12.read_bytes()).hexdigest()})
        model=tmp/"fixture.gguf"
        shutil.copyfile(args.model,model)
        native=stack.enter_context(local_server(args.server.resolve(),model))
        endpoint,calls,gate,_=stack.enter_context(recording_relay(native,reply))
        gate["mode"]="fixture"
        capacity=write_contract(tmp/"capacity.json",endpoint,args.server.resolve(),model,reserve=protocol["profile"]["output_reserve"])
        try:
            for schema, versioned in ((12,lab_v12),(13,binary)):
                with TemporaryDirectory(prefix=f"b12-v{schema}-",dir="/tmp") as case:
                    case_root=Path(case)
                    evidence=args.out/f"v{schema}"
                    evidence.mkdir()
                    with database(case_root) as (dsn,sql,_):
                        _,env,tokens=environment(case_root,dsn,versioned)
                        assert sql("SELECT version FROM aegis_version") == str(schema)
                        env.update(AEGIS_BLOB_DIR=str(case_root/"blobs"),AEGIS_SKILL_TRUST_ADMINS="owner",AEGIS_MODEL_ENDPOINT=endpoint,
                                   AEGIS_MODEL_CAPACITY_FILE=str(capacity),AEGIS_MODEL_ID=ALIAS,AEGIS_WORKERS="0")
                        for key in ("AEGIS_CLOUD_PROVIDER_FILE","OPENAI_API_KEY","DEEPSEEK_API_KEY"):
                            env.pop(key,None)
                        app=Service(versioned,env)
                        try:
                            exercise(case_root,evidence,app,old,env,tokens,sql,dsn,body,protocol["question"],calls,gate,schema)
                            if schema == 13:
                                signed_authority = json.loads((evidence/"authority.json").read_text())
                                scoped = Service(default_binary,env)
                                before = len(calls)
                                try:
                                    api = Client(scoped.start(),tokens)
                                    project = "/" + sql("SELECT min(id) FROM projects")
                                    signed = signed_authority["snapshot"]["fixed_sources"][0]
                                    keys = ("kind","id","version","origin","role","representation","range",
                                            "original_sha256","excerpt_sha256","signed_reference")
                                    denied = pin_snapshot(api,project,{k:signed[k] for k in keys},status=409)
                                    assert denied["reason"] == "signed_reference_disabled" and len(calls) == before, denied
                                    save(evidence,"default-closed",{"denied":denied,"new_requests":0})
                                finally:
                                    scoped.kill()
                        finally:
                            gate["release"].set()
                            app.kill()
            expected = json.loads((args.out/"v12/accepted.json").read_text())["ledger"]
            resumed = json.loads((args.out/"v13/accepted.json").read_text())["ledger"]
            for key in ("effective_messages_utf8","input_sha256","context_snapshot_digest","source_refs"):
                assert expected[key] == resumed[key], key
            save(args.out,"matched-controls",{"actual_input_and_sources_equal":True,"same_trial_record_reused":False})
        finally:
            save(args.out,"receipts",calls)


if __name__ == "__main__":
    main()
