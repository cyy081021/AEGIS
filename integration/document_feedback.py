"""Verify bounded document feedback over the production HTTP, PostgreSQL and native model interface."""
import argparse
import json
from pathlib import Path
import tempfile
import time

from acceptance import database
from agent_local_model import local_server
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import freeze, manifest, project
from core_c3_run import save, sha, wait
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment

NO_ANSWER = {"status":"insufficient_sources","summary":"The supplied sources do not establish an answer.","citations":[]}
GOAL = "Which instruction and color apply to the current packing sample? Verify the release note if a required fact is missing."


def envelope(d):
    return json.dumps({"model":"aegis-synthetic","choices":[{"finish_reason":"stop","message":{"content":json.dumps(d)}}]}).encode()


def fixture(payload):
    messages=payload["messages"]
    v=json.loads(messages[-1]["content"])
    now={}
    i=len(messages)-2
    while i>0:
        try: src=json.loads(messages[i]["content"])
        except ValueError: break
        if not isinstance(src,dict) or src.get("source_scope")!="current": break
        now[src["citation_index"]]=src["content"]
        i-=1
    task=v["goal"]
    if task=="Search the approved titles before answering." and not v.get("tool_result"):
        return envelope({"action":"search","query":"release note"})
    if task=="Read an unavailable handle.":
        return envelope({"action":"read","handles":["h16"]}) if "read" in v["available_actions"] else envelope({"action":"finish","result":NO_ANSWER})
    if task=="Repeat the first handle.":
        return envelope({"action":"read","handles":["h1"]}) if "read" in v["available_actions"] else envelope({"action":"finish","result":NO_ANSWER})
    if task=="Invalid action shape.":
        return envelope({"action":"read","handles":["h2"],"query":"extra"})
    if "read" not in v["available_actions"]:
        receipt=v.get("tool_result")
        if receipt and receipt["status"]!="ok":
            return envelope({"action":"finish","result":NO_ANSWER})
    for idx,content in sorted(now.items()):
        if "Final packing instruction" in content:
            result={"status":"complete","summary":content,"citations":[idx]}
            return envelope({"action":"finish","result":result})
        for variant,handle in (("amber","h3"),("jade","h4")):
            if f"Active marker is {variant}" in content and "read" in v["available_actions"]:
                return envelope({"action":"read","handles":[handle]})
    if "read" in v["available_actions"]:
        return envelope({"action":"read","handles":["h2"]})
    return envelope({"action":"finish","result":NO_ANSWER})


def seed(api,typed,p,marker):
    docs=[
        ("Packing guide", "The initial note requires a wrapper. Its final color is in the release note."),
        ("Release note",f"Active marker is {marker}. Use the matching packing insert."),
        ("Amber packing insert","Final packing instruction: use a red wrapper for amber."),
        ("Jade packing insert","Final packing instruction: use a blue wrapper for jade."),
    ]
    pins=[]
    for i,(title,body) in enumerate(docs):
        mid=must(api,"editor","POST",p+"/materials",dict(name=title,body=body),201)["id"]
        pins.append(pin("material",mid,f"entry-{i+1}",body.encode()))
    return freeze(typed,p,pins),freeze(typed,p,pins[:1])


def begin(api,p,m,initial,catalog,key,mode,task=GOAL):
    return must(api,"editor","POST",p+"/conversations",{
        "request_key":key,"manifest":{"id":m["id"],"version":m["version"]},"message":task,
        "context_snapshot_id":initial["id"],
        "document_feedback":{"catalog_snapshot_id":catalog["id"],"mode":mode}},201)


def advance(api,p,c,key,version=None,wanted=202):
    path=f"{p}/conversations/{c}"
    detail=must(api,"editor","GET",path)
    data=dict(request_key=key,revision=detail["revision"])
    if version is not None:data["history_summary_version"]=version
    return must(api,"editor","POST",path+"/document-feedback/advance",data,wanted)


def record(api,p,turn,calls,offset):
    led=wait(api,p,turn)
    wire=calls[offset:]
    if led["state"] in ("input_rejected","cancelled","revoked") and not wire:
        return dict(ledger=led,wire=None)
    assert len(wire)==1
    req=json.loads(wire[0]["request_utf8"])
    assert req["messages"]==led["effective_messages"]
    assert led["wire_request_sha256"]==sha(wire[0]["request_utf8"].encode())
    cap=led["capacity"]
    assert cap["input_tokens"]<=cap["available_input_tokens"]
    return dict(ledger=led,wire=wire[0])


