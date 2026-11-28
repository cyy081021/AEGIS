#!/usr/bin/env python3
"""Recompute the two approved receipts from sealed bytes, with no Provider call."""
import argparse
from decimal import Decimal
import json
from pathlib import Path

from jsonschema import Draft202012Validator

from context_capacity_a04 import sha, size

ROOT = Path(__file__).resolve().parents[1]
PREFLIGHT = ROOT / "docs/verification/context-quality-a051/preflight.json"
SCHEMAS = {
    "export-field-check": "export_field_check_v1.schema.json",
    "counter-comparison": "counter_comparison_v1.schema.json",
}
HISTORIC_RATES_PER_MILLION = {
    "cache_hit_input_tokens": Decimal("0.10"),
    "cache_write_input_tokens": Decimal("2.50"),
    "uncached_input_tokens": Decimal("2.00"),
    "output_tokens": Decimal("10.00"),
}


def inspect(pair, archive):
    name = pair["case"]
    rec = json.loads((archive / f"live-{name}.json").read_bytes())
    expected = pair["compact"]
    assert rec["case"] == name and rec["tool_dispatches"] == 0
    body = rec["request_body_utf8"]
    assert body == expected["request_body_utf8"]
    assert sha(body) == expected["request_sha256"] == rec["request_sha256"]
    assert size(body) == expected["http_body_bytes"]
    assert rec["result_contract"] == pair["result_contract"]
    response = rec["provider_response_utf8"]
    assert sha(response) == rec["response_sha256"]
    compact_ledger = rec["receipt"]
    assert compact_ledger["http_status"] == 200 and compact_ledger["stage"] == "response_received"
    assert compact_ledger["usage_status"] == "reported"
    envelope = json.loads(response)
    result = envelope["choices"][0]
    assert result["finish_reason"] == rec["model_finish"] == "stop"
    assert envelope["model"] == compact_ledger["response_model"] == "gpt-6.2-sol"
    raw_draft = result["message"]["content"]
    draft = json.loads(raw_draft)
    pin = rec["result_contract"]
    schema = (ROOT / "internal/agentruntime" / SCHEMAS[pin["key"]]).read_bytes().strip()
    assert sha(schema.decode("utf-8")) == pin["sha256"]
    Draft202012Validator(json.loads(schema)).validate(draft)
    assert rec["classification"] == "succeeded"
    evidence = {row["citation_index"]: row for row in pair["current_evidence"]}
    for item in [*draft["observations"], draft["recommendation"]]:
        assert all(i in evidence for i in item["source_indices"])
    usage = compact_ledger["usage"]
    baseline = pair["full"]
    return {
        "case": name, "prompt_version": pair["prompt_version"], "request_sha256": sha(body),
        "response_sha256": sha(response), "model": envelope["model"],
        "full_input_tokens": baseline["usage"]["input_tokens"], "compact_input_tokens": usage["input_tokens"],
        "full_output_tokens": baseline["usage"]["output_tokens"], "compact_output_tokens": usage["output_tokens"],
        "full_classification": baseline["archived_classification"], "compact_classification": rec["classification"],
        "judgment": draft["judgment"], "action": draft["recommendation"]["action"],
        "current_source_refs": [row["source_indices"] for row in draft["observations"]],
        "elapsed_seconds": rec["elapsed_seconds"], "usage": usage,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    plan = json.loads(PREFLIGHT.read_bytes())
    cases = [inspect(pair, args.archive) for pair in plan["pairs"]]
    totals = {field: sum(row["usage"][field] for row in cases) for field in cases[0]["usage"]}
    estimated_cost = sum(totals[field] * rate for field, rate in HISTORIC_RATES_PER_MILLION.items()) / 1_000_000
    audit = {"model_calls": len(cases), "full_view_replays": 0, "tool_dispatches": 0, "cases": cases,
             "compact_usage": totals, "historic_a03_rate_estimated_usd": str(estimated_cost), "verified_invoice_usd": None}
    args.out.write_bytes((json.dumps(audit, ensure_ascii=False, indent=2) + "\n").encode())
    for row in cases:
        print(row["case"], row["compact_classification"], row["full_input_tokens"], "->",
              row["compact_input_tokens"], row["judgment"], row["action"])


if __name__ == "__main__":
    main()
