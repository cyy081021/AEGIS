"""Prepare and score the sealed A01 message pair without running the exporter."""

import argparse
from datetime import datetime, timezone
from decimal import Decimal
import json
from pathlib import Path
import time
from urllib.request import Request

from acceptance import ROOT
from agent_local_model import local_server
from context_working_history_a01 import common_prefix, read
from core_c1_tokenizer import OPENER, sha, tokenized, write_contract


A01 = ROOT / "docs/verification/context-selector/a01-working-history"
SOURCE_KEYS = ("kind", "id", "version", "role", "representation", "range", "original_sha256",
               "excerpt_sha256", "content", "output", "lineage")
USAGE_FIELDS = ("input_tokens", "output_tokens", "reasoning_tokens", "cache_hit_input_tokens",
                "cache_write_input_tokens", "uncached_input_tokens")
LIMITS = (8192, 16384)
WINDOW, RESERVE, MARGIN = 8192, 700, 64
RATE_SNAPSHOT = {
    "gpt-6.2-sol": {"tier": "standard_short_30m", "source": "https://developers.openai.com/api/docs/pricing",
                    "usd_per_million": {"uncached_input_tokens": "2.00", "cache_hit_input_tokens": "0.10",
                                        "cache_write_input_tokens": "2.50", "output_tokens": "10.00"}},
    # The two sealed calls were off-peak. This snapshot is only used on those receipts.
    "deepseek-flash": {"tier": "off_peak", "source": "https://api-docs.deepseek.com/quick_start/pricing/?hl=en-GB",
                       "usd_per_million": {"uncached_input_tokens": "0.15", "cache_hit_input_tokens": "0.003",
                                           "output_tokens": "0.60"}},
}


def message_bytes(messages):
    raw = json.dumps(messages, ensure_ascii=False, separators=(",", ":"))
    # encoding/json defaults used by the Go input ledger and payload.
    for char in "<>&\u2028\u2029":
        raw = raw.replace(char, "\\u%04x" % ord(char))
    return raw.encode("utf-8")


def prepare():
    archive = read(A01 / "comparison.json")
    timeline = [r["conversation_turn"] for r in read(A01 / "timeline.json") if "conversation_turn" in r]
    rounds = []
    models = {}
    for i, row in enumerate(archive["series"]):
        original, work = row["original_messages"], row["working_messages"]
        work_ledger = timeline[i]["invocation"]
        assert message_bytes(work) == work_ledger["effective_messages_utf8"].encode("utf-8")
        assert sha(message_bytes(work)) == work_ledger["input_sha256"]
        assert len(message_bytes(original)) == row["serialized_message_bytes"]["original"]
        count = row["current_source_count"]
        pins = []
        remap = {}
        for full, projected in zip(original[-count-1:-1], work[-count-1:-1], strict=True):
            a, b = json.loads(full["content"]), json.loads(projected["content"])
            assert a["citation_index"] == b["citation_index"]
            assert all(a.get(k) == b.get(k) for k in SOURCE_KEYS)
            assert len(a["content"].encode()) == a["range"]["end"] - a["range"]["start"]
            assert sha(a["content"].encode()) == a["excerpt_sha256"]
            if a["name"] != b["name"]:
                assert a["output"]["role"] == b["output"]["role"] == "stdout"
                assert a["name"].startswith("stdout-") and b["name"].startswith("stdout-")
                remap[b["name"]] = a["name"]
            pins.append(a)
        aligned = []
        for msg in work:
            text = msg["content"]
            if msg["role"] == "user" and text.startswith('{"snapshot_ordinal":'):
                name = json.loads(text)["name"]
                if name in remap:
                    text = text.replace('"name":' + json.dumps(name), '"name":' + json.dumps(remap[name]), 1)
            aligned.append(dict(msg, content=text))
        assert original[-count-1:] == aligned[-count-1:] and original[0] == aligned[0]
        metrics = {}
        for arm, messages, tokens in (
            ("raw", original, row["tokens"]["original"]),
            ("working", work, row["tokens"]["working"]),
            ("working_same_names", aligned, row["tokens"]["working_aligned_names_counterfactual"]),
        ):
            raw = message_bytes(messages)
            metrics[arm] = {"messages_sha256": sha(raw), "serialized_messages_bytes": len(raw),
                            "local_tokens_a01": tokens, "cloud_byte_preflight": {
                                cap: {"remaining_bytes": cap-len(raw), "admissible": len(raw) <= cap} for cap in LIMITS}}
        if i < 2:
            assert aligned == original
        else:
            historical = archive["series"][i-1]["original_messages"]
            alias, _, prior = next(m["content"].partition("\n") for m in aligned
                                   if m["content"].startswith('{"history_to_current_citations":'))
            alias = json.loads(alias)
            assert alias["history_to_current_citations"] == {"1": 1, "2": 2}
            suffix = alias["same_suffix_as_current_question_bytes"]
            assert prior.encode() + original[-1]["content"].encode()[-suffix:] == historical[-1]["content"].encode()
            for old, current in alias["history_to_current_citations"].items():
                assert json.loads(historical[-4+int(old)]["content"]) == pins[current-1]
            assert row["historical_terminal"] == "unknown"
            models = {"raw": original, "working_same_names": aligned}
        rounds.append({"round": i+1, "variants": metrics, "current_pins": pins,
                       "template_token_prefix": row["token_prefix"]})
    return {"rounds": rounds, "paired_arms": models, "historical_terminal": "unknown",
            "original_4k_available_input_tokens": archive["available_input_tokens"], "new_executions": 0}


