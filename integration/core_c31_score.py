"""Recompute retrieved evidence and grade model deliveries without running services."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path

from core_c3_packets import read, write
from core_c3_score import fraction, matches, retrieval_rates, search

POLICIES=("g8","g8-no-query-gate","evidence-v1")


def collect(raw, sealed):
    manifest=read(sealed/"SEALED.json")["files"]
    for name,digest in manifest.items():
        assert hashlib.sha256((sealed/name).read_bytes()).hexdigest()==digest
    docs,questions,gold=(read(sealed/(name+".json")) for name in ("documents","questions","gold"))
    catalog=read(raw/"catalog.json")
    assert all(all(catalog[d["key"]][k]==v for k,v in d.items()) for d in docs)
    ids={d["material_id"]:k for k,d in catalog.items()}
    results=[]
    packets={}
    for q in questions:
        qid=q["id"]
        gold_row=gold[qid]
        packet={"question":q["task"],"responses":[]}
        for policy in POLICIES:
            path=raw/f"{qid}-{policy}.json.gz"
            record=read(path)
            receipt=record["response"]
            keys=[ids[h["material_id"]] for h in receipt["items"] if h.get("candidate_rank")]
            chosen=[ids[h["material_id"]] for h in receipt["items"] if h["selected"]]
            trace=dict(response=receipt,request=record["request"],candidates=keys,selected=chosen,http_status=201,errors=[])
            row=search(q,gold_row,trace,catalog)
            row.update(policy=policy,scope=q["scope"]["mode"],support=receipt.get("support"),
                       coverage=receipt.get("coverage"),search_latency_ms=record["elapsed_ms"],
                       history_representation="original" if q["history"] else "none")
            if "trial" in record:
                trial=record["trial"]
                led=trial["ledger"]
                wire=trial["wire"]
                request=json.loads(wire["request_utf8"])
                assert wire["request_sha256"]==led["wire_request_sha256"]==hashlib.sha256(wire["request_utf8"].encode()).hexdigest()
                assert request["messages"]==led["effective_messages"]
                pins=trial["snapshot"].get("fixed_sources",[])
                assert len(pins)==len(chosen)==len(led["source_refs"])
                scope=request["messages"][-1-len(pins):-1]
                evidence=[]
                for i,(m,s,k) in enumerate(zip(scope,pins,chosen),1):
                    current=json.loads(m["content"])
                    assert current["source_scope"]=="current" and current["citation_index"]==i and "id" not in current
                    assert int(s["id"])==catalog[k]["material_id"] and s["version"]==1
                    assert current["content"]==catalog[k]["body"].encode()[s["range"]["start"]:s["range"]["end"]].decode()
                    evidence.append(dict(index=i,key=k,text=current["content"]))
                d=led.get("provider_outcome",{}).get("draft") or {}
                valid=led["state"]=="succeeded"
                ident=hashlib.sha256(f"C31-blind-v1:{qid}:{policy}".encode()).hexdigest()[:20]
                packet["responses"].append(dict(id=ident,answer=d.get("summary",""),citations=d.get("citations",[]),
                                                state=d.get("status"),valid=valid,evidence=evidence))
                reply=json.loads(wire["response_utf8"])
                choice=(reply.get("choices") or [{}])[0]
                row.update(review_id=ident,finish_reason=choice.get("finish_reason"),
                           provider_usage=reply.get("usage"),wire_state=led["state"],answer_status=d.get("status"),
                           source_count=len(pins),budget_violation=led["capacity"]["input_tokens"]>led["capacity"]["available_input_tokens"],
                           facts=[dict(id=f["id"],kind=f["kind"],
                                       input=any(src["key"] in f["sources"] and matches(src["text"],f["input_patterns"]) for src in evidence),
                                       exact_pattern=valid and matches(d["summary"],f["patterns"])) for f in gold_row["facts"]],
                           citations=d.get("citations",[]))
            results.append(row)
        packet["responses"].sort(key=lambda r:r["id"])
        packets[qid]=packet
    return results,packets


def score_rows(rows, reviews):
    m=retrieval_rates(rows)
    trial=[r for r in rows if "wire_state" in r]
    if not trial:
        return m
    a=[r for r in trial if not r["no_answer"]]
    neg=[r for r in trial if r["no_answer"]]
    n_facts=sum(len(r["facts"]) for r in a)
    m.update(structure=fraction(sum(r["wire_state"]=="succeeded" for r in trial),len(trial)),
             input=fraction(sum(f["input"] for r in a for f in r["facts"]),n_facts),
             regex_only_fact_hits=fraction(sum(f["exact_pattern"] for r in a for f in r["facts"]),n_facts),
             independent_reviews=bool(reviews),
             budget_violations=sum(r["budget_violation"] for r in trial))
    if reviews:
        def grade(r):
            g=reviews[r["review_id"]]
            ids={f["id"] for f in r["facts"]}
            a,b=set(g["correct_facts"]),set(g["supported_facts"])
            s=set(g["relevant_citations"])
            assert b<=a<=ids and s<=set(r["citations"])
            assert r["wire_state"]=="succeeded" or not (a or s or g["abstains"] or g["unsupported"])
            return g
        m.update(answer_correct=fraction(sum(len(grade(r)["correct_facts"]) for r in a),n_facts),
                 cited_support=fraction(sum(len(grade(r)["supported_facts"]) for r in a),n_facts),
                 complete=fraction(sum(len(grade(r)["correct_facts"])==len(r["facts"]) and not grade(r)["unsupported"] for r in a),len(a)),
                 appropriate_abstention=fraction(sum(grade(r)["abstains"] and not grade(r)["unsupported"] for r in neg),len(neg)),
                 unsupported=fraction(sum(grade(r)["unsupported"] for r in trial),len(trial)))
    return m


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--sealed",type=Path,required=True)
    p.add_argument("--raw",type=Path,required=True)
    p.add_argument("--out",type=Path,required=True)
    p.add_argument("--review",type=Path)
    x=p.parse_args()
    data,packets=collect(x.raw,x.sealed)
    reviews=read(x.review) if x.review else {}
    if reviews: assert set(reviews)=={r["review_id"] for r in data if "review_id" in r}
    write(x.out/"packets.json",packets)
    write(x.out/"per-question.json",data)
    output={}
    for p in POLICIES:
        group=[r for r in data if r["policy"]==p]
        strata={"overall":group}
        for col in ("lang","scope","type","history_representation"):
            for v in sorted({r[col] for r in group}):
                strata[col+"/"+v]=[r for r in group if r[col]==v]
        output[p]={key:score_rows(rows,reviews) for key,rows in strata.items()}
    write(x.out/"metrics.json",output)
