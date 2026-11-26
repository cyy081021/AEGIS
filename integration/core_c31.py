"""Exercise C.3.1 through PostgreSQL, the real encoder, and local llama.cpp."""
import argparse
import json
from pathlib import Path
import tempfile
import time

from acceptance import ROOT, database
from agent_local_model import local_server
from agent_v040 import permission
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c2_quality import create, append
from core_c3_retrieval import seed_index
from core_c3_run import save, sealed_inputs, sha, wait
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment

POLICIES = ("g8", "g8-no-query-gate", "evidence-v1")
NO_SOURCES = {"status": "insufficient_sources", "summary": "The supplied sources do not establish an answer.", "citations": []}


def manifest(api, project, key, result_profile):
    cfg = must(api, "owner", "GET", project+"/agent-configs/document-review")["config"]
    cfg.update(provider="local", model="aegis-synthetic", budget=64000,
               goal="Read the supplied ordinary manuals.", system="Answer the requested document question.")
    must(api, "owner", "POST", project+"/agent-configs", dict(profile=key,config=cfg),201)
    return must(api,"owner","POST",project+"/agent-manifests",dict(profile=key,version=1,
                request_key=key,contract_version=2,result_profile=result_profile),201)


def project(api, name):
    p="/"+str(must(api,"owner","POST","",{"name":name},201)["id"])
    must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
    for cap in ("model.invoke@1","words@1"):
        permission(api,p,cap,True)
    return p


def freeze(api, p, pins, search=None):
    req=dict(contract_version=2,sources=pins)
    if not pins: req["no_sources"]=True
    if search: req["search_id"]=int(search)
    return must(api,"editor","POST",p+"/fixed-context-snapshots",req,201)


def from_hits(items):
    return [dict(kind="material",id=str(h["material_id"]),version=1,origin="selected",role=f"source-{i}",
                 representation="original_excerpt",original_sha256=h["sha256"],
                 range=dict(start=h["range_start"],end=h["range_end"]),
                 excerpt_sha256=sha(h["content"].encode()))
            for i,h in enumerate((h for h in items if h["selected"]),1)]


def request(typed,p,q,policy):
    body=dict(query=q["query"],scope=q["scope"],strategy=policy,budget=2048)
    if policy=="evidence-v1":body["support_facets"]=q["support_facets"]
    t=time.perf_counter()
    receipt=must(typed,"editor","POST",p+"/semantic-searches",body,201)
    out={"request":body,"response":receipt,"elapsed_ms":(time.perf_counter()-t)*1000}
    assert receipt["scope"]==body["scope"] and receipt["query"]==body["query"]
    assert receipt["used"]<=body["budget"]
    ranks=[it["candidate_rank"] for it in receipt["items"] if it.get("candidate_rank")]
    assert ranks==list(range(1,len(ranks)+1))
    assert all(it.get("candidate_rank") or it["reason"] in ("edition_scope","edition_mismatch") for it in receipt["items"])
    return out


def deterministic_reply(payload):
    sources=[m for m in payload["messages"] if '"source_scope":"current"' in m["content"]]
    draft=dict(status="complete",summary="Recorded from the fixed manual.",citations=[1]) if sources else NO_SOURCES
    return json.dumps(dict(model="aegis-synthetic",choices=[dict(finish_reason="stop",message=dict(content=json.dumps(draft)))] )).encode()


