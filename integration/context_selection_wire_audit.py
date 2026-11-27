#!/usr/bin/env python3
"""Independently audit the official Context Selector wire and sealed source coverage."""
import argparse
from collections import Counter, defaultdict
from decimal import Decimal
import gzip
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
FIXTURES = ROOT / "integration/fixtures"
HOLDOUT = FIXTURES / "context_selection_holdout"
SEAL_PATH = HOLDOUT / "PROTOCOL_SEAL.json"


def read(path):
    data = path.read_bytes()
    return json.loads(gzip.decompress(data) if path.suffix == ".gz" else data)


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def covers(passage, first, last):
    return passage is not None and passage[0] <= first < last <= passage[1]


def in_scope(document, scope):
    mode = scope["mode"]
    if mode == "all":
        return True
    if mode in ("current", "historical"):
        return document["current"] == (mode == "current")
    assert mode in ("edition", "compare"), mode
    return document["edition"].casefold() in {value.casefold() for value in scope["editions"]}


def fixtures(phase):
    if phase == "holdout":
        public = read(HOLDOUT / "public.json")
        return public["questions"], public["documents"], read(HOLDOUT / "gold.json")
    folder = FIXTURES / "core_c_final_holdout"
    return read(folder / "questions.json"), read(folder / "documents.json"), read(folder / "gold.json")


def check_wire(run, key, case):
    receipt = read(run / "remote" / f"{key}.receipt.json")
    intent = read(run / "remote" / f"{key}.intent.json")
    assert receipt["intent"] == intent and intent["id"] == key
    sent = intent["sent"]
    encoded = json.dumps(sent, separators=(",", ":"), ensure_ascii=False).encode("utf-8")
    assert intent["digest"] == sha256(encoded)
    assert sent["model"] == "deepseek-flash" and sent["thinking"] == {"type": "disabled"}
    assert sent["temperature"] == 0 and sent["response_format"] == {"type": "json_object"}
    assert sent["max_tokens"] == 700 and intent["reserved_prompt_tokens"] <= 3648

    [frame] = case["wire"]
    invocation = case["invocation"]
    go_request = json.loads(frame["request_utf8"])
    assert sha256(frame["request_utf8"].encode("utf-8")) == frame["request_sha256"]
    assert frame["request_sha256"] == invocation["wire_request_sha256"]
    assert go_request["messages"] == invocation["effective_messages"]
    assert go_request["model"] == "aegis-synthetic"
    assert go_request["response_format"]["type"] == "json_schema"
    assert go_request["response_format"]["json_schema"]["strict"] is True
    assert {k: v for k, v in go_request.items() if k not in ("model", "response_format")} == {
        k: v for k, v in sent.items() if k not in ("model", "response_format", "thinking")
    }

    response = receipt["response"]
    assert receipt["state"] in ("model_response", "refused", "length") and response["http"] == 200
    official = json.loads(response["response_utf8"])
    assert official == response["response"] and official["model"] == sent["model"]
    go_response = json.loads(frame["response_utf8"])
    expected = {k: v for k, v in official.items() if k != "usage"}
    expected["model"] = go_request["model"]
    assert go_response == expected and invocation["raw_result"] == frame["response_utf8"]
    output_sha = sha256(frame["response_utf8"].encode("utf-8"))
    assert output_sha == invocation["raw_result_sha256"] == invocation["output_receipt"]["sha256"]
    usage = official["usage"]
    assert 0 < usage["prompt_tokens"] <= intent["reserved_prompt_tokens"]
    assert 0 <= usage["completion_tokens"] <= sent["max_tokens"]
    assert usage["total_tokens"] == usage["prompt_tokens"] + usage["completion_tokens"]
    assert usage["prompt_tokens"] == usage["prompt_cache_hit_tokens"] + usage["prompt_cache_miss_tokens"]
    return sent["messages"], usage


