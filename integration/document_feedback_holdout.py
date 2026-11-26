"""Run the sealed feedback tasks locally and score their persisted raw traces offline."""
import argparse
from collections import Counter
import json
from pathlib import Path
import re
import tempfile

from core_c3_packets import read, write

ROOT=Path(__file__).resolve().parents[1]
SEALED=ROOT/"integration/fixtures/document_feedback"
MODES=("single","feedback","feedback-hints")


def verify():
    import hashlib
    seal=read(SEALED/"SEALED.json")
    assert all(hashlib.sha256((SEALED/name).read_bytes()).hexdigest()==value for name,value in seal.items())
    return seal


def run_local(args):
    from acceptance import database, service
    from agent_local_model import local_server
    from core_c1_joint import pin, recording_relay
    from core_c1_tokenizer import write_contract
    from core_c31 import freeze, manifest, project
    from core_c2_quality import create
    from core_c3_run import save
    from document_feedback import record, scenario
    from http_fixture import Client, must
    from research_acceptance import environment

    seal=verify()
    tasks=read(SEALED/"public.json")
    args.out.mkdir(parents=True,exist_ok=False)
    write(args.out/"seal.json",seal)
    with tempfile.TemporaryDirectory(dir="/tmp",prefix="feedback-holdout-") as d:
        tmp=Path(d)
        with database(tmp) as (dsn,_,_),local_server(args.server.resolve(),args.model.resolve()) as native,recording_relay(native) as relay:
            binary,env,tokens=environment(tmp,dsn)
            config=write_contract(tmp/"capacity.json",relay[0],args.server,args.model,reserve=384)
            env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(config))
            write(args.out/"capacity.json",read(config))
            with service(binary,env) as origin:
                api=Client(origin,tokens)
                typed=Client(origin.replace("/v1/projects","/v2/projects"),tokens)
                for item in tasks:
                    qid=item["id"]
                    p=project(api,f"Ordinary holdout {qid}")
                    m=manifest(api,p,"ordinary-feedback","document-feedback")
                    doc=manifest(api,p,"ordinary-calibration","document-review")
                    pins=[]
                    for i,(title,body) in enumerate(item["documents"],1):
                        mid=must(api,"editor","POST",p+"/materials",dict(name=title,body=body),201)["id"]
                        pins.append(pin("material",mid,f"source-{i}",body.encode()))
                    full=freeze(typed,p,pins)
                    initial=freeze(typed,p,[pins[i-1] for i in item["initial"]])
                    offset=len(relay[1])
                    turn=create(api,p,doc,full,"a",item["goal"])
                    save(args.out/f"{qid}-a.json.gz",dict(records=[record(api,p,turn,relay[1],offset)]))
                    for mode in MODES:
                        row=scenario(api,p,m,initial,full,mode,mode,relay[1],task=item["goal"])
                        save(args.out/f"{qid}-{mode}.json.gz",row)
                    if qid.startswith("paired-"):
                        row=scenario(api,p,m,initial,full,"packed","feedback",relay[1],packed=True,task=item["goal"])
                        save(args.out/f"{qid}-packed.json.gz",row)
                    print("holdout complete",qid,flush=True)


def model_answer(trial):
    ledger=trial["ledger"]
    draft=ledger.get("provider_outcome",{}).get("draft") or {}
    if "action" in draft:
        return draft.get("result",{}) if draft["action"]=="finish" else {}
    return draft


def current_sources(row):
    ledger=row["ledger"]
    # Numbered current excerpts precede the final task projection. The ledger's
    # source refs distinguish this suffix from history's other citation scopes.
    count=len(ledger["source_refs"])
    if not count:return {}
    rows=ledger["effective_messages"][-1-count:-1]
    docs={}
    for msg in rows:
        view=json.loads(msg["content"])
        assert view["source_scope"]=="current"
        docs[view["citation_index"]]=view["content"]
    return docs


