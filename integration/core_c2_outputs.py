"""Private response lifecycle via real AEGIS/HTTP/PostgreSQL and a deterministic wire fixture."""
import argparse
import base64
from contextlib import contextmanager, ExitStack
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import hashlib
import json
import subprocess
from pathlib import Path
import tempfile
import threading
import time

from acceptance import database, run, service
from agent_v040 import permission
from core_c1_joint import completion, pin
from core_r1_slices import upload
from http_fixture import Client, must
from migration_core_c1 import restored_env
from migration_v4 import blob_backup
from research_acceptance import BODY, environment, prepare

def sha(value):
    return hashlib.sha256(value).hexdigest()

@contextmanager
def provider(tmp):
    model = tmp / "fixture.txt"
    model.write_text("Synthetic output storage fixture, no model inference.")
    template = "fixture-template"
    config = tmp / "capacity.json"
    config.write_text(json.dumps(dict(version="llama.cpp-text-chat@1",model="fixture",model_path=str(model),
        model_sha256=sha(model.read_bytes()),template_sha256=sha(template.encode()),build_info="fixture",
        context_window=16384,output_reserve=256,safety_margin=32)))
    gate = {"mode":"small","calls":0,"bytes":b"","entered":threading.Event(),"release":threading.Event()}
    class Wire(BaseHTTPRequestHandler):
        def do_GET(self):
            assert self.path == "/props"
            self.reply(json.dumps(dict(build_info="fixture",model_alias="fixture",model_path=str(model),
                chat_template=template,default_generation_settings={"n_ctx":16384})).encode())
        def do_POST(self):
            body=json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            if self.path == "/tokenize":
                return self.reply(json.dumps({"tokens":[ord(c) for c in body["content"]]}).encode())
            if self.path == "/apply-template":
                return self.reply(json.dumps({"prompt":json.dumps(body["messages"],ensure_ascii=False)}).encode())
            assert self.path == "/v1/chat/completions"
            gate["calls"]+=1
            mode=gate["mode"]
            finish="length" if mode=="model_length" else "stop"
            draft=json.dumps({"summary":"The manual specifies a file format.","citations":[1]})
            size=90000 if mode in ("large","quota","disk","rollback","pause") else 0
            if mode=="oversized": size=150000
            payload=json.dumps(dict(model="fixture",choices=[dict(finish_reason=finish,message={"content":draft})],
                    synthetic_attachment=mode+"-"+("A"*size))).encode()
            if mode=="malformed": payload=b'{"invalid":]'
            if mode=="partial": payload=b'{"model":"fixture"'
            gate["bytes"]=payload
            gate["entered"].set()
            if mode=="pause": assert gate["release"].wait(12)
            return self.reply(payload,8 if mode=="partial" else 0)
        def reply(self,b,extra=0):
            self.send_response(200)
            self.send_header("Content-Length",str(len(b)+extra))
            self.end_headers()
            try: self.wfile.write(b)
            except (BrokenPipeError,ConnectionResetError): pass
        def log_message(self,*_): pass
    with ThreadingHTTPServer(("127.0.0.1",0),Wire) as server:
        thread=threading.Thread(target=server.serve_forever,daemon=True)
        thread.start()
        try:
            yield gate, {"AEGIS_MODEL_ID":"fixture","AEGIS_MODEL_ENDPOINT":f"http://127.0.0.1:{server.server_port}/v1/chat/completions","AEGIS_MODEL_CAPACITY_FILE":str(config)}
        finally:
            gate["release"].set()
            server.shutdown()
            thread.join()