def run_turn(api,p,man,snap,key,q,relay,cid=None,summary=None):
    before=len(relay)
    if cid is None:
        turn=create(api,p,man,snap,key,q)
    else:
        opts={"history_summary_version":summary["version"]} if summary else {}
        turn=append(api,p,cid,snap,key,q,**opts)
    led=wait(api,p,turn)
    wire=relay[before:]
    assert len(wire)==1
    assert wire[0]["request_sha256"]==led["wire_request_sha256"]
    assert json.loads(wire[0]["request_utf8"])["messages"]==led["effective_messages"]
    assert led["capacity"]["input_tokens"]<=led["capacity"]["available_input_tokens"]
    assert led["context_snapshot_digest"]==snap["digest"]
    for item in led["source_refs"]:
        src=snap["fixed_sources"][item["snapshot_ordinal"]-1]
        assert (src["id"],src["version"],src["excerpt_sha256"])==(item["id"],item["version"],item["excerpt_sha256"])
        delivered=json.loads(led["effective_messages"][item["citation_index"]-len(led["source_refs"])-2]["content"])
        assert delivered["content"]==src["content"] and delivered["citation_index"]==item["citation_index"]
        assert "id" not in delivered and delivered["source_scope"]=="current"
    return cid if cid is not None else turn["id"], dict(ledger=led,wire=wire[0],snapshot=snap)


def engineering(api,typed,p,man,relay,gate,sql):
    seed=[dict(key="old",title="Rotor instructions 1",family="Rotor",edition="1",language="en",current=False,
               body="Rotor guide: torque limit is 12 Nm. For transport use cloth."),
          dict(key="new",title="Rotor instructions 2",family="Rotor",edition="2",language="en",current=True,
               body="Rotor guide: torque limit is 17 Nm. For transport use cloth.")]
    docs=seed_index(api,p,seed)
    must(api,"editor","POST",p+"/materials",dict(name="Unindexed unrelated",body="Pottery"),201)
    q=dict(query="Compare Rotor torque limit for the two editions.",scope=dict(version=1,mode="compare",editions=["1","2"]),
           support_facets=[["torque limit"]])
    result=request(typed,p,q,"evidence-v1")
    receipt=result["response"]
    assert receipt["support"]=="covered" and receipt["index_incomplete"] and len(receipt["coverage"])==2
    assert must(typed,"editor","GET",p+"/semantic-searches/"+receipt["id"])==receipt
    chosen=from_hits(receipt["items"])
    assert {x["id"] for x in chosen}=={str(x["material_id"]) for x in docs.values()}
    snap=freeze(typed,p,chosen,receipt["id"])
    missing=dict(q,query="What is the rotor's paint drying time?",support_facets=[["drying time"]])
    miss=request(typed,p,missing,"evidence-v1")["response"]
    assert miss["state"]=="insufficient_sources" and miss["index_incomplete"] and miss["support"]=="incomplete"
    assert all(it["reason"]=="unsupported_facets" for it in miss["items"])
    empty=freeze(typed,p,[],miss["id"])
    assert empty["no_sources"] and "fixed_sources" not in empty
    assert typed.request("editor","POST",p+"/fixed-context-snapshots",
            dict(contract_version=2,sources=[],no_sources=True,search_id=int(receipt["id"])))[0] in (400,409)
    original=manifest(api,p,"archive-compat","archive-draft")
    assert api.request("editor","POST",p+"/conversations",dict(request_key="legacy-empty",
        manifest={"id":original["id"],"version":original["version"]},message="Read this.",context_snapshot_id=empty["id"]))[0]==400
    gate["mode"]="fixture"
    cid,parent=run_turn(api,p,man,snap,"eng-parent",q["query"],relay)
    cid,no_source=run_turn(api,p,man,empty,"eng-empty",missing["query"],relay,cid)
    assert no_source["ledger"]["provider_outcome"]["draft"]==NO_SOURCES
    assert not no_source["ledger"]["source_refs"]
    summary=must(api,"editor","POST",f"{p}/conversations/{cid}/history-summaries",
                 dict(request_key="pack-2",through_seq=4),201)
    assert len(summary["parents"])==2
    cid,packed=run_turn(api,p,man,empty,"eng-packed","Is the paint drying time recorded?",relay,cid,summary)
    assert packed["ledger"]["state"]=="succeeded"
    ids={}
    foreign=project(api,"Another synthetic workbench")
    for label,actor,path,ident in (("other_project","editor",foreign,receipt["id"]),("other_actor","owner",p,receipt["id"])):
        ids[label]=typed.request(actor,"GET",path+"/semantic-searches/"+ident)[0]
        assert ids[label] in (403,404)
    gate["mode"]="refusal"
    _,refused=run_turn(api,p,man,snap,"eng-refused","What is the torque limit?",relay)
    assert refused["ledger"]["state"]=="refused" and not refused["ledger"]["provider_outcome"].get("draft")
    gate["mode"]="native"
    _,native=run_turn(api,p,man,empty,"eng-native",missing["query"],relay)
    sql(f"DELETE FROM members WHERE project_id={int(p[1:])} AND actor = 'editor'")
    ids["revoked"]=typed.request("editor","GET",p+"/fixed-context-snapshots/"+str(empty["id"]))[0]
    assert ids["revoked"] in (403,404)
    must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
    ids["regranted_old_snapshot"]=typed.request("editor","GET",p+"/fixed-context-snapshots/"+str(empty["id"]))[0]
    assert ids["regranted_old_snapshot"] in (403,404)
    return dict(search=result,insufficient=miss,packed=packed,parent=parent,empty=no_source,native=native,refusal=refused,access=ids)


