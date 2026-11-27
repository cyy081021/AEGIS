"""Build arm-masked judging packets from the actual provider traces."""
import argparse
from pathlib import Path
from collections import Counter
from decimal import Decimal
from random import Random

from core_c3_packets import read, write
from core_c3_flash import encode
from core_c_final_ab1 import AB, FIXTURES, SEAL, verified_seal
from core_c_final_holdout_score import distinct_matches, fraction
from core_c31_expansion import quantiles
from document_feedback_flash_a import classify, production_validate, sha
from document_feedback_model_baseline import flat_result, response_text


ARMS = ("A", "B1")


def mark(arm, case):
    return sha(f"core-c-ab1-judgment@1/{case}/{arm}".encode())[:16]


def receipt(path):
    if not path.exists():
        return None
    row = read(path)
    assert row["cloud_request_sha256"] == sha(encode(row["cloud_request"]))
    assert row["cloud_state"] == classify(row["cloud_receipt"])[0]
    return row


def pack(a, b, out):
    verified_seal()
    gold = read(FIXTURES/"gold.json")
    docs = {d["key"]: d for d in read(FIXTURES/"documents.json")}
    plan = read(AB/"public-plan.json")
    a_items = {}
    for item in plan["items"]:
        qid = item["id"]
        fresh = receipt(a/"calls"/(qid+".receipt.json"))
        if fresh:
            assert fresh["cloud_request"] == item["request"]
            a_items[qid] = fresh
    accepted = production_validate([
        dict(ID=qid, Raw=raw, Count=len(row["cloud_request"]["messages"])-2)
        for qid, row in a_items.items()
        for state, raw in [classify(row["cloud_receipt"])] if state=="model_response"])
    cases, packets = {}, []
    for item in plan["items"]:
        qid = item["id"]
        g = gold[qid]
        for arm in ARMS:
            key = mark(arm,qid)
            row, received, valid, state, trace, attempts = None, {}, False, "not_run", {}, []
            if arm == "A":
                row = a_items.get(qid)
                if row:
                    attempts = [row]
                    state = row["cloud_state"]
                    if state == "transport_unknown":
                        state = "unknown"
                    if row["usage_within_limits"] and state in ("model_response","length","refused"):
                        received = {str(i): k for i, k in enumerate(item["a_sources"],1)}
                    valid = qid in accepted
                elif (a/"calls"/(qid+".intent.json")).is_file():
                    state = "unknown"
            else:
                trace_path = b/"cases"/(qid+".json.gz")
                intents = b/"calls"/qid
                attempts = [r for path in sorted(intents.glob("*.receipt.json")) if (r:=receipt(path))]
                if trace_path.exists():
                    trace = read(trace_path)
                    assert trace["offline_control"] is False, "offline control cannot enter model quality"
                    current = trace["records"][-1]
                    row = current["wire"]
                    received = {i: x["key"] for i,x in trace["delivered_by_turn"][-1].items()}
                    valid = trace["stop"]=="finished" and current["ledger"]["state"]=="succeeded"
                    state = trace["stop"]
                    if row and row["cloud_state"] != "model_response":
                        state = row["cloud_state"]
                elif attempts or list(intents.glob("*.intent.json")):
                    state = ("unknown" if len(attempts) < len(list(intents.glob("*.intent.json")))
                             else "incomplete_trace")
            positions = sorted(set(received.values()) & set(g["required"]))
            alternatives = distinct_matches(list(received.values()),g)
            facts = [{"claim": f["claim"], "canonical_content_delivered": set(f["sources"]) <= set(positions),
                      "equivalent_content_delivered": set(f["sources"]) <= alternatives.keys()} for f in g["facts"]]
            raw = response_text(row["cloud_receipt"]) if row else None
            stop_result = flat_result(raw)
            if arm=="B1":
                stop_result = stop_result.get("result",{}) if stop_result.get("action")=="finish" else {}
            cases[key] = dict(id=qid, arm=arm, project=item["project"], language=item["language"], observed=state,
                              structure=valid, delivery=received, required=g["required"], canonical=positions, equivalent=alternatives,
                              facts=facts, no_answer=g["no_answer"], expected=g["status"], response=stop_result,
                              calls=len(attempts), actions=trace.get("actions",[]),
                              tool_receipts=trace.get("tool_receipts",[]),
                              token_usage=[r.get("provider_usage") for r in attempts],
                              new_documents_by_turn=[sorted(set(x["key"] for x in turn.values()) -
                                   set(x["key"] for x in previous.values())) for turn, previous in zip(
                                   trace.get("delivered_by_turn",[]),[{}]+trace.get("delivered_by_turn",[])[:-1])],
                              peak_estimates_usd=[r.get("peak_uncached_estimate_usd") for r in attempts])
            packets.append(dict(key=key, question=item["goal"], gold=g, sources=[
                dict(key=k, title=docs[k]["title"], edition=docs[k]["edition"], body=docs[k]["body"])
                for k in item["a_sources"]], actual_citations=received, raw=raw))
    write(out/"cases.json",cases)
    write(out/"reader-packets.json",sorted(packets,key=lambda item:item["key"]))


