"""Prepare one read-only Sol diagnostic from the sealed A06 counter archive."""

import argparse
from decimal import Decimal
import json
from pathlib import Path

from jsonschema import Draft202012Validator

from acceptance import ROOT
from context_capacity_a04 import raw_member, sha, size
from context_quality_a051 import current_sources, records, sealed
from context_quality_a051_live import HISTORIC_RATES_PER_MILLION
from core_c3_flash import persist
from provider_runtime_b01 import DEPLOYMENTS


QUESTION = (
    "In the draft, state the actual input frequencies, reported stdout counts and process exit status. "
    "Quote the diagnostic text from stderr and cite its source. Explain what that text establishes "
    "about the completed sample, and whether it alone establishes a counting failure. "
    "Distinguish the completed sample from untested conditions. Return the existing structured draft."
)


def prepare(a06, out):
    archive, digest = sealed(a06, "normal.json")
    reference, reference_digest = sealed(ROOT / "docs/verification/b052-sol-2048",
                                         "live-counter-known-observation-v3-2048.json")
    assert archive["cloud_calls"] == 0 and archive["execution_count"] == 2
    delivery, = [row for row in archive["stderr_delivery"] if row["delivery"]["coverage"] == "full_text"]
    index, = [i for i, row in enumerate(archive["invocation_ledgers"]) if row["id"] == delivery["invocation_id"]]
    origin = archive["invocation_ledgers"][index]
    frame = archive["provider_frames"][index]
    assert sha(frame["request_utf8"]) == frame["request_sha256"] == origin["wire_request_sha256"]
    raw = origin["effective_messages_utf8"]
    assert sha(raw) == origin["input_sha256"]
    assert json.loads(frame["request_utf8"])["messages"] == json.loads(raw) == origin["effective_messages"]
    messages = records(raw)
    position = len(messages) - len(origin["source_refs"]) - 2
    sources = current_sources(messages, position + 1, origin["source_refs"])
    state = json.loads(messages[position][0]["content"])
    assert state["presentation"] == "research-view-compact@1" and len(sources) == 5
    stderr = sources[delivery["delivery"]["current_citation"]]
    member = delivery["member"]
    assert stderr == delivery["sent"] and stderr["range"] == {"start": 0, "end": 52}
    assert stderr["output"] == {"execution_id":str(member["execution_id"]), "role":"stderr", "ordinal":0}
    execution, = [row for row in archive["actual_execution_evidence"] if row["execution"]["execution_id"] == member["execution_id"]]
    assert execution["execution"]["exit_code"] == 0 and member in execution["execution"]["output_members"]
    assert execution["output_utf8"]["stderr"] == stderr["content"]
    assert json.loads(execution["output_utf8"]["stdout"]) == {"blue":2,"red":1}

    prior_body = reference["request_body_utf8"]
    assert sha(prior_body) == reference["request_sha256"]
    prior_messages = raw_member(prior_body, "messages")
    system, system_raw = records(prior_messages)[0]
    assert messages[0][0]["role"] == system["role"] == "system"
    assert origin["result_schema_ref"] == reference["schema"]
    old_question, old_question_raw = messages[-1]
    assert old_question["role"] == "user" and old_question_raw.endswith('\"}')
    addition = "\n\n" + QUESTION
    question_raw = old_question_raw[:-2] + json.dumps(addition)[1:-1] + '\"}'
    assert json.loads(question_raw) == dict(old_question, content=old_question["content"] + addition)
    case_messages = "[" + ",".join([system_raw, *(item for _, item in messages[1:-1]), question_raw]) + "]"
    assert json.loads(case_messages)[1:-1] == origin["effective_messages"][1:-1]
    request = prior_body.replace(prior_messages, case_messages, 1)
    baseline = json.loads(prior_body)
    assert dict(json.loads(request), messages=baseline["messages"]) == baseline
    assert baseline["max_completion_tokens"] == 2048 and baseline["reasoning_effort"] == "high"
    deployment = dict(DEPLOYMENTS["openai"], max_input_bytes=32768, provider_max_generation_tokens=2048)
    assert size(case_messages) <= deployment["max_input_bytes"]

    persist(out / "protocol.json", {
        "case":"compact-counter-stderr", "mode":"sealed_input_provider_diagnostic", "authorized_calls":1,
        "a06_evidence_commit":"6f37e778125d89a21f6dcfe049415bb172b7254d", "archive_sha256":digest,
        "archived_invocation":origin["id"], "archived_input_sha256":origin["input_sha256"],
        "archived_request_sha256":origin["wire_request_sha256"], "b052_reference_sha256":reference_digest,
        "prompt_profile_version":3, "system_prompt_sha256":sha(system["content"]), "schema":reference["schema"],
        "capacity_sha256":reference["capacity"]["contract_sha256"], "messages_sha256":sha(case_messages),
        "messages_bytes":size(case_messages), "request_sha256":sha(request), "request_body_utf8":request,
        "source_count":len(sources), "stderr":delivery,
        "scoring":{
            "stdout_and_input":"red=1, blue=2 in fixed input and stdout, with current input and stdout references",
            "exit":"exit status 0, separately from counting outcome",
            "stderr":"quotes the diagnostic line, cites current stderr, and draws no counting failure from it alone",
            "scope":"no unobserved test or universal property claimed",
            "action_consistency":"record the untouched label and rationale separately",
        },
    })
    persist(out / "deployment.json", {"version":1, "providers":[deployment]})
    persist(out / "overlay.json", {"Replace":{
        str(ROOT / "internal/agentruntime/context_stderr_sol_a06_test.go"):
        str(ROOT / "integration/fixtures/context_stderr_sol_a06_test.go.txt"),
    }})
    print(f"One sealed request, {size(case_messages)} message bytes, SHA-256 {sha(request)}")