def result(row):
    return row["ledger"].get("provider_outcome",{}).get("draft") or {}


def stepdata(row):
    return json.loads(row["ledger"]["effective_messages"][-1]["content"])


def scenario(api,p,m,initial,catalog,key,mode,calls,app=None,packed=False,task=GOAL):
    records=[]
    offset=len(calls)
    turn=begin(api,p,m,initial,catalog,key,mode,task)
    cid=turn["id"]
    records.append(record(api,p,turn,calls,offset))
    path=f"{p}/conversations/{cid}"
    first=status(api,"editor","POST",path+"/messages",dict(request_key="direct-"+key,revision=must(api,"editor","GET",path)["revision"],content="Not a feedback receipt",context_snapshot_id=initial["id"]))
    assert first in (400,409)
    for i in (1,2):
        if records[-1]["ledger"]["state"]!="succeeded" or result(records[-1]).get("action") not in ("read","search") or mode=="single":
            break
        version=None
        if packed:
            count=len(must(api,"editor","GET",path)["messages"])
            summary=must(api,"editor","POST",path+"/history-summaries",dict(request_key=f"{key}-summary-{i}",through_seq=count),201)
            assert len(summary["parents"])==i
            version=summary["version"]
        if app is not None and i==2:
            app.kill()
            api.base=app.start()
        offset=len(calls)
        turn=advance(api,p,cid,f"{key}-advance-{i}",version)
        records.append(record(api,p,turn,calls,offset))
        data=stepdata(records[-1])
        assert data["tool_result"]["call_id"]==f"t{i}"
        assert data["tool_result"]["request"]["action"]==result(records[-2])["action"]
    detail=must(api,"editor","GET",path)
    return dict(records=records,conversation=detail,request=task,mode=mode,packed=packed)


def status(api,actor,method,path,data=None):
    return api.request(actor,method,path,data)[0]


def faults(api,typed,p,m,initial,catalog,app,sql,calls,gate):
    psql=int(p[1:])
    failures={}
    start=begin(api,p,m,initial,catalog,"eng-audit","feedback")
    wait(api,p,start)
    cid=start["id"]
    route=f"{p}/conversations/{cid}"
    before=must(api,"editor","GET",route)
    q=dict(request_key="advance-with-audit",revision=before["revision"])
    sql("""CREATE FUNCTION deny_feedback_audit() RETURNS trigger LANGUAGE plpgsql AS $$
      BEGIN IF NEW.action LIKE 'coreb.feedback.%' THEN RAISE EXCEPTION 'fixture audit refusal'; END IF;
      RETURN NEW; END $$;
      CREATE TRIGGER deny_feedback_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION deny_feedback_audit()""")
    assert status(api,"editor","POST",route+"/document-feedback/advance",q)==500
    assert must(api,"editor","GET",route)==before
    sql("DROP TRIGGER deny_feedback_audit ON audit_events; DROP FUNCTION deny_feedback_audit()")
    one=must(api,"editor","POST",route+"/document-feedback/advance",q,202)
    wait(api,p,one)
    replay=must(api,"editor","POST",route+"/document-feedback/advance",q,202)
    assert replay["invocation_id"]==one["invocation_id"]
    failures["audit_rollback_and_idempotence"]=True
    gate["mode"]="pause_fixture"
    start=begin(api,p,m,initial,catalog,"eng-unknown","feedback")
    assert gate["entered"].wait(15)
    cid=start["id"]
    old=len(calls)
    app.kill()
    gate["release"].set()
    api.base=app.start()
    unknown=wait(api,p,start)
    assert unknown["state"]=="unknown" and len(calls)==old
    route=f"{p}/conversations/{cid}"
    rev=must(api,"editor","GET",route)["revision"]
    assert status(api,"editor","POST",route+"/document-feedback/advance",dict(request_key="unknown",revision=rev))==409
    failures["unknown"]=unknown
    gate["entered"].clear()
    gate["release"].clear()
    start=begin(api,p,m,initial,catalog,"eng-cancel","feedback")
    assert gate["entered"].wait(15)
    route=f"{p}/conversations/{start['id']}"
    rev=must(api,"editor","GET",route)["revision"]
    must(api,"editor","POST",route+"/actions",dict(action="stop",expected_revision=rev,request_key="stop"),200)
    gate["release"].set()
    stop=wait(api,p,start)
    assert stop["state"] in ("unknown","cancelled")
    assert not result(dict(ledger=stop))
    failures["cancel"]=stop
    gate["mode"]="fixture"
    start=begin(api,p,m,initial,catalog,"eng-revoke","feedback")
    wait(api,p,start)
    route=f"{p}/conversations/{start['id']}"
    rev=must(api,"editor","GET",route)["revision"]
    sql(f"DELETE FROM members WHERE project_id={psql} AND actor='editor'")
    request=dict(request_key="revoked",revision=rev)
    a=status(api,"editor","POST",route+"/document-feedback/advance",request)
    assert a in (403,404)
    must(api,"owner","PUT",p+"/members",dict(member="editor",role="editor"),204)
    b=status(api,"editor","POST",route+"/document-feedback/advance",request)
    assert b in (403,404)
    failures["permission"]=[a,b]
    return failures