def baseline_receipts(directory):
    rows = []
    for name in ("live-openai-export", "live-deepseek-export", "live-deepseek-document"):
        case = read(directory / (name + ".json"))
        ledger = case["ledger"]
        dispatch = ledger["provider_dispatch"]
        wire = dispatch["request_body_utf8"]
        assert sha(wire.encode()) == dispatch["request_sha256"] == ledger["wire_request_sha256"]
        start = wire.index('"messages":') + len('"messages":')
        messages, end = json.JSONDecoder().raw_decode(wire, start)
        effective = wire[start:end].encode()
        assert messages == ledger["effective_messages"] and effective == ledger["effective_messages_utf8"].encode()
        assert sha(effective) == ledger["input_sha256"] == ledger["capacity"]["messages_sha256"]
        assert len(effective) == ledger["capacity"]["input_bytes"]
        receipt = dispatch.get("receipt") or {}
        usage = receipt.get("usage") or {}
        values = {field: usage.get(field) for field in USAGE_FIELDS} if receipt.get("usage_status") == "reported" else None
        if values and values["reasoning_tokens"] is not None:
            assert values["output_tokens"] >= values["reasoning_tokens"]
        invocation = next(row for row in case["conversation"]["invocations"] if row["id"] == ledger["id"])
        began = datetime.fromisoformat(invocation["created_at"])
        elapsed = (datetime.fromisoformat(invocation["finished_at"]) - began).total_seconds()
        rate = RATE_SNAPSHOT[ledger["model"]]
        utc = began.astimezone(timezone.utc)
        if rate["tier"] == "off_peak":
            assert utc.weekday() >= 5 or utc.hour not in (1, 2, 3, 6, 7, 8, 9)
        rows.append(dict(case=name, state=ledger["state"], model=ledger["model"], receipt_stage=receipt.get("stage"),
                         usage_status=receipt.get("usage_status"), usage=values,
                         request_sha256=dispatch["request_sha256"], messages_bytes=len(effective),
                         request_body_bytes=len(wire.encode()), created_at=invocation["created_at"],
                         app_elapsed_seconds=elapsed, rate_assumption=rate,
                         estimated_cost_usd=estimate_cost(values, rate["usd_per_million"]), actual_invoice_usd=None))
    return rows


def estimate_cost(usage, rates):
    if usage is None or any(usage.get(field) is None for field in rates):
        return None
    # Total generation already includes any reported reasoning.
    return str(sum(Decimal(value) * usage[field] for field, value in rates.items()) / 1_000_000)


