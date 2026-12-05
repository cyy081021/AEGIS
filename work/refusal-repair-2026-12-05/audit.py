"""Read-only post-run audit of the bounded real-model continuation."""
import base64
import hashlib
import json
from pathlib import Path

out = Path(__file__).resolve().parent
repo = out.parents[1]
case = out / "rules-live-001"
original = repo / "work/docs-rules-002"
load = lambda p: json.loads(p.read_text(encoding="utf-8"))
sha = lambda b: hashlib.sha256(b).hexdigest()
before = load(original / "frozen-plan.json")
after = load(case / "research/frozen-plan.json")
budget_fields = ("budget", "max_model_calls", "max_executions", "wall_seconds")
assert all(before["plan"][k] == after["plan"][k] for k in budget_fields)
assert before["provider"] == after["provider"]
assert [t["control"] for t in before["plan"]["tools"]] == [t["control"] for t in after["plan"]["tools"]]
assert before["tools"] == after["tools"]
assert before["inputs"]["prompt_package_sha256"] == after["inputs"]["prompt_package_sha256"]
baseline_hashes = load(case / "original-sha256.json")
assert all(sha((original / name).read_bytes()) == h for name, h in baseline_hashes.items())
trace = load(case / "trace.json")
assert len(trace) == 12
assert all(t["step"] == t["original_step"] for t in trace[:10])
assert trace[10]["refusal_feedback"] and trace[10]["questions"][0]["state"] == "answered"
assert trace[10]["step"]["action"]["tool"] == "reopen_question"
assert trace[11]["questions"][0]["state"] == "open"
assert trace[11]["step"]["check"]["outcome"] == "contradicts"
exchanges_before = load(original / "target-exchanges.json")
exchanges_after = load(case / "research/target-exchanges.json")
assert len(exchanges_before) == len(exchanges_after) == 9
for b, a in zip(exchanges_before, exchanges_after):
    assert b["request"]["method"] == a["request"]["method"]
    assert b["request"]["path"] == a["request"]["path"]
    assert b["response"]["status"] == a["response"]["status"]
    assert b["response"]["body_sha256"] == a["response"]["body_sha256"]
    assert base64.b64decode(a["response"]["body_base64"]) == base64.b64decode(b["response"]["body_base64"])
usage, sizes = [], []
for n in (11, 12):
    receipt = load(case / f"research/rounds/round-{n:02d}.json")["invocation_receipt"]
    request = (case / f"live-{n:02d}-request.json").read_bytes()
    response = load(case / f"live-{n:02d}-response.json")
    assert sha(request) == receipt["wire_request_sha256"]
    assert json.loads(request)["messages"] == receipt["effective_messages"]
    assert response == json.loads(receipt["raw_result"])
    assert receipt["capacity"]["max_input_bytes"] == 163840
    sizes.append(receipt["capacity"]["input_bytes"])
    usage.append(response["usage"])
questions = load(case / "final-questions.json")
events = load(case / "final-question-events.json")
assert len(questions) == 1 and questions[0]["state"] == "refuted"
assert [e["kind"] for e in events] == ["raised", "checked", "checked", "checked", "answered", "reopened", "checked", "refuted"]
assert events[6]["outcome"] == "contradicts" and events[6]["evidence_ref"]["id"] == 6
assert questions[0]["checks"][0]["ref"]["invocation_id"] == 12
checkpoint = load(case / "final-checkpoint.json")[0]
assert checkpoint["state"] == "budget_exhausted" and checkpoint["checkpoint"]["refusal_used"]
assert not load(case / "research/model-findings.json")
result = {"passed": True, "original_files_verified": len(baseline_hashes),
          "prefix_decisions_unchanged": 10, "new_real_model_calls": 2,
          "target_exchanges_replayed_byte_identical": 9,
          "budgets_provider_tool_binaries_and_prompt_package_unchanged": True,
          "raw_live_requests_and_responses_match_coreb_receipts": True,
          "accepted_events": ["reopened", "checked", "refuted"],
          "input_bytes": sizes, "input_tokens": sum(u["prompt_tokens"] for u in usage),
          "output_tokens": sum(u["completion_tokens"] for u in usage),
          "invoice_cost": "not independently obtained"}
(out / "audit.json").write_text(json.dumps(result, indent=2) + "\n")
print(json.dumps(result))
