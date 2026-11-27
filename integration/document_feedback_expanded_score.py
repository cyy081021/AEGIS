"""Recompute frozen ordinary-document quality from local production ledgers and raw replies."""
import argparse
from collections import Counter, defaultdict
import hashlib
import json
from pathlib import Path
import random
import re

from core_c3_packets import read, write
from document_feedback_holdout import ROOT, current_sources, model_answer

FIXTURES = ROOT / "integration/fixtures/document_feedback_expanded"
ARMS = ("a", "b1-original", "b1-revised")
EMPTY = ("The supplied sources do not establish an answer.", "现有资料不足以回答。")


def check_seal(name):
    for relative, expected in read(FIXTURES / name).items():
        actual = hashlib.sha256((FIXTURES / relative).read_bytes()).hexdigest()
        if actual != expected:
            raise ValueError(f"{relative}: SHA-256 mismatch")


def raw_result(wire):
    if not wire or not wire.get("response_utf8"):
        return {}, None, {}
    envelope = json.loads(wire["response_utf8"])
    choices = envelope.get("choices") or []
    if not choices:
        return {}, None, envelope.get("usage") or {}
    choice = choices[0]
    try:
        payload = json.loads(choice.get("message", {}).get("content") or "")
    except (TypeError, ValueError):
        payload = {}
    if not isinstance(payload, dict):
        payload = {}
    if "action" in payload:
        payload = payload.get("result", {}) if payload["action"] == "finish" else {}
    return payload if isinstance(payload, dict) else {}, choice.get("finish_reason"), envelope.get("usage") or {}


def matches(answer, gold, documents):
    summary = answer.get("summary")
    text = summary if isinstance(summary, str) else ""
    citations = answer.get("citations")
    refs = {i for i in citations if type(i) is int and i in documents} if isinstance(citations, list) else set()
    cited_documents = {documents[i] for i in refs}
    facts = gold["facts"]
    lexical = [bool(re.search(fact["pattern"], text, re.IGNORECASE)) for fact in facts]
    cited = [hit and bool(cited_documents.intersection(fact["docs"])) for fact, hit in zip(facts, lexical)]
    return text, lexical, cited


def score_task(task, gold, records):
    final = records[-1]
    answer = model_answer(final)
    raw, finish, _ = raw_result(final["wire"])
    refs = current_sources(final)
    original = {body: i for i, (_, body) in enumerate(task["documents"], 1)}
    actual = {i: original[text] for i, text in refs.items()}
    accepted = bool(answer) and final["ledger"]["state"] == "succeeded"
    summary, raw_hits, _ = matches(raw, gold, actual)
    _, hits, cited = matches(answer, gold, actual)
    all_facts = len(gold["facts"])
    expected = gold["status"]
    abstain = expected == "insufficient_sources"
    # Snapshot coverage and literal response matches remain separate.
    coverage = sum(bool(set(actual.values()).intersection(f["docs"])) for f in gold["facts"])
    no_answer = accepted and abstain and answer["status"] == expected
    calls = Counter()
    costs = Counter()
    for rec in records:
        if not rec["wire"]:
            continue
        calls["total"] += 1
        capacity = rec["ledger"]["capacity"]
        payload = json.loads(rec["wire"]["request_utf8"])
        assert payload["messages"] == rec["ledger"]["effective_messages"]
        assert hashlib.sha256(rec["wire"]["request_utf8"].encode()).hexdigest() == rec["ledger"]["wire_request_sha256"]
        assert payload["max_tokens"] == 384 and 0 < capacity["input_tokens"] <= 3648
        _, _, usage = raw_result(rec["wire"])
        assert usage["prompt_tokens"] == capacity["input_tokens"]
        assert 0 <= usage["completion_tokens"] <= 384
        costs.update(input_tokens=usage["prompt_tokens"], output_tokens=usage["completion_tokens"])
    assert calls["total"] <= 3
    summary_status = raw.get("status")
    return dict(family=task["family"], language=task["language"], category=task["category"],
                expected=expected, abstain=abstain, eligible_facts=all_facts, actual_coverage=coverage,
                raw_status=summary_status, raw_summary=summary, raw_citations=raw.get("citations"),
                raw_fact_count=sum(raw_hits), raw_fact_matches=raw_hits,
                raw_lexical_complete=bool(all_facts and all(raw_hits)), accepted=accepted,
                final_status=answer.get("status"), final_summary=answer.get("summary"),
                final_citations=answer.get("citations"), final_fact_count=sum(hits), final_fact_matches=hits,
                final_citation_matches=cited, final_citation_support=sum(cited),
                deliverable_lexical_complete=bool(accepted and all_facts and all(cited) and answer["status"] == expected),
                lexical_abstention=no_answer, unchecked_completion=bool(
                    summary_status in ("complete", "conflicting_sources") and (abstain or all_facts > coverage)),
                canonical_empty=summary in EMPTY and raw.get("citations") == [],
                source_index=actual, finish_reason=finish, summary_code_points=len(summary),
                technical_states=[rec["ledger"]["state"] for rec in records],
                model_calls=calls["total"], input_tokens=costs["input_tokens"], output_tokens=costs["output_tokens"])


