"""Replay the disclosed B2/B4 G8 HTTP tests and independently rescore stored rows."""
import argparse
from collections import Counter, defaultdict
import gzip
import json
import tempfile
from pathlib import Path

from acceptance import ROOT, database, service
from core_a3_encoder_fixture import encoder
from core_c3_retrieval import retrieve, seed_index, sha
from http_fixture import Client, must
from research_acceptance import environment

EVIDENCE = ROOT / "docs/verification"
SAVED = EVIDENCE / "core-c3/retrieval"
EXCLUSIONS = {"edition_scope", "edition_mismatch"}


def read(p):
    return json.loads(p.read_bytes())


def dump(path, obj):
    path.write_text(json.dumps(obj, ensure_ascii=False, indent=2)+"\n",encoding="utf8")


def fixtures():
    b2 = EVIDENCE/"core-a2/blind/b2"
    b4 = EVIDENCE/"core-a3/holdout/b4"
    raw = read(b2/"core-a2-blind-b2-corpus.json")["documents"]
    d2 = [dict(key=f"{d['source_id']}@{d['version']}", title=d["name"], body=d["text"],
               family=d["family"], language=d["language"], edition=d["edition"],
               current=d["active"], project=d["project"]) for d in raw]
    q2 = []
    for q in read(b2/"core-a2-blind-b2-gold.json"):
        spans = {f"{g['source_id']}@{g['version']}":g["byte_ranges"] for g in q["gold"]}
        q2.append(dict(q, query=q["question"], spans=spans, required=list(spans), relevant=[]))
    raw4 = read(b4/"core-a3-holdout.json")
    q4 = []
    for q in raw4["questions"]:
        spans = defaultdict(list)
        for s in q.get("evidence_spans",[])+q.get("equivalent_evidence_spans",[]):
            spans[s["source_key"]].append([s["byte_start"],s["byte_end"]])
        q4.append(dict(q, query=q["question"], spans=spans, edition=q.get("requested_edition"),
                       required=q["required_source_keys"], relevant=q["relevant_source_keys"], project="main"))
    return {"b2":(d2,q2),"b4":(raw4["sources"],q4)}


def archive(dataset):
    if dataset == "b2":
        with gzip.open(EVIDENCE/"core-a3/historical-b2-g8.jsonl.gz","rt",encoding="utf8") as f:
            return [json.loads(line) for line in f]
    with (EVIDENCE/"core-a3/holdout/b4/g8.jsonl").open(encoding="utf8") as f:
        return [json.loads(line) for line in f]


def score(q, response, ids, docs, dataset):
    rows=[]
    for rank,h in enumerate(response["items"],1):
        key=ids[str(h["material_id"])]
        d=docs[key]
        body=d["body"].encode()
        assert d["project"] == q["project"]
        assert h["sha256"] == sha(body)
        assert all(h[k] == d[k] for k in ("edition","family","language","current"))
        a,b=h["range_start"],h["range_end"]
        assert 0 <= a < b <= len(body)
        if h["selected"]:
            assert h["content"].encode() == body[a:b]
        spans=q["spans"].get(key,[])
        covers=all(a<=lo<hi<=b for lo,hi in spans)
        rows.append(dict(key=key,rank=rank,reason=h["reason"],selected=h["selected"],
                         covers=covers,span=[a,b],semantic=h["semantic"],lexical=h["lexical"]))
    by={r["key"]:r for r in rows}
    selected=[r["key"] for r in rows if r["selected"]]
    missed=[]
    for key in q["required"]:
        r=by.get(key)
        if r and r["selected"] and (dataset=="b2" or r["covers"]):
            continue
        stage=("outside_returned_candidate_pool" if not r else
               "edition_filter" if r["reason"] in EXCLUSIONS else
               "selected_range_missing_fact" if r["selected"] else r["reason"])
        missed.append(dict(key=key,stage=stage,hit=r))
    false=not q["answerable"] and bool(set(selected)-set(q["relevant"]))
    return dict(qid=q["qid"],direction=q["direction"],language=q["query_language"],query=q["query"],
                intent=q.get("edition_intent"),unsupported_type=q.get("unsupported_type"),answerable=q["answerable"],
                required=q["required"],missed=missed,selected=selected,selected_unsupported=false,
                strongest=max((r["semantic"] for r in rows if r["reason"] not in EXCLUSIONS), default=None),
                candidates=[r["key"] for r in rows if r["reason"] not in EXCLUSIONS],
                selected_rows=[r for r in rows if r["selected"]],response_state=response["state"])


