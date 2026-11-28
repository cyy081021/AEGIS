"""Read-only audit of archived B04 replies and the B05 observation freeze.

Arguments: frozen worktree, historical Sol work directory, B05 working evidence,
and destination. This tool uses no Provider credentials or network operations.
"""
from hashlib import sha256
import json
from pathlib import Path
import re
import sys

from jsonschema import Draft202012Validator

frozen, historical, prior_b05, output = (Path(arg) for arg in sys.argv[1:])
sensitive = re.compile(rb"(?:sk-[A-Za-z0-9_-]{20,}|Bearer\s+[A-Za-z0-9_-]{20,})")


def read(p):
    return json.loads(p.read_text(encoding="utf-8"))


def digest(raw):
    return sha256(raw.encode("utf-8")).hexdigest()


def write(p, value):
    data = (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode()
    assert sensitive.search(data) is None, p.name
    p.write_bytes(data)


def archived_case(label, source, validator):
    record = read(historical / source)
    invocation, = record["ledger"]
    dispatch = invocation["provider_dispatch"]
    assert invocation["state"] == "invalid_output" and record["execution_count"] == 0
    assert dispatch["receipt"]["http_status"] == 200
    assert record["same_first_prompt_as_qwen_except_run_fields"]
    request = dispatch["request_body_utf8"]
    assert digest(request) == dispatch["request_sha256"] == invocation["wire_request_sha256"]
    wire = json.loads(request)
    messages = wire["messages"]
    prompt = "\n".join(m["content"] for m in messages)
    assert wire["model"] == "gpt-6.2-sol" and wire["reasoning_effort"] == "high"
    assert wire["response_format"] == {"type": "json_object"}
    assert not re.search(r"\b360\b|maxLength|schema\s*:", prompt, re.I)
    assert wire["max_completion_tokens"] == 700 and wire["store"] is False
    assert "compare_reference and compare_boundary run their already pinned input artifacts" in prompt
    assert "Finish with a scoped result, or request_evidence and describe a concrete gap." in prompt
    state = json.loads(messages[1]["content"])
    plan = record["terminal"]["plan"]
    assert len(invocation["source_refs"]) == 1
    source_record = json.loads(messages[2]["content"])
    assert source_record["role"] == "objective" and source_record["citation_index"] == 1
    assert digest(source_record["content"]) == source_record["excerpt_sha256"]
    assert not state["observations"] and not state["experiments"]
    assert {cap["record"]["id"] for cap in state["available_capabilities"]} == {"b-counter", "b-elf-structure"}
    for binding in plan["counter_inputs"].values():
        assert binding["sha256"] in prompt and binding["role"] == "fixture-input"
    operands = [v["text"] for v in state["applicable_versions"] if v["text"].startswith("fixture-input ")]
    assert len(operands) == 2
    round_state = json.loads(messages[-1]["content"].split("State and constraints: ",1)[1])
    assert not round_state["completed_controls"] and round_state["executions_remaining"] == 2
    response, = record["provider_archives"]
    assert digest(response) == invocation["output_receipt"]["sha256"]
    choice, = json.loads(response)["choices"]
    assert choice["finish_reason"] == "stop" and not choice["message"].get("refusal")
    draft = json.loads(choice["message"]["content"])
    rec = draft["recommendation"]
    assert rec["action"] == "request_evidence" and "compare_boundary" in rec["rationale"]
    errors = [{"field":".".join(str(i) for i in e.path), "validator":e.validator,
               "limit":e.validator_value} for e in validator.iter_errors(draft)]
    assert errors == [{"field":"recommendation.rationale", "validator":"maxLength", "limit":360}]
    write(output/(label+"-wire.json"), {
        "request_body_utf8":request, "request_sha256":digest(request),
        "provider_response_utf8":response, "provider_response_sha256":digest(response),
        "provider_receipt":dispatch["receipt"],
    })
    return {
        "case":label,"formal_result":invocation["state"],"rationale_code_points":len(rec["rationale"]),
        "schema_errors":errors,"length_limit_in_wire":False,"finish_reason":choice["finish_reason"],
        "action":rec["action"],"action_named_in_rationale":"compare_boundary","judgment":draft["judgment"],
        "archived_exact_source_count":len(invocation["source_refs"]),"sources_present":["objective"],
        "exact_input_or_stdout_delivered":False,"pinned_operand_digests_delivered":True,
        "available_capabilities":state["available_capabilities"],"recorded_execution_count":record["execution_count"],
    }


def verify_observations():
    protocol = read(prior_b05/"protocol.json")
    assert protocol["baseline"] == "8b2373497a5dc392833a6336cbc7e0b91325d148"
    assert len(protocol["cases"]) == 3
    result = []
    for case in protocol["cases"]:
        archived = frozen / case["archive"]
        assert sha256(archived.read_bytes()).hexdigest() == case["archive_sha256"]
        local = read(archived)
        ledger = local["invocation_ledgers"][1]
        assert ledger["effective_messages_utf8"] == case["messages_utf8"]
        pre = read(prior_b05/("preflight-"+case["id"]+".json"))
        assert digest(pre["request_body_utf8"]) == pre["request_sha256"]
        wire = json.loads(pre["request_body_utf8"])
        assert wire["messages"] == json.loads(case["messages_utf8"])
        assert digest(case["messages_utf8"]) == case["messages_sha256"] == pre["capacity"]["messages_sha256"]
        assert pre["capacity"]["input_bytes"] == len(case["messages_utf8"].encode())
        result.append({"case":case["id"],"effective_messages_sha256":case["messages_sha256"],
                       "preflight_request_sha256":pre["request_sha256"],"bytes":pre["capacity"]["input_bytes"],
                       "available_bytes":pre["capacity"]["max_input_bytes"],"read_only_check":"pass"})
    rejected = read(prior_b05/"live-exporter-observation.json")
    classification = json.loads(rejected["provider_response_utf8"])["error"]["code"]
    assert rejected["receipt"]["http_status"] == 401 and classification == "invalid_api_key"
    assert rejected["receipt"]["usage_status"] == "missing" and rejected["draft"] is None
    for name, previous in (("exporter-observation","401/invalid_api_key"),
                           ("counter-known-observation","not_dispatched"),
                           ("counter-variant-observation","not_dispatched")):
        row = next(r for r in result if r["case"] == name)
        row.update(previous_status=previous, model_semantics="not_scored")
    return result


output.mkdir(parents=True,exist_ok=True)
schema = read(frozen/"internal/agentruntime/counter_comparison_v1.schema.json")
validator = Draft202012Validator(schema)
summary = {"historical_b04":[archived_case("known", "sol-first-20261128/known.json", validator),
                             archived_case("variant", "sol-variant-before-send-recovery/variant.json", validator)],
           "frozen_observations":verify_observations(),"new_provider_requests":0,"new_model_generations":0,
           "new_tool_executions":0}
write(output/"audit.json", summary)
print("PASS exact wire, two raw schema replays, three frozen observation payloads")
