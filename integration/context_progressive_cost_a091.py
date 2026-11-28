"""Reconcile A09's archived effective-message bytes without replaying the requests."""

import argparse
from collections import Counter
from hashlib import sha256
import json
from pathlib import Path


def size(text):
    return len(text.encode())


def compact(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def projection_bytes(content, buckets, scope):
    payload = json.loads(content)
    assert payload["mode"] == "confirmed-ranges@1"
    residual = size(content)
    for key, kind in (("candidates", "catalog_and_provenance"), ("tool_result", "confirm_receipt")):
        if key in payload:
            field = compact(key) + ":" + compact(payload[key])
            assert field in content, (scope, key)
            buckets[f"{scope}_{kind}"] += size(field)
            residual -= size(field)
    assert residual >= 0
    buckets[f"{scope}_task_budget_and_other_projection"] += residual


def analyze(ledger):
    buckets = Counter()
    messages = ledger["effective_messages"]
    for index, message in enumerate(messages):
        role, content = message["role"], message["content"]
        if role == "system":
            buckets["system"] += size(content)
        elif role == "assistant":
            buckets["prior_model_reply"] += size(content)
        elif index == len(messages) - 1:
            projection_bytes(content, buckets, "current")
        else:
            assert role == "user"
            first, _, remainder = content.partition("\n")
            parsed = json.loads(first)
            if "history_to_current_citations" in parsed:
                buckets["history_citation_alias"] += size(first) + 1
                projection_bytes(remainder, buckets, "history")
            else:
                assert parsed["source_scope"] == "current"
                raw = size(parsed["content"])
                buckets["current_source_body"] += raw
                buckets["current_source_wrapper"] += size(content) - raw
    counted = sum(buckets.values())
    wire = ledger["effective_messages_utf8"]
    assert size(wire) >= counted
    assert counted == sum(size(m["content"]) for m in messages)
    assert sha256(wire.encode()).hexdigest() == ledger["input_sha256"]
    buckets["message_framing_and_json_escaping"] = size(wire) - counted
    return dict(invocation_id=ledger["id"], effective_message_bytes=size(wire),
                input_tokens=ledger["capacity"]["input_tokens"], input_sha256=ledger["input_sha256"],
                component_bytes=dict(buckets))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    raw = args.archive.read_bytes()
    archive = json.loads(raw)
    rounds = [analyze(row["ledger"]) for row in [archive["initial"], *archive["advances"]]]
    counts = [0, *(row["measurement"]["new_approved_excerpt_bytes"] for row in archive["advances"])]
    prior = Counter()
    for row, raw_added in zip(rounds, counts, strict=True):
        current = Counter(row["component_bytes"])
        keys = current.keys() | prior.keys()
        row["delta_from_prior_round"] = {key: current[key] - prior[key] for key in sorted(keys)}
        row["new_confirmed_body_bytes"] = raw_added
        prior = current
    result = {"archive_sha256": sha256(raw).hexdigest(),
              "scope": "Exact UTF-8 message JSON. Field bytes exclude the surrounding comma. No replay.",
              "rounds": rounds}
    args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