def check_initial_requests(task, traces, protocol):
    full, control, revised = [json.loads(trace[0]["wire"]["request_utf8"]) for trace in traces]

    def sources(messages):
        decoded = [json.loads(message["content"]) for message in messages[1:-1]]
        assert all(source["source_scope"] == "current" and source["citation_index"] == i
                   for i,source in enumerate(decoded, 1))
        return [[source["title"],source["content"]] for source in decoded]

    assert all(full[key] == control[key] == revised[key] for key in ("model","temperature","max_tokens","stream"))
    assert sources(full["messages"]) == task["documents"]
    assert full["messages"][-1]["content"] == task["goal"]
    assert control["response_format"] == revised["response_format"]
    assert revised["messages"][0]["content"] == control["messages"][0]["content"] + "\n\n" + protocol["concise_instruction"]
    assert sources(control["messages"]) == sources(revised["messages"]) == [
        task["documents"][index-1] for index in task["initial"]
    ]
    goals = [json.loads(r["messages"][-1]["content"]) for r in (control,revised)]
    assert all(projection["goal"] == task["goal"] for projection in goals)
    for projection in goals:
        projection.pop("expires_at", None)
    assert goals[0] == goals[1]


def interval(rows, field, eligible):
    """Percentile cluster bootstrap, sampling whole document families."""
    groups = defaultdict(list)
    for row in rows:
        if eligible(row):
            groups[row["family"]].append(bool(row[field]))
    counts = [(sum(values), len(values)) for _, values in sorted(groups.items())]
    if not counts:
        return None
    rng = random.Random(20261127)
    results = []
    for _ in range(10000):
        sample = rng.choices(counts, k=len(counts))
        results.append(sum(n for n, _ in sample) / sum(d for _, d in sample))
    results.sort()
    return [results[249], results[9749]]


