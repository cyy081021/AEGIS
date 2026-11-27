"""Offline review of the trade-off batch. The application runner never loads this gold."""
import argparse
from collections import Counter
from decimal import Decimal
from itertools import product
import json
import math
from pathlib import Path

from agent_local_model import local_server
from context_selection_eval import OUTPUT_MAX, charge, go_compact, target_count
from context_selection_score import (candidate_records, fact_credit, gold_facts, raw_claim, retained,
                                     retained_control, retained_selector, tally)
from context_selection_tradeoff import CAP, FIXTURE, MAX_COST, verify
from core_c3_flash import encode
from core_c3_packets import read, write
from core_c3_run import sha
from core_c_final_holdout_score import distinct_matches


def observed(case, candidates, docs, native, label):
    records = {mid:docs[key] for mid,(key,_) in candidates.items()}
    pins = {key:pin for key,pin in candidates.values()}
    required, equivalent = label["required"], label["equivalent"]
    target = {"effective":{"system":case["target_system"]}}
    required_size = None
    if required:
        choices = [[key,*equivalent.get(key,[])] for key in required]
        counts = [target_count(native,target,case["q"]["query"],[pins[k] for k in choice],records)
                  for choice in product(*choices) if set(choice)<=pins.keys() and len(set(choice))==len(choice)]
        required_size = min(counts,default=None)
    classification = ("insufficient" if not required else
                      "missing_candidates" if required_size is None else
                      "all_fit" if case["baselines"]["all"]["fit"] else
                      "tradeoff" if required_size<=case["final_limit"] else "too_small")
    return classification,required_size


def measure(case, candidates, docs, mode, root):
    frames, ledger = case["wire"], case["invocation"]
    [frame] = frames
    assert ledger["selector_wire_request"] == frame["request_utf8"]
    assert ledger["raw_result"] == frame["response_utf8"]
    wire = json.loads(frame["request_utf8"])
    assert wire["response_format"] == {"type":"json_object"} and "tools" not in wire
    assert wire["messages"] == ledger["effective_messages"]
    projection = json.loads(wire["messages"][-1]["content"])
    assert not any(s["required"] for s in projection["presented_spans"])
    refs = [json.loads(m["content"]) for m in wire["messages"][1:-1]]
    presented = retained(refs,candidates,docs)
    envelope=json.loads(frame["response_utf8"])
    use=None
    intent=dict(sent=wire)
    if mode=="flash":
        key=case["id"]
        intent=read(root/"remote"/f"{key}.intent.json")
        remote=read(root/"remote"/f"{key}.receipt.json")
        assert remote["intent"]==intent and intent["id"]==key
        assert sha(encode(intent["sent"]))==intent["digest"]
        assert remote["state"] in ("model_response","length","refused")
        official=remote["response"]["response"]
        assert {k:v for k,v in intent["sent"].items() if k not in ("model","thinking")} == {
            k:v for k,v in wire.items() if k!="model"}
        expected={k:v for k,v in official.items() if k!="usage"}
        assert dict(expected,model=wire["model"])==envelope
        use=official["usage"]
    outcome=case["selection"]
    synthetic_receipt=None
    if outcome.get("plan"):
        original=envelope["choices"][0]["message"]["content"]
        info=ledger["selector_wire_result"]
        assert info["status"]=="valid" and info["assistant_content_sha256"]==sha(original.encode())
        obj=json.loads(original)
        change=info.get("change")
        if change:
            assert obj.pop("type")=="json_object"
            assert change["rule"]=="context-selection-json-object-type@1"
            assert change["removed_path"]=="/type" and change["removed_value"]=="json_object"
            assert change["before_sha256"]==sha(original.encode())
            normalized=go_compact(dict(sorted(obj.items())))
            assert change["after_sha256"]==sha(normalized.encode())
        assert obj==outcome["plan"]
        synthetic_receipt=dict(state="model_response",response=dict(response=dict(choices=[
            dict(message=dict(content=json.dumps(obj)))])))
    result=retained_selector(case,candidates,docs,intent,synthetic_receipt)
    return result,presented,raw_claim(envelope),use


def coverage(present, label, facts):
    needed=set(label["required"])
    return dict(sources=len(needed&present.keys()),equiv_sources=len(distinct_matches(present,label)),
                facts=sum(fact_credit(f,present) for f in facts),
                equiv_facts=sum(fact_credit(f,present,True) for f in facts))