def exercise(tmp,dsn,sql,restart,gate,modelenv):
    exe,env,tokens=environment(tmp,dsn)
    blobs=tmp/"blobs"
    blobs.mkdir(mode=0o700)
    env.update(modelenv,AEGIS_BLOB_DIR=str(blobs),AEGIS_BLOB_MAX_BYTES="140000",AEGIS_BLOB_PROJECT_BYTES="250000")
    results={"transport":"deterministic synthetic HTTP envelope, not model inference","checks":{}}
    checks=results["checks"]
    with service(exe,env) as url:
        api=Client(url,tokens)
        typed=Client(url.replace("/v1/projects","/v2/projects"),tokens)
        p,m,first=prepare(api)
        q,_,_=prepare(api)
        for key in ("model.invoke@1","words@1"): permission(api,p,key,True)
        base=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
        cfg=dict(base,provider="local",model="fixture",budget=64000)
        must(api,"owner","POST",p+"/agent-configs",{"profile":"output-fixture","config":cfg},201)
        man=must(api,"owner","POST",p+"/agent-manifests",dict(request_key="manifest",version=1,profile="output-fixture",contract_version=2,result_profile="archive-draft"),201)
        snap=must(typed,"editor","POST",p+"/fixed-context-snapshots",dict(contract_version=2,sources=[pin("material",m,"manual",BODY)]),201)
        def send(mode,key=None):
            gate["mode"]=mode
            r=dict(request_key=key or mode,message="Describe the ordinary manual and cite it.",
                   manifest={"id":man["id"],"version":1},context_snapshot_id=snap["id"])
            return must(api,"editor","POST",p+"/conversations",r,201)
        def measure(mode,state):
            v=completion(api,p,send(mode),{state})
            checks[mode]=dict(state=v["state"],receipt=v["output_receipt"])
            return v
        def output_path(v):
            return f"{p}/invocations/{v['id']}/output"

        small=measure("small","succeeded")
        assert small["raw_result"].encode()==gate["bytes"] and small["output_receipt"]["storage"]=="inline"
        data=(b"Ordinary software documentation.\n"*2900)
        art=upload(api,p,m,"manual","large.txt",data)
        def read_art(api):
            v=must(api,"viewer","GET",f"{p}/artifacts/{art['id']}/versions/1/range?offset=100&limit=32")
            assert base64.b64decode(v["content_base64"])==data[100:132] and v["sha256"]==sha(data)
            return v
        checks["project_artifact"]=read_art(api)
        # Prepare both kinds of C.2 inputs over a source with a real external object.
        # The next process will recover both accepted checkpoints after we damage it.
        artifact_snap=must(typed,"editor","POST",p+"/fixed-context-snapshots",
             dict(contract_version=2,sources=[pin("artifact",art["id"],"manual",data,span=(0,32))]),201)
        first=must(api,"editor","POST",p+"/conversations",dict(request_key="artifact-summary",
            message="Cite this manual.",manifest={"id":man["id"],"version":1},context_snapshot_id=artifact_snap["id"]),201)
        completion(api,p,first,{"succeeded"})
        local=p+"/conversations/"+str(first["id"])
        destination=p+"/conversations/"+str(small["conversation_id"])
        summary=must(api,"editor","POST",local+"/history-summaries",{"through_seq":2,"request_key":"prefix"},201)
        grant=must(api,"editor","POST",destination+"/history-grants",dict(request_key="read-prefix",
             source_conversation_id=first["id"],summary_version=summary["version"],summary_sha256=summary["sha256"]),201)
        for mode,state,receipt,reason in (("partial","unknown","transport_incomplete","transport_incomplete"),
                    ("oversized","invalid_output","receive_limit","receive_limit"),
                    ("malformed","invalid_output","complete",""),("model_length","invalid_output","complete","")):
            v=measure(mode,state)
            info=v["output_receipt"]
            assert (info["receipt"],info["reason"])==(receipt,reason)
            if receipt=="complete": assert info["sha256"]==sha(gate["bytes"])
            else: assert "sha256" not in info and api.request("editor","GET",output_path(v))[0]==409
        assert checks["model_length"]["receipt"]["model_finish"]=="length"

        # Cause a real file creation failure before publishing the object.
        blobs.chmod(0o500)
        try: v=measure("disk","provider_error")
        finally: blobs.chmod(0o700)
        assert v["output_receipt"]["reason"]=="archive_failed" and read_art(api)

        # A denied audit rolls back the receipt, assistant message and terminal update.
        sql("""CREATE FUNCTION fail_c2_output() RETURNS trigger LANGUAGE plpgsql AS $$
          BEGIN IF NEW.action='coreb.invocation.succeeded' AND EXISTS(SELECT FROM coreb_conversations c JOIN coreb_invocations i ON (i.project_id,i.conversation_id)=(c.project_id,c.id) WHERE i.id=NEW.object_id AND c.request_key='rollback') THEN RAISE EXCEPTION 'synthetic output commit failure'; END IF; RETURN NEW; END $$;
          CREATE TRIGGER fail_c2_output BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION fail_c2_output()""")
        gate["entered"].clear()
        rollback=send("rollback")
        assert gate["entered"].wait(5)
        key=sha(gate["bytes"])
        target=blobs/key[:2]/(key+".blob")
        until=time.monotonic()+6
        while not target.exists() and time.monotonic()<until: time.sleep(.02)
        assert target.exists()
        rid=int(rollback["invocation_id"])
        assert sql(f"SELECT count(*) FROM corec2_invocation_outputs WHERE invocation_id={rid}")=="0"

        large=measure("large","succeeded")
        source=gate["bytes"]
        path=output_path(large)
        assert large["output_receipt"]["storage"]=="file_sha256" and "raw_result" not in large
        assert large["output_receipt"]["sha256"]==sha(source)
        replay=send("large")
        assert replay["invocation_id"]==large["id"]
        parts=[]
        for off in range(0,len(source),32768):
            v=must(api,"editor","GET",path+f"?offset={off}&limit=32768")
            b=base64.b64decode(v["content_base64"])
            assert sha(b)==v["excerpt_sha256"] and v["sha256"]==sha(source)
            parts.append(b)
        assert b"".join(parts)==source and v["integrity_basis"]=="registered_sha256"
        assert api.request("editor","GET",path+"?limit=65537")[0]==400
        assert api.request("editor","GET",path+f"?offset={len(source)+1}")[0]==400
        assert api.request("owner","GET",path)[0]==404 and api.request("viewer","GET",path)[0]==404
        assert api.request("outside","GET",path)[0]==403
        assert api.request("editor","GET",path.replace(p+"/",q+"/",1))[0]==404
        assert sql("SELECT count(*) FROM artifact_versions WHERE sha256=decode('"+sha(source)+"','hex')")=="0"
        checks["private_ranges"]={"round_trip_bytes":len(source),"sha256":sha(source),"range_count":len(parts),
             "project_owner":404,"project_viewer":404,"outside":403,"cross_project":404,"public_aliases":0}
        quota=measure("quota","provider_error")
        assert quota["output_receipt"]["reason"]=="storage_limit" and read_art(api)
        target_sha=sha(source)
        blob=blobs/target_sha[:2]/(target_sha+".blob")
        with blob.open("r+b") as f: f.write(b"!")
        assert api.request("editor","GET",path+"?offset=5&limit=1")[0]==500
        with blob.open("r+b") as f: f.write(source[:1])
        checks["damaged_blob_http"]=500
        gate["entered"].clear()
        stopped=send("pause")
        assert gate["entered"].wait(5)
        conv=p+"/conversations/"+str(stopped["id"])
        detail=must(api,"editor","GET",conv)
        must(api,"editor","POST",conv+"/actions",{"action":"stop","expected_revision":detail["revision"],"request_key":"stop"},200)
        gate["release"].set()
        assert completion(api,p,stopped,{"unknown"})["state"]=="unknown"
        assert sql(f"SELECT count(*) FROM corec2_invocation_outputs WHERE invocation_id={int(stopped['invocation_id'])}")=="0"
        checks["cancel_after_dispatch"]="unknown; no bytes released"
    sql("DROP TRIGGER fail_c2_output ON audit_events")
    restart()
    before=gate["calls"]
    raw=run([exe,"blob-check"],env=env)
    assert not target.exists() and blob.exists()
    checks["gc_result"]=raw.stdout.strip()+raw.stderr.strip()
    with ExitStack() as locks, service(exe,env) as url:
        api=Client(url,tokens)
        assert completion(api,p,rollback,{"unknown"})["state"]=="unknown"
        seq=int(sql("SELECT last_value+1 FROM coreb_invocations_id_seq"))
        parked=[]
        lock=locks.enter_context(subprocess.Popen(["psql","-XAtq","-v","ON_ERROR_STOP=1",dsn],stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True))
        locks.callback(lock.stdin.close)
        for j,path0,options in [(seq,local,dict(history_summary_version=summary["version"])),
                (seq+1,destination,dict(history_grant_id=grant["id"]))]:
            lock.stdin.write(f"SELECT pg_advisory_lock(hashtextextended('coreb:invocation:{j}',0)); SELECT 'locked';\n")
            lock.stdin.flush()
            assert lock.stdout.readline().strip()=="" and lock.stdout.readline().strip()=="locked"
            detail=must(api,"editor","GET",path0)
            turn=must(api,"editor","POST",path0+"/messages",dict(request_key="park",revision=detail["revision"],
                 content="Which format does the manual specify?",context_snapshot_id=snap["id"],**options),202)
            assert turn["invocation_id"]==j
            parked.append(turn)
    ancestor=blobs/sha(data)[:2]/(sha(data)+".blob")
    with ancestor.open("r+b") as f: f.write(b"!")
    with service(exe,env) as url:
        api=Client(url,tokens)
        for turn in parked:
            declined=completion(api,p,turn,{"input_rejected"})
            assert declined["capacity_status"]=="input_changed" and "wire_request_sha256" not in declined
        checks["changed_summary_parent"]={"local":"input_changed","imported":"input_changed","new_chat_calls":gate["calls"]-before}
        assert gate["calls"]==before
        with ancestor.open("r+b") as f: f.write(data[:1])
        assert completion(api,p,rollback,{"unknown"})["state"]=="unknown"
        assert read_art(api) and must(api,"editor","GET",path)["sha256"]==sha(source)
        assert gate["calls"]==before
    bundle=tmp/"paired"
    manifest=blob_backup.backup(dsn,blobs,bundle)
    assert {"key":sha(source),"size":len(source)} in manifest["objects"]
    # A historical/incomplete manifest omitting a private object cannot publish a restored DB.
    original_manifest=(bundle/"manifest.json").read_bytes()
    missing=dict(manifest,objects=[o for o in manifest["objects"] if o["key"]!=sha(source)])
    (bundle/"manifest.json").write_text(json.dumps(missing))
    try:
        restored_env(tmp,"c2_output_incomplete",env,bundle,sql)
        raise AssertionError("missing private blob was accepted")
    except (subprocess.CalledProcessError,ValueError):
        broken_dsn=dsn.replace("dbname=postgres","dbname=c2_output_incomplete")
        assert blob_backup.once(broken_dsn,"SELECT to_regclass('coreb_invocations') IS NULL")=="t"
        assert not (tmp/"c2_output_incomplete-blobs").exists()
        checks["omitted_private_object_restore"]="rejected, empty database and unpublished directory"
    finally:
        (bundle/"manifest.json").write_bytes(original_manifest)
    recovered=restored_env(tmp,"c2_output_restore",env,bundle,sql)
    with service(exe,recovered) as url:
        api=Client(url,tokens)
        v=must(api,"editor","GET",path+"?offset=333&limit=15")
        assert base64.b64decode(v["content_base64"])==source[333:348] and read_art(api)
        blob_backup.once(recovered["AEGIS_DSN"],f"DELETE FROM members WHERE project_id={int(p[1:])} AND actor='editor'")
        assert api.request("editor","GET",path)[0]==403
        must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
        assert api.request("editor","GET",path)[0]==404
    checks["paired_restore"]={"verified_objects":manifest["objects"],"restored_private_sha256":sha(source),"revoked":403,"rejoined":404}
    # A damaged installation must not cause GC/backup to silently revert to the old inventory.
    sql("DROP VIEW corec2_blob_inventory")
    broken_check=subprocess.run([exe,"blob-check"],env=env,capture_output=True,text=True)
    assert broken_check.returncode and "incomplete C.2" in broken_check.stderr
    try:
        blob_backup.backup(dsn,blobs,tmp/"broken-bundle")
        raise AssertionError("backup accepted a missing private inventory view")
    except ValueError as err:
        assert "incomplete private blob inventory" in str(err)
    assert not (tmp/"broken-bundle").exists() and blob.read_bytes()==source and ancestor.read_bytes()==data
    sql("DROP TABLE corec2_invocation_outputs")
    try:
        blob_backup.backup(dsn,blobs,tmp/"missing-both")
        raise AssertionError("backup ignored C.2 component marker")
    except ValueError as err:
        assert "incomplete private blob inventory" in str(err)
    assert not (tmp/"missing-both").exists() and blob.read_bytes()==source
    checks["component_marker_requires_private_inventory"]=True
    checks["missing_inventory_view"]={"gc_exit":broken_check.returncode,"backup":"rejected","surviving_objects":2}
    return results

if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--out",type=Path,required=True)
    args=parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="c2-output-") as sandbox:
        tmp=Path(sandbox)
        with database(tmp) as (dsn,sql,restart), provider(tmp) as (gate,settings):
            result=exercise(tmp,dsn,sql,restart,gate,settings)
    args.out.parent.mkdir(parents=True,exist_ok=True)
    args.out.write_text(json.dumps(result,ensure_ascii=False,indent=2)+"\n")
    print("PASS private output lifecycle, original bytes, range integrity, actor/generation, failure, cleanup and paired restore.")
