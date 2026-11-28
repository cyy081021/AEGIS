
"""Independently reconcile the saved real Track-C02 request, result and consumption."""
import argparse
import hashlib
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent


def sha(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def verify(path):
    suite = json.loads((HERE / "fixtures/track_c02/acceptance.json").read_bytes())
    doc = json.loads(path.read_bytes())
    assert doc["phase"] == "real" and doc["completed"] and doc["external_generations"] == 0
    assert len(doc["actual_requests"]) == 1 and doc["actual_requests"][0]["mode"] == "native"
    trace = doc["trace"]
    wire = trace["wire"]
    ledger = trace["ledger"]
    assert wire["request_sha256"] == ledger["wire_request_sha256"] == sha(wire["request_utf8"])
    messages = json.loads(wire["request_utf8"])["messages"]
    assert messages == json.loads(ledger["effective_messages_utf8"])
    assert ledger["input_sha256"] == sha(ledger["effective_messages_utf8"])
    sources = [json.loads(entry["content"]) for entry in messages[-3:-1]]
    checks = []
    for i, (source, name, role) in enumerate(zip(sources, ("reference", "mismatch"), ("reference", "observed"), strict=True),1):
        content = suite["data"][name]
        assert (source["snapshot_ordinal"], source["citation_index"], source["role"], source["version"]) == (i,i,role,1)
        assert source["content"] == content and source["range"] == dict(start=0,end=len(content.encode()))
        assert source["excerpt_sha256"] == source["original_sha256"] == sha(content)
        checks.append({"position":i,"role":role,"id":source["id"],"version":source["version"],
                       "range":source["range"],"sha256":source["excerpt_sha256"]})
    provider = json.loads(wire["response_utf8"])
    draft = json.loads(provider["choices"][0]["message"]["content"])
    archive = trace["private"]["archive_checkpoint_outputs"]["archive"]
    reference = archive["result_ref"]
    assert (archive["summary"], archive["citations"]) == (draft["summary"], draft["citations"])
    assert [row["outputs"]["archive"] for row in trace["checkpoints"] if row["step_key"] == "record"] == [archive]
    assert [row["outputs"]["result"] for row in trace["checkpoints"] if row["step_key"] == "analyze"] == [reference]
    assert reference["invocation_id"] == str(ledger["id"]) and reference["attempt"] == 1
    assert reference["actual_input_sha256"] == ledger["input_sha256"]
    assert reference["context_sha256"] == ledger["context_snapshot_digest"]
    count = ledger["capacity"]
    reported = provider["usage"]
    assert count["count_mode"] == "exact" and count["input_tokens"] == reported["prompt_tokens"]
    assert count["input_tokens"] + count["output_reserve"] + count["safety_margin"] <= count["context_window"]
    return {"result":"PASS wire, sources, validated result and downstream checkpoint reconciliation",
            "source_checks":checks,"draft":draft,"prompt_tokens":reported["prompt_tokens"],
            "output_tokens":reported["completion_tokens"],"finish":provider["choices"][0]["finish_reason"]}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("receipt", type=Path)
    args=parser.parse_args()
    print(json.dumps(verify(args.receipt),ensure_ascii=False,indent=2))
