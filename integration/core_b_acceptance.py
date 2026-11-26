"""Exercise fixed-source manifests/conversations without automatic retrieval."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import math
from pathlib import Path
import platform
import subprocess
import tempfile
import time

from acceptance import ROOT,database
from agent_v040 import configuration,permission
from http_fixture import Client,must
from research_acceptance import prepare
from migration_v4 import blob_backup
import runtime_v030 as local

def wait(api,p,conv,count,states,actor="editor"):
    deadline=time.monotonic()+18
    while True:
        detail=must(api,actor,"GET",p+"/conversations/"+str(conv))
        calls=detail.get("invocations") or []
        if len(calls)==count and calls[-1]["state"] in states:
            return detail
        if time.monotonic()>deadline:raise RuntimeError(("timed out",count,states,detail))
        time.sleep(.035)

def concurrent_read_at_stop(dsn,sql,api,actor,path,rev):
    # Park the reader after its conversation header and before its messages.
    with subprocess.Popen(["psql","-XAt","-v","ON_ERROR_STOP=1",dsn],stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE,text=True) as locker, ThreadPoolExecutor(1) as pool:
        locker.stdin.write("BEGIN; LOCK TABLE coreb_messages IN ACCESS EXCLUSIVE MODE; SELECT 'parked';\n")
        locker.stdin.flush()
        while locker.stdout.readline().strip()!="parked":
            if locker.poll() is not None:raise RuntimeError("fixture lock failed")
        read=pool.submit(must,api,actor,"GET",path)
        try:
            deadline=time.monotonic()+6
            while sql("SELECT count(*) FROM pg_stat_activity WHERE wait_event_type='Lock' AND query LIKE 'SELECT seq,role,content,created_at FROM coreb_messages%'")=="0":
                if time.monotonic()>deadline:raise RuntimeError("reader never reached the checkpoint")
                time.sleep(.02)
            must(api,actor,"POST",path+"/actions",dict(action="stop",request_key="snapshot-stop",expected_revision=rev))
        finally:
            locker.stdin.write("COMMIT;\n");locker.stdin.close();locker.wait(timeout=4)
        checkpoint=read.result()
        assert (checkpoint["state"],checkpoint["invocations"][0]["state"])==("open","running"), "mixed read: "+repr(checkpoint)
        assert must(api,actor,"GET",path)["state"]=="closed"


def exercise(tmp,dsn,sql,out):
    exe,env,tokens=local.setup(tmp,dsn)
    env["AEGIS_AGENT_FIXTURES"]="1"
    measurements=[]
    def measured(op,fn):
        t=time.perf_counter()
        val=fn()
        measurements.append(dict(operation=op,ms=(time.perf_counter()-t)*1000))
        return val
    with local.running_service(exe,env) as (base,proc):
        api=Client(base,tokens)
        p,mat,_=prepare(api)
        q,foreign,_=prepare(api)
        def publish(name,key):
            return measured("publish",lambda:must(api,"owner","POST",p+"/agent-manifests",dict(profile=name,version=1,request_key=key),201))
        configs=[publish(x,"publish-"+x) for x in ("material-analysis","document-review","report")]
        assert len(set(m["digest"] for m in configs))==3
        assert must(api,"editor","GET",p+"/agent-manifests?limit=2")["next_after"]
        assert must(api,"editor","POST",p+"/agent-manifests/preview",{"profile":"report","version":1})["grants_issued"]==0
        first=configs[0];ref={"kind":"material","id":mat}
        def opening(m,key):
            return {"request_key":key,"manifest":{"id":m["id"],"version":m["version"]},"message":"What format does the fixed document describe?","refs":[ref]}
        rq=opening(first,"start")
        must(api,"editor","POST",p+"/conversations",rq,403)
        for cap in ("model.invoke@1","words@1"):
            permission(api,p,cap,True)
        # Publishing a new profile revision preserves the old model and its prompt.
        cfg=configuration(api,p,"revisions",provider="mock-v1")
        v1=publish("revisions","v1")
        cfg2=dict(cfg,provider="mock-v2",model="mock-v2",system="Summarize each cited document in a sentence.")
        must(api,"owner","PUT",p+"/agent-configs/revisions",dict(revision=1,config=cfg2))
        v2=must(api,"owner","POST",p+"/agent-manifests",dict(profile="revisions",version=2,request_key="v2"),201)
        assert v1["digest"]!=v2["digest"] and publish("revisions","rebuild-v1")==v1
        history=must(api,"editor","GET",p+f"/agent-manifests/{v1['id']}/versions")["items"]
        assert [r["version"] for r in history]==[1,2]
        for m in [v1,v2]:
            made=must(api,"editor","POST",p+"/conversations",opening(m,"switch-"+str(m["version"])),201)
            actual=wait(api,p,made["id"],1,{"succeeded"})["invocations"][0]
            assert actual["model"]==m["effective"]["model"]
            recorded=must(api,"editor","GET",p+f"/invocations/{actual['id']}")
            assert recorded["effective_messages"][0]["content"]==m["effective"]["system"]
        # Simultaneous duplicate admissions produce one conversation, first turn and invoice.
        with ThreadPoolExecutor(3) as pool:
            created=list(pool.map(lambda _:must(api,"editor","POST",p+"/conversations",rq,201),range(3)))
        cid=created[0]["id"]
        assert len({c["id"] for c in created})==1 and len({c["invocation_id"] for c in created})==1
        path=p+"/conversations/"+str(cid)
        detail=wait(api,p,cid,1,{"succeeded"})
        for turn in (2,3):
            query=dict(content=f"Explain the same document, turn {turn}.",revision=detail["revision"],request_key="turn-"+str(turn),refs=[ref])
            measured("append",lambda:must(api,"editor","POST",path+"/messages",query,202))
            replay=must(api,"editor","POST",path+"/messages",query,202)
            assert replay["invocation_id"]
            detail=wait(api,p,cid,turn,{"succeeded"})
            assert api.request("editor","POST",path+"/messages",dict(query,request_key="stale"+str(turn)))[0]==409
        assert [x["role"] for x in detail["messages"]]==["user","assistant"]*3
        assert all(json.loads(m["content"])["citations"]==[1] for m in detail["messages"] if m["role"]=="assistant")
        assert [x["seq"] for x in detail["messages"]]==list(range(1,7))
        for suffix,field,expected in (("messages","seq",list(range(1,7))),("invocations","id",[i["id"] for i in detail["invocations"]])):
            values=[]
            cursor=0
            while True:
                page=must(api,"editor","GET",path+f"/{suffix}?limit=2&after={cursor}")
                values.extend(item[field] for item in page["items"])
                if page["next_after"] is None:break
                assert page["next_after"]>cursor
                cursor=page["next_after"]
            assert values==expected
        ledgers=[]
        previous_messages=[]
        for turn,inv in enumerate(detail["invocations"],1):
            ledger=must(api,"editor","GET",p+f"/invocations/{inv['id']}")
            wire=ledger["effective_messages_utf8"]
            assert hashlib.sha256(wire.encode("utf-8")).hexdigest()==ledger["input_sha256"]
            assert json.loads(wire)==ledger["effective_messages"]
            assert ledger["effective_messages"][:len(previous_messages)]==previous_messages
            previous_messages=ledger["effective_messages"]
            assert ledger["source_refs"] and ledger["model"]==inv["model"]
            assert any(m["role"]=="user" and rq["message"] in m["content"] for m in ledger["effective_messages"])
            if turn>1: assert any(m["role"]=="assistant" for m in ledger["effective_messages"])
            assert api.request("owner","GET",p+f"/invocations/{inv['id']}")[0] in (403,404)
            assert api.request("editor","GET",q+f"/invocations/{inv['id']}")[0] in (403,404)
            ledgers.append(ledger["input_sha256"])
        assert len(set(ledgers))==3
        assert cid in [c["id"] for c in must(api,"editor","GET",p+"/conversations")["items"]]
        # Other members cannot replay a private turn, or read by knowing its ID.
        assert api.request("owner","GET",path)[0] in (403,404)
        assert api.request("owner","POST",path+"/messages",query)[0] in (403,404)
        assert api.request("editor","POST",p+"/conversations",dict(rq,request_key="foreign",refs=[dict(kind="material",id=foreign)]))[0] in (400,403,404)
        assert api.request("editor","POST",q+"/conversations",dict(rq,request_key="foreign-manifest"))[0] in (400,403,404)
        sql("ALTER TABLE audit_events ADD CONSTRAINT deny_coreb CHECK(action<>'coreb.conversation.append') NOT VALID")
        assert api.request("editor","POST",path+"/messages",dict(query,revision=detail["revision"],request_key="audit-fail"))[0]>=400
        sql("ALTER TABLE audit_events DROP CONSTRAINT deny_coreb")
        assert must(api,"editor","GET",path)==detail
        permission(api,p,"model.invoke@1",False)
        assert api.request("editor","POST",path+"/messages",dict(query,revision=detail["revision"],request_key="denied"))[0]==403
        permission(api,p,"model.invoke@1",True)
        for name,expected in (("mock-refuse","refused"),("mock-invalid","invalid_output"),("mock-error","provider_error")):
            configuration(api,p,name,provider=name)
            m=publish(name,"manifest-"+name)
            v=must(api,"editor","POST",p+"/conversations",opening(m,name),201)
            stopped=wait(api,p,v["id"],1,{expected})
            assert len(stopped["messages"])==1
        # Local mock blocked in Invoke allows inspection of the post-dispatch failure window.
        configuration(api,p,"waiting",provider="mock-wait")
        waiting=publish("waiting","manifest-waiting")
        w=must(api,"editor","POST",p+"/conversations",opening(waiting,"stop-running"),201)
        active=wait(api,p,w["id"],1,{"running"})
        second=must(api,"editor","POST",p+"/conversations",opening(waiting,"capacity-two"),201)
        otherActive=wait(api,p,second["id"],1,{"running"})
        assert api.request("editor","POST",p+"/conversations",opening(waiting,"capacity-three"))[0]==429
        must(api,"editor","POST",p+"/conversations/"+str(second["id"])+"/actions",
             dict(action="stop",request_key="free-capacity",expected_revision=otherActive["revision"]))
        stop=dict(action="stop",request_key="explicit-stop",expected_revision=active["revision"])
        for _ in range(2): must(api,"editor","POST",p+"/conversations/"+str(w["id"])+"/actions",stop)
        closed=wait(api,p,w["id"],1,{"unknown","cancelled"})
        assert closed["state"]=="closed" and len(closed["messages"])==1
        sample=must(api,"editor","POST",p+"/conversations",opening(waiting,"reader-at-stop"),201)
        old=wait(api,p,sample["id"],1,{"running"})
        concurrent_read_at_stop(dsn,sql,api,"editor",p+"/conversations/"+str(sample["id"]),old["revision"])
        pending=must(api,"editor","POST",p+"/conversations",opening(waiting,"crash"),201)
        wait(api,p,pending["id"],1,{"running"})
        # Park a second turn before dispatch by holding its normal claim lock.
        next_id=int(sql("SELECT last_value+1 FROM pg_sequences WHERE schemaname=current_schema() AND sequencename='coreb_invocations_id_seq'"))
        with subprocess.Popen(["psql","-XAt","-v","ON_ERROR_STOP=1",dsn],stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True) as locker:
            locker.stdin.write(f"SELECT pg_advisory_lock(hashtextextended('coreb:invocation:{next_id}',0)); SELECT 'parked';\n")
            locker.stdin.flush()
            while locker.stdout.readline().strip()!="parked":
                if locker.poll() is not None:raise RuntimeError("invocation lock failed")
            try:
                unsent=must(api,"editor","POST",p+"/conversations",opening(first,"accepted-before-crash"),201)
                assert unsent["invocation_id"]==next_id
                wait(api,p,unsent["id"],1,{"accepted"})
                proc.kill();proc.wait(timeout=10)
            finally:
                locker.stdin.close();locker.wait(timeout=5)
    with local.running_service(exe,env) as (base,_):
        api=Client(base,tokens)
        reconciled=wait(api,p,pending["id"],1,{"unknown"})
        assert len(reconciled["messages"])==1
        resumed=wait(api,p,unsent["id"],1,{"succeeded"})
        assert len(resumed["messages"])==2 and resumed["invocations"][0]["id"]==next_id
        assert must(api,"editor","GET",path)==detail
        for trial in range(3):
            for seq in range(8):
                key=f"bench-{trial}-{seq}"
                m=measured("assemble-preview",lambda:must(api,"editor","POST",p+"/agent-manifests/preview",{"profile":"document-review","version":1}))
                assert m["effective"]["role"]
                v=measured("create",lambda:must(api,"editor","POST",p+"/conversations",opening(first,key),201))
                d=wait(api,p,v["id"],1,{"succeeded"})
                uri=p+"/conversations/"+str(v["id"])+"/messages"
                measured("append-bench",lambda:must(api,"editor","POST",uri,dict(request_key=key+"-next",revision=d["revision"],content="Summarize the fixed text.",refs=[ref]),202))
                d=measured("observe-completion",lambda:wait(api,p,v["id"],2,{"succeeded"}))
                assert len(d["messages"])==4
    bundle=tmp/"bundle"
    blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)
    sql("CREATE DATABASE conversation_copy")
    other=dsn.replace("dbname=postgres","dbname=conversation_copy")
    blob_backup.restore(other,bundle,tmp/"restored")
    with local.running_service(exe,dict(env,AEGIS_DSN=other,AEGIS_BLOB_DIR=str(tmp/"restored"))) as (base,_):
        api=Client(base,tokens)
        assert must(api,"editor","GET",path)==detail
        assert must(api,"viewer","GET",p+"/agent-manifests/"+str(first["id"]))==first
    with local.running_service(exe,env) as (base,_):
        api=Client(base,tokens)
        sql("DELETE FROM members WHERE project_id="+p[1:]+" AND actor='editor'")
        assert api.request("editor","GET",path)[0] in (403,404)
        must(api,"owner","PUT",p+"/members",dict(member="editor",role="editor"),204)
        assert api.request("editor","GET",path)[0] in (403,404)
        assert api.request("editor","GET",p+f"/invocations/{inv['id']}")[0] in (403,404)
        assert not must(api,"editor","GET",p+"/conversations")["items"]
    summary={}
    for op in sorted(set(x["operation"] for x in measurements)):
        vals=sorted(x["ms"] for x in measurements if x["operation"]==op)
        summary[op]={"n":len(vals),**{f"p{k}_ms":vals[math.ceil(len(vals)*k/100)-1] for k in (50,95,99)}}
    result={"postgres":sql("SHOW server_version"),"platform":platform.platform(),"provider":"deterministic mock",
            "verified_input_sha256":ledgers,"observations":measurements,"summary":summary,"three_turns":detail,"recovered_unknown":reconciled,"resumed_before_dispatch":resumed}
    out.write_text(json.dumps(result,indent=2)+"\n")
    print(json.dumps(summary))

if __name__=="__main__":
    import argparse
    ap=argparse.ArgumentParser()
    ap.add_argument("--out",type=Path,default=ROOT/"docs/verification/core-b/runtime.json")
    args=ap.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,sql,_):
        exercise(Path(folder),dsn,sql,args.out)