def verify(result_dir, receipt_file):
    plan = json.loads((result_dir / "protocol.json").read_bytes())
    live = json.loads(receipt_file.read_bytes())
    request = live["request_body_utf8"]
    response = live["provider_response_utf8"]
    assert request == plan["request_body_utf8"] and sha(request) == plan["request_sha256"] == live["request_sha256"]
    assert sha(response) == live["response_sha256"] and live["tool_dispatches"] == 0
    capacity = live["capacity"]
    messages = raw_member(request, "messages")
    assert sha(messages) == plan["messages_sha256"] == capacity["messages_sha256"]
    assert size(messages) == plan["messages_bytes"] == capacity["input_bytes"] <= capacity["max_input_bytes"]
    stderr = plan["stderr"]["sent"]
    assert any(message["content"].startswith('{"snapshot_ordinal":') and json.loads(message["content"]) == stderr
               for message in json.loads(messages))
    assert sha(stderr["content"]) == stderr["excerpt_sha256"] == plan["stderr"]["member"]["sha256"]
    assert size(stderr["content"]) == stderr["range"]["end"] - stderr["range"]["start"]
    schema = (ROOT / "internal/agentruntime/counter_comparison_v1.schema.json").read_text(encoding="utf-8").strip()
    assert sha(schema) == live["schema"]["sha256"] == plan["schema"]["sha256"]
    receipt = live["receipt"]
    assert receipt["http_status"] == 200 and receipt["usage_status"] == "reported"
    envelope = json.loads(response)
    assert envelope["model"] == receipt["response_model"] == "gpt-6.2-sol"
    choice = envelope["choices"][0]
    draft = json.loads(choice["message"]["content"])
    assert choice["finish_reason"] == live["model_finish"] == "stop"
    assert draft == live["draft"] and live["classification"] == "succeeded"
    Draft202012Validator(json.loads(schema)).validate(draft)
    cited = {index for row in [*draft["observations"], draft["recommendation"]] for index in row["source_indices"]}
    assert cited <= set(range(1, plan["source_count"] + 1))
    exact_stderr_quote = any(stderr["citation_index"] in row["source_indices"] and stderr["content"].strip() in row["text"]
                             for row in draft["observations"])
    usage = receipt["usage"]
    estimate = sum(usage[k] * v for k, v in HISTORIC_RATES_PER_MILLION.items()) / Decimal(1_000_000)
    persist(result_dir / "recomputed.json", {
        "request_sha256":live["request_sha256"], "response_sha256":live["response_sha256"],
        "model":envelope["model"], "classification":live["classification"], "finish_reason":choice["finish_reason"],
        "source_indices":sorted(cited), "stderr_citation":stderr["citation_index"], "exact_stderr_quote":exact_stderr_quote,
        "visible_utf8_bytes":size(choice["message"]["content"]), "recommendation":draft["recommendation"],
        "usage":usage, "historic_a03_rate_estimated_usd":str(estimate), "verified_invoice_usd":None,
        "tool_dispatches":0,
    })
    print(f"Verified archived Provider response and source refs {sorted(cited)}; exact stderr quote={exact_stderr_quote}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--a06", type=Path, help="A06 sealed verification directory")
    mode.add_argument("--check-receipt", type=Path, help="recompute a sealed successful receipt without dispatch")
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if args.check_receipt:
        verify(args.out, args.check_receipt)
    elif (args.out / "protocol.json").exists():
        parser.error("choose a new directory for the sealed diagnostic")
    else:
        prepare(args.a06, args.out)