def main(args):
    if args.out.exists():raise SystemExit("Use a new output directory.")
    args.out.mkdir(parents=True)
    with tempfile.TemporaryDirectory(prefix="document-feedback-",dir="/tmp") as folder:
        tmp=Path(folder)
        with database(tmp) as (dsn,sql,_),local_server(args.server.resolve(),args.model.resolve()) as native,recording_relay(native,fixture) as relay:
            binary,env,tokens=environment(tmp,dsn)
            config=write_contract(tmp/"capacity.json",relay[0],args.server,args.model,reserve=384,margin=64)
            env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(config))
            app=Service(binary,env)
            calls,gate=relay[1:3]
            try:
                api=Client(app.start(),tokens)
                typed=Client(api.base.replace("/v1/projects","/v2/projects"),tokens)
                p=project(api,"Synthesized packing manuals")
                m=manifest(api,p,"feedback-testing","document-feedback")
                markers={x:seed(api,typed,p,x) for x in ("amber","jade")}
                gate["mode"]="fixture"
                for marker in markers:
                    catalog,initial=markers[marker]
                    for mode in ("single","feedback","feedback-hints"):
                        row=scenario(api,p,m,initial,catalog,f"{marker}-{mode}",mode,calls)
                        save(args.out/f"fixture-{marker}-{mode}.json.gz",row)
                        if mode!="single":
                            assert len(row["records"])==3
                            assert result(row["records"][0])["handles"]==["h2"]
                            assert result(row["records"][1])["handles"]==(["h3"] if marker=="amber" else ["h4"])
                            assert ("red" if marker=="amber" else "blue") in result(row["records"][2])["result"]["summary"]
                catalog,initial=markers["jade"]
                for key,task in [
                    ("search","Search the approved titles before answering."),
                    ("unavailable","Read an unavailable handle."),
                    ("duplicate","Repeat the first handle."),
                    ("bad-output","Invalid action shape."),
                ]:
                    row=scenario(api,p,m,initial,catalog,"eng-"+key,"feedback",calls,task=task)
                    save(args.out/f"fixture-{key}.json.gz",row)
                    if key=="bad-output":
                        assert row["records"][-1]["ledger"]["state"]=="invalid_output"
                    else:
                        expected={"search":"ok","unavailable":"source_unavailable","duplicate":"no_new_information"}[key]
                        assert stepdata(row["records"][1])["tool_result"]["status"]==expected
                gate["mode"]="native"
                for marker,(cat,ini) in markers.items():
                    for mode in ("single","feedback","feedback-hints"):
                        t=time.monotonic()
                        row=scenario(api,p,m,ini,cat,f"native-{marker}-{mode}",mode,calls)
                        save(args.out/f"native-{marker}-{mode}.json.gz",dict(row,seconds=time.monotonic()-t))
                        print("native",marker,mode,[result(r).get("action",r["ledger"]["state"]) for r in row["records"]],flush=True)
                gate["mode"]="fixture"
                packed=scenario(api,p,m,initial,catalog,"eng-compacted","feedback",calls,app=app,packed=True)
                typed.base=api.base.replace("/v1/projects","/v2/projects")
                assert result(packed["records"][1])["handles"]==["h4"]
                assert "blue" in result(packed["records"][2])["result"]["summary"]
                assert packed["records"][2]["ledger"]["history_compression"]
                save(args.out/"compression-restart.json.gz",packed)
                save(args.out/"faults.json.gz",faults(api,typed,p,m,initial,catalog,app,sql,calls,gate))
                print("PASS production feedback, packed restart, tool bounds, audit, cancellation, epochs and unknown")
            except Exception:
                if app.proc and app.proc.poll() is not None:print(app.proc.stderr.read(),flush=True)
                raise
            finally:
                app.kill()


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    for name in ("server","model","out"):
        p.add_argument("--"+name,type=Path,required=True)
    main(p.parse_args())