def tally(rows):
    def count(part):
        return dict(requests=len(part),required=sum(len(r["required"]) for r in part),
                    missed=sum(len(r["missed"]) for r in part),
                    no_answer=sum(not r["answerable"] for r in part),
                    no_answer_selected=sum(r["selected_unsupported"] for r in part),
                    failure_stages=dict(Counter(m["stage"] for r in part for m in r["missed"])))
    groups={"all":rows}
    for field in ("language","direction","intent","unsupported_type"):
        for v in sorted({r[field] for r in rows if r[field]}):
            groups[field+"="+v]=[r for r in rows if r[field]==v]
    return {k:count(v) for k,v in groups.items()}


def project(api, name):
    return "/"+str(must(api,"owner","POST","",{"name":name},201)["id"])


def smoke(api,tokens,out):
    p=project(api,"C3 development fixture")
    other=project(api,"C3 development isolation")
    must(api,"owner","PUT",p+"/members",{"member":"editor","role":"editor"},204)
    text="Northbeam sample handbook: the ordinary counter increments by seventeen."
    d=dict(key="dev",title="Northbeam sample handbook",body=text,language="en",edition="1.0",
           current=True,family="Northbeam")
    docs=seed_index(api,p,[d])
    result=retrieve(api,p,{"query":text},docs)
    assert not result["errors"] and result["selected"]==["dev"],result
    typed=Client(api.base.replace("/v1/projects","/v2/projects"),tokens)
    body=dict(contract_version=2,search_id=int(result["response"]["id"]),sources=result["pins"])
    fixed=must(typed,"editor","POST",p+"/fixed-context-snapshots",body,201)
    assert fixed["fixed_sources"][0]["content"]==text
    wrong_status,_=typed.request("editor","POST",other+"/fixed-context-snapshots",body)
    assert wrong_status in (403,404),wrong_status
    empty=retrieve(api,p,{"query":text,"edition":"0.5"},docs)
    assert not empty["errors"] and empty["pins"]==[] and not empty["selected"],empty
    dump(out/"development-smoke.json",dict(search=result,fixed=fixed,foreign_http=wrong_status,
                                           no_matching_edition=empty))
    print("G8 HTTP, fixed byte range binding, cross-project denial and empty selection passed",flush=True)


