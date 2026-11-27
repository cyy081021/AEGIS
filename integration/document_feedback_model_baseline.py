"""Replay the expanded A inputs against Flash without enabling any tools."""
import argparse
from decimal import Decimal
import json
from pathlib import Path
import os

from core_c3_flash import MODEL, call, encode, persist
from core_c3_packets import read, write
from document_feedback_expanded_score import FIXTURES, check_seal, matches, interval
from document_feedback_flash_a import (INPUT_LIMIT, OUTPUT_LIMIT, TEMPLATE_ALLOWANCE,
                                      classify, credential, load_tokenizer,
                                      production_validate, sha)
from document_feedback_holdout import ROOT

BASE = ROOT / "docs/verification/document-feedback/expanded/holdout"
PREFLIGHT = ROOT / "docs/verification/document-feedback/model-baseline-preflight.json"
LIVE = PREFLIGHT.with_name("model-baseline-live")
APPROVAL_CEILING = Decimal("0.11")
INPUT_PRICE = Decimal("0.30")
OUTPUT_PRICE = Decimal("1.20")
N = 60


def price(input_tokens, output_tokens):
    return (input_tokens * INPUT_PRICE + output_tokens * OUTPUT_PRICE) / 1_000_000


def within_limits(reply, input_limit):
    response = reply["response"]
    usage = response.get("usage") if isinstance(response, dict) else None
    return (isinstance(usage, dict) and type(usage.get("prompt_tokens")) is int
            and type(usage.get("completion_tokens")) is int
            and 0 < usage["prompt_tokens"] <= input_limit
            and 0 <= usage["completion_tokens"] <= OUTPUT_LIMIT)


def frozen_cases():
    check_seal("PROTOCOL_SEAL.json")
    check_seal("SEALED.json")
    tasks = read(FIXTURES / "holdout.public.json")
    assert len({case["id"] for case in tasks}) == len(tasks) == N
    for task in tasks:
        record, = read(BASE / (task["id"] + "-a.json.gz"))["records"]
        wire, ledger = record["wire"], record["ledger"]
        assert sha(wire["request_utf8"].encode()) == wire["request_sha256"] == ledger["wire_request_sha256"]
        old = json.loads(wire["request_utf8"])
        messages = old["messages"]
        assert old["max_tokens"] == OUTPUT_LIMIT and old["temperature"] == 0 and old["stream"] is False
        assert ledger["result_schema_ref"]["key"] == "document-review"
        assert ledger["result_schema_ref"]["version"] == 1
        assert messages == ledger["effective_messages"] and len(messages) == len(task["documents"]) + 2
        assert messages[0]["role"] == "system" and messages[-1] == {"role": "user", "content": task["goal"]}
        for index, (message, (title, body)) in enumerate(zip(messages[1:-1], task["documents"]), 1):
            assert message["role"] == "user"
            assert json.loads(message["content"]) == {"source_scope": "current", "citation_index": index,
                                                       "title": title, "content": body}
        request = dict(model=MODEL, messages=messages, max_tokens=OUTPUT_LIMIT, temperature=0,
                       stream=False, thinking={"type": "disabled"}, response_format={"type": "json_object"})
        yield task, ledger, wire, request


def prepare(counter_dir):
    encoder, tokenizer = load_tokenizer(counter_dir)
    cases = []
    for task, ledger, wire, request in frozen_cases():
        rendered = encoder.encode_messages(request["messages"], thinking_mode="chat")
        local_tokens = len(tokenizer.encode(rendered, add_special_tokens=False).ids)
        assert 0 < local_tokens <= INPUT_LIMIT - TEMPLATE_ALLOWANCE
        cases.append(dict(id=task["id"], source_count=len(task["documents"]),
                          reference_schema=ledger["result_schema_ref"],
                          original_wire_sha256=wire["request_sha256"], wire_sha256=sha(encode(request)),
                          local_input_tokens=local_tokens, input_limit=local_tokens + TEMPLATE_ALLOWANCE,
                          rendered_sha256=sha(rendered.encode()), request=request))
    input_sum = sum(c["local_input_tokens"] for c in cases)
    reserved_sum = sum(c["input_limit"] for c in cases)
    return dict(model=MODEL, calls=N, hard_input_limit_per_call=INPUT_LIMIT, output_limit_per_call=OUTPUT_LIMIT,
                total_local_input_tokens=input_sum, total_reserved_input_tokens=reserved_sum,
                total_output_limit=N * OUTPUT_LIMIT, authorization_ceiling_usd=str(APPROVAL_CEILING),
                estimated_reserved_peak_uncached_usd=str(price(reserved_sum, N * OUTPUT_LIMIT)),
                estimated_full_ceiling_peak_uncached_usd=str(price(N * INPUT_LIMIT, N * OUTPUT_LIMIT)),
                cases=cases)


