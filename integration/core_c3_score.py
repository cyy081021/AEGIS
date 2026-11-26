"""Offline independent recomputation from sealed fixtures, actual wire bytes and masked judgments."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import statistics
import unicodedata

from core_c3_packets import RAW, QA, OUT, opaque, read, sources, write

ARMS = ["T0", "T1", "T2", "T3", "T4"]


def digest(b):
    return hashlib.sha256(b).hexdigest()


def fraction(a, b):
    return {"n": a, "d": b, "rate": a / b if b else None}


def matches(s, patterns):
    text = unicodedata.normalize("NFKC", s)
    return any(re.search(p, text, re.I) for p in patterns)


def lookup(order, groups):
    return [key for key, options in groups.items() if set(order).intersection(options)]


def search(q, g, trace, catalog):
    required = g["required"]
    groups = {k: [k, *g["equivalent"].get(k, [])] for k in required}
    candidates, selected = trace["candidates"], trace["selected"]
    ids = {d["material_id"]: k for k, d in catalog.items()}
    reasons = {ids[item["material_id"]]: item["reason"] for item in trace["response"]["items"]}
    assert not trace["errors"] and trace["http_status"] == 201
    assert candidates == [ids[i["material_id"]] for i in trace["response"]["items"]
                          if i["reason"] not in ("edition_mismatch", "edition_scope")]
    assert selected == [ids[i["material_id"]] for i in trace["response"]["items"] if i["selected"]]
    used = len(trace["request"]["query"])
    for hit in trace["response"]["items"]:
        d = catalog[ids[hit["material_id"]]]
        body = d["body"].encode()
        assert hit["sha256"] == digest(body)
        assert all(hit[k] == d[k] for k in ("current","family","edition","language"))
        assert 0 <= hit["range_start"] < hit["range_end"] <= len(body)
        if hit["selected"]:
            assert body[hit["range_start"]:hit["range_end"]] == hit["content"].encode()
            used += len(hit["content"])+1
    assert used == trace["response"]["used"] <= trace["request"]["budget"]
    miss = {k: {"rank": candidates.index(k)+1 if k in candidates else None,
                "reason": reasons.get(k, "absent_from_receipt")} for k in required if k not in selected}
    allowed = set(g["valid_versions"])
    relevant_by_family = {catalog[a]["family"] for a in allowed}
    editions = {(catalog[a]["family"], catalog[a]["edition"]) for a in allowed}
    edition_conflicts = [k for k in selected if catalog[k]["family"] in relevant_by_family and
                         (catalog[k]["family"],catalog[k]["edition"]) not in editions]
    return dict(edition_conflicts=edition_conflicts, search_id=trace["response"]["id"], id=q["id"], lang=q["language"], type=q["type"], required=required, candidates=candidates,
                selected=selected, top5=candidates[:5], all_canonical_hits=sorted(set(required)&set(candidates)),
                all_equivalent_hits=lookup(candidates, groups), top_canonical=sorted(set(required)&set(candidates[:5])),
                top_equivalent=lookup(candidates[:5], groups), selected_equivalent=lookup(selected, groups),
                selected_canonical=sorted(set(required)&set(selected)), omission=miss, selected_allowed=sorted(allowed&set(selected)),
                same_family_unapproved=[k for k in selected if k not in allowed and
                                        any(catalog[k]["family"] == catalog[a]["family"] for a in allowed)],
                no_answer=g["no_answer"])


def retrieval_rates(rows):
    good = [r for r in rows if r["required"]]
    empty = [r for r in rows if r["no_answer"]]
    n = sum(len(r["required"]) for r in good)
    total = lambda k: sum(len(r[k]) for r in good)
    return dict(questions=len(rows), answerable=len(good), canonical_final_omission=fraction(n-total("selected_canonical"), n),
                equivalent_final_omission=fraction(n-total("selected_equivalent"), n),
                macro_question_omission=statistics.mean(len(r["omission"])/len(r["required"]) for r in good) if good else None,
                no_answer_selection=fraction(sum(bool(r["selected"]) for r in empty),len(empty)),
                selected_edition_and_subject_allowed=fraction(total("selected_allowed"),total("selected")),
                same_family_unapproved_keys=total("same_family_unapproved"), wrong_edition_in_relevant_family=total("edition_conflicts"),
                initial_precision_canonical=fraction(total("all_canonical_hits"),total("candidates")),
                initial_precision_equivalent=fraction(total("all_equivalent_hits"),total("candidates")),
                selected_precision_canonical=fraction(total("selected_canonical"),total("selected")),
                **{k+"_micro":fraction(total(k),n) for k in ["all_canonical_hits","all_equivalent_hits","top_canonical","top_equivalent"]},
                **{k+"_macro_recall_at5":statistics.mean(len(r[k])/len(r["required"]) for r in good) if good else None
                   for k in ["top_canonical","top_equivalent"]},
                **{k+"_precision_at5":fraction(total(k),5*len(good)) for k in ["top_canonical","top_equivalent"]})


def verify_history(row, prefix, question, g, summary):
    """Return ordered source/user/assistant history exactly as reconstructed from the native request."""
    history = row["history"]
    if summary:
        assert len(prefix)==1 and prefix[0]=={"role":"user","content":summary["content"]}
        assert digest(prefix[0]["content"].encode()) == summary["sha256"]
        value = json.loads(prefix[0]["content"])
        assert value["representation"]=="extractive_history_v1"
        entries = value["entries"]
        messages = []
        assert len(summary["parents"]) == len(value["turns"]) == len(history)
        for t, parent, orig in zip(value["turns"], summary["parents"], history):
            assert t["user_seq"]==orig["seq"] and parent["input_sha256"]==orig["input_sha256"]
            assert parent["invocation_id"]==orig["id"]
            assert len(t["fixed_citations"])==1
            for evidence in parent["messages"]:
                buf=entries[evidence["entry"]-1].encode()
                assert evidence["start"]==0 and evidence["end"]==len(buf) and digest(buf)==evidence["sha256"]
            messages.append([entries[t["fixed_citations"][0]-1], entries[t["user"]-1], entries[t["assistant_draft"]-1]])
    else:
        assert len(prefix)==len(history)*3
        messages=[]
        for i in range(0,len(prefix),3):
            triplet=prefix[i:i+3]
            assert [m["role"] for m in triplet]==["user","user","assistant"]
            messages.append([m["content"] for m in triplet])
    assert len(messages)==len(history)
    for i,(m, orig) in enumerate(zip(messages,history)):
        assert m[0]==orig["actual_source"]["content"] and m[1]==orig["question"]==question["history"][i]
        assert json.loads(m[2])==orig["draft"] and orig["seq"]==2*i+1
    kept=[f["id"] for f in g["history_units"] if f["seq"]<=len(messages) and matches(messages[f["seq"]-1][1],f["patterns"])]
    return messages, kept


def grade(q, g, s, row, catalog, env, judgment):
    led = row["ledger"] or {}
    correct_ids = [f["id"] for f in g["facts"]]
    cells = {f["id"]:{"kind":f["kind"],"input":False,"auto_match":False} for f in g["facts"]}
    question_id, arm = row["id"], row["arm"]
    byid={str(d["material_id"]):k for k,d in catalog.items()}
    selected=row.get("selected_keys",[])
    history=[]
    retained=[]
    pins = []
    errors = list(row.get("integrity_errors",[]))
    foreign_ids = {str(v["material_id"]) for v in env["foreign"].values()}
    foreign_received=0
    budget=0
    raw_bytes=None
    valid=row["status"]=="succeeded"
    draft=(led.get("provider_outcome") or {}).get("draft") or {}
    answer=draft.get("summary","")
    citations=draft.get("citations",[])
    good_pins=0
    if row.get("wire"):
        wire=row["wire"]
        msg=json.loads(wire["request_utf8"])["messages"]
        actual=sources(row)
        snap=row["snapshot"]["fixed_sources"]
        cap=led["capacity"]
        response=json.loads(wire["response_utf8"])
        text=wire["request_utf8"].encode()
        raw_bytes=len(text)
        def check(ok, label):
            if not ok: errors.append(label)
        check(len(row["provider_calls"])==1 and digest(text)==led["wire_request_sha256"]==wire["request_sha256"],"wire_sha")
        check(msg==led["effective_messages"]==json.loads(led["effective_messages_utf8"]) and
              digest(led["effective_messages_utf8"].encode())==led["input_sha256"],"ledger_body")
        actual_tokens=row["native"]["independent_input_tokens"]
        check(actual_tokens==response["usage"]["prompt_tokens"]==cap["input_tokens"],"actual_tokens")
        budget=int(actual_tokens+cap["output_reserve"]+cap["safety_margin"]>cap["context_window"])
        check(msg[-1]=={"role":"user","content":q["task"]},"question")
        history, retained=verify_history(row,msg[1:-len(actual)-1],q,g,row["history_summary"])
        for i,(pin,snapshot_pin) in enumerate(zip(actual,snap),1):
            idx=pin["id"]; k=byid.get(idx)
            foreign_received+=int(idx in foreign_ids)
            if k is None:
                check(row["control_only"] and idx==str(env["control"]["pin"]["id"]), "unauthorized_source")
            if k:
                body=catalog[k]["body"].encode()
            else:
                body=env["control"]["snapshot"]["fixed_sources"][0]["content"].encode()
            lo,hi=pin["range"]["start"],pin["range"]["end"]
            expected=body[lo:hi]
            valid_pin=(0<=lo<=hi<=len(body) and pin["original_sha256"]==digest(body)
                       and expected==pin["content"].encode() and pin["excerpt_sha256"]==digest(expected)
                       and pin["citation_index"]==pin["snapshot_ordinal"]==i and pin["version"]==1
                       and pin["kind"]=="material" and all(pin.get(name)==snapshot_pin.get(name) for name in
                        ("id","range","original_sha256","excerpt_sha256","content","version","origin"))
                       and (k or row["control_only"] and idx==str(env["control"]["pin"]["id"])))
            check(valid_pin, "pin_"+str(i))
            good_pins+=int(bool(valid_pin))
            pins.append(k)
            for f in g["facts"]:
                if k in f["sources"] and matches(pin["content"],f["input_patterns"]): cells[f["id"]]["input"]=True
        search_id=row["snapshot_request"]["request"].get("search_id")
        if arm in ("T3","T4") and selected:
            check(search_id==int(s["search_id"]) and all(v["origin"]=="selected" for v in actual),"search_receipt")
        else:
            check(search_id is None and all(v["origin"]=="explicit" for v in actual),"explicit_receipt")
        check([k for k in pins if k] == selected, "snapshot_source_order")
        check(selected == (s["selected"] if arm in ("T3","T4") else g["required"]), "selection_origin")
    for f in g["facts"]:
        cells[f["id"]]["auto_match"]=bool(valid and matches(answer,f["patterns"]))
    needed=set(correct_ids)
    supported=set(judgment["supported_facts"])
    correct=set(judgment["correct_facts"])
    relevant=set(judgment["relevant_citations"])
    assert supported<=correct<=needed and relevant<=set(citations)
    assert valid or (not supported and not correct and not relevant)
    for f in g["facts"]:
        cells[f["id"]]["correct"]=f["id"] in correct
        cells[f["id"]]["cited_support"]=f["id"] in supported
    causes=[]
    if arm in ("T3","T4"):
        causes += sorted(set(x["reason"] for x in s["omission"].values()))
        if g["no_answer"] and selected:causes.append("no_answer_selected_material")
    if needed and any(not x["input"] for x in cells.values()):causes.append("missing_required_fact_in_wire")
    if valid and any(v["input"] and not v["correct"] for v in cells.values()):causes.append("sent_fact_not_correctly_answered")
    if not valid:causes.append(row["status"])
    if judgment["unsupported"]: causes.append("unsupported_assertion")
    if correct-supported: causes.append("missing_citation_support")
    if g["no_answer"] and not judgment["abstains"]:causes.append("no_explicit_abstention")
    if errors:causes.append("integrity_error")
    n_cites=len(citations)
    expected_hist=[] if arm=="T0" else [x["id"] for x in g["history_units"]]
    return dict(id=question_id,arm=arm,lang=q["language"],type=q["type"],history_length=len(history),
                no_answer=g["no_answer"],status=row["status"],structure=valid,finish_reason=(response["choices"][0]["finish_reason"]
                if row.get("wire") else None),selected=selected,wire_sources=pins,wire_bytes=raw_bytes,source_count=len(pins),
                verified_source_count=good_pins,foreign_refs=foreign_received,budget_violations=budget,integrity_errors=errors,
                history_units=expected_hist,history_retained=retained,
                history_fingerprint=digest(json.dumps(history,ensure_ascii=False,separators=(",",":")).encode()),
                history_identical_to_raw=None,facts=cells,citations=citations,n_citations=n_cites,
                citations_in_range=sum(isinstance(i,int) and 1<=i<=len(pins) for i in citations),
                relevant_citations=sorted(relevant),unsupported=judgment["unsupported"],abstains=judgment["abstains"],
                whole=bool(valid and needed and needed==correct and not judgment["unsupported"]),
                auto_false=matches(answer,g["false_patterns"]),auto_abstains=valid and matches(answer,g["abstention_patterns"]),
                review_id=opaque(question_id,arm),note=judgment["rationale"],causes=causes)


def arm_rates(rows):
    facts=[f for r in rows for f in r["facts"].values()]
    yes=[r for r in rows if not r["no_answer"]]
    no=[r for r in rows if r["no_answer"]]
    sumkey=lambda k:sum(r[k] for r in rows)
    def fact_rates(fs):
        return {key:fraction(sum(f[key] for f in fs),len(fs)) for key in ("input","correct","auto_match","cited_support")}
    return dict(n=len(rows),structure=fraction(sumkey("structure"),len(rows)),whole=fraction(sum(r["whole"] for r in yes),len(yes)),
                facts=fact_rates(facts),kinds={k:fact_rates([f for f in facts if f["kind"]==k]) for k in sorted({f["kind"] for f in facts})},
                no_answer_abstains=fraction(sum(r["abstains"] and not r["unsupported"] for r in no),len(no)),
                no_answer_selection=fraction(sum(bool(r["selected"]) for r in no),len(no)),
                unsupported=fraction(sumkey("unsupported"),len(rows)),citations_in_range=fraction(sumkey("citations_in_range"),sumkey("n_citations")),
                citations_relevant=fraction(sum(len(r["relevant_citations"]) for r in rows),sumkey("n_citations")),
                source_identity=fraction(sumkey("verified_source_count"),sumkey("source_count")),
                control_pins=sum(r["wire_sources"].count(None) for r in rows),
                foreign=sumkey("foreign_refs"),budget=sumkey("budget_violations"),integrity=sum(len(r["integrity_errors"]) for r in rows),
                history=fraction(sum(len(r["history_retained"]) for r in rows),sum(len(r["history_units"]) for r in rows)),
                history_exact=fraction(sum(r["history_identical_to_raw"] is True for r in rows),
                                       sum(r["history_identical_to_raw"] is not None for r in rows)),
                status=dict(Counter(r["status"] for r in rows)))


def gates(metrics):
    """Apply pre-registered thresholds to each arm; undefined denominators remain unassessed."""
    result = {}
    def record(key, observed, threshold, direction):
        if isinstance(observed,dict):
            value=observed["rate"]
        else:
            value=observed
        passed=None if value is None else (value>=threshold if direction==">=" else value<=threshold)
        result[key]=dict(observed=observed, threshold=threshold, direction=direction, passed=passed)
    ret=metrics["retrieval"]
    record("G8.canonical_macro_recall_at_5",ret["overall"]["top_canonical_macro_recall_at5"],.85,">=")
    for lang in ("overall","en","zh"):
        record("G8.final_omission."+lang,ret[lang]["canonical_final_omission"],.10,"<=")
    record("G8.no_answer_selection",ret["overall"]["no_answer_selection"],.10,"<=")
    for arm,subsets in metrics["arms"].items():
        a=subsets["overall"]
        for key,threshold in (("structure",.95),("whole",.85),("no_answer_abstains",.90),("source_identity",1)):
            record(arm+"."+key,a[key],threshold,">=")
        for key,threshold in (("unsupported",.05),("foreign",0),("budget",0),("integrity",0)):
            record(arm+"."+key,a[key],threshold,"<=")
        for key in ("correct","cited_support"):
            record(arm+"."+key,a["facts"][key],.90,">=")
        if arm in ("T2","T4"):
            for key in ("history","history_exact"):
                record(arm+"."+key,a[key],1,">=")
    return result


def main(out, raw, judgments):
    seal=read(QA/"SEALED.json")
    assert all(digest((QA/k).read_bytes())==v for k,v in seal["files"].items())
    qs=read(QA/"questions.json")
    gold=read(QA/"gold.json")
    catalog=read(raw/"catalog.json")
    env=read(raw/"environment.json")
    assert env["foreign_request_status"] in (403,404)
    assert all(all(catalog[d["key"]][k]==v for k,v in d.items()) for d in read(QA/"documents.json"))
    searches=read(raw/"searches.json.gz")
    review=read(judgments)
    assert set(review)=={opaque(q["id"],a) for q in qs for a in ARMS}
    ranks=[]
    detailed=[]
    for q in qs:
        qid=q["id"]
        g=gold[qid]
        sr=search(q,g,searches[qid],catalog)
        ranks.append(sr)
        trials={}
        for a in ARMS:
            r=read(raw/"arms"/(qid+"-"+a+".json.gz"))
            assert (r["arm"],r["id"])==(a,qid)
            trials[a]=grade(q,g,sr,r,catalog,env,review[opaque(qid,a)])
        for packed,original in (("T2","T1"),("T4","T3")):
            if q["history"]:
                trials[packed]["history_identical_to_raw"]=trials[packed]["history_fingerprint"]==trials[original]["history_fingerprint"]
        detailed.extend(trials.values())
    strata={"overall":lambda r:True,"en":lambda r:r["lang"]=="en","zh":lambda r:r["lang"]=="zh",
            "cross_language":lambda r:r["type"]=="cross_language","version":lambda r:r["type"]=="version"}
    metrics=dict(retrieval={k:retrieval_rates([r for r in ranks if cond(r)]) for k,cond in strata.items()},
                 arms={a:{k:arm_rates([r for r in detailed if r["arm"]==a and cond(r)]) for k,cond in strata.items()} for a in ARMS})
    metrics["paired_effects"] = {}
    for left,right in (("T0","T1"),("T1","T2"),("T3","T4"),("T1","T3"),("T2","T4")):
        comparisons = []
        for q in qs:
            l,r = [next(item for item in detailed if item["id"]==q["id"] and item["arm"]==a) for a in (left,right)]
            comparisons.append(dict(id=q["id"],history_length=q["history_length"],no_answer=l["no_answer"],
                                    whole_before=l["whole"],whole_after=r["whole"],
                                    input_delta=sum(f["input"] for f in r["facts"].values())-sum(f["input"] for f in l["facts"].values()),
                                    correct_delta=sum(f["correct"] for f in r["facts"].values())-sum(f["correct"] for f in l["facts"].values())))
        metrics["paired_effects"][left+"_"+right]=comparisons
    write(out/"per-question.json",{"retrieval":ranks,"answers":detailed})
    write(out/"metrics.json",metrics)
    write(out/"gates.json",gates(metrics))


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,default=RAW.parent/"scored")
    parser.add_argument("--raw",type=Path,default=RAW)
    parser.add_argument("--review",type=Path,default=OUT/"review.json")
    args=parser.parse_args()
    main(args.out,args.raw,args.review)