def run(api,out):
    for name,(docs,questions) in fixtures().items():
        print("starting",name,len(docs),"documents",len(questions),"questions",flush=True)
        docs_by_key={d["key"]:d for d in docs}
        archives={r["qid"]:r for r in archive(name)}
        projects={}
        indexes={}
        for d in docs:
            project_name=d["project"]
            if project_name not in projects:
                projects[project_name]=project(api,name+" "+project_name)
            indexes.update(seed_index(api,projects[project_name],[d]))
        ids={str(d["material_id"]):k for k,d in indexes.items()}
        historical_ids={str(i):d["key"] for i,d in enumerate(docs,1)}
        old_scores,new_scores=[],[]
        traces=[]
        for q in questions:
            old=archives[q["qid"]]
            old_score=score(q,old["response"],old.get("materials",historical_ids),docs_by_key,name)
            if name=="b2":
                assert old["omitted"]==len(old_score["missed"])
            p=projects[q["project"]]
            result=retrieve(api,p,q,indexes,budget=old["response"]["budget"],actor="owner")
            assert not result["errors"],result
            live_score=score(q,result["response"],ids,docs_by_key,name)
            old_scores.append(old_score)
            new_scores.append(live_score)
            traces.append(dict(qid=q["qid"],project=p,**result,score=live_score))
        lines="".join(json.dumps(r,ensure_ascii=False,separators=(",",":"))+"\n" for r in traces)
        (out/("historical-"+name+".jsonl.gz")).write_bytes(gzip.compress(lines.encode(),mtime=0))
        dump(out/(name+"-index.json"), {k:{v:d[v] for v in ("material_id","project_path","sha256","index_ms","index_receipt")} for k,d in indexes.items()})
        scores={"archive":tally(old_scores),"replay":tally(new_scores)}
        def only_fail(rows):
            return [r for r in rows if r["missed"] or r["selected_unsupported"]]
        diff=[]
        for left,right in zip(old_scores,new_scores):
            differences=[k for k in ("candidates","selected","missed","selected_unsupported","response_state") if left[k]!=right[k]]
            if differences:
                diff.append(dict(qid=left["qid"],differences=differences))
        dump(out/(name+"-diagnosis.json"),dict(metrics=scores,archive_failures=only_fail(old_scores),
                          replay_failures=only_fail(new_scores),per_request_comparison_differences=diff))
        print(name,scores["replay"]["all"],"comparison_differences",len(diff),flush=True)


def verify_retrieval(saved):
    results={}
    for dataset,(documents,questions) in fixtures().items():
        docs={d["key"]:d for d in documents}
        index=read(saved/(dataset+"-index.json"))
        live_ids={str(data["material_id"]):key for key,data in index.items()}
        original_ids={str(i):d["key"] for i,d in enumerate(documents,1)}
        old={r["qid"]:r for r in archive(dataset)}
        with gzip.open(saved/("historical-"+dataset+".jsonl.gz"),"rt",encoding="utf8") as f:
            live={r["qid"]:r for r in map(json.loads,f)}
        assert set(old)==set(live)=={q["qid"] for q in questions}
        archived_rows=[]
        measured_rows=[]
        differences=[]
        for q in questions:
            key=q["qid"]
            a,b=old[key],live[key]
            assert b["http_status"]==201 and not b["errors"]
            left=score(q,a["response"],a.get("materials",original_ids),docs,dataset)
            right=score(q,b["response"],live_ids,docs,dataset)
            archived_rows.append(left)
            measured_rows.append(right)
            if any(left[k]!=right[k] for k in ("candidates","selected","missed","selected_unsupported","response_state")):
                differences.append(key)
        diagnosis=read(saved/(dataset+"-diagnosis.json"))
        computed={"archive":tally(archived_rows),"replay":tally(measured_rows)}
        assert computed==diagnosis["metrics"]
        assert differences==[x["qid"] for x in diagnosis["per_request_comparison_differences"]]
        results[dataset]=dict(metrics=computed["replay"],differences=differences)
    return results


def response_content(wire):
    return json.loads(wire["response_utf8"])["choices"][0]["message"]["content"]


def wire_messages(wire):
    assert sha(wire["request_utf8"].encode())==wire["request_sha256"]
    return json.loads(wire["request_utf8"])["messages"]


def review_c1(path):
    reg=read(path)
    stages={}
    for row in reg["ledgers"]:
        if row["fixture"] not in ("experiment","single-output"):
            continue
        messages=wire_messages(row["wire"])
        sources=[json.loads(m["content"]) for m in messages[1:-1]]
        assert [s["citation_index"] for s in sources]==list(range(1,len(sources)+1))
        payload=json.loads(sources[0]["content"])
        assert any(r["public_id"]=="paper" and r["count"]==7 for r in payload)
        answer=json.loads(response_content(row["wire"]))
        assert answer==row["draft"]
        stages[row["fixture"]]=dict(actual_sources=len(sources),paper_count_input=7,
                          draft=answer,output_mentions_7=any("7" in o["text"] for o in answer["observations"]),
                          request_digest=row["wire"]["request_sha256"])
    return stages


