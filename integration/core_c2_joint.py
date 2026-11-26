"""Populated C.1 migration, independent restoration, two native arms and lifecycle checks."""
import argparse
import base64
import json
from pathlib import Path
import subprocess
import tempfile
import time

from acceptance import ROOT, database, run, service
from agent_local_model import local_server
from core_c1_joint import completion, recording_relay
from core_c1_tokenizer import write_contract
from core_c2_quality import GOLD, append, create, fixture_response, native_arm, seed, summary_score
from core_r1_faults import Service
from http_fixture import Client, must
from migration_core_c0 import build_revision
from migration_core_c1 import readback, restored_env, save, setup_old, sha
from migration_v4 import blob_backup

C1 = "83c5429eaed4762842ad6cf5e0adea4855166ec3"


def rejection(binary, mode, env, expected):
    cmd = subprocess.run([binary, mode], env=env, capture_output=True, text=True, timeout=30)
    assert cmd.returncode and expected in cmd.stderr, (mode, cmd.stderr)
    return cmd.stderr.strip()


def observe(pid):
    raw = Path(f"/proc/{pid}/status").read_text().splitlines()
    return {"vm_rss_kib":int(next(v for v in raw if v.startswith("VmRSS:")).split()[1]),
            "vm_peak_rss_kib":int(next(v for v in raw if v.startswith("VmHWM:")).split()[1]),
            "proc_io":{k:int(v) for k,v in (v.split(":") for v in Path(f"/proc/{pid}/io").read_text().splitlines())}}


