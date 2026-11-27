"""Real loopback llama.cpp experiment and archive drafts from an upgraded R1 database."""
import argparse
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import subprocess
from pathlib import Path
import tempfile
import threading
import time
import urllib.error
import urllib.request

from acceptance import database, service
from agent_local_model import local_server
from core_c1_tokenizer import CHAT, tokenized, write_contract
from http_fixture import Client, must
from migration_core_c1 import exercise, readback, restored_env, save, sha
from migration_v4 import blob_backup
from research_acceptance import BODY
from runtime_v030 import raw
from core_r1_faults import Service


@contextmanager
def recording_relay(native, fixture_reply=None):
    calls, timings = [], []
    gate = dict(mode="native", entered=threading.Event(), release=threading.Event())
    upstream = native[:-len(CHAT)]
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            self.forward()

        def do_POST(self):
            self.forward()

        def forward(self):
            if self.path not in (CHAT,"/props","/apply-template","/tokenize"):
                return self.send_error(404)
            payload = self.rfile.read(int(self.headers["Content-Length"])) if self.command=="POST" else None
            started = time.perf_counter()
            mode = gate["mode"] if self.path==CHAT else "native"
            if self.path == CHAT:
                rec = {"mode":mode,"request_utf8":payload.decode(),"request_sha256":sha(payload)}
                calls.append(rec)
            if mode in ("pause","pause_fixture"):
                gate["entered"].set()
                assert gate["release"].wait(35)
            response_headers = {}
            try:
                if mode in ("fixture", "pause_fixture") and fixture_reply is not None:
                    result = fixture_reply(json.loads(payload))
                    if isinstance(result, tuple):
                        if len(result) != 3:
                            raise ValueError("typed fixture reply must be (status, body, headers)")
                        status, body, response_headers = result
                        if not isinstance(status, int) or not 100 <= status <= 599 or not isinstance(body, bytes) or not isinstance(response_headers, dict):
                            raise ValueError("invalid typed fixture reply")
                        outcome = next((v for k, v in response_headers.items() if k.lower() == "x-aegis-provider-outcome"), None)
                        valid_status={"transport_unknown":502,"input_rejected":400}
                        if outcome is not None and valid_status.get(outcome)!=status:
                            raise ValueError("typed provider outcome has an invalid HTTP status")
                    else:
                        body, status, response_headers = result, 200, {}
                elif mode in ("refusal","invalid"):
                    message = {"refusal":"Fixture refusal."} if mode=="refusal" else {"content":'{"summary":"wrong schema","citations":[99]}'}
                    body=json.dumps({"model":"aegis-synthetic","choices":[{"finish_reason":"stop","message":message}]}).encode()
                    status=200
                else:
                    request=urllib.request.Request(upstream+self.path,data=payload,headers={"Content-Type":"application/json"})
                    with opener.open(request,timeout=60) as reply:
                        status,body=reply.status,reply.read()
            except urllib.error.HTTPError as err:
                status,body=err.status,err.read()
            timings.append({"path":self.path,"elapsed_ms":(time.perf_counter()-started)*1000,"status":status})
            if self.path==CHAT:
                rec.update(status=status,response_utf8=body.decode())
            self.send_response(status)
            self.send_header("Content-Type","application/json")
            self.send_header("Content-Length",str(len(body)))
            for name, value in response_headers.items():
                if name.lower() == "x-aegis-provider-outcome" and value in ("transport_unknown","input_rejected"):
                    self.send_header(name, value)
            self.end_headers()
            try: self.wfile.write(body)
            except (BrokenPipeError,ConnectionResetError): pass

        def log_message(self, *_):
            pass

    with ThreadingHTTPServer(("127.0.0.1",0),Handler) as proxy:
        thread=threading.Thread(target=proxy.serve_forever,daemon=True)
        thread.start()
        try:
            yield f"http://127.0.0.1:{proxy.server_port}{CHAT}",calls,gate,timings
        finally:
            gate["release"].set()
            proxy.shutdown()
            thread.join()


