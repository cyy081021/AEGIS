#!/usr/bin/env python3
"""Seal A05 candidates against the already generated B05 full-view receipts."""
import argparse
import json
from pathlib import Path

from context_capacity_a04 import raw_member, sha, size

PAIRS = {
    "exporter-observation": "export-native-final",
    "counter-known-observation": "counter-followup",
    "counter-variant-observation": "counter-followup-variant",
}


def prepare(b05, a04, compact):
    candidates = {(row["archive"], row["round"]): row for row in json.loads(compact.read_bytes())}
    paired = []
    for case, archive in PAIRS.items():
        baseline = json.loads((b05 / f"{case}.json").read_bytes())
        ledger = json.loads((a04 / f"{archive}.json").read_bytes())["invocation_ledgers"][1]
        candidate = candidates[archive, 2]
        old_request = baseline["request_body_utf8"]
        old_messages = raw_member(old_request, "messages")
        new_messages = candidate["a05_effective_messages_utf8"]
        assert sha(old_request) == baseline["request_sha256"]
        assert old_messages == ledger["effective_messages_utf8"]
        assert sha(new_messages) == candidate["a05_input_sha256"]
        old_wire = json.loads(old_request)
        new_request = old_request.replace(old_messages, new_messages, 1)
        new_wire = json.loads(new_request)
        for key in old_wire:
            if key != "messages":
                assert old_wire[key] == new_wire[key]
        old, new = old_wire["messages"], new_wire["messages"]
        state_idx = len(old) - len(ledger["source_refs"]) - 2
        assert old[:state_idx] == new[:state_idx] and old[state_idx + 1:] == new[state_idx + 1:]
        assert old[state_idx]["content"] != new[state_idx]["content"]
        assert json.loads(old[state_idx]["content"])["state_sha256"] == json.loads(new[state_idx]["content"])["state_sha256"]
        paired.append({
            "case": case, "archive": archive + ".json", "round": 2,
            "a04_request_sha256": sha(old_request), "a04_http_body_bytes": size(old_request),
            "a04_provider_response_sha256": baseline["response_sha256"],
            "a05_request_sha256": sha(new_request), "a05_http_body_bytes": size(new_request),
            "a04_messages_bytes": size(old_messages), "a05_messages_bytes": size(new_messages),
            "a05_request_body_utf8": new_request, "a05_status": "prepared_not_sent",
        })
    return {"mode": "request bytes paired offline, no provider calls",
            "b05_baseline": "5ea53f0", "new_generations": 0, "pairs": paired}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("b05", "a04", "compact", "out"):
        parser.add_argument("--" + field, type=Path, required=True)
    args = parser.parse_args()
    args.out.write_text(json.dumps(prepare(args.b05, args.a04, args.compact), ensure_ascii=False, indent=2) + "\n",
                        encoding="utf-8", newline="\n")