def live_receipts(directory, pair):
    rate = RATE_SNAPSHOT["gpt-6.2-sol"]
    extended = dict(rate["usd_per_million"], cache_write_input_tokens="5.00")
    settings = []
    rows = []
    for arm, messages in pair["paired_arms"].items():
        intent = read(directory / f"{arm}.intent.json")
        result = read(directory / f"{arm}.result.json")
        wire = intent["request_body_utf8"]
        assert sha(wire.encode()) == intent["request_sha256"] == result["request_sha256"]
        start = wire.index('"messages":') + len('"messages":')
        decoded, end = json.JSONDecoder().raw_decode(wire, start)
        assert decoded == messages and wire[start:end].encode() == message_bytes(messages)
        assert sha(message_bytes(messages)) == intent["messages_sha256"]
        params = json.loads(wire)
        del params["messages"]
        settings.append((params, intent["model"], intent["result_contract"]))
        receipt = result.get("receipt") or {}
        envelope = json.loads(result["raw_envelope_utf8"]) if result["raw_envelope_utf8"] else {}
        returned = receipt.get("usage") or {}
        usage = {key: returned.get(key) for key in USAGE_FIELDS} if receipt.get("usage_status") == "reported" else None
        if usage and envelope.get("usage"):
            raw_usage = envelope["usage"]
            assert usage["input_tokens"] == raw_usage.get("prompt_tokens")
            assert usage["output_tokens"] == raw_usage.get("completion_tokens")
            details = raw_usage.get("prompt_tokens_details") or {}
            assert usage["cache_hit_input_tokens"] == details.get("cached_tokens")
            assert usage["cache_write_input_tokens"] == details.get("cache_write_tokens")
        rows.append({"arm":arm, "state":result["state"], "http_status":receipt.get("http_status"),
                     "request_id":receipt.get("request_id"), "request_sha256":intent["request_sha256"],
                     "receipt_stage":receipt.get("stage"), "usage_status":receipt.get("usage_status"),
                     "service_tier":envelope.get("service_tier"), "usage":usage,
                     "duration_seconds":result["duration_seconds"], "request_body_bytes":len(wire.encode()),
                     "estimated_standard_short_30m_usd":estimate_cost(usage, rate["usd_per_million"]),
                     "estimated_standard_short_12h_usd":estimate_cost(usage, extended),
                     "invoice_usd":None})
    assert settings[0] == settings[1]
    return {"source":rate["source"], "arms":rows, "settings":settings[0],
            "scope":"I01 direct Provider adapter replay of the sealed final turn, no full task invoice or runtime write"}


def local_pair(server, model, out, pair):
    # One bounded engineering generation per arm. Start a fresh process for
    # each arm so leftover local prompt cache cannot favor either arm.
    archived_turn = [row["conversation_turn"] for row in read(A01 / "timeline.json") if "conversation_turn" in row][-1]
    archived_payload = json.loads(archived_turn["wire"][0]["request_utf8"])
    assert archived_payload["max_tokens"] == RESERVE
    response_format = archived_payload["response_format"]
    result = {}
    for arm, messages in pair["paired_arms"].items():
        with local_server(server.resolve(), model.resolve(), context_window=WINDOW) as endpoint:
            contract = read(write_contract(out / f"{arm}.local-deployment.json", endpoint, server, model,
                                           reserve=RESERVE, margin=MARGIN, context_window=WINDOW))
            contract.pop("model_path")
            (out / f"{arm}.local-deployment.json").write_bytes(message_bytes(contract))
            _, tokens = tokenized(endpoint, messages)
            assert len(tokens) == pair["rounds"][-1]["variants"][arm]["local_tokens_a01"]
            assert len(tokens) + RESERVE + MARGIN <= WINDOW
            # Keep the archived current-citation grammar as actually rendered.
            payload = dict(archived_payload, messages=messages, seed=1729, cache_prompt=False)
            assert payload["response_format"] == response_format
            request = message_bytes(payload)
            (out / f"{arm}.local-request.json").write_bytes(request)
            start = time.monotonic()
            with OPENER.open(Request(endpoint, request, headers={"Content-Type":"application/json"}), timeout=90) as reply:
                raw = reply.read()
            elapsed = time.monotonic() - start
            (out / f"{arm}.local-response.json").write_bytes(raw)
            response = json.loads(raw)
            result[arm] = {"elapsed_seconds": elapsed, "exact_local_input_tokens": len(tokens),
                           "generated_usage": response.get("usage"), "finish_reason": response["choices"][0]["finish_reason"],
                           "outbound": "isolated native provider only", "external_fees_usd": 0}
    return result


def main(args):
    args.out.mkdir(parents=True, exist_ok=False)
    pair = prepare()
    for arm, messages in pair["paired_arms"].items():
        (args.out / f"{arm}.messages.json").write_bytes(message_bytes(messages))
    if args.b01_archive:
        pair["b01_historical_unpaired_receipts"] = baseline_receipts(args.b01_archive)
    if args.cloud_archive:
        pair["a02_replayed_provider_receipts"] = live_receipts(args.cloud_archive, pair)
    (args.out / "preflight.json").write_bytes(message_bytes(pair))
    if args.local:
        if not args.server or not args.model:
            raise ValueError("--local requires --server and --model")
        results = local_pair(args.server, args.model, args.out, pair)
        (args.out / "local-results.json").write_bytes(message_bytes(results))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--b01-archive", type=Path)
    parser.add_argument("--cloud-archive", type=Path)
    parser.add_argument("--local", action="store_true")
    parser.add_argument("--server", type=Path)
    parser.add_argument("--model", type=Path)
    main(parser.parse_args())