def evaluate(raw, native):
    run=read(raw/"run.json")
    mode=run["mode"]
    if mode=="flash":
        assert run["seal"]==verify()
    public,protected=(read(FIXTURE/"public.json"),read(FIXTURE/"gold.json"))
    documents={d["key"]:d for d in public["documents"]}
    rows=[]
    for q in public["questions"]:
        qid=q["id"]
        label=protected["cases"][qid]
        gold=gold_facts(label,documents,protected["equivalent_spans"].get(qid,{}))
        row=dict(id=qid,language=q["language"],expected=label["capacity_class"],scenario=label["scenario"],
                 source_total=len(label["required"]),fact_total=len(gold),state="not_run",
                 controls={},processable=False,published=False,raw_claim=None,integrity_issue=None,
                 delivered=coverage({},label,gold))
        path=raw/"cases"/f"{qid}.json.gz"
        if path.exists():
            try:
                case=read(path)
                assert case["q"]==q and case["final_limit"]==q["selection_limit"]
                candidates=candidate_records(case,q,documents)
                obs,needed=observed(case,candidates,documents,native,label)
                ledger=case["invocation"]
                row.update(observed=obs, minimum_input_tokens=needed, available_final_tokens=q["selection_limit"],
                           selector_local_tokens=ledger["capacity"]["input_tokens"])
                row["controls"]={key:dict(input_tokens=case["baselines"][key]["count"],published=case["baselines"][key]["fit"],
                         **coverage(retained_control(case,key,candidates,documents),label,gold)) for key in ("all","g8")}
                row["candidate_source_count"]=len(candidates)
                result,presented,claim,use=measure(case,candidates,documents,mode,raw)
                row.update(state=case["selection"]["status"],presented=coverage(presented,label,gold),
                           raw_claim=claim,provider_usage=use,elapsed_ms=case["elapsed_ms"] if mode=="flash" else None)
                final=case["selection"].get("final_capacity")
                if mode=="prepare":
                    assert final and final["count_mode"]=="exact","app target renderer not exercised"
                    fetched=[pin for _,pin in candidates.values() if pin["role"] in
                             {x["span_handle"] for x in case["selection"]["plan"]["selected"]}]
                    exact=target_count(native,{"effective":{"system":case["target_system"]}},q["query"],fetched,
                                       {mid:documents[k] for mid,(k,_) in candidates.items()})
                    assert exact==final["input_tokens"]
                    row["verified_target_probe_tokens"]=exact
                else:
                    row.update(delivered=coverage(result,label,gold),published=case["snapshot"] is not None,
                               processable=case["selection"].get("plan") is not None and
                                   row["state"] not in ("invalid_reference","mandatory_source_omitted","source_unavailable"))
            except (AssertionError, KeyError, ValueError, TypeError) as error:
                row.update(state="evidence_error",integrity_issue=str(error) or type(error).__name__)
        rows.append(row)
    return mode,rows