def total(rows):
    answerable = [r for r in rows if not r["abstain"]]
    reviewed = [r for r in rows if r["review"] is not None]
    reviewed_answerable = [r for r in answerable if r["review"] is not None]
    reviewed_abstention = [r for r in reviewed if r["abstain"]]
    return dict(questions=len(rows), families=len({r["family"] for r in rows}), answerable=len(answerable),
                insufficient=len(rows)-len(answerable), raw_with_summary=sum(bool(r["raw_summary"]) for r in rows),
                accepted=sum(r["accepted"] for r in rows), supported_input_facts=sum(r["actual_coverage"] for r in rows),
                raw_fact_matches=sum(r["raw_fact_count"] for r in rows),
                fact_matches=sum(r["final_fact_count"] for r in rows),
                citation_support=sum(r["final_citation_support"] for r in rows),
                eligible_facts=sum(r["eligible_facts"] for r in rows),
                raw_lexical_correct=sum(r["raw_lexical_complete"] for r in answerable),
                final_lexical_correct=sum(r["deliverable_lexical_complete"] for r in answerable),
                lexical_abstention=sum(r["lexical_abstention"] for r in rows),
                unchecked_completion=sum(r["unchecked_completion"] for r in rows),
                reviewed=len(reviewed), reviewed_answerable=len(reviewed_answerable),
                reviewed_abstention=len(reviewed_abstention),
                reviewed_semantic_raw_correct=sum(r["semantic_raw_correct"] for r in reviewed_answerable),
                reviewed_semantic_deliverable=sum(r["semantic_deliverable"] for r in reviewed_answerable),
                reviewed_semantic_abstention=sum(r["semantic_abstention"] for r in reviewed_abstention),
                reviewed_unsupported_assertions=sum(r["review"]["unsupported"] for r in reviewed),
                raw_lexical_correct_ci95=interval(rows, "raw_lexical_complete", lambda r: not r["abstain"]),
                final_lexical_correct_ci95=interval(rows, "deliverable_lexical_complete", lambda r: not r["abstain"]),
                semantic_complete_ci95=interval(reviewed_answerable,"semantic_deliverable",lambda _: True),
                model_calls=sum(r["model_calls"] for r in rows),
                input_tokens=sum(r["input_tokens"] for r in rows), output_tokens=sum(r["output_tokens"] for r in rows),
                finish_reasons=Counter(str(r["finish_reason"]) for r in rows),
                technical_states=Counter(r["technical_states"][-1] for r in rows),
                cloud_requests=0, cost_usd=0)


def run(args):
    check_seal("PROTOCOL_SEAL.json")
    check_seal("DEV_SEALED.json" if args.dataset == "dev" else "SEALED.json")
    public = read(FIXTURES / f"{args.dataset}.public.json")
    gold = read(FIXTURES / f"{args.dataset}.gold.json")
    protocol = read(FIXTURES / "protocol.json")
    reviews = read(args.review) if args.review else {}
    assert len(public) == (60 if args.dataset == "holdout" else 6)
    assert len({r["id"] for r in public}) == len(gold) == len(public)
    if args.review:
        assert set(reviews) == {f"{case}/{arm}" for case in gold for arm in ARMS}
        assert all(type(review[key]) is bool for review in reviews.values()
                   for key in ("raw_correct","deliverable","abstention","unsupported"))
    by_arm = {arm: {} for arm in ARMS}
    for task in public:
        ident = task["id"]
        traces = [read(args.raw / f"{ident}-{arm}.json.gz")["records"] for arm in ARMS]
        check_initial_requests(task, traces, protocol)
        for arm, trace in zip(ARMS, traces):
            row = score_task(task, gold[ident], trace)
            row["review"] = reviews.get(f"{ident}/{arm}")
            if row["review"] is not None:
                review = row["review"]
                grounded = not review["unsupported"]
                row["semantic_raw_correct"] = review["raw_correct"] and grounded
                row["semantic_deliverable"] = (review["deliverable"] and grounded and row["accepted"]
                                               and row["final_status"] == row["expected"])
                row["semantic_abstention"] = review["abstention"] and grounded and row["lexical_abstention"]
            by_arm[arm][ident] = row
    budget = protocol["budget"]
    for case in gold:
        assert sum(by_arm[arm][case]["model_calls"] for arm in ARMS) <= budget["max_model_calls_per_question"]
    overall = {arm: total(list(rows.values())) for arm, rows in by_arm.items()}
    for key in ("model_calls", "input_tokens", "output_tokens"):
        assert sum(a[key] for a in overall.values()) <= budget["max_"+key]
    groups = {}
    for field in ("family", "language", "category"):
        groups[field] = defaultdict(dict)
        for arm,rows in by_arm.items():
            subsets = defaultdict(list)
            for row in rows.values():
                subsets[row[field]].append(row)
            for kind, subset in subsets.items():
                groups[field][kind][arm] = total(subset)
    write(args.out, dict(dataset=args.dataset, initial_request_pairs_verified=len(public),
                         overall=overall, summaries=groups, cases=by_arm))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dataset", choices=("dev", "holdout"), required=True)
    parser.add_argument("--raw", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--review", type=Path)
    if not __debug__:
        parser.error("Scoring requires assertions enabled.")
    run(parser.parse_args())