def execute(bundle, out, key, send=call):
    assert len(bundle["cases"]) == bundle["calls"] == N
    assert price(N * INPUT_LIMIT, N * OUTPUT_LIMIT) <= APPROVAL_CEILING
    # Persist each attempted charge before dispatch. A second run in this
    # directory is refused, including after an unknown network outcome.
    out.mkdir(parents=True, exist_ok=False)
    write(out / "bundle.json", bundle)
    for case in bundle["cases"]:
        case_id = case["id"]
        intent = out / f"{case_id}.intent.json"
        with intent.open("xb") as stream:
            stream.write(encode(case) + b"\n")
            stream.flush()
            os.fsync(stream.fileno())
        reply = send(key, "/chat/completions", case["request"])
        state, _ = classify(reply)
        measured = within_limits(reply, case["input_limit"])
        persist(out / f"{case_id}.receipt.json", dict(reply=reply, state=state, usage_within_limits=measured))
        if state not in ("model_response", "refused", "length") or not measured:
            raise SystemExit(f"{case_id}: stopped batch at {state}, accounting verified={measured}.")
        usage = reply["response"]["usage"]
        print(case_id, state, usage["prompt_tokens"], usage["completion_tokens"], flush=True)


def response_text(reply):
    response = reply.get("response")
    if not isinstance(response, dict):
        return None
    choices = response.get("choices")
    if not isinstance(choices, list) or not choices or not isinstance(choices[0], dict):
        return None
    message = choices[0].get("message")
    text = message.get("content") if isinstance(message, dict) else None
    return text if isinstance(text, str) else None


def flat_result(text):
    try:
        data = json.loads(text)
    except (TypeError, ValueError):
        return {}
    return data if isinstance(data, dict) else {}


def verify_receipts(out):
    bundle = read(out / "bundle.json")
    rows = bundle["cases"]
    assert len(rows) == N
    items = {}
    gold = read(FIXTURES / "holdout.gold.json")
    for preflight, (task, ledger, wire, request) in zip(rows, frozen_cases(), strict=True):
        case = task["id"]
        assert preflight["id"] == case and preflight["source_count"] == len(task["documents"])
        assert preflight["request"] == request and preflight["wire_sha256"] == sha(encode(request))
        assert preflight["original_wire_sha256"] == wire["request_sha256"]
        assert preflight["reference_schema"] == ledger["result_schema_ref"]
        intent, receipt = out / f"{case}.intent.json", out / f"{case}.receipt.json"
        if intent.exists():
            assert read(intent) == preflight
        if not receipt.exists():
            continue
        assert intent.exists()
        item = read(receipt)
        reply = item["reply"]
        state, raw = classify(reply)
        assert state == item["state"]
        assert within_limits(reply, preflight["input_limit"]) == item["usage_within_limits"]
        items[case] = (task, gold[case], preflight, reply, state, raw)
    return items