def summarize(rows, mode, raw):
    def group(items):
        answered=[r for r in items if r["source_total"]]
        no_answer=[r for r in items if not r["source_total"]]
        out=dict(cases=len(items),observed=dict(Counter(r.get("observed","not_run") for r in items)),
                 states=dict(Counter(r["state"] for r in items)),integrity_errors=sum(r["integrity_issue"] is not None for r in items),
                 controls={})
        for arm in ("g8","all"):
            out["controls"][arm]={
                metric:tally(sum(r["controls"].get(arm,{}).get(metric,0) for r in items),sum(r[total] for r in items))
                for metric,total in (("sources","source_total"),("equiv_sources","source_total"),("facts","fact_total"),("equiv_facts","fact_total"))}
        if mode!="flash":
            return out
        out.update(published=tally(sum(r["published"] for r in items),len(items)),
                   processable=tally(sum(r["processable"] for r in items),len(items)),
                   false_sufficient=tally(sum(r["raw_claim"]=="sufficient" for r in no_answer),len(no_answer)),
                   insufficiency_unobserved=sum(r["raw_claim"] is None for r in no_answer),
                   sufficient_complete=tally(sum(r["raw_claim"]=="sufficient" and
                       r["delivered"]["equiv_sources"]==r["source_total"] and
                       r["delivered"]["equiv_facts"]==r["fact_total"] for r in answered),len(answered)),
                   omission={name:tally(sum(r[total]-r["delivered"][name] for r in items),sum(r[total] for r in items))
                   for name,total in (("sources","source_total"),("equiv_sources","source_total"),("facts","fact_total"),("equiv_facts","fact_total"))})
        return out
    result={"quality_measured":mode=="flash","groups":{"overall":group(rows)}}
    for language in ("en","zh"):
        result["groups"][language]=group([r for r in rows if r["language"]==language])
    for label in ("tradeoff","all_fit","too_small","insufficient"):
        family=[r for r in rows if r["expected"]==label]
        result["groups"][label]=group(family)
        for language in ("en","zh"):
            result["groups"][f"{label}/{language}"]=group([r for r in family if r["language"]==language])
    if mode=="flash":
        counts=Counter()
        for p in raw.glob("remote/*.intent.json"):
            counts["calls"]+=1
            receipt=p.with_name(p.name.replace(".intent.json",".receipt.json"))
            if receipt.is_file():
                usage=(read(receipt)["response"].get("response") or {}).get("usage") or {}
                input_tokens,output_tokens=usage.get("prompt_tokens"),usage.get("completion_tokens")
                intent=read(p)
                if (type(input_tokens) is not int or type(output_tokens) is not int or
                        not 0<input_tokens<=intent["reserved_prompt_tokens"] or not 0<=output_tokens<=OUTPUT_MAX):
                    counts["unmetered"]+=1
                else:
                    counts["input"]+=input_tokens
                    counts["output"]+=output_tokens
            else:
                counts["unmetered"]+=1
        cost=charge(counts["input"],counts["output"])
        result["counts"]=dict(counts,estimated_peak_uncached_usd=str(cost),approved_cap=MAX_COST)
        times=sorted(r["elapsed_ms"] for r in rows if r["elapsed_ms"] is not None)
        result["timing_ms"]={f"p{p}":times[math.ceil(p*len(times)/100)-1] for p in (50,95,99)} if times else {}
        groups = result["groups"]
        paired=Counter()
        for row in rows:
            if row["expected"]=="tradeoff":
                def complete(mark):
                    return mark.get("equiv_sources",0)==row["source_total"] and mark.get("equiv_facts",0)==row["fact_total"]
                g8,selector=complete(row["controls"].get("g8",{})),complete(row["delivered"])
                paired[("both" if g8 else "selector_only") if selector else ("g8_only" if g8 else "neither")]+=1
        result["tradeoff_paired_coverage"]=dict(paired)
        result["frozen_gates"] = dict(
            complete_batch=counts["calls"]==CAP and counts["unmetered"]==0 and all(r["state"]!="not_run" for r in rows),
            sources=all(groups[k]["omission"]["sources"]["rate"] <= .10 for k in ("overall","en","zh")),
            facts=all(groups[k]["omission"]["facts"]["rate"] <= .10 for k in ("overall","en","zh")),
            processable=groups["overall"]["processable"]["rate"]>=.95,
            sufficient_complete=groups["overall"]["sufficient_complete"]["rate"]>=.90,
            false_sufficient=groups["overall"]["false_sufficient"]["rate"]<=.05 and not groups["overall"]["insufficiency_unobserved"],
            retained_integrity=groups["overall"]["integrity_errors"]==0,
            cost=cost<=Decimal(MAX_COST) and counts["calls"]<=CAP and counts["unmetered"]==0)
    return result


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for option in ("raw","server","model","out"):
        parser.add_argument("--"+option,type=Path,required=True)
    options=parser.parse_args()
    if not __debug__:
        raise SystemExit("Run this verifier without Python optimization.")
    with local_server(options.server.resolve(),options.model.resolve()) as native:
        mode,rows=evaluate(options.raw,native)
        summary=summarize(rows,mode,options.raw)
    write(options.out/"per-case.json",rows)
    write(options.out/"summary.json",summary)
    if mode=="prepare":
        assert all(not r["integrity_issue"] and r.get("observed")==r["expected"] and
                   r["presented"]["equiv_sources"]==r["source_total"] and
                   r["presented"]["equiv_facts"]==r["fact_total"] for r in rows)
    print(mode,summary["groups"]["overall"]["observed"])