def review_window(path):
    data=read(path)
    group=[r for r in data["admission_trials"] if r["case"]=="optional_metadata_omitted"]
    invalid=[r for r in group if r["state"]=="invalid_output"]
    usage=[]
    for row in invalid:
        response=json.loads(row["invalid_raw"])
        choice=response["choices"][0]
        assert choice["finish_reason"]=="length"
        try:
            json.loads(choice["message"]["content"])
        except json.JSONDecodeError:
            pass
        else:
            raise AssertionError("truncated case contains a complete JSON document")
        usage.append(response["usage"]["completion_tokens"])
    return dict(requests=len(group),invalid=len(invalid),output_tokens=sorted(set(usage)),
                input_tokens=sorted({r["input_tokens"] for r in group}),
                output_reserve=data["environment"]["deployment"]["output_reserve"],
                admission_states=dict(Counter(r["state"] for r in data["admission_trials"])))


def review_c2(folder):
    gold=read(folder/"summary-and-gold.json")["holdout"]["gold"]
    result={}
    for variant in ("original","packed"):
        d=read(folder/("native-"+variant+".json"))
        messages=wire_messages(d["wire"])
        content="\n".join(m["content"] for m in messages[:-1])
        units={x["concept"]:x["text"].casefold() in content.casefold() for x in gold}
        answer=json.loads(response_content(d["wire"]))["summary"]
        body={k:node in answer for k,node in [("old_date","2032-04-09"),("old_quantity","17 reels"),
                  ("new_date","2032-04-16"),("new_quantity","11 reels")]}
        result[variant]=dict(input_tokens=d["input_tokens"],wire_hash=d["wire"]["request_sha256"],
                             input_fact_presence=units,answer_fact_presence=body,answer=answer)
    flights=read(folder/"migration-and-faults.json")["faults"]["in_flight"]
    result["short_case"]={k:{f:d[f] for f in ("before_tokens","after_tokens","final","input","wire")} for k,d in flights.items()}
    return result


def rescore(saved):
    current=EVIDENCE/"core-c3/regressions"
    return dict(retrieval=verify_retrieval(saved),
         c1={label:review_c1(path/"joint-model.json") for label,path in
             [("archive",EVIDENCE/"core-c1"),("frozen_replay",current/"c1-replay/frozen-joint"),
              ("current_models",current/"c1-replay/current-models")]},
         window={"archive":review_window(EVIDENCE/"core-c1/platform-benchmark.json"),
                 "current":review_window(current/"c1-replay/platform.json")},
         c2={"archive":review_c2(EVIDENCE/"core-c2"),"current":review_c2(current/"joint")})


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    mode=parser.add_mutually_exclusive_group()
    mode.add_argument("--smoke-only",action="store_true")
    mode.add_argument("--rescore",action="store_true",help="offline independent rescore; print JSON only")
    parser.add_argument("--saved",type=Path,default=SAVED,help="C3 G8 evidence directory for --rescore")
    parser.add_argument("--out",type=Path,help="new directory for a live rerun; existing paths are refused")
    args=parser.parse_args()
    if args.rescore:
        if args.out:
            parser.error("--rescore writes only to stdout")
        print(json.dumps(rescore(args.saved),ensure_ascii=False,indent=2))
    else:
        if not args.out:
            parser.error("live runs require --out NEW_DIRECTORY")
        try:
            args.out.mkdir(parents=True,exist_ok=False)
        except FileExistsError:
            parser.error("output already exists; choose a new directory")
        with tempfile.TemporaryDirectory(dir="/tmp") as folder,database(Path(folder)) as (dsn,_,_),encoder() as url:
            binary,env,tokens=environment(Path(folder),dsn)
            env["AEGIS_EMBEDDING_URL"]=url
            with service(binary,env) as origin:
                api=Client(origin,tokens)
                smoke(api,tokens,args.out)
                if not args.smoke_only:
                    run(api,args.out)
