
"""Track-C02 acceptance with real PostgreSQL, Blob data and existing Core-B transport."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from copy import deepcopy
import json
import os
from pathlib import Path
import select
import shutil
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database
from agent_local_model import local_server
from core_a_fixtures import grant_scheduler
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_r1_faults import Service
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment, prepare
from runtime_v030 import raw
from track_c01 import watch

SUITE = json.loads((ROOT / "integration/fixtures/track_c02/acceptance.json").read_bytes())
PROMPT = "In one short sentence state both the expected and observed counts for blue, then cite both sources."
TERMINAL = {"succeeded", "invalid_output", "input_rejected", "refused", "revoked", "cancelled", "unknown", "timed_out", "provider_error"}


def fixture_reply(request):
    msg = request["messages"][-1]["content"]
    if msg.startswith("unknown"):
        return 502, b"{}", {"X-AEGIS-Provider-Outcome": "transport_unknown"}
    label = "Record B reports the observed sample and the reference value." if msg.startswith("second") else "Record A retains both fixed sources."
    return json.dumps({"model": ALIAS, "choices": [{"finish_reason": "stop", "message": {
        "content": json.dumps({"summary": label, "citations": [1, 2]})
    }}]}).encode()


def steps(api, route, actor="editor"):
    return {item["step_key"]: item for item in must(api, actor, "GET", route + "/steps")["items"]}


def step_state(api, route, key, state):
    end = time.monotonic() + 25
    while time.monotonic() < end:
        current = steps(api, route)[key]
        if current["state"] == state:
            return current
        time.sleep(.05)
    raise AssertionError((route, key, state, current, must(api, "editor", "GET", route)))


def deploy(api):
    p, _, _ = prepare(api)
    material = SUITE["data"]["reference"].encode()
    mat = must(api, "editor", "POST", p + "/materials", {"name": "Inventory manual", "body": material.decode()}, 201)["id"]
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    snapshots = {}
    for k in ("match", "mismatch"):
        b = SUITE["data"][k].encode()
        art = json.loads(raw(api, "editor", "POST", f"{p}/artifact-streams?material_id={mat}&name={k}&filename={k}.txt", b))["id"]
        snapshots[k] = must(typed, "editor", "POST", p + "/fixed-context-snapshots", dict(
            contract_version=2, sources=[pin("material", mat, "reference", material), pin("artifact", art, "observed", b)]), 201)
    for cap in ("words@1", "model.invoke@1"):
        grant(api, p, cap, True)
    cfg = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
    cfg.update(provider="local", model=ALIAS, budget=64000, goal="Report the expected and observed counts in two supplied sources.")
    must(api, "owner", "POST", p + "/agent-configs", dict(profile="track-c02-analysis", config=cfg), 201)
    manifest = must(api, "owner", "POST", p + "/agent-manifests", dict(profile="track-c02-analysis", request_key="publish-analysis",
                    version=1, contract_version=2, result_profile="archive-draft"), 201)
    d = must(api, "owner", "POST", p + "/workflow-definitions", dict(SUITE["definition"], request_key="typed-definition"), 201)
    detail = must(api, "viewer", "GET", f"{p}/workflow-definitions/{d['id']}/versions/{d['version']}")
    assert detail["contract_version"] == 4 and detail["steps"] == SUITE["definition"]["steps"]
    grant_scheduler(api, p)
    return p, d, manifest, snapshots


def grant(api, p, cap, enabled):
    must(api, "owner", "PUT", p + "/agent-capability-grants", dict(actor="editor", key=cap, enabled=enabled), 204)


def run_body(d, snap, tag):
    return dict(contract_version=4, definition_id=d["id"], version=d["version"], request_key=tag,
                context_snapshot_id=str(snap["id"]), input_bindings={"reference": [1], "observed": [2]})


def begin(api, p, d, snap, tag, parallel=False):
    def start(_=None):
        return must(api, "editor", "POST", p + "/workflow-runs", run_body(d, snap, tag), 202)
    if parallel:
        with ThreadPoolExecutor(max_workers=8) as pool:
            replies = list(pool.map(start, range(16)))
        assert all(r == replies[0] for r in replies)
        started = replies[0]
    else:
        started = start()
    return p + f"/workflow-runs/{started['id']}"


def approve(api, route, tag, parallel=False):
    gated = watch(api, route, {"waiting_review"})
    payload = dict(request_key=tag, expected_revision=gated["revision"], decision="accept", rationale="Checked both fixed ordinary sources.")
    def decide(_=None):
        return must(api, "owner", "POST", route + "/steps/approval/decisions", payload, 201)
    if parallel:
        with ThreadPoolExecutor(max_workers=5) as pool:
            results = list(pool.map(decide, range(8)))
        assert all(r == results[0] for r in results)
    else:
        decide()
    return step_state(api, route, "analyze", "ready")


def analysis_payload(api, route, manifest, snap, tag, message):
    r = must(api, "editor", "GET", route)
    s = steps(api, route)["analyze"]
    return dict(request_key=tag, manifest={"id":manifest["id"], "version":manifest["version"]},
                context_snapshot_id=snap["id"], message=message, expected_run_revision=r["revision"],
                expected_step_revision=s["revision"])


def submit(api, route, payload, status=201):
    return must(api, "editor", "POST", route + "/steps/analyze/invocation", payload, status)


@contextmanager
def hold_dispatch(dsn, inv):
    pg=Path(os.environ["PGBIN"])/"psql"
    with subprocess.Popen([pg,"-XAtq","-v","ON_ERROR_STOP=1",dsn],stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True) as client:
        client.stdin.write(f"SELECT pg_advisory_lock(hashtextextended('coreb:invocation:{inv}',0))\n\\g\nSELECT 'READY';\n")
        client.stdin.flush()
        try:
            ready,_,_=select.select([client.stdout],[],[],10)
            assert ready and client.stdout.readline().strip()=="" and client.stdout.readline().strip()=="READY"
            yield
        finally:
            client.terminate()
            client.wait(timeout=10)


def trace(api, sql, p, route, call, gen):
    run = must(api, "editor", "GET", route)
    public = steps(api, route, "viewer")
    private = must(api, "editor", "GET", route + "/steps/analyze/invocation")
    for actor, wanted in (("viewer", 403), ("owner", 404), ("outside", 403)):
        must(api, actor, "GET", route + "/steps/analyze/invocation", expected=wanted)
    private_out = private["archive_checkpoint_outputs"]["archive"]
    assert private_out["result_ref"]["invocation_id"] == str(gen["invocation_id"])
    assert private["assistant_message_seq"] == private_out["result_ref"]["message_seq"]
    assert public["record"]["checkpoint"]["attempt"] == 1 and "outputs" not in public["analyze"]["checkpoint"]
    assert all('"result_ref":' not in json.dumps(item) and '"invocation_id":' not in json.dumps(item) for item in public.values())
    ledger = must(api, "editor", "GET", p + "/invocations/" + str(gen["invocation_id"]))
    assert call["request_sha256"] == ledger["wire_request_sha256"]
    assert json.loads(call["request_utf8"])["messages"] == json.loads(ledger["effective_messages_utf8"])
    result = json.loads(call["response_utf8"])["choices"][0]["message"]["content"]
    result = json.loads(result)
    assert (result["summary"], result["citations"]) == (private_out["summary"], private_out["citations"])
    cid = int(run["id"])
    checks = json.loads(sql(f"SELECT jsonb_agg(to_jsonb(c) ORDER BY step_key)::text FROM workflow_checkpoints c WHERE run_id={cid}"))
    assert len([cp for cp in checks if cp["step_key"] == "record"]) == 1
    events = sql(f"SELECT string_agg(action, ',' ORDER BY id) FROM audit_events WHERE object_id={cid} AND action IN ('gate.accept','workflow.model.authorized','workflow.step.admitted')").split(",")
    assert events == ["gate.accept", "workflow.model.authorized", "workflow.step.admitted"], events
    return dict(run=run, public_steps=public, private=private, checkpoints=checks, ledger=ledger, wire=call, lifecycle=events)


def engineering(tmp, app, api, sql, env, tokens, p, d, man, snaps, calls, gate, evidence):
    rejected = run_body(d, snaps["match"], "missing-role")
    rejected["input_bindings"] = {"reference": [1]}
    missing = must(api, "editor", "POST", p + "/workflow-runs", rejected, 400)
    assert missing["reason"] == "input_slot_cardinality"
    evidence["missing_input"] = missing
    sql("ALTER TABLE audit_events ADD CONSTRAINT tc02_checkpoint_fault CHECK(action<>'workflow.checkpoint') NOT VALID")
    rollback = begin(api, p, d, snaps["match"], "rollback-checkpoint")
    first = step_state(api, rollback, "verify_observed", "ready")
    assert first["attempt"] == 0 and first["checkpoint"] is None
    sql("ALTER TABLE audit_events DROP CONSTRAINT tc02_checkpoint_fault")
    evidence["checkpoint_rollback"] = watch(api,rollback,{"waiting_review"})
    ids = {}
    for tag, which in (("first", "match"), ("second", "mismatch")):
        snap = snaps[which]
        route = begin(api, p, d, snap, tag, parallel=tag=="first")
        if tag=="first":
            changed=must(api,"editor","POST",p+"/workflow-runs",run_body(d,snaps["mismatch"],tag),409)
            assert changed["reason"]=="idempotency_conflict"
            assert sql("SELECT count(*) FROM audit_events WHERE action='run.start' AND object_id="+route.split("/")[-1])=="1"
            evidence["concurrent_start"]={"requests":16,"run_start_events":1,"changed_binding":changed["reason"]}
        before = watch(api, route, {"waiting_review"})
        payload = analysis_payload(api, route, man, snap, tag+"-call", tag + " " + PROMPT)
        submit(api, route, payload, 409)
        assert not calls or tag == "second"
        if tag=="first":
            app.kill()
            api = Client(app.start(), tokens)
            assert must(api, "editor", "GET", route) == before
        approve(api, route, tag+"-approve", parallel=tag=="first")
        gate["mode"] = "fixture"
        payload = analysis_payload(api, route, man, snap, tag+"-call", tag + " " + PROMPT)
        if tag=="first":
            sql("ALTER TABLE audit_events ADD CONSTRAINT tc02_fault CHECK(action<>'workflow.step.admitted') NOT VALID")
            submit(api, route, payload, 400)
            assert sql("SELECT count(*) FROM workflow_step_invocations") == "0"
            assert not calls and steps(api, route)["analyze"]["state"] == "ready"
            sql("ALTER TABLE audit_events DROP CONSTRAINT tc02_fault")
            with ThreadPoolExecutor(max_workers=5) as pool:
                responses=list(pool.map(lambda _: submit(api, route, payload), range(8)))
            assert len({x["invocation_id"] for x in responses})==1
            gen=responses[0]
        else:
            gen=submit(api, route, payload)
        evidence[tag+"_admission"]=completion(api,p,gen,TERMINAL)
        assert evidence[tag+"_admission"]["state"]=="succeeded", evidence[tag+"_admission"]["capacity_status"]
        watch(api, route, {"succeeded"})
        ids[tag]=trace(api, sql, p, route, calls[-1],gen)
        assert must(api, "editor", "GET", route)["choice_decisions"][0]["case"] == ("same" if which=="match" else "differs")
        inactive = steps(api, route)["differs_record" if which=="match" else "same_record"]
        assert inactive["state"]=="skipped" and inactive["attempt"]==0 and inactive["checkpoint"] is None
        if tag=="first":
            cfg=must(api,"owner","GET",p+"/agent-configs/track-c02-analysis")["config"]
            must(api,"owner","POST",p+"/agent-configs",dict(profile="track-c02-alternate",config=cfg),201)
            alternate=must(api,"owner","POST",p+"/agent-manifests",dict(profile="track-c02-alternate",version=1,
                request_key="publish-alternate",contract_version=2,result_profile="archive-draft"),201)
            changed=dict(payload,manifest={"id":alternate["id"],"version":alternate["version"]})
            submit(api,route,changed,409)
            assert len(calls)==1
            evidence["manifest_replay_conflict"]={"original_manifest":man["id"],"alternate_manifest":alternate["id"],"http":409,"extra_sends":0}
    assert ids["first"]["private"]["archive_checkpoint_outputs"] != ids["second"]["private"]["archive_checkpoint_outputs"]
    assert len(calls)==2
    evidence["comparisons"]=ids
    # The usual graph admits observed verification first in lexical order.
    # Publish the equivalent topology with the reference ready step first.
    reversed_graph=deepcopy(SUITE["definition"])
    reversed_graph["key"]="reverse-source-readiness"
    for key, replacement in (("verify_reference","a_reference"),("verify_observed","z_observed")):
        reversed_graph["steps"][replacement]=reversed_graph["steps"].pop(key)
        for step in reversed_graph["steps"].values():
            for bind in step["inputs"].values():
                if bind.get("from",{}).get("step")==key:
                    bind["from"]["step"]=replacement
    reverse_def=must(api,"owner","POST",p+"/workflow-definitions",dict(reversed_graph,request_key="reverse-definition"),201)
    reverse_route=begin(api,p,reverse_def,snaps["match"],"reverse-run")
    reverse_view=watch(api,reverse_route,{"waiting_review"})
    original_id=ids["first"]["run"]["id"]
    reverse_id=reverse_view["id"]
    def order(cid, a, b):
        return sql(f"SELECT string_agg(step_key, ',' ORDER BY started_at) FROM workflow_step_attempts WHERE run_id={int(cid)} AND step_key IN ('{a}','{b}')")
    assert order(original_id,"verify_reference","verify_observed")=="verify_observed,verify_reference"
    assert order(reverse_id,"a_reference","z_observed")=="a_reference,z_observed"
    digests=sql(f"SELECT string_agg(DISTINCT output_digest,',') FROM workflow_checkpoints WHERE step_key='selected' AND run_id IN ({int(original_id)},{int(reverse_id)})")
    assert len(digests)==64 and reverse_view["choice_decisions"][0]["case"]=="same"
    evidence["reverse_readiness"]={"before":["observed","reference"],"after":["reference","observed"],"join_digest":digests}
    for tag, mode, expected in (("invalid","invalid","invalid_output"),("refuse","refusal","refused"),
                                ("capacity","fixture","input_rejected"),("unknown","fixture","unknown")):
        snap=snaps["mismatch"]
        route=begin(api,p,d,snap,tag)
        approve(api,route,tag+"-approve")
        gate["mode"]=mode
        before=len(calls)
        message=(tag + " " + PROMPT) if tag!="capacity" else " 42"*4100
        gen=submit(api,route,analysis_payload(api,route,man,snap,tag+"-call",message))
        ledger=completion(api,p,gen,TERMINAL)
        assert ledger["state"]==expected,ledger
        view=watch(api,route,{"failed","blocked"})
        assert steps(api,route)["record"]["checkpoint"] is None
        assert len(calls)==before+(tag!="capacity")
        evidence[tag]=dict(run=view,ledger=ledger)
    reads_before=len(calls)
    app.kill()
    api=Client(app.start(),tokens)
    unknown=evidence["unknown"]
    readback=must(api,"editor","GET",p+f"/invocations/{unknown['ledger']['id']}")
    assert readback==unknown["ledger"] and len(calls)==reads_before
    evidence["unknown_restart_sends"]=len(calls)-reads_before
    app.kill()
    bundle=tmp/"paired"
    manifest=blob_backup.backup(env["AEGIS_DSN"],Path(env["AEGIS_BLOB_DIR"]),bundle)
    sql("CREATE DATABASE track_c02_recovered")
    restored_dsn=env["AEGIS_DSN"].replace("dbname=postgres","dbname=track_c02_recovered")
    restored_blobs=tmp/"paired-blobs"
    assert blob_backup.restore(restored_dsn,bundle,restored_blobs)==manifest and manifest["schema"]==12
    restored=Service(app.binary,dict(env,AEGIS_DSN=restored_dsn,AEGIS_BLOB_DIR=str(restored_blobs)))
    try:
        recovered=Client(restored.start(),tokens)
        for trace_record in ids.values():
            path=p+"/workflow-runs/"+trace_record["run"]["id"]
            assert must(recovered,"editor","GET",path)==trace_record["run"]
            assert steps(recovered,path,"viewer")==trace_record["public_steps"]
            assert must(recovered,"editor","GET",path+"/steps/analyze/invocation")==trace_record["private"]
        assert must(recovered,"editor","GET",p+f"/invocations/{unknown['ledger']['id']}")==unknown["ledger"]
    finally:
        restored.kill()
    assert len(calls)==reads_before
    evidence["paired_restore"]={"schema":manifest["schema"],"db_sha256":manifest["db_sha256"],
                                "objects":manifest["objects"],"extra_requests":len(calls)-reads_before}
    api=Client(app.start(),tokens)
    for tag,expected in (("cancel","cancelled"),("revoke","revoked"),("revoke-capability","revoked")):
        snap=snaps["mismatch"]
        route=begin(api,p,d,snap,tag)
        approve(api,route,tag+"-approve")
        gate["mode"]="pause_fixture"
        gate["entered"].clear()
        gate["release"].clear()
        gen=submit(api,route,analysis_payload(api,route,man,snap,tag+"-call",tag+" "+PROMPT))
        assert gate["entered"].wait(8)
        if tag=="cancel":
            view=must(api,"editor","GET",route)
            must(api,"editor","POST",route+"/actions",dict(action="cancel",expected_revision=view["revision"],request_key=tag+"-action",reason="Stop ordinary fixture."),200)
        else:
            capability="words@1" if tag=="revoke-capability" else "model.invoke@1"
            grant(api,p,capability,False)
        gate["release"].set()
        terminal=watch(api,route,{"cancelled","blocked"})
        if tag.startswith("revoke"):
            state=sql("SELECT state FROM coreb_invocations WHERE id="+str(gen["invocation_id"]))
            grant(api,p,capability,True)
        else:
            state=completion(api,p,gen,TERMINAL)["state"]
        assert state==expected and steps(api,route)["record"]["checkpoint"] is None
        evidence[tag]=dict(run=terminal,state=state)
    gate["mode"]="fixture"
    for tag, final in (("accepted-restart","succeeded"),("cancel-before-dispatch","cancelled")):
        snap=snaps["mismatch"]
        route=begin(api,p,d,snap,tag)
        approve(api,route,tag+"-approve")
        next_inv=int(sql("SELECT last_value+1 FROM coreb_invocations_id_seq"))
        before=len(calls)
        with hold_dispatch(env["AEGIS_DSN"],next_inv):
            gen=submit(api,route,analysis_payload(api,route,man,snap,tag+"-call",tag+" "+PROMPT))
            assert gen["invocation_id"]==next_inv and len(calls)==before
            if final=="cancelled":
                view=must(api,"editor","GET",route)
                must(api,"editor","POST",route+"/actions",dict(action="cancel",expected_revision=view["revision"],
                     request_key=tag+"-stop",reason="Cancel an acknowledged but unsent fixture."),200)
            app.kill()
        api=Client(app.start(),tokens)
        ledger=completion(api,p,gen,TERMINAL)
        assert ledger["state"]==final and len(calls)==before+(final=="succeeded")
        evidence[tag]=dict(run=watch(api,route,{final}),ledger=ledger,sends=len(calls)-before)

    for operation in ("cancel","withdraw"):
        tag=f"race-{operation}"
        snap=snaps["mismatch"]
        route=begin(api,p,d,snap,tag)
        approve(api,route,tag+"-approve")
        payload=analysis_payload(api,route,man,snap,tag+"-call",PROMPT)
        stop=dict(action="cancel",expected_revision=payload["expected_run_revision"],request_key=tag+"-stop",reason="Race the explicit admission.")
        next_inv=int(sql("SELECT last_value+1 FROM coreb_invocations_id_seq"))
        prior=len(calls)
        with hold_dispatch(env["AEGIS_DSN"],next_inv):
            with ThreadPoolExecutor(max_workers=2) as pool:
                a=pool.submit(api.request,"editor","POST",route+"/steps/analyze/invocation",payload)
                if operation=="cancel":
                    b=pool.submit(api.request,"editor","POST",route+"/actions",stop)
                else:
                    b=pool.submit(api.request,"owner","PUT",p+"/agent-capability-grants",dict(actor="editor",key="model.invoke@1",enabled=False))
                admitted,receipt=a.result(timeout=18)[:2]
                changed=b.result(timeout=18)[0]
            if operation=="cancel":
                assert (admitted,changed) in {(201,409),(409,200)},(admitted,changed)
                if admitted==201:
                    view=must(api,"editor","GET",route)
                    must(api,"editor","POST",route+"/actions",dict(stop,expected_revision=view["revision"]),200)
            else:
                assert admitted in (201,403) and changed==204,(admitted,changed)
            app.kill()
        api=Client(app.start(),tokens)
        if admitted==201:
            expected="cancelled" if operation=="cancel" else "revoked"
            end=time.monotonic()+15
            while time.monotonic()<end:
                observed=sql("SELECT state FROM coreb_invocations WHERE id="+str(receipt["invocation_id"]))
                if observed==expected: break
                time.sleep(.1)
            assert observed==expected
        assert len(calls)==prior and steps(api,route)["record"]["checkpoint"] is None
        evidence[tag]={"admission_http":admitted,"competing_http":changed,"sends":len(calls)-prior}
        if operation=="withdraw":
            grant(api,p,"model.invoke@1",True)

    snap=snaps["mismatch"]
    route=begin(api,p,d,snap,"crash-after-send")
    approve(api,route,"crash-after-send-approve")
    gate["mode"]="pause_fixture"
    gate["entered"].clear()
    gate["release"].clear()
    gen=submit(api,route,analysis_payload(api,route,man,snap,"crash-after-send-call",PROMPT))
    assert gate["entered"].wait(8)
    before=len(calls)
    app.kill()
    gate["release"].set()
    api=Client(app.start(),tokens)
    ledger=completion(api,p,gen,TERMINAL)
    assert ledger["state"]=="unknown" and len(calls)==before
    evidence["crash-after-send"]=dict(run=watch(api,route,{"blocked"}),ledger=ledger,extra_sends=len(calls)-before)
    defects = {
        "stale": ("analysis_result_attempt_changed", "UPDATE workflow_steps SET generation=generation+1 WHERE run_id={} AND step_key='analyze'"),
        "schema": ("analysis_result_schema_changed", "ALTER TABLE workflow_step_invocations DISABLE TRIGGER retain_workflow_step_invocation; "
                   "UPDATE workflow_step_invocations SET schema_version=2 WHERE run_id={}; "
                   "ALTER TABLE workflow_step_invocations ENABLE TRIGGER retain_workflow_step_invocation"),
        "affiliation": ("analysis_result_unavailable", "ALTER TABLE workflow_step_results DISABLE TRIGGER retain_workflow_step_result; "
                        "UPDATE workflow_step_results SET message_seq=1 WHERE invocation_id=(SELECT invocation_id FROM workflow_step_invocations WHERE run_id={}); "
                        "ALTER TABLE workflow_step_results ENABLE TRIGGER retain_workflow_step_result"),
    }
    for tag, (reason, injected) in dict(defects,reconcile=("","SELECT 1")).items():
        snap=snaps["mismatch"]
        route=begin(api,p,d,snap,tag)
        approve(api,route,tag+"-approve")
        app.kill()
        env["AEGIS_WORKERS"]="0"
        api=Client(app.start(),tokens)
        gate["mode"]="fixture"
        gen=submit(api,route,analysis_payload(api,route,man,snap,tag+"-call",tag+" "+PROMPT))
        assert completion(api,p,gen,TERMINAL)["state"]=="succeeded"
        app.kill()
        sql(injected.format(int(route.split("/")[-1])))
        env["AEGIS_WORKERS"]="2"
        api=Client(app.start(),tokens)
        before=len(calls)
        r=watch(api,route,{"blocked"} if reason else {"succeeded"})
        assert r["block_reason"]==reason and bool(steps(api,route)["record"]["checkpoint"])==bool(not reason)
        assert len(calls)==before
        evidence[tag]=r

    sql("ALTER TABLE audit_events ADD CONSTRAINT tc02_predicate_fault CHECK(action<>'workflow.choice.select') NOT VALID")
    route=begin(api,p,d,snaps["mismatch"],"predicate")
    checked=step_state(api,route,"compare","succeeded")
    assert checked["checkpoint"]
    app.kill()
    sql("ALTER TABLE workflow_checkpoints DISABLE TRIGGER retain_workflow_checkpoint; "
        "UPDATE workflow_checkpoints SET outputs=outputs-'matches' WHERE run_id="+route.split("/")[-1]+" AND step_key='compare'; "
        "ALTER TABLE workflow_checkpoints ENABLE TRIGGER retain_workflow_checkpoint; "
        "ALTER TABLE audit_events DROP CONSTRAINT tc02_predicate_fault")
    api=Client(app.start(),tokens)
    evidence["predicate"]=watch(api,route,{"blocked"})
    assert evidence["predicate"]["block_reason"]=="predicate_invalid"
    assert steps(api,route)["selected"]["checkpoint"] is None
    evidence["requests"]=len(calls)


def real(app, api, sql, p, d, man, snaps, calls, gate, evidence):
    snap=snaps["mismatch"]
    route=begin(api,p,d,snap,"native")
    approve(api,route,"native-approve")
    gate["mode"]="native"
    gen=submit(api,route,analysis_payload(api,route,man,snap,"native-call",PROMPT))
    ledger=completion(api,p,gen,TERMINAL)
    evidence["invocation"]=ledger
    assert len(calls)==1 and ledger["state"]=="succeeded",ledger["state"]
    watch(api,route,{"succeeded"})
    evidence["trace"]=trace(api,sql,p,route,calls[0],gen)
    draft=evidence["trace"]["private"]["archive_checkpoint_outputs"]["archive"]
    text=draft["summary"].lower()
    evidence["quality"]={"values_present": "12" in text and "9" in text, "citations":draft["citations"],"semantic_review":"recorded_separately"}
    assert evidence["quality"]["values_present"] and draft["citations"]==[1,2],draft


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    for name in ("server","model","out"):
        parser.add_argument("--"+name,type=Path,required=True)
    parser.add_argument("--phase",choices=["engineering","real"],required=True)
    args=parser.parse_args()
    args.server=args.server.resolve()
    args.model=args.model.resolve()
    evidence={"phase":args.phase,"external_generations":0}
    try:
        with TemporaryDirectory(prefix="track-c02-",dir="/tmp") as folder:
            tmp=Path(folder)
            model=tmp/args.model.name
            shutil.copyfile(args.model,model)
            with database(tmp) as (dsn,sql,_), local_server(args.server,model) as endpoint, recording_relay(endpoint,fixture_reply) as (relay,calls,gate,timings):
                binary,env,tokens=environment(tmp,dsn)
                blobs=tmp/"blobs"
                blobs.mkdir(mode=0o700)
                capacity=write_contract(tmp/"capacity.json",relay,args.server,model)
                for key in ("AEGIS_CLOUD_PROVIDER_FILE","OPENAI_API_KEY","DEEPSEEK_API_KEY"):
                    env.pop(key,None)
                env.update(AEGIS_MODEL_ID=ALIAS,AEGIS_MODEL_ENDPOINT=relay,AEGIS_MODEL_CAPACITY_FILE=str(capacity),
                           AEGIS_BLOB_DIR=str(blobs),AEGIS_WORKERS="2")
                app=Service(binary,env)
                try:
                    api=Client(app.start(),tokens)
                    p,d,man,snaps=deploy(api)
                    if args.phase=="engineering":
                        engineering(tmp,app,api,sql,env,tokens,p,d,man,snaps,calls,gate,evidence)
                    else:
                        real(app,api,sql,p,d,man,snaps,calls,gate,evidence)
                    evidence["completed"]=True
                finally:
                    gate["release"].set()
                    app.kill()
                    evidence["actual_requests"]=calls
                    evidence["transport_timings"]=timings
    finally:
        args.out.write_text(json.dumps(evidence, indent=2)+"\n",encoding="utf-8")
    print("PASS Track-C02",args.phase)


if __name__=="__main__":
    main()