def exercise(tmp, dsn, sql, restart, args):
    out = args.out
    out.mkdir(parents=True, exist_ok=True)
    _, env, tokens, history = setup_old(tmp,dsn)
    old = build_revision(tmp,C1)
    run([old,"migrate"],env=env)
    new = tmp/"aegis-c2"
    run(["go","build","-o",new,"./cmd/aegis"],cwd=ROOT)
    with local_server(args.server.resolve(),args.model.resolve()) as native, recording_relay(native, fixture_response) as relay:
        endpoint,calls,gate,timings = relay
        contract = write_contract(tmp/"capacity.json",endpoint,args.server,args.model,reserve=384,margin=64)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(contract))
        p = history["project"]
        gate["mode"]="fixture"
        with service(old,env) as url:
            api=Client(url,tokens)
            seeded=seed(api,p,history["material"])
            held=f"{p}/conversations/{seeded['id']}"
            originals=must(api,"editor","GET",held)
            save(out/"c1-synthetic-parents.json",dict(conversation=originals,snapshots=seeded["snaps"],
                manifest=seeded["manifest"],ledgers=seeded["ledgers"]))
            busy=rejection(new,"migrate",env,"disconnect")
        before=tmp/"pre-c2"
        assert sql("SELECT version FROM fixed_context_schema")=="2"
        manifest=blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),before)
        control=restored_env(tmp,"c2_control",env,before,sql)
        readback(old,control,tokens,history)
        with service(old,control) as url:
            api=Client(url,tokens)
            assert must(api,"editor","GET",held)==originals
            gate["mode"]="native"
            plain=native_arm(api,native,calls,p,seeded)
            save(out/"native-original.json",plain)
        sql("""CREATE FUNCTION interrupt_c2() RETURNS event_trigger LANGUAGE plpgsql AS $$
            BEGIN IF EXISTS (SELECT FROM fixed_context_schema WHERE version=3) THEN
             RAISE EXCEPTION 'injected C2 marker failure'; END IF; END $$;
            CREATE EVENT TRIGGER interrupt_c2 ON ddl_command_end WHEN TAG IN ('ALTER TABLE') EXECUTE FUNCTION interrupt_c2()""")
        injected=rejection(new,"migrate",env,"injected C2 marker failure")
        assert sql("SELECT version FROM fixed_context_schema")=="2"
        assert sql("SELECT to_regclass('coreb_history_summaries') IS NULL AND to_regclass('corec2_invocation_outputs') IS NULL")=="t"
        sql("DROP EVENT TRIGGER interrupt_c2; DROP FUNCTION interrupt_c2()")
        with service(old,env) as url:
            assert must(Client(url,tokens),"editor","GET",held)==originals
        for _ in range(2): run([new,"migrate"],env=env)
        assert sql("SELECT version FROM fixed_context_schema")=="3" and sql("SELECT version FROM aegis_version")=="9"
        fenced={mode:rejection(old,mode,env,"fixed context schema") for mode in ("serve","migrate")}
        readback(new,env,tokens,history)
        app=Service(new,env)
        try:
            api=Client(app.start(),tokens)
            assert must(api,"editor","GET",held)==originals
            summary_path=held+"/history-summaries"
            body=dict(request_key="paired-prefix",through_seq=len(originals["messages"]))
            initial=observe(app.proc.pid)
            t=time.perf_counter()
            summary=must(api,"editor","POST",summary_path,body,201)
            summary_ms=1000*(time.perf_counter()-t)
            assert must(api,"editor","POST",summary_path,body,201)==summary
            assert must(api,"editor","GET",summary_path+"/"+str(summary["version"]))==summary
            scored=summary_score(summary,seeded)
            faults={}
            for who in ("viewer","owner","outside"):
                status=api.request(who,"GET",summary_path+"/"+str(summary["version"]))[0]
                assert status in (403,404)
                faults["private_summary_"+who]=status
            assert api.request("editor","POST",summary_path,dict(body,through_seq=2))[0]==409
            assert api.request("editor","POST",summary_path,dict(request_key="incomplete",through_seq=body["through_seq"]+2))[0] in (400,409)
            sql("""CREATE FUNCTION reject_summary_audit() RETURNS trigger LANGUAGE plpgsql AS $$
                BEGIN IF NEW.action='coreb.history.summary' THEN RAISE EXCEPTION 'injected summary audit'; END IF; RETURN NEW; END $$;
                CREATE TRIGGER reject_summary_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION reject_summary_audit()""")
            status=api.request("editor","POST",summary_path,dict(request_key="audit-fail",through_seq=2))[0]
            assert status==500 and sql("SELECT count(*) FROM coreb_history_summaries")=="1"
            sql("DROP TRIGGER reject_summary_audit ON audit_events; DROP FUNCTION reject_summary_audit()")
            assert must(api,"editor","GET",held)==originals
            faults["audit_rollback"]=status
            packed=native_arm(api,native,calls,p,seeded,summary)
            save(out/"native-packed.json",packed)
            cmp=packed["ledger"]["history_compression"]
            assert (cmp["before"]["messages_sha256"],cmp["before"]["native"]["input_tokens"])==(plain["ledger"]["input_sha256"],plain["input_tokens"])
            assert cmp["after"]["messages_sha256"]==packed["ledger"]["input_sha256"] and cmp["after"]["native"]["input_tokens"]==packed["input_tokens"]
            savings=1-packed["input_tokens"]/plain["input_tokens"]
            resources=observe(app.proc.pid)
            timing_pairs=[]
            from core_c1_tokenizer import tokenized
            for i in range(5):
                pair={}
                for name,arm in ((("plain",plain),("packed",packed)) if i%2==0 else (("packed",packed),("plain",plain))):
                    start=time.perf_counter()
                    _,ids=tokenized(native,arm["ledger"]["effective_messages"])
                    pair[name]=1000*(time.perf_counter()-start)
                    assert len(ids)==arm["input_tokens"]
                timing_pairs.append(pair)
            storage=sql("SELECT coalesce(sum(pg_column_size(document)),0) FROM coreb_history_summaries")
            save(out/"native-recount.json",dict(unit="ms",rounds=timing_pairs,method="alternating warm template render plus tokenize, excludes model generation",
                summary_db_column_storage_bytes=int(storage),pair_count=5))
            current=must(api,"editor","GET",held)
            assert current["messages"][:len(originals["messages"])]==originals["messages"]
            save(out/"summary-and-gold.json",dict(holdout=GOLD,summary=summary,score=scored))
            save(out/"paired-measurements.json",dict(original_tokens=plain["input_tokens"],compressed_tokens=packed["input_tokens"],
                original_bytes=plain["input_bytes"],compressed_bytes=packed["input_bytes"],savings=savings,
                savings_threshold=.20,meets_target=savings>=.20,summary_ms=summary_ms,original_request_s=plain["response_seconds"],
                packed_request_s=packed["response_seconds"],service_before=initial,service_after=resources,
                seed_source="C1 HTTP + deterministic chat fixture; actual pinned tokenizer; native inference for paired final turns",
                effective_capacity=json.loads(contract.read_text())))
            gate["mode"]="fixture"
            small=must(api,"editor","POST",summary_path,dict(request_key="short",through_seq=2),201)
            assert small["version"]!=summary["version"] and small["through_seq"]==2
            snap=seeded["snaps"][-1]
            large=create(api,p,seeded["manifest"],snap,"large-envelope","Capture the long fixture envelope.")
            receipt=completion(api,p,large,{"succeeded"})
            legacy=seeded["ledgers"][0]
            legacy_view=must(api,"editor","GET",f"{p}/invocations/{legacy['id']}/output")
            assert legacy_view["integrity_basis"]=="legacy_read_time_sha256"
            assert base64.b64decode(legacy_view["content_base64"])==legacy["raw_result"].encode()
            outpath=f"{p}/invocations/{large['invocation_id']}/output?offset=64000&limit=9000"
            original_bytes=calls[-1]["response_utf8"].encode()
            view=must(api,"editor","GET",outpath)
            assert receipt["output_receipt"]["storage"]=="file_sha256" and view["sha256"]==sha(original_bytes)
            assert base64.b64decode(view["content_base64"])==original_bytes[64000:73000]
            exp=next(v for v in history["receipt"]["output_members"] if v["role"]=="parsed")
            experiment_path=f"{p}/artifacts/{exp['artifact_id']}/versions/{exp['artifact_version']}/range?limit=13"
            exp_view=must(api,"viewer","GET",experiment_path)
            assert exp_view["sha256"]==exp["sha256"] and exp_view["source_kind"]=="execution_output" and exp_view["parents"]
            count=len(calls)
            oversized=append(api,p,seeded["id"],snap,"no-room"," x"*5200,history_summary_version=summary["version"])
            over=completion(api,p,oversized,{"input_rejected"})
            assert over["capacity_status"]=="budget_exceeded" and len(calls)==count and not over.get("wire_request_sha256")
            faults["oversized"]=dict(capacity_status=over["capacity_status"],sent=False,tokens=over["capacity"]["input_tokens"])
            from core_c2_reuse import exercise_reuse
            reuse=exercise_reuse(api,p,tokens,seeded["manifest"],snap,seeded["id"],small,sql,gate=gate,calls=calls)
            save(out/"reuse.json",reuse)
            from core_c2_projections import exercise_projections
            projections=exercise_projections(api,p,tokens,seeded["manifest"],history["material"],sql,calls)
            save(out/"typed-projections.json",projections)
            from core_c2_recovery import crash_and_cancel
            api,faults["in_flight"]=crash_and_cancel(app,api,p,seeded["manifest"],snap,gate,calls)
            projected_path=f"{p}/invocations/{projections['invocation_id']}"
            projected_read=must(api,"editor","GET",projected_path)
            imported_path=f"{p}/invocations/{projections['cross_session']['invocation_id']}"
            imported_read=must(api,"editor","GET",imported_path)
            snapshots={projected_path:projected_read,imported_path:imported_read,summary_path+"/"+str(summary["version"]):summary,outpath:view,experiment_path:exp_view,
                       f"{p}/invocations/{packed['ledger']['id']}":packed["ledger"]}
        finally:
            gate["release"].set()
            app.kill()
        calls_before=len(calls)
        restart()
        with service(new,env) as url:
            api=Client(url,tokens)
            for path,expected in snapshots.items(): assert must(api,"editor","GET",path)==expected
        post=tmp/"post-c2"
        after=blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),post)
        restored=restored_env(tmp,"c2_restored",env,post,sql)
        readback(new,restored,tokens,history)
        with service(new,restored) as url:
            api=Client(url,tokens)
            for path,expected in snapshots.items(): assert must(api,"editor","GET",path)==expected
        assert len(calls)==calls_before
        sums={}
        for tab in ("coreb_history_summaries","coreb_history_grants","coreb_invocation_history","coreb_history_dependencies",
                    "corec2_invocation_outputs","coreb_messages","coreb_invocations","fixed_context_source_members","research_output_evidence"):
            query=f"SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]') FROM {tab} t"
            expected=sql(query)
            actual=run(["psql","-XAt",restored["AEGIS_DSN"],"-c",query]).stdout.strip()
            assert expected==actual
            sums[tab]={"rows":len(json.loads(expected)),"sha256":sha(expected.encode())}
        save(out/"migration-and-faults.json",dict(old=C1,base=9,component=[2,3],busy=busy,rollback=injected,legacy_writer=fenced,
            pre_backup_objects=len(manifest["objects"]),post_backup_objects=len(after["objects"]),old_http_objects=len(history["originals"]),
            restored=sums,rerun_calls=len(calls)-calls_before,faults=faults,range_example=view,experiment_range=exp_view))
        save(out/"provider-timings.json",timings)
        assert savings>=.20, ("repetitive holdout below registered target",savings)
        print(f"PASS paired {plain['input_tokens']} -> {packed['input_tokens']} tokens; gold {scored['retained']}/{scored['required']}; migration, permissions and independent restore")


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    for key in ("server","model","out"): parser.add_argument("--"+key,required=True,type=Path)
    args=parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="c2-joint-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,restart):
            exercise(tmp,dsn,sql,restart,args)
