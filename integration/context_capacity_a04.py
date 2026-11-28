#!/usr/bin/env python3
"""Recompute A03 capacity evidence from sealed invocations without dispatch."""
import hashlib
import json
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SEALED = ROOT / "docs/verification/context-state-a03"
DECODER = json.JSONDecoder()


def sha(raw):
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def size(raw):
    return len(raw.encode("utf-8"))


def raw_values(raw, start, close):
    # The archived body and effective array are compact Go JSON.
    while raw[start] != close:
        value, end = DECODER.raw_decode(raw, start)
        yield value, raw[start:end]
        if raw[end] == close:
            break
        assert raw[end] == ","
        start = end + 1


def raw_member(raw, wanted):
    offset = 1
    while raw[offset] != "}":
        key, end = DECODER.raw_decode(raw, offset)
        assert raw[end] == ":"
        _, after = DECODER.raw_decode(raw, end + 1)
        if key == wanted:
            return raw[end + 1:after]
        if raw[after] == "}":
            break
        assert raw[after] == ","
        offset = after + 1
    raise KeyError(wanted)


def classify(index, total, count, message):
    if index == 0:
        assert message["role"] == "system"
        return "system"
    if index == total - 1:
        return "current_question"
    if index == total - count - 2:
        assert json.loads(message["content"])["contract"] == "research-working-state@1"
        return "research_state"
    if index > total - count - 2:
        assert json.loads(message["content"])["citation_index"] > 0
        return "current_sources"
    return "working_history"


def audit():
    source = SEALED / "final-live-run.json"
    run = json.loads(source.read_bytes())
    manifest = run["manifest"]
    rows = []
    for ledger in run["ledgers"]:
        effective = ledger["effective_messages_utf8"]
        messages = ledger["effective_messages"]
        dispatch = ledger["provider_dispatch"]
        wire = dispatch["request_body_utf8"]
        body = json.loads(wire)
        receipt = dispatch["receipt"]
        capacity = ledger["capacity"]
        assert ledger["state"] == "succeeded" and ledger["capacity_status"] == "verified"
        assert capacity["count_mode"] == "cloud_message_bytes@1"
        assert dispatch["deployment"]["model"] == body["model"] == capacity["model"]
        assert capacity["contract_sha256"] == manifest["capacity_sha256"]
        assert capacity["max_input_bytes"] == dispatch["deployment"]["max_input_bytes"]
        assert size(effective) == capacity["input_bytes"] <= capacity["max_input_bytes"]
        assert sha(effective) == ledger["input_sha256"] == capacity["messages_sha256"]
        assert sha(wire) == dispatch["request_sha256"] == ledger["wire_request_sha256"]
        exact_wire_messages = raw_member(wire, "messages")
        assert exact_wire_messages == effective
        assert json.loads(effective) == messages == body["messages"]
        groups, repeated, exact = Counter(), Counter(), set()
        for index, (message, raw) in enumerate(raw_values(effective, 1, "]")):
            category = classify(index, len(messages), len(ledger["source_refs"]), message)
            groups[category] += size(raw)
            key = (message["role"], message["content"])
            if key in exact:
                repeated[category] += size(raw)
            exact.add(key)
        groups["array_framing"] = len(messages) + 1
        assert sum(groups.values()) == size(effective)
        rows.append({
            "invocation": ledger["id"], "capacity_status": ledger["capacity_status"],
            "message_bytes": size(effective), "http_body_bytes": size(wire),
            "body_envelope_bytes": size(wire) - size(exact_wire_messages),
            "message_limit": capacity["max_input_bytes"],
            "message_headroom": capacity["max_input_bytes"] - size(effective),
            "input_sha256": sha(effective), "http_body_sha256": sha(wire),
            "bytes_by_effective_message_category": dict(groups),
            "exact_duplicate_message_object_bytes_by_category": dict(repeated),
            "local_tokenizer_tokens_for_this_request": None,
            "provider_usage_status": receipt["usage_status"], "provider_usage": receipt["usage"],
            "provider_http_status": receipt["http_status"],
        })
    local_source = SEALED / "offline-inputs.json"
    local = json.loads(local_source.read_bytes())
    return {
        "source": source.name, "source_file_sha256": hashlib.sha256(source.read_bytes()).hexdigest(),
        "manifest": {key: manifest[key] for key in ("id", "version", "digest", "capacity_sha256")},
        "deployment": run["ledgers"][0]["provider_dispatch"]["deployment"],
        "rounds": rows, "new_provider_calls": 0,
        "separate_local_replay_not_cloud_estimates": {
            "source": local_source.name,
            "source_file_sha256": hashlib.sha256(local_source.read_bytes()).hexdigest(),
            "rounds": [{key: row["capacity"][key] for key in (
                "count_mode", "input_tokens", "context_window", "available_input_tokens",
                "remaining_tokens", "messages_sha256")}
                for row in local["invocation_ledgers"]],
        },
    }


if __name__ == "__main__":
    encoded = json.dumps(audit(), indent=2, ensure_ascii=False) + "\n"
    if len(sys.argv) == 2:
        Path(sys.argv[1]).write_text(encoded, encoding="utf-8", newline="\n")
    else:
        print(encoded, end="")