def score_one(task, gold, sample):
    trials=sample["records"]
    final=trials[-1]
    answer=model_answer(final)
    docs=current_sources(final)
    doc_ids={txt:i+1 for i,(_,txt) in enumerate(task["documents"])}
    # Each holdout document is short and pinned in full.
    assert all(txt in doc_ids for txt in docs.values())
    sent={doc_ids[t] for t in docs.values()}
    cites={doc_ids[docs[i]] for i in answer.get("citations",[]) if i in docs}
    facts=gold.get("facts",[])
    hits=[]
    supported=[]
    for f in facts:
        correct=bool(re.search(f["pattern"],answer.get("summary",""),re.I))
        hits.append(correct)
        supported.append(correct and bool(cites.intersection(f["docs"])))
    receipts=[]
    usage=Counter()
    technical=[]
    native_ms=0
    for trial in trials:
        sent_message=trial["ledger"]["effective_messages"][-1]["content"]
        if sent_message.startswith('{"goal":'):
            projection=json.loads(sent_message)
            if projection.get("tool_result"):receipts.append(projection["tool_result"])
        technical.append(trial["ledger"]["state"])
        if trial.get("wire"):
            reply=json.loads(trial["wire"]["response_utf8"])
            timing=reply.get("timings",{})
            native_ms+=timing.get("prompt_ms",0)+timing.get("predicted_ms",0)
            for key in ("prompt_tokens","completion_tokens"):
                usage[key]+=reply.get("usage",{}).get(key,0)
    support=sum(any(i in sent for i in f["docs"]) for f in facts)
    return dict(id=task["id"],status=answer.get("status"),technical=technical,model_calls=len(trials),
                receipts=receipts,tool_calls=sum(r["tool_calls"] for r in receipts),
                request_handles=[r["request"].get("handles",[]) for r in receipts],tokens=dict(usage),native_model_ms=native_ms,
                necessary=len(facts),candidate_coverage=sum(any(i<=len(task["documents"]) for i in f["docs"]) for f in facts),
                sent_coverage=support,matched_facts=sum(hits),supported_matches=sum(supported),
                lexical_complete=bool(facts) and all(supported) and answer.get("status")==gold.get("status","complete"),
                no_answer_expected=gold.get("abstain",False),
                declared_insufficient=answer.get("status")=="insufficient_sources",
                after_observation=gold.get("after_observation"),
                followed_branch=(gold.get("after_observation") in receipts[-1].get("read_handles",[])
                          if len(receipts)>1 and gold.get("after_observation") else None),answer=answer)


def score(args):
    seal=verify()
    assert read(args.raw/"seal.json")==seal
    public={d["id"]:d for d in read(SEALED/"public.json")}
    gold=read(SEALED/"gold.json")
    metrics={}
    for mode in ("a",*MODES,"packed"):
        rows=[]
        for qid in public:
            if mode=="packed" and not qid.startswith("paired-"):continue
            path=args.raw/f"{qid}-{mode}.json.gz"
            rows.append(score_one(public[qid],gold[qid],read(path)))
        metrics[mode]=dict(tasks=len(rows),answerable=sum(not r["no_answer_expected"] for r in rows),
            facts=sum(r["necessary"] for r in rows),input_facts=sum(r["sent_coverage"] for r in rows),
            matched_facts=sum(r["matched_facts"] for r in rows),cited_matches=sum(r["supported_matches"] for r in rows),
            complete=sum(r["lexical_complete"] for r in rows),declared_sufficient_without_required_evidence=sum(
                r["status"] in ("complete","conflicting_sources") and (r["no_answer_expected"] or r["sent_coverage"]<r["necessary"])
                for r in rows),declared_insufficient_despite_required_evidence=sum(
                r["declared_insufficient"] and r["necessary"]>0 and r["sent_coverage"]==r["necessary"] for r in rows),
            no_answer_declared_insufficient=sum(r["declared_insufficient"] and r["no_answer_expected"] for r in rows),
            model_calls=sum(r["model_calls"] for r in rows),tool_calls=sum(r["tool_calls"] for r in rows),
            native_model_ms=sum(r["native_model_ms"] for r in rows),rows=rows)
    write(args.out,metrics)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode",choices=["run","score"])
    p.add_argument("--out",type=Path,required=True)
    for name in ("server","model","raw"):
        p.add_argument("--"+name,type=Path)
    args=p.parse_args()
    if args.mode=="run":
        if not args.server or not args.model:p.error("provide --server and --model")
        run_local(args)
    else:
        if not args.raw:p.error("provide --raw")
        score(args)