def verify_passages(case, question, documents, messages):
    projection = json.loads(messages[-1]["content"])
    assert projection["question"] == question["query"]
    assert projection["explicit_version_scope"] == question["scope"]
    assert projection["candidate_set_sha256"] == case["selection"]["candidate_set_sha256"]
    assert all(message["role"] == "user" for message in messages[1:])
    passages = [json.loads(message["content"]) for message in messages[1:-1]]
    assert [value["role"] for value in passages] == [
        value["span_handle"] for value in projection["presented_spans"]
    ]
    candidates = {
        str(row["material_id"]): row for row in case["search"]["items"] if row.get("candidate_rank")
    }
    supplied = {}
    for passage in passages:
        material = case["catalog"][passage["id"]]
        candidate = candidates[passage["id"]]
        key = material["key"]
        document = documents[key]
        assert document["project"] == question["project"] and in_scope(document, question["scope"])
        assert document["title"] == passage["name"]
        assert document["edition"] == material["edition"] == candidate["edition"]
        assert passage["kind"] == "material" and passage["version"] == 1
        body = document["body"].encode("utf-8")
        assert len(body) == passage["original_byte_length"]
        digest = sha256(body)
        assert digest == material["sha"] == candidate["sha256"] == passage["original_sha256"]
        first, last = passage["range"]["start"], passage["range"]["end"]
        assert (first, last) == (candidate["range_start"], candidate["range_end"])
        excerpt = passage["content"].encode("utf-8")
        assert 0 <= first < last <= len(body) and body[first:last] == excerpt
        assert sha256(excerpt) == passage["excerpt_sha256"]
        assert key not in supplied, (case["id"], key)
        supplied[key] = first, last
    return supplied


def fact_spans(fact, phase, documents):
    if phase == "holdout":
        return ((span["document"], span["start"], span["end"]) for span in fact["spans"])
    return ((key, 0, len(documents[key]["body"].encode("utf-8"))) for key in fact["sources"])


def qualified_counts(phase, label, documents, supplied):
    necessary = set(label["required"])
    facts = label["facts"]
    return Counter(
        cases=1,
        passages=len(supplied),
        canonical_sources_expected=len(necessary),
        canonical_sources_present=len(necessary & supplied.keys()),
        facts_expected=len(facts),
        facts_present=sum(
            all(covers(supplied.get(key), first, last)
                for key, first, last in fact_spans(fact, phase, documents))
            for fact in facts
        ),
    )


def evaluate(run):
    seal = read(SEAL_PATH)
    for name, digest in seal["files"].items():
        assert sha256((ROOT / name).read_bytes()) == digest, name
    environment = read(run / "environment.json")
    assert environment["seal"] == seal and environment["mode"] == "flash"
    complete = read(run / "complete.json")
    assert complete["mode"] == "flash"
    cohort = defaultdict(Counter)
    metered = Counter()
    question_counts = {}
    case_keys = set()
    for phase in ("history", "holdout"):
        questions, docs, gold = fixtures(phase)
        documents = {document["key"]: document for document in docs}
        assert len(questions) == seal["datasets"][phase]
        for question in questions:
            qid = question["id"]
            key = f"{phase}-{qid}"
            assert key not in case_keys
            case_keys.add(key)
            case = read(run / "cases" / f"{key}.json.gz")
            assert case["phase"] == phase and case["id"] == qid and case["q"] == question
            messages, usage = check_wire(run, key, case)
            metered.update({name: usage[name] for name in (
                "prompt_tokens", "completion_tokens", "total_tokens",
                "prompt_cache_hit_tokens", "prompt_cache_miss_tokens",
            )})
            supplied = verify_passages(case, question, documents, messages)
            counts = qualified_counts(phase, gold[qid], documents, supplied)
            cohort[f"{phase}/overall"].update(counts)
            cohort[f"{phase}/{question['language']}"].update(counts)
            question_counts[key] = {**counts, "selection_state": case["selection"]["status"]}

    for directory, suffix in (("cases", ".json.gz"), ("remote", ".intent.json"), ("remote", ".receipt.json")):
        files = {path.name.removesuffix(suffix) for path in (run / directory).glob(f"*{suffix}")}
        assert files == case_keys, (directory, suffix, sorted(case_keys ^ files))
    assert len(case_keys) == complete["upstream_calls"] == sum(seal["datasets"].values())
    assert len(case_keys) <= 160
    cost_ceiling = ((Decimal("0.30") * metered["prompt_tokens"]
                    + Decimal("1.20") * metered["completion_tokens"]) / 1_000_000)
    assert cost_ceiling <= Decimal("0.34")
    return {
        "protocol": seal["version"],
        "protocol_seal_sha256": sha256(SEAL_PATH.read_bytes()),
        "scope": "Official sent Selector messages only. Presence does not establish model comprehension or target-context publication.",
        "history_fact_basis": "whole source document proxy",
        "holdout_fact_basis": "sealed half-open UTF-8 spans",
        "cases_verified": len(case_keys),
        "metered_tokens": metered,
        "uncached_estimate_usd": str(cost_ceiling),
        "cohorts": cohort,
        "questions": question_counts,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--raw", required=True, type=Path)
    args = parser.parse_args()
    assert __debug__, "Run the audit without Python optimization."
    print(json.dumps(evaluate(args.raw), ensure_ascii=False, indent=2, sort_keys=True))
