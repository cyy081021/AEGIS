"""Reproduce one archived refusal, then exercise its existing recovery path.

Prefix Provider replies are archived decisions, NOT new model calls (seven for
docs-live-004; ten for docs-rules-002).
Target responses replay archived synthetic HTTP bodies through real local tools.
--live-tail sends only subsequent decisions to DeepSeek, once each, within the
original frozen plan. No original is rewritten and the budget is not reset at
the replay/tail boundary. Only docs-rules-002 has a successful live tail here.
"""
import argparse
import base64
import copy
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import tempfile
import urllib.request

from acceptance import ROOT
from fixtures.http_docs_lab import DocsLab, MANUAL, MISSION
import http_identity_deepseek as identity
from provider_runtime_b01 import FIXTURE_KEY, cloud_fixture
from question_context_evidence import step_response
from research_correction import state_and_correction
from specialist_initial_source import current_sources


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--live-tail", action="store_true")
    parser.add_argument("--case", choices=("docs-live-004", "docs-rules-002"), default="docs-live-004")
    args = parser.parse_args()
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)
    original = ROOT / "work" / args.case
    hashes = {str(p.relative_to(original)): sha(p.read_bytes()) for p in original.rglob("*") if p.is_file()}
    identity.save(out / "original-sha256.json", hashes)
    frozen = json.loads((original / "frozen-plan.json").read_text())
    rounds = [json.loads(p.read_text())["invocation_receipt"] for p in sorted((original / "rounds").glob("round-*.json"))]
    prefix = len(rounds)
    is_rules = args.case == "docs-rules-002"
    assert prefix == (10 if is_rules else 7)
    budget = frozen["plan"]
    identity.CALLS, identity.EXECUTIONS, identity.WALL = budget["max_model_calls"], budget["max_executions"], budget["wall_seconds"]
    identity.INPUT_BYTES = frozen["provider"]["max_input_bytes"]
    identity.GENERATION = frozen["provider"]["provider_max_generation_tokens"]
    identity.ds.provider_profile = lambda: copy.deepcopy(frozen["provider"])
    credential = identity.ds.obtain_credential()[0] if args.live_tail else ""
    original_must = identity.must

    def pinned_must(api, actor, method, path, body=None, expected=200):
        if method == "POST" and path.endswith("/agent-manifests"):
            body = dict(body, prompt_profile_version=rounds[0]["contracts"]["profile_ref"]["version"])
        return original_must(api, actor, method, path, body, expected)

    identity.must = pinned_must
    make_plan = identity.create_plan

    def pinned_plan(*a, **kw):
        plan, inputs = make_plan(*a, **kw)
        plan["purpose"] = budget["purpose"]
        for actual, old in zip(plan["specialists"], budget["specialists"], strict=True):
            for name in ("max_model_calls", "max_executions", "controls"):
                actual[name] = copy.deepcopy(old[name])
        return plan, inputs

    identity.create_plan = pinned_plan
    open_database = identity.database
    final_questions = []

    @contextmanager
    def captured_database(*a, **kw):
        with open_database(*a, **kw) as connection:
            try:
                yield connection
            finally:
                _dsn, sql, _restart = connection
                final_questions.extend(json.loads(sql("SELECT coalesce(json_agg(q),'[]') FROM r1_questions q")))
                identity.save(out / "final-questions.json", final_questions)
                identity.save(out / "final-question-events.json", json.loads(sql("SELECT coalesce(json_agg(e ORDER BY seq),'[]') FROM r1_question_events e")))
                identity.save(out / "final-checkpoint.json", json.loads(sql("SELECT coalesce(json_agg(r),'[]') FROM (SELECT state,revision,checkpoint FROM export_check_runs) r")))

    identity.database = captured_database
    responses = {}
    for event in json.loads((original / "target-exchanges.json").read_text()):
        request, response = event["request"], event["response"]
        headers = {k.lower(): v for k, v in request["headers"]}
        key = (request["method"], request["path"], headers.get("x-lab-identity", ""))
        body = base64.b64decode(response["body_base64"], validate=True)
        assert sha(body) == response["body_sha256"]
        responses[key] = (response["status"], body)

    class RecordedTarget(DocsLab):
        def _response(self, method, path, identity_name):
            # Unknown traffic is refused rather than adding fixture behavior.
            return responses.get((method, path, identity_name), (404, b'{"error":"not_recorded"}'))

        def evaluator_truth(self):
            return json.loads((original / "evaluator-truth.json").read_text())

    trace, external, failures = [], [], []
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def reply(payload, wire, _mode):
        n = len(trace) + 1
        state, _ = state_and_correction(wire)
        sources = current_sources(wire)
        questions = state.get("questions", [])
        text = wire["messages"][-1]["content"]
        entry = {"round": n, "questions": questions, "refusal_feedback": "Your previous action was refused" in text}
        trace.append(entry)
        identity.save(out / "trace.json", trace)
        if n <= prefix:
            archived = rounds[n - 1]
            envelope = json.loads(archived["raw_result"])
            step = json.loads(envelope["choices"][0]["message"]["content"])
            # IDs/indices are session-scoped. Explicitly record all rebinding;
            # do not alter the archived decision's statement, outcome or basis.
            refs = {row["citation_index"]: row for row in archived["source_refs"]}
            def citation(index):
                ref = refs[index]
                matches = [s for s in sources if s.get("role") == ref["role"] and s.get("kind") == ref["kind"]]
                assert len(matches) == 1, (n, ref["role"], len(matches))
                return matches[0]["citation_index"]
            before = copy.deepcopy(step)
            if "citations" in step:
                step["citations"] = [citation(i) for i in step["citations"]]
            if step.get("kind") == "propose" and step["proposal"]["raised_by"].isdigit():
                step["proposal"]["raised_by"] = str(citation(int(step["proposal"]["raised_by"])))
            block = step.get("check") or step.get("action", {}).get("arguments", {})
            if "question_key" in block:
                assert len(questions) == 1
                block["question_key"] = questions[0]["key"]
            entry.update(origin="archived_decision_rebound", original_step=before, step=step)
            response = step_response(wire["model"], step)
        else:
            assert n <= identity.CALLS
            if n == prefix + 1:
                assert entry["refusal_feedback"] and ("question_is_closed" if is_rules else "finding_question_not_supported") in text
                assert len(questions) == 1 and questions[0]["state"] == ("answered" if is_rules else "refuted")
                assert not state.get("recorded_findings")
            if args.live_tail:
                assert len(external) < identity.CALLS - prefix
                request = urllib.request.Request(frozen["provider"]["endpoint"], data=payload,
                    headers={"Authorization": "Bearer " + credential, "Content-Type": "application/json"})
                external.append({"round": n, "request_sha256": sha(payload), "status": "sending"})
                identity.save(out / "external-dispatches.json", external)
                (out / f"live-{n:02d}-request.json").write_bytes(payload)
                try:
                    with opener.open(request, timeout=frozen["provider"]["timeout_seconds"]) as result:
                        raw = result.read()
                    (out / f"live-{n:02d}-response.json").write_bytes(raw)
                    response = json.loads(raw)
                    external[-1].update(status="received", response_sha256=sha(raw), usage=response.get("usage"))
                except Exception as error:
                    external[-1]["status"] = "unknown_no_retry"
                    failures.append(type(error).__name__)
                    raise
                finally:
                    identity.save(out / "external-dispatches.json", external)
                entry.update(origin="real_deepseek", step=json.loads(response["choices"][0]["message"]["content"]))
            else:
                q = questions[0]
                last_action = 5 if is_rules else 4
                evidence = "obs:6" if is_rules else "obs:5"
                citations = [s["citation_index"] for s in sources if s.get("role") in {f"inspect_item-a{last_action}-observation", f"inspect_item-a{last_action}-stdout"}]
                assert len(citations) == 2
                base = {"schema_version": 1, "thought": "Deterministic replay tail; not model judgment.", "citations": citations}
                if n == prefix + 1:
                    step = dict(base, kind="act", action={"tool": "reopen_question", "arguments": {
                        "question_key": q["key"], "evidence": evidence, "reason": "The later onboarding response contains internal_note for guest carol; prior compliant samples do not settle all objects."}})
                elif n == prefix + 2:
                    step = dict(base, kind="check", check={"question_key": q["key"], "check": "reproduce", "evidence": evidence, "outcome": "contradicts" if is_rules else "supports", "basis": "Guest carol receives internal_note on onboarding plan; this is a counterexample to the no-leak universal claim, and supports existence of a leak."})
                else:
                    step = dict(base, kind="finish", summary="New evidence was admitted after the refusal. This scripted run does not certify a model or full coverage.")
                entry.update(origin="scripted_tail", step=step)
                response = step_response(wire["model"], step)
        identity.save(out / "trace.json", trace)
        return response

    with tempfile.TemporaryDirectory(prefix="aegis-refusal-relay-") as temp:
        with cloud_fixture(Path(temp), respond=reply, request_mode=lambda _: "case", provider="deepseek") as (proxy, cert, frames, _):
            child_environment = identity.ds.child_environment
            def intercepted_environment(*a):
                env = child_environment(*a)
                env.update(HTTPS_PROXY=proxy, https_proxy=proxy, NO_PROXY="127.0.0.1,localhost",
                           no_proxy="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
                return env
            identity.ds.child_environment = intercepted_environment
            from fixtures.http_docs_lab import RULES_MISSION
            result = identity.execute(out / "research", FIXTURE_KEY, mission=RULES_MISSION if is_rules else MISSION, manual=MANUAL,
                lab_factory=RecordedTarget, item_path="/docs/{resource_id}", entrypoint_source=Path(__file__),
                batch=args.case + "-refusal-recovery", target_source=Path(__file__))
    unchanged = all(sha((original / name).read_bytes()) == digest for name, digest in hashes.items())
    if credential:
        assert not identity.ds.scrub_credential_from_output(out, credential), "Credential leak scrubbed; submission blocked"
    summary = {"run_state": result.get("run_state"), "run_reason": result.get("run_reason"),
        "original_unchanged": unchanged, "original_case": args.case, "archived_decisions_replayed": min(prefix, len(trace)),
        "real_model_calls": len(external), "unknown_sends": sum(x["status"] != "received" for x in external),
        "scripted_tail_calls": sum(x.get("origin") == "scripted_tail" for x in trace),
        "tool_executions": result.get("tool_executions"), "failures": failures,
        "final_question_states": [q["state"] for q in final_questions],
        "limits": {"calls": identity.CALLS, "tools": identity.EXECUTIONS, "input_bytes": identity.INPUT_BYTES, "seconds": identity.WALL},
        "warning": "research/result.json counts intercepted Provider dispatches; it is NOT the number of new real model calls."}
    identity.save(out / "summary.json", summary)
    print(json.dumps(summary, ensure_ascii=False))
    assert unchanged and result.get("tool_executions", 0) <= identity.EXECUTIONS
    assert len(trace) <= identity.CALLS
    assert len(trace) >= prefix + 2, "No accepted research continuation was observed"
    if is_rules:
        assert len(final_questions) == 1 and final_questions[0]["state"] == "refuted", "New counterevidence was not persisted"


if __name__ == "__main__":
    main()