def evaluate(api,typed,p,man,docs,questions,gold,relay,gate,out,run_model):
    catalog=seed_index(api,p,docs)
    save(out/"catalog.json",catalog)
    for q in questions:
        for policy in POLICIES:
            row=request(typed,p,q,policy)
            snap=freeze(typed,p,from_hits(row["response"]["items"]),row["response"]["id"])
            row["snapshot"]=snap
            if run_model:
                gate["mode"]="fixture"
                cid=None
                history=[]
                # No document is added merely to seed test history.
                for i, line in enumerate(q["history"]):
                    empty=freeze(typed,p,[])
                    cid,parent=run_turn(api,p,man,empty,f"{q['id']}-{policy}-h{i}",line,relay,cid)
                    assert parent["ledger"]["state"]=="succeeded"
                    history.append(parent)
                gate["mode"]="native"
                _,trial=run_turn(api,p,man,snap,f"{q['id']}-{policy}",q["task"],relay,cid)
                row["trial"]=trial
                row["history"]=history
            save(out/f"{q['id']}-{policy}.json.gz",row)
            print(q["id"],policy,row["response"]["state"],row.get("trial",{}).get("ledger",{}).get("state",""),flush=True)


def main(args):
    if args.out.exists() and any(args.out.iterdir()):
        raise SystemExit("Choose an empty output directory.")
    args.out.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="c31-",dir="/tmp") as d:
        tmp=Path(d)
        with database(tmp) as (dsn,sql,_),encoder() as enc,local_server(args.server.resolve(),args.model.resolve()) as native,recording_relay(native,deterministic_reply) as relay:
            binary,env,tokens=environment(tmp,dsn)
            path=write_contract(tmp/"capacity.json",relay[0],args.server,args.model,reserve=384)
            env.update(AEGIS_EMBEDDING_URL=enc,AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",
                       AEGIS_MODEL_CAPACITY_FILE=str(path))
            app=Service(binary,env)
            try:
                api=Client(app.start(),tokens)
                typed=Client(api.base.replace("/v1/projects","/v2/projects"),tokens)
                p=project(api,"C.3.1 ordinary document engineering")
                man=manifest(api,p,"document-contract","document-review")
                save(args.out/"engineering.json.gz",engineering(api,typed,p,man,relay[1],relay[2],sql))
                if args.holdout:
                    docs,questions,gold=sealed_inputs(args.holdout)
                    p=project(api,"Sealed ordinary manual evaluation")
                    man=manifest(api,p,"sealed-document","document-review")
                    evaluate(api,typed,p,man,docs,questions,gold,relay[1],relay[2],args.out/"holdout",True)
            except Exception:
                if app.proc and app.proc.poll() is not None:
                    print(app.proc.stderr.read(),flush=True)
                raise
            finally:
                app.kill()


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for name in ("server","model","out"):
        parser.add_argument("--"+name,type=Path,required=True)
    parser.add_argument("--holdout",type=Path)
    main(parser.parse_args())