def pin(kind, ident, role, data, rep="original_excerpt", version=1, span=None):
    first,last=span or (0,len(data))
    return {"kind":kind,"id":str(ident),"version":version,"role":role,"origin":"explicit","representation":rep,
            "original_sha256":sha(data),"range":{"start":first,"end":last},"excerpt_sha256":sha(data[first:last])}


def completion(api,p,turn,states):
    deadline=time.monotonic()+45
    while True:
        ledger=must(api,"editor","GET",p+"/invocations/"+str(turn["invocation_id"]))
        if ledger["state"] in states: return ledger
        if ledger["state"] not in ("accepted","running") or time.monotonic()>deadline:
            raise AssertionError(("unexpected model invocation",ledger))
        time.sleep(.035)


def models(new,env,tokens,data,sql,tmp,model,exe,out):
    with local_server(exe.resolve(),model.resolve()) as native, recording_relay(native) as (endpoint,calls,gate,timings):
        config=write_contract(tmp/"capacity.json",endpoint,exe,model,reserve=384,margin=64)
        env=dict(env,AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(config))
        app=Service(new,env)
        p=data["project"]
        url=app.start()
        try:
            api=Client(url,tokens)
            typed=Client(url.replace("/v1/projects","/v2/projects"),tokens)
            def freeze(sources,optional=()):
                return must(typed,"editor","POST",p+"/fixed-context-snapshots",
                            dict(contract_version=2,sources=sources,optional_source_roles=list(optional)),201)
            def send(man,snap,key,question):
                return must(api,"editor","POST",p+"/conversations",{"request_key":key,
                    "manifest":{"id":man["id"],"version":man["version"]},"message":question,"context_snapshot_id":snap["id"]},201)
            def publish(key,kind,ver=2):
                request=dict(request_key=key,profile="local-doc",version=1)
                if ver==2: request.update(contract_version=2,result_profile=kind)
                return must(api,"owner","POST",p+"/agent-manifests",request,201)
            base=must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
            cfg=dict(base,provider="local",model="aegis-synthetic",system="Answer the user's ordinary document question. Cite the supplied source numbers.",goal="Read the supplied local material.",budget=64000)
            must(api,"owner","POST",p+"/agent-configs",dict(profile="local-doc",config=cfg),201)
            oldman=publish("archive-legacy","",1)
            archive=publish("archive-native","archive-draft")
            experiment=publish("experiment-native","experiment-draft")
            assert len({m["id"] for m in (oldman,archive,experiment)})==3
            assert archive["contracts"]["policy_ref"]==experiment["contracts"]["policy_ref"]
            assert archive["contracts"]["result_schema_ref"]!=experiment["contracts"]["result_schema_ref"]
            outputs=data["receipt"]["output_members"]
            pins={}
            for role in ("stdout","parsed"):
                row=next(x for x in outputs if x["role"]==role)
                content=raw(api,"viewer","GET",f"{p}/artifacts/{row['artifact_id']}/versions/{row['artifact_version']}/content")
                pins[role]=pin("execution_output",row["artifact_id"],role,content,
                    "converted_text" if role=="parsed" else "original_excerpt",row["artifact_version"])
            observation=pin("observation",data["observation"],"observation",data["observation_text"].encode())
            doc=pin("material",data["material"],"manual",BODY,span=(BODY.index(b"Supported"),len(BODY)-1))
            ss=freeze([doc]); es=freeze([pins["stdout"],pins["parsed"],observation])
            assert es["fixed_sources"][1]["lineage"] and es["fixed_sources"][1]["output"]["role"]=="parsed"
            ledgers=[]
            def verified(man,snap,key,question,previous=None):
                before=len(calls)
                if previous is None:
                    turn=send(man,snap,key,question)
                else:
                    cid=previous["conversation_id"]
                    detail=must(api,"editor","GET",p+"/conversations/"+str(cid))
                    turn=must(api,"editor","POST",p+"/conversations/"+str(cid)+"/messages",
                              dict(request_key=key,revision=detail["revision"],content=question,context_snapshot_id=snap["id"]),202)
                    turn["id"]=cid
                led=completion(api,p,turn,{"succeeded"})
                assert len(calls)==before+1
                wire=calls[-1]
                payload=json.loads(wire["request_utf8"]); result=json.loads(wire["response_utf8"])
                assert led["effective_messages_utf8"] in wire["request_utf8"]
                assert json.loads(led["effective_messages_utf8"])==payload["messages"]
                chosen=[v for v in led["budget_plan"] if v.get("citation_index")]
                received=[json.loads(m["content"]) for m in payload["messages"][-len(chosen)-1:-1]]
                if previous is not None:
                    prior=previous["effective_messages"]
                    assert payload["messages"][:len(prior)]==prior
                    assert payload["messages"][len(prior)]["role"]=="assistant"
                    assert led["capacity"]["input_tokens"]>previous["capacity"]["input_tokens"]
                assert len(received)==len(chosen)
                for cited,choice in zip(received,chosen):
                    origin=snap["fixed_sources"][choice["snapshot_ordinal"]-1]
                    assert cited["citation_index"]==choice["citation_index"] and cited["snapshot_ordinal"]==choice["snapshot_ordinal"]
                    for field in ("kind","id","version","role","representation","original_sha256","output","lineage"):
                        assert cited.get(field)==origin.get(field),field
                    assert origin["range"]==choice["original_range"] and cited["range"]==choice["retained_range"]
                    a,b=cited["range"]["start"]-origin["range"]["start"],cited["range"]["end"]-origin["range"]["start"]
                    assert origin["content"].encode()[a:b]==cited["content"].encode()
                    assert choice["original_excerpt_sha256"]==origin["excerpt_sha256"]
                    assert sha(cited["content"].encode())==cited["excerpt_sha256"]==choice["retained_excerpt_sha256"]
                    if choice["required"]: assert origin["range"]==cited["range"]
                prompt,ids=tokenized(native,payload["messages"])
                cap=led["capacity"]
                assert led["input_sha256"]==sha(led["effective_messages_utf8"].encode())==cap["messages_sha256"]
                assert sha(prompt.encode())==cap["rendered_sha256"]
                assert cap["input_tokens"]==len(ids)==led["provider_prompt_tokens"]==result["usage"]["prompt_tokens"]
                assert led["context_snapshot_digest"]==snap["digest"] and led["wire_request_sha256"]==wire["request_sha256"]
                assert payload["max_tokens"]==cap["output_reserve"] and cap["remaining_tokens"]>=0
                detail=must(api,"editor","GET",p+"/conversations/"+str(turn["id"]))
                draft=json.loads(detail["messages"][-1]["content"])
                data["originals"][p+"/invocations/"+str(turn["invocation_id"])]=led
                data["originals"][p+"/conversations/"+str(turn["id"])]=detail
                ledgers.append({"fixture":key,"snapshot":snap,"manifest":man,"ledger":led,"wire":wire,
                                "draft":draft,"native_ids":ids,"rendered_prompt":prompt})
                return draft,led
            legacy_turn=must(api,"editor","POST",p+"/conversations",{"request_key":"legacy-ok","manifest":{"id":oldman["id"],"version":1},
                  "message":"Which file format does the Widget manual support? Cite source 1.",
                  "refs":[{"kind":"material","id":data["material"]}]},201)
            legacy=completion(api,p,legacy_turn,{"succeeded"})
            legacy_wire=calls[-1]
            assert legacy["contract_version"]==1 and legacy["wire_request_sha256"]==legacy_wire["request_sha256"]
            assert legacy["effective_messages_utf8"] in legacy_wire["request_utf8"]
            assert legacy["provider_prompt_tokens"]==legacy["capacity"]["input_tokens"]
            legacy_detail=must(api,"editor","GET",p+"/conversations/"+str(legacy_turn["id"]))
            legacy_draft=json.loads(legacy_detail["messages"][-1]["content"])
            assert legacy_draft["citations"]==[1] and "plain text" in legacy_draft["summary"].lower(),legacy_draft
            draft,manual_ledger=verified(archive,ss,"manual","Which file format does source 1 support? Cite source 1.")
            assert "plain text" in draft["summary"].lower() and draft["citations"]==[1],draft
            followup,_=verified(archive,ss,"second-turn","Read the fixed manual again. Quote the file format and cite source 1.",previous=manual_ledger)
            assert followup["citations"]==[1],followup
            question="Report the count for paper, as one observation using source 1. Mention the limits of this single export."
            draft,_=verified(experiment,es,"experiment",question)
            assert draft["observations"] and any(1 in o["source_indices"] for o in draft["observations"]),draft
            def gives_count(draft):
                return any("7" in o["text"] or "seven" in o["text"].lower() for o in draft["observations"])
            answer_checks={"multi_source_answer_includes_count_7":gives_count(draft)}
            direct=freeze([pins["stdout"]])
            one,_=verified(experiment,direct,"single-output",
                           "Read the JSON array in source 1's content field. What is the value of count for public_id paper? Cite source 1.")
            assert one["observations"] and all(o["source_indices"]==[1] for o in one["observations"]),one
            answer_checks["single_output_answer_includes_count_7"]=gives_count(one)
            assert must(api,"viewer","GET",data["finding_path"])==data["originals"][data["finding_path"]]
            # The same deployment has a native-enforced 4K window. Every ' x' is one native token here.
            big=(" x"*4500).encode()
            m=must(api,"editor","POST",p+"/materials",dict(name="Appendix",body=big.decode()),201)
            appendix=pin("material",m["id"],"appendix",big)
            before=len(calls)
            legacy_turn=must(api,"editor","POST",p+"/conversations",{"request_key":"legacy-oversize","manifest":{"id":oldman["id"],"version":1},
                "message":"Read the whole appendix.","refs":[{"kind":"material","id":m["id"]}]},201)
            legacy_rejected=completion(api,p,legacy_turn,{"input_rejected"})
            assert legacy_rejected["capacity_status"]=="budget_exceeded" and len(calls)==before
            oversized=completion(api,p,send(archive,freeze([doc,appendix]),"oversize","Read both sources."),{"input_rejected"})
            assert len(calls)==before and oversized["capacity_status"]=="budget_exceeded" and not oversized.get("wire_request_sha256")
            optional=freeze([doc,appendix],["appendix"])
            _,selected=verified(archive,optional,"optional","Which file format does source 1 support? Cite source 1.")
            assert big.decode() not in selected["effective_messages_utf8"]
            appendix_plan=next(x for x in selected["budget_plan"] if x["role"]=="appendix")
            assert appendix_plan["status"]=="shortened_optional_budget" and 0<appendix_plan["retained_excerpt_bytes"]<len(big)
            checks={}
            # Claim lock delays the real dispatcher, preserving an accepted, cancellable turn.
            next_id=int(sql("SELECT last_value+1 FROM coreb_invocations_id_seq"))
            before=len(calls)
            with subprocess.Popen(["psql","-XAtq","-v","ON_ERROR_STOP=1",env["AEGIS_DSN"]],stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True) as locker:
                locker.stdin.write(f"SELECT pg_advisory_lock(hashtextextended('coreb:invocation:{next_id}',0)); SELECT 'parked';\n")
                locker.stdin.flush()
                while locker.stdout.readline().strip()!="parked":
                    assert locker.poll() is None
                try:
                    pending=send(experiment,es,"stop-pending",question)
                    assert pending["invocation_id"]==next_id
                    state=must(api,"editor","GET",p+"/conversations/"+str(pending["id"]))
                    must(api,"editor","POST",p+"/conversations/"+str(pending["id"])+"/actions",
                         dict(request_key="stop",action="stop",expected_revision=state["revision"]))
                    checked=completion(api,p,pending,{"cancelled"})
                    assert not checked.get("wire_request_sha256") and len(calls)==before
                    checks["stopped_before_dispatch"]=checked["state"]
                finally:
                    locker.stdin.close()
            for mode,state in (("refusal","refused"),("invalid","invalid_output")):
                gate["mode"]=mode
                before=len(calls)
                led=completion(api,p,send(experiment,es,mode,question),{state})
                assert len(calls)==before+1 and "raw_result" in led
                checks[mode]=led["state"]
            def pause():
                gate["entered"].clear();gate["release"].clear();gate["mode"]="pause"
            def resume():
                gate["release"].set();gate["mode"]="native"
            pause()
            cancelled=send(experiment,es,"cancel","Report the count.")
            assert gate["entered"].wait(12)
            detail=must(api,"editor","GET",p+"/conversations/"+str(cancelled["id"]))
            must(api,"editor","POST",p+"/conversations/"+str(cancelled["id"])+"/actions",
                 dict(request_key="stop",action="stop",expected_revision=detail["revision"]),200)
            resume()
            checks["stopped_after_dispatch"]=completion(api,p,cancelled,{"unknown"})["state"]
            assert must(api,"editor","GET",p+"/conversations/"+str(cancelled["id"]))["state"]=="closed"
            pause()
            unknown=send(experiment,es,"unknown","Report the count.")
            assert gate["entered"].wait(12)
            app.kill()
            before=len(calls)
            resume()
            api=Client(app.start(),tokens)
            checks["restart"]=completion(api,p,unknown,{"unknown"})["state"]
            assert len(calls)==before
            # Restore while the original member generation is still authorized to read.
            bundle=tmp/"active-ledger-pair"
            manifest=blob_backup.backup(env["AEGIS_DSN"],Path(env["AEGIS_BLOB_DIR"]),bundle)
            restored=restored_env(tmp,"c1_authorized_ledger",env,bundle,sql)
            before=len(calls)
            readback(new,restored,tokens,data)
            with service(new,restored) as address:
                restored_api=Client(address.replace("/v1/projects","/v2/projects"),tokens)
                for fixed in (ss,es,optional,direct):
                    assert must(restored_api,"editor","GET",p+"/fixed-context-snapshots/"+str(fixed["id"]))==fixed
            assert len(calls)==before
            checks["authorized_paired_restore"]={"snapshots":4,"compared_http_records":len(data["originals"]),
                    "verified_blob_objects":len(manifest["objects"]),"extra_chat_requests":len(calls)-before}
            pause()
            revoked=send(experiment,es,"revoke",question)
            assert gate["entered"].wait(12)
            for role in ("viewer","editor"):
                must(api,"owner","PUT",p+"/members",{"member":"editor","role":role},204)
            resume()
            deadline=time.monotonic()+20
            while sql(f"SELECT state FROM coreb_invocations WHERE id={int(revoked['invocation_id'])}")!="revoked":
                assert time.monotonic()<deadline
                time.sleep(.04)
            checks["revocation"]="revoked"
            assert sql("SELECT count(*) FROM finding_reviews")=="0" and sql("SELECT count(*) FROM goal_acceptances")=="0"
            # Readbacks of prior-generation conversations are correctly forbidden after regrant.
            for path in list(data["originals"]):
                if "/conversations/" in path or "/invocations/" in path:
                    status,_=api.request("editor","GET",path)
                    assert status in (403,404), (path,status)
                    data.setdefault("denied_paths",{})[path]=status
            save(out/"joint-model.json",{"model":"Qwen2.5-0.5B-Instruct Q4_K_M","ledgers":ledgers,
                "legacy_success":{"ledger":legacy,"wire":legacy_wire,"draft":legacy_draft},"oversized":oversized,"legacy_oversized":legacy_rejected,"fault_states":checks,"unknown_replays":len([c for c in calls if c["mode"]=="pause"])-3,
                "answer_checks":answer_checks,"native_route_timings":timings,"human_signoffs":0})
            print("PASS real archive and experiment drafts, wire/input/native counts, required/optional budget, cancellation, restart, revocation")
        finally:
            gate["release"].set()
            app.kill()


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    for key in ("server","model","out"):parser.add_argument("--"+key,type=Path,required=True)
    args=parser.parse_args()
    args.out.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, database(Path(folder)) as (dsn,sql,_):
        tmp=Path(folder)
        exercise(tmp,dsn,sql,args.out,lambda *base:models(*base,tmp,args.model,args.server,args.out))