def reduce(prepared, reviews, out):
    """Semantic judgments are supplied offline, one fact/citation boolean per gold fact."""
    verified_seal()
    cases = read(prepared/"cases.json")
    judgments = read(reviews)
    expected = {key for key,row in cases.items() if row["observed"] not in ("not_run","unknown","incomplete_trace")}
    assert set(judgments) == expected
    for key, review in judgments.items():
        assert set(review) == {"correct","citation_supported","unsupported","abstains","rationale"}
        assert type(review["unsupported"]) is bool and type(review["abstains"]) is bool and review["rationale"]
        assert len(review["correct"]) == len(review["citation_supported"]) == len(cases[key]["facts"])
        assert all(type(x) is bool for name in ("correct","citation_supported") for x in review[name])
    metrics = {}
    complete_cases = {}
    for arm in ARMS:
        rows = [(row,judgments.get(key,{})) for key,row in cases.items() if row["arm"]==arm]
        ans = [(r,j) for r,j in rows if not r["no_answer"]]
        no = [(r,j) for r,j in rows if r["no_answer"]]
        facts = sum(len(r["facts"]) for r,j in ans)
        correct = lambda r,j: bool(j.get("correct")) and all(j["correct"])
        support = lambda r,j: bool(j.get("citation_supported")) and all(j["citation_supported"])
        def complete(r,j):
            return bool(r["structure"] and correct(r,j) and support(r,j)
                        and r["response"].get("status")==r["expected"] and not j["unsupported"])
        complete_cases[arm] = {r["id"]:(r["project"],r["language"],int(complete(r,j))) for r,j in ans}
        omission = {}
        for label in ("overall","en","zh"):
            group = [r for r,j in ans if label=="overall" or r["language"]==label]
            needed = sum(len(r["required"]) for r in group)
            omission[label] = {name:fraction(needed-sum(len(r[name]) for r in group),needed)
                               for name in ("canonical","equivalent")}
        metrics[arm] = dict(planned=len(rows), classified=len(expected & {k for k,r in cases.items() if r["arm"]==arm}),
            states=dict(Counter(r["observed"] for r,j in rows)),
            raw_correct=fraction(sum(correct(r,j) for r,j in ans),len(ans)),
            structure=fraction(sum(r["structure"] for r,j in rows),len(rows)),
            complete=fraction(sum(complete(r,j) for r,j in ans),len(ans)),
            omission=omission, calls=sum(r["calls"] for r,j in rows),
            peak_uncached_estimate_usd=str(sum(Decimal(value) for r,j in rows for value in
                                              r["peak_estimates_usd"] if value is not None)),
            no_answer_with_body=fraction(sum(bool(r["delivery"]) for r,j in no),len(no)),
            no_answer_erroneously_confirmed=fraction(sum(r["structure"] and r["response"].get("status") in
                                                       ("complete","conflicting_sources") for r,j in no),len(no)),
            facts_correct=fraction(sum(sum(j.get("correct",[])) for r,j in ans),facts),
            citations_supported=fraction(sum(sum(j.get("citation_supported",[])) for r,j in ans),facts),
            actual_facts_delivered=fraction(sum(sum(f["canonical_content_delivered"] for f in r["facts"]) for r,j in ans),facts),
            abstention=fraction(sum(r["structure"] and r["response"].get("status")=="insufficient_sources"
                                    and j.get("abstains",False) and not j["unsupported"] for r,j in no),len(no)),
            unsupported_observed=fraction(sum(j.get("unsupported",False) for r,j in rows),len(rows)),
            unsupported_unknown=sum(not j for r,j in rows))
    rng = Random(620271)
    comparisons = {}
    for language in ("overall","en","zh"):
        blocks = {}
        for case,(project, lang, correct_a) in complete_cases["A"].items():
            if language not in ("overall",lang):
                continue
            blocks.setdefault(project,[]).append(complete_cases["B1"][case][2]-correct_a)
        block_values = [(sum(values),len(values)) for _,values in sorted(blocks.items())]
        samples = (rng.choices(block_values,k=len(block_values)) for _ in range(20_000))
        interval = quantiles([sum(x for x,n in draw)/sum(n for x,n in draw) for draw in samples])
        comparisons[language] = dict(cluster95=interval,
            delta=sum(x for x,n in block_values)/sum(n for x,n in block_values))
    write(out,dict(arms=metrics,paired_complete_delta=comparisons))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode",choices=("pack","reduce"))
    for name in ("a","b","out","prepared","reviews"):
        p.add_argument("--"+name,type=Path)
    a = p.parse_args()
    assert __debug__
    if a.mode=="pack":
        pack(a.a,a.b,a.out)
    else:
        reduce(a.prepared,a.reviews,a.out)