def score(out, reviews_file=None):
    items = verify_receipts(out)
    reviews = read(reviews_file) if reviews_file else None
    if reviews is not None:
        assert set(reviews) == set(items)
        assert all(type(item[field]) is bool for item in reviews.values()
                   for field in ("raw_correct", "deliverable", "abstention", "unsupported"))
    accepted = production_validate([
        dict(ID=case, Raw=raw, Count=preflight["source_count"])
        for case, (_, _, preflight, _, state, raw) in items.items() if state == "model_response"
    ])
    result = {}
    input_tokens, output_tokens, unknown_usage = 0, 0, 0
    for case, (task, gold, preflight, reply, state, raw) in items.items():
        text = response_text(reply)
        answer = flat_result(text)
        response = reply["response"]
        usage = response.get("usage") if isinstance(response, dict) else None
        if isinstance(usage, dict) and type(usage.get("prompt_tokens")) is int and type(usage.get("completion_tokens")) is int:
            input_tokens += usage["prompt_tokens"]
            output_tokens += usage["completion_tokens"]
        else:
            unknown_usage += 1
        doc_indices = {i: i for i in range(1, preflight["source_count"] + 1)}
        summary, raw_matches, _ = matches(answer, gold, doc_indices)
        _, fact_matches, citation_matches = matches(accepted.get(case, {}), gold, doc_indices)
        failure = None
        if state != "model_response":
            failure = state
        elif case not in accepted:
            failure = "summary_over_500_code_points" if len(summary) > 500 else "invalid_document_contract"
        elif accepted[case]["status"] != gold["status"]:
            failure = "wrong_business_status"
        row = dict(family=task["family"], language=task["language"], category=task["category"],
                   expected=gold["status"], abstain=gold["status"] == "insufficient_sources",
                   state=state, failure=failure, raw_text=text, raw=answer, accepted=accepted.get(case),
                   summary_code_points=len(summary), eligible_facts=len(gold["facts"]),
                   raw_fact_matches=raw_matches, fact_matches=fact_matches, citation_matches=citation_matches,
                   usage=usage, usage_within_limits=within_limits(reply, preflight["input_limit"]))
        if reviews is not None:
            label = reviews[case]
            row["review"] = label
            row["semantic_raw_correct"] = label["raw_correct"] and not label["unsupported"]
            row["semantic_deliverable"] = bool(label["deliverable"] and not label["unsupported"] and
                                                not row["abstain"] and row["accepted"] and not failure)
            row["semantic_abstention"] = bool(label["abstention"] and not label["unsupported"] and
                                               row["abstain"] and row["accepted"] and not failure)
            if not failure and (label["unsupported"] or
                                not (row["semantic_deliverable"] or row["semantic_abstention"])):
                row["failure"] = "unsupported_assertion" if label["unsupported"] else "incomplete_or_ungrounded_answer"
        result[case] = row
    observed = list(result.values())
    assert len(observed) <= N
    answered = [row for row in observed if not row["abstain"]]
    counts = dict(questions_planned=N, questions_observed=len(observed), answerable_observed=len(answered),
                  valid=sum(row["accepted"] is not None for row in observed),
                  eligible_facts=sum(row["eligible_facts"] for row in observed),
                  correct_facts=sum(sum(row["fact_matches"]) for row in observed),
                  supported_citations=sum(sum(row["citation_matches"]) for row in observed),
                  insufficient_observed=len(observed) - len(answered))
    if reviews is not None:
        counts.update(raw_correct=sum(row["semantic_raw_correct"] for row in answered),
                      complete=sum(row["semantic_deliverable"] for row in answered),
                      qualified_abstentions=sum(row["semantic_abstention"] for row in observed),
                      unsupported=sum(row["review"]["unsupported"] for row in observed),
                      complete_ci95=interval(answered, "semantic_deliverable", lambda _: True))
    intents = sum(1 for _ in out.glob("*.intent.json"))
    write(out / "scores.json", dict(counts=counts, cases=result, intents=intents,
          input_tokens=input_tokens, output_tokens=output_tokens,
          unverified_usage_calls=unknown_usage + intents - len(observed),
          observed_peak_uncached_usd=str(price(input_tokens, output_tokens))))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("prepare", "run", "score"))
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--tokenizer-dir", type=Path)
    parser.add_argument("--key-file", type=Path)
    parser.add_argument("--review", type=Path)
    parser.add_argument("--approved-usd", type=Decimal)
    args = parser.parse_args()
    if not __debug__:
        parser.error("The sealed comparison requires Python assertions enabled.")
    if args.mode == "score":
        score(args.out, args.review)
    else:
        if not args.tokenizer_dir:
            parser.error("--tokenizer-dir is required")
        bundle = prepare(args.tokenizer_dir)
        if args.mode == "prepare":
            if args.out.exists():
                parser.error("Use a new output path.")
            write(args.out, bundle)
        else:
            if args.approved_usd != APPROVAL_CEILING:
                parser.error("The recorded batch ceiling must first be approved.")
            if args.out.resolve() != LIVE or bundle != read(PREFLIGHT):
                parser.error("Use the single recorded batch and approved request packet.")
            execute(bundle, args.out, credential(args.key_file))
