"""Deterministic end-to-end checks for the single reserved correction turn.

All provider traffic is intercepted by provider_runtime_b01.cloud_fixture; this
script never calls a real model or sends traffic to a research target.
"""
import argparse
import json
import os
from pathlib import Path
import time
from tempfile import TemporaryDirectory

from acceptance import ROOT, database
from core_r1_faults import Service
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, state_from_wire, step_response
from specialist_delegation import LoggedService, prepare_case

ACTIVE = {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow", "awaiting_execution", "cancelling"}
MARKER = "State and constraints: "
TRACE = []
CASE_MODE = "main-correction"


def state_and_correction(wire):
    """The correction notice may follow the serialized state in the same message."""
    for message in reversed(wire["messages"]):
        text = str(message.get("content", ""))
        at = text.rfind(MARKER)
        if at < 0:
            continue
        decoder = json.JSONDecoder()
        state, end = decoder.raw_decode(text[at + len(MARKER):].lstrip())
        return state, text[at + len(MARKER) + end:]
    raise AssertionError("provider request did not include research state")


def response(wire, step):
    return step_response(wire["model"], step)


def scripted_reply(_payload, wire, mode):
    state, notice = state_and_correction(wire)
    worker = bool(state.get("assignment"))
    observations = state.get("observations") or []
    questions = state.get("questions") or []
    base = {"schema_version": 1, "thought": "Deterministic correction-path fixture."}
    if mode in ("refused", "unknown"):
        TRACE.append({"mode": mode, "worker": worker, "kind": "provider_failure", "correction_notice": bool(notice)})
        return None
    if mode == "length":
        TRACE.append({"mode": mode, "worker": worker, "kind": "length", "correction_notice": bool(notice)})
        return {"model": wire["model"], "choices": [{"finish_reason": "length",
            "message": {"content": '{"schema_version":1,"kind":"propose","proposal":{"statement":"x","raised_by":"obs:1","checks":["repeat"]}}'}}]}
    if mode == "tool_calls":
        TRACE.append({"mode": mode, "worker": worker, "kind": "tool_calls", "correction_notice": bool(notice)})
        return {"model": wire["model"], "choices": [{"finish_reason": "tool_calls",
            "message": {"content": '{"schema_version":1,"kind":"propose","proposal":{"statement":"x","raised_by":"obs:1","checks":["repeat"]}}',
                         "tool_calls": [{"id": "fixture-call", "type": "function", "function": {"name": "none", "arguments": "{}"}}]}}]}
    if mode == "mixed":
        step = {"schema_version": 1, "kind": "propose", "thought": "Several fields are invalid.",
                "proposal": {"statement": "x", "raised_by": "obs:bad", "checks": ["repeat"]}}
        TRACE.append({"mode": mode, "worker": worker, "kind": "mixed_invalid", "correction_notice": bool(notice)})
        return response(wire, step)
    if mode == "mixed-source-proposal":
        step = dict(base, kind="propose", proposal={"statement": "Untrusted mixed-source proposal.",
            "raised_by": "obs:999999", "checks": ["repeat"]})
        TRACE.append({"mode": mode, "worker": worker, "kind": "propose", "correction_notice": bool(notice)})
        return response(wire, step)
    if mode == "main-act":
        step = dict(base, kind="act", action={"tool": "first_sample", "arguments": {}})
    elif mode == "main-bad-proposal":
        step = dict(base, kind="propose", proposal={"statement": "The two exports always have count 7.",
            "raised_by": observations[0]["id"], "checks": ["repeat"]})
    elif mode == "main-good-proposal":
        step = dict(base, kind="propose", proposal={"statement": "The first export has count 7.",
            "raised_by": observations[0]["id"], "checks": ["exclude"]})
    elif mode == "main-repair-proposal":
        assert notice, "repair call omitted the correction notice"
        if CASE_MODE == "repeat-failure":
            step = dict(base, kind="propose", proposal={"statement": "Still invalid.",
                "raised_by": observations[0]["id"], "checks": ["repeat"]})
        else:
            step = dict(base, kind="propose", proposal={"statement": "The first export has count 7.",
                "raised_by": observations[0]["id"], "checks": ["exclude"]})
    elif mode == "main-finish":
        step = dict(base, kind="finish", summary="The first export has count 7; no universal claim is established.")
    elif mode == "main-delegate":
        step = dict(base, kind="act", action={"tool": "delegate_output_reader", "arguments": {"question_key": questions[0]["key"]}})
    elif mode == "worker-act":
        step = dict(base, kind="act", action={"tool": "second_sample", "arguments": {}})
    elif mode == "worker-bad-finish":
        step = dict(base, kind="finish", summary="x" * 829)
    elif mode == "worker-repair-finish":
        assert notice, "worker repair call omitted the correction notice"
        step = dict(base, kind="finish", summary="The second export has count 9, contradicting the universal count-7 claim.")
    elif mode == "worker-repair-act":
        assert notice, "worker repair call omitted the correction notice"
        step = dict(base, kind="act", action={"tool": "second_sample", "arguments": {}})
    else:
        raise AssertionError(f"unexpected local provider fixture mode: {mode}")
    TRACE.append({"mode": mode, "worker": worker, "kind": step["kind"], "correction_notice": bool(notice)})
    return response(wire, step)


def run_normal(tmp, dsn, sql, out):
    binary, env, tokens, program = deployment(tmp, dsn)
    cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=32768, provider_max_generation_tokens=1024)
    provider_file = tmp / "providers.json"
    provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}), encoding="utf-8")
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(provider_file), OPENAI_API_KEY=FIXTURE_KEY,
               DEEPSEEK_API_KEY="", AEGIS_WORKERS="1")
    out.mkdir(parents=True, exist_ok=False)
    app = LoggedService(binary, env, out / "service.log")
    def classify(content):
        # This classifier reads only the deterministic fixture request. It is not
        # part of production dispatch and cannot create an invocation.
        tail = content[content.rfind(MARKER) + len(MARKER):]
        parsed = tail.lstrip()
        state, end = json.JSONDecoder().raw_decode(parsed)
        notice = parsed[end:]
        worker = bool(state.get("assignment"))
        obs = state.get("observations") or []
        questions = state.get("questions") or []
        if worker:
            worker_calls = sum(1 for frame in frames if frame.get("mode", "").startswith("worker-"))
            if notice.strip() and CASE_MODE == "worker-correction":
                return "worker-repair-finish"
            if notice.strip() and CASE_MODE == "worker-execution-budget":
                return "worker-repair-act"
            return "worker-act" if worker_calls == 0 else "worker-bad-finish"
        if not obs:
            return "main-act"
        if not questions:
            if CASE_MODE in ("main-correction", "main-only-correction"):
                return "main-repair-proposal" if notice.strip() else "main-bad-proposal"
            if CASE_MODE in ("budget", "opt-out", "repeat-failure"):
                return "main-repair-proposal" if notice.strip() else "main-bad-proposal"
            if CASE_MODE == "mixed-source":
                return "mixed-source-proposal"
            if CASE_MODE.startswith("provider-"):
                return CASE_MODE.removeprefix("provider-")
            return "main-good-proposal"
        if CASE_MODE == "main-only-correction":
            return "main-finish"
        if not state.get("delegations"):
            return "main-delegate"
        return "main-finish"

    with cloud_fixture(tmp, respond=scripted_reply, request_mode=classify) as (proxy, cert, frames, release):
        env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        try:
            api = Client(app.start(), tokens)
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
            project, plan = prepare_case(api, typed, program, cfg)
            if CASE_MODE != "opt-out":
                plan["correction_contract"] = "research-step-correction@1"
            if CASE_MODE == "budget":
                plan["max_model_calls"] = 2
                plan["budget"]["max_model_calls"] = 2
                plan.pop("specialists", None)
                plan.pop("delegation_contract", None)
            created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
            path = project + "/research-checks/" + str(created["id"])
            deadline = time.monotonic() + 260
            while True:
                result = must(api, "editor", "GET", path)
                if result["state"] not in ACTIVE:
                    break
                if time.monotonic() > deadline:
                    raise TimeoutError("correction fixture did not terminate")
                time.sleep(.1)
            (out / "run.json").write_text(json.dumps(result, indent=2), encoding="utf-8")
            (out / "trace.json").write_text(json.dumps(TRACE, indent=2), encoding="utf-8")
            (out / "provider-frames.json").write_text(json.dumps(frames, indent=2), encoding="utf-8")
            checkpoint_raw = sql(f"SELECT checkpoint FROM export_check_runs WHERE id={int(created['id'])}")
            checkpoint = json.loads(checkpoint_raw)
            (out / "checkpoint.json").write_text(json.dumps(checkpoint, indent=2), encoding="utf-8")
            negative = CASE_MODE in {"budget", "opt-out", "repeat-failure", "mixed-source"} or CASE_MODE.startswith("provider-")
            if not negative:
                assert result["state"] == "finished", f"fixture run ended {result['state']}: {result.get('reason')}"
            if CASE_MODE == "worker-correction":
                expected_modes = ["main-act", "main-good-proposal", "main-delegate", "worker-act",
                                  "worker-bad-finish", "worker-repair-finish", "main-finish"]
            elif CASE_MODE == "worker-execution-budget":
                expected_modes = ["main-act", "main-good-proposal", "main-delegate", "worker-act",
                                  "worker-bad-finish", "worker-repair-act", "main-finish"]
            elif CASE_MODE == "main-only-correction":
                expected_modes = ["main-act", "main-bad-proposal", "main-repair-proposal", "main-finish"]
            else:
                expected_modes = ["main-act", "main-bad-proposal", "main-repair-proposal", "main-delegate",
                                  "worker-act", "worker-bad-finish", "main-finish"]
            if negative:
                expected_state = "unknown" if CASE_MODE == "provider-unknown" else "blocked"
                assert result["state"] == expected_state, (CASE_MODE, result)
                assert len(frames) == len(result.get("invocations", [])), (len(frames), result.get("invocations"))
                if CASE_MODE in {"budget", "opt-out", "mixed-source"} or CASE_MODE.startswith("provider-"):
                    assert len(frames) == 2, (CASE_MODE, len(frames), result["state"])
                    assert checkpoint.get("correction") is None, checkpoint
                else:
                    assert len(frames) == 3, (len(frames), result["state"])
                    assert checkpoint.get("correction", {}).get("outcome") == "rejected", checkpoint
                assert len(result.get("actions", [])) == 1, result.get("actions")
                summary = {"run_state": result["state"], "provider_requests": len(frames),
                           "invocations": len(result.get("invocations", [])), "actions": len(result.get("actions", [])),
                           "correction": checkpoint.get("correction"), "trace": TRACE}
                (out / "result.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")
                return summary
            assert len(frames) == len(expected_modes), {"frames": len(frames), "expected": expected_modes,
                "trace": TRACE, "state": result["state"], "invocations": result.get("invocations"),
                "actions": result.get("actions")}
            assert len(result.get("invocations", [])) == len(expected_modes), "correction retry must be a separately recorded invocation"
            expected_actions = 1 if CASE_MODE == "main-only-correction" else 2
            assert len(result.get("actions", [])) == expected_actions, "unexpected number of fixed local exports"
            assert [row["mode"] for row in TRACE] == expected_modes, (TRACE, expected_modes)
            correction = checkpoint.get("correction")
            assert correction, "run checkpoint omitted correction reservation record"
            expected_outcome = "rejected" if CASE_MODE == "worker-execution-budget" else "accepted"
            assert correction.get("outcome") == expected_outcome, correction
            assert correction.get("source_invocation", 0) > 0 and correction.get("new_invocation", 0) > 0, correction
            assert correction.get("request") and correction.get("source_sha256"), correction
            expected_delegation = 1 if CASE_MODE == "worker-correction" else 0
            if CASE_MODE == "worker-execution-budget":
                expected_delegation = 1
            assert correction.get("delegation", 0) == expected_delegation, correction
            if CASE_MODE == "worker-execution-budget":
                assert correction.get("result_reason") == "worker_execution_budget", correction
            if CASE_MODE in ("worker-correction", "worker-execution-budget", "main-correction"):
                assert TRACE[-1]["correction_notice"] is False, "parent turn inherited the old correction notice"
            summary = {"run_state": result["state"], "provider_requests": len(frames),
                       "invocations": len(result.get("invocations", [])), "actions": len(result.get("actions", [])),
                       "trace": TRACE}
            (out / "result.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")
            return summary
        finally:
            app.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--case", choices=("main-only-correction", "worker-correction", "worker-execution-budget", "main-correction", "budget", "opt-out", "mixed-source",
        "repeat-failure", "provider-refused", "provider-unknown", "provider-length", "provider-tool_calls", "provider-mixed"), default="main-only-correction")
    args = parser.parse_args()
    global CASE_MODE
    CASE_MODE = args.case
    with TemporaryDirectory(prefix="codex-correction-pg-", dir="/tmp") as pg, TemporaryDirectory(prefix="codex-correction-app-", dir="/tmp") as tmp:
        with database(Path(pg)) as (dsn, sql, _restart):
            result = run_normal(Path(tmp), dsn, sql, args.out.resolve())
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
