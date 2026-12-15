"""Compatibility regression for the test-only counter and ordinary commissions.

Run with python3 -B integration/commission_local_check.py on non-root Linux/WSL.
Uses a disposable PostgreSQL cluster and the dependencies of commission_start.py.
"""

import base64
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time
from unittest.mock import patch

from acceptance import ROOT, database, run, service
from commission_start import prepare_commissions, table_counts
from core_r1_slices import assert_output_provenance, sha, upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import observation_sources, read_artifact, state_from_wire, step_response
from research_acceptance import environment


TOOL = "b-counter"
SAMPLE = b"red\nblue\nred\n"
INSTRUCTIONS = b"For this attendance exercise, record each observed color separately.\n"
STDOUT = b'{"blue":1,"red":2}\n'
CHECK_GOAL = "Check the fixed classroom color sample."
READ_GOAL = "Read the classroom instructions."


def wait_finished(api, path, expected="finished"):
    deadline = time.monotonic() + 40
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", path)
        if row["state"] == expected:
            return row
        if row["state"] == "unknown":
            reasons = []
            for action in row["actions"]:
                if execution := action.get("execution_id"):
                    info = must(api, "editor", "GET", f"/{row['project_id']}/research-executions/{execution}")
                    reasons.append((execution, info["state"], info["reason"]))
            raise AssertionError(f"Unknown outcome, no retry: {row.get('reason')}, executions={reasons}")
        if row["state"] in {"finished", "blocked", "budget_exhausted", "needs_evidence", "failed", "cancelled"}:
            raise AssertionError(f"Commission ended early: {row}")
        time.sleep(0.2)
    raise AssertionError(f"Commission {path} did not finish: {row}")


def exercise(api, project, manifest, counter, sql, calls, fixture):
    route = project + "/research-commissions"

    def material(name, body):
        return int(must(api, "editor", "POST", project + "/materials", {
            "name": name, "body": body.decode(),
        }, 201)["id"])

    guide = material("Classroom instructions", INSTRUCTIONS)
    listing = material("Classroom samples", b"Versioned class handout.")
    program = upload(api, project, listing, "program", "normal-counter", counter)
    protocol = upload(api, project, listing, "protocol", "color-count-contract",
                      (ROOT / "internal/execution/protocols/counter.json").read_bytes())
    sample = must(api, "editor", "POST", project + "/artifacts", {
        "material_id": listing, "name": "Observed colors", "filename": "colors.txt",
        "content_base64": base64.b64encode(SAMPLE).decode(),
    }, 201)
    assert sample["sha256"] == sha(SAMPLE), sample
    attachment = int(sample["id"])
    # A different newer edition also fits the counter, so choosing latest would change the result.
    must(api, "editor", "POST", f"{project}/artifacts/{attachment}/versions", {
        "expected_revision": 1, "filename": "colors.txt",
        "content_base64": base64.b64encode(b"blue\nblue\n").decode(),
    }, 201)
    materials = [
        {"material_id": guide, "inputs": [{"kind": "body"}]},
        {"material_id": listing, "inputs": [{"kind": "artifact", "artifact_id": attachment, "version": 1}]},
    ]
    input_name = f"m{listing}_a{attachment}"
    control = "measure_" + input_name
    fixture.update(sample_id=attachment, sample_name=input_name, control=control,
                   read_controls={f"read_m{guide}_body", "read_" + input_name})
    payload = {
        "request_key": "class-counter", "goal": CHECK_GOAL, "manifest_id": manifest,
        "authorization_scope": "Read only selected text and allow offline color counting on the selected sample.",
        "include_originals": True, "materials": materials,
        "budget": {"max_model_calls": 2, "max_executions": 1, "wall_seconds": 120},
    }

    def reject(key, status, reason, **changes):
        before = table_counts(sql)
        sent = len(calls)
        failure = must(api, "editor", "POST", route, dict(payload, request_key=key, **changes), status)
        assert failure["reason"] == reason, failure
        assert before == table_counts(sql) and sent == len(calls), (key, calls)

    presets = must(api, "editor", "GET", route + "/presets")
    assert presets["ready"] and presets["can_include_originals"] and "local_check" not in presets, presets
    permitted, = [p for p in presets["manifests"] if int(p["id"]) == manifest]
    assert permitted["reasoning_mode"] == "max" and not permitted.get("blocker"), permitted
    assert all("reasoning_mode" not in p for p in presets["manifests"] if p.get("blocker"))
    reject("no-counter-grant", 409, "local_check_unavailable", local_check_ref="0" * 64)
    # Reuse the normal owner route to provision only the disposable test project.
    must(api, "owner", "PUT", project + "/research-tool-grants",
         {"tool": TOOL, "actor": "editor", "enabled": True}, 204)
    option = must(api, "editor", "GET", route + "/presets")["local_check"]
    assert option["ref"] and option["label"] and option["input_hint"] and option["program_sha256"] == sha(counter), option
    payload["local_check_ref"] = option["ref"]
    reject("unknown-counter-ref", 409, "local_check_unavailable", local_check_ref="0" * 64)
    reject("counter-one-turn", 400, "local_check_budget_insufficient",
           budget=dict(payload["budget"], max_model_calls=1))
    reject("counter-incompatible", 400, "local_check_no_compatible_input", materials=materials[:1])

    result = must(api, "editor", "POST", route, payload, 202)
    assert result["pinned"]["manifest"]["reasoning_mode"] == "max"
    assert result["pinned"]["local_check"] == option, result
    initial = result["run"]
    selected, = [item for item in initial["plan"]["corpus"] if item["name"] == input_name]
    assert (int(selected["artifact"]["id"]), selected["artifact"]["version"], selected["artifact"]["sha256"]) == (
        attachment, 1, sha(SAMPLE),
    ), selected
    check_path = f"{project}/research-checks/{initial['id']}"
    row = wait_finished(api, check_path)
    assert len(row["invocations"]) == 2, row
    assert row["budget_view"]["model_requests"] == [
        {"provider": "deepseek", "model": "deepseek-flash", "reasoning_mode": "max",
         "records": 2, "matching_responses": 2},
    ], row["budget_view"]
    action, = row["actions"]
    assert (action["control"], action["capability"], action["state"]) == (control, TOOL, "observed"), action
    execution_id = action["execution_id"]
    receipt = must(api, "editor", "GET", f"{project}/research-executions/{execution_id}")
    assert (receipt["state"], receipt["tool"], receipt["deployment_sha256"]) == ("succeeded", TOOL, sha(counter)), receipt
    expected = {
        "program": (int(program["id"]), program["version"], program["sha256"]),
        "protocol": (int(protocol["id"]), protocol["version"], protocol["sha256"]),
        "fixture-input": (attachment, 1, sha(SAMPLE)),
    }
    members = {item["role"]: item for item in receipt["input_members"]}
    assert len(receipt["input_members"]) == 3 and set(members) == set(expected), receipt
    for role, item in members.items():
        assert (int(item["artifact_id"]), item["artifact_version"], item["sha256"]) == expected[role], item
    assert read_artifact(api, project, members["fixture-input"]) == SAMPLE
    assert_output_provenance(receipt, TOOL)
    out, = [item for item in receipt["output_members"] if item["role"] == "stdout"]
    assert out["ordinal"] == 0 and out["sha256"] == sha(STDOUT), out
    assert read_artifact(api, project, out) == STDOUT
    observed = action["observation"]
    assert (int(observed["artifact_id"]), observed["artifact_version"], observed["sha256"]) == (
        int(out["artifact_id"]), out["artifact_version"], sha(STDOUT),
    ), observed

    brief = must(api, "editor", "GET", check_path + "/review-brief")
    assert "推理设置 max" in brief["report_markdown"] and "派发记录 2 次" in brief["report_markdown"]
    fixture["verified_report"] = (check_path, brief["report_markdown"])
    draft = brief["draft"]
    input_index, output_index = fixture["final_citations"]
    assert set(draft["stop_source_indices"]) == {input_index, output_index}, draft
    sources = {source["citation_index"]: source for source in draft["sources"]}
    final_input, final_output = sources[input_index], sources[output_index]
    assert (final_input["kind"], int(final_input["id"]), final_input["version"], final_input["excerpt_sha256"]) == (
        "artifact", attachment, 1, sha(SAMPLE),
    ), final_input
    assert (final_output["kind"], int(final_output["id"]), final_output["version"], final_output["excerpt_sha256"]) == (
        "execution_output", int(out["artifact_id"]), out["artifact_version"], sha(STDOUT),
    ), final_output
    assert final_input["range"] == {"start": 0, "end": len(SAMPLE)}, final_input
    assert final_output["range"] == {"start": 0, "end": len(STDOUT)}, final_output
    assert int(final_output["output"]["execution_id"]) == int(execution_id), final_output
    recorded, = brief["recorded_actions"]
    # Research-step has a verified closing source ledger, not the fixed-profile
    # next-action recommendation. Assert the actual pair at the point of use.
    measured = recorded["measurement"]
    assert measured["input_index"] == input_index and measured["output_index"] == output_index, measured
    assert measured["input_referenced"] and measured["output_referenced"] and measured["has_closing_list"], measured
    assert brief["delivery"]["read_count"] == 0 and brief["delivery"]["local_check"]["samples"] == 1, brief
    assert brief["delivery"]["local_check"]["paired_samples"] == 1
    assert "其中 1 项同时引用了样本和对应输出" in brief["report_markdown"]
    assert f"末轮实测输出 #{output_index}（已引用）" in brief["report_markdown"], brief

    before = table_counts(sql)
    replay = must(api, "editor", "POST", route, payload, 202)["run"]
    assert replay["id"] == row["id"] and before == table_counts(sql) and len(calls) == 2, replay

    plain = dict(payload, request_key="plain-classroom-reading", goal=READ_GOAL)
    del plain["local_check_ref"]
    submitted = must(api, "editor", "POST", route, plain, 202)
    assert "local_check" not in submitted["pinned"], submitted
    assert [tool["tool"] for tool in submitted["run"]["plan"]["tools"]] == ["material-read"], submitted
    plain_row = wait_finished(api, f"{project}/research-checks/{submitted['run']['id']}")
    assert not plain_row["actions"] and len(plain_row["invocations"]) == 1 and len(calls) == 3, plain_row
    assert not plain_row["plan"].get("correction_contract")
    reject("class-counter", 409, "idempotency_conflict", local_check_ref="")

    # Only a new, independently admitted decision may cause an execution.
    for scenario, limit, expected_calls in (("nesting", 3, 3), ("twice", 4, 2), ("unknown", 3, 1), ("short", 2, 1)):
        before = len(calls)
        fixture.update(scenario=scenario, turn=0)
        request = dict(payload, request_key="new-choice-" + scenario, goal="Check sample " + scenario,
                       include_originals=False, materials=materials[1:],
                       budget=dict(payload["budget"], max_model_calls=limit))
        start = must(api, "editor", "POST", route, request, 202)["run"]
        path = f"{project}/research-checks/{start['id']}"
        positive = scenario == "nesting"
        run = wait_finished(api, path, "finished" if positive else "blocked")
        turns = run["invocations"]
        assert len(calls) - before == len(turns) == expected_calls and turns[0]["state"] == "invalid_output", run
        record = json.loads(sql(f"SELECT coalesce(checkpoint->'correction','null'::jsonb) FROM export_check_runs WHERE id={int(start['id'])}"))
        if expected_calls > 1:
            assert record["reason"] == "action_fields_at_root" and record["source_invocation"] == turns[0]["id"], record
            assert record["new_invocation"] == turns[1]["id"] and record["outcome"] == ("accepted" if positive else "rejected"), record
            assert record["source_sha256"] == fixture["first_sha"], record
        else:
            assert record is None
        if not positive:
            assert not run["actions"] and run["reason"] == "invocation_invalid_output", run
            note = must(api, "editor", "GET", path + "/review-brief")["delivery"].get("correction_note", "")
            assert ("第 2 次调用重新提交的决定未被接纳" in note) == (scenario == "twice"), note
            continue
        only, = run["actions"]
        assert only["invocation_id"] == turns[1]["id"] and only["state"] == "observed", only
        review = must(api, "editor", "GET", path + "/review-brief")
        assert review["delivery"]["read_count"] == 0 and review["delivery"]["inputs"][0]["final_indices"], review
        assert review["delivery"]["local_check"]["without_result"] == []
        assert "第 2 次调用重新提交的决定已接纳" in review["delivery"]["correction_note"]
        assert review["delivery"]["correction_note"] in review["report_markdown"]
        assert "读取回执" not in review["delivery"]["next"] and "已取得实测结果 1 / 1 项" in review["report_markdown"]
        assert review["recorded_actions"][0]["measurement"]["output_referenced"], review
        assert must(api, "editor", "POST", route, request, 202)["run"]["id"] == run["id"]
        assert len(calls) == before + 3

    # A request can carry the original via measurement only. An interrupted
    # reply must not turn it into a separate read or a closing citation.
    for scenario in ("extra-content", "input-only", "length"):
        before = len(calls)
        fixture.update(scenario=scenario, turn=0)
        request = dict(payload, request_key=scenario, goal="Check sample " + scenario,
                       include_originals=False, materials=materials[1:],
                       budget=dict(payload["budget"], max_model_calls=4, max_executions=2))
        start = must(api, "editor", "POST", route, request, 202)["run"]
        path = f"{project}/research-checks/{start['id']}"
        run = wait_finished(api, path, "finished" if scenario == "input-only" else "blocked")
        assert len(calls) - before == len(run["invocations"]) == 2
        action, = run["actions"]
        assert action["control"] == control and action["state"] == "observed"
        latest, = must(api, "editor", "GET", project + "/research-checks?sort=-id&limit=1")["items"]
        assert int(latest["id"]) == int(run["id"]) and "已实测 1 / 1 项样本" in latest["reading_summary"], latest
        review = must(api, "editor", "GET", path + "/review-brief")
        delivery = review["delivery"]
        assert delivery["read_count"] == 0 and delivery["local_check"]["without_result"] == []
        item, = delivery["inputs"]
        if scenario != "input-only":
            assert run["reason"] == "invocation_invalid_output" and not review.get("draft")
            assert item["interrupted_request"] == 2 and not item.get("cited_indices"), item
            assert "paired_samples" not in delivery["local_check"] and not delivery.get("correction_note")
            assert "已核对本次请求输入中的 1 / 1 项原文" in review["report_markdown"]
            assert ("因长度限制停止生成" in delivery["answer"]) == (scenario == "length")
            assert "unreleased text" not in review["report_markdown"]
        else:
            assert item["cited_indices"] and not item.get("interrupted_request")
            assert delivery["local_check"]["paired_samples"] == 0
            assert "部分实测依据未成对引用" in review["report_markdown"]
            quote, = item["quote_checks"]
            assert quote["match"] == "unique" and quote["range"] == {"start": 4, "end": 8}, quote
            assert "字节 [4, 8)" in review["report_markdown"]

    # A successful transport can still carry a non-executable application
    # choice. Only a new reply naming a real selector can commit an action.
    for scenario, limit, turns in (("program-name", 3, 3), ("program-twice", 4, 2),
                                   ("program-mixed", 4, 2), ("program-extra", 4, 1),
                                   ("program-short", 2, 1), ("program-stop", 3, 2)):
        before = len(calls)
        fixture.update(scenario=scenario, turn=0)
        request = dict(payload, request_key=scenario, goal="Check sample " + scenario,
                       include_originals=False, materials=materials[1:],
                       budget=dict(payload["budget"], max_model_calls=limit))
        start = must(api, "editor", "POST", route, request, 202)["run"]
        path = f"{project}/research-checks/{start['id']}"
        finished = scenario in ("program-name", "program-stop")
        run = wait_finished(api, path, "finished" if finished else "blocked")
        assert len(calls) - before == len(run["invocations"]) == turns
        assert run["invocations"][0]["state"] == "succeeded"
        record = json.loads(sql(f"SELECT checkpoint->'correction' FROM export_check_runs WHERE id={int(start['id'])}") or "null")
        review = must(api, "editor", "GET", path + "/review-brief")
        if turns == 1:
            assert record is None and "correction_note" not in review["delivery"]
        else:
            assert record["reason"] == "sample_control_as_argument" and record["source_invocation"] == run["invocations"][0]["id"]
            assert record["new_invocation"] == run["invocations"][1]["id"]
            assert record["outcome"] == ("accepted" if finished else "rejected")
            assert "样本动作名误填在程序参数中，原动作未执行" in review["report_markdown"]
        if scenario == "program-name":
            only, = run["actions"]
            assert only["invocation_id"] == run["invocations"][1]["id"] and only["state"] == "observed"
            assert review["delivery"]["local_check"]["paired_samples"] == 1
        else:
            assert not run["actions"]
            if not finished:
                reason = "invocation_invalid_output" if scenario == "program-mixed" else "control_arguments_unsupported"
                assert run["reason"] == reason
        assert must(api, "editor", "POST", route, request, 202)["run"]["id"] == run["id"]
        assert len(calls) == before + turns

    return payload


def grant_rotation(api, project, payload, sql, calls):
    route = project + "/research-commissions"
    for enabled in (False, True):
        must(api, "owner", "PUT", project + "/research-tool-grants",
             {"tool": TOOL, "actor": "editor", "enabled": enabled}, 204)
        before, sent = table_counts(sql), len(calls)
        expired = must(api, "editor", "POST", route, dict(payload, request_key="expired-check-choice"), 409)
        assert expired["reason"] == "local_check_unavailable"
        assert before == table_counts(sql) and sent == len(calls)
        current = must(api, "editor", "GET", route + "/presets")
        assert current["ready"] and bool(current.get("local_check")) == enabled
        if enabled:
            assert current["local_check"]["ref"] != payload["local_check_ref"]


def ordinary_after_upgrade(api, project, payload, sql, calls, verified):
    # The same database, installed program and live grant must not turn a
    # regression fixture into a new option in a normal service build.
    route = project + "/research-commissions"
    path, report = verified
    before, sent = table_counts(sql), len(calls)
    presets = must(api, "editor", "GET", route + "/presets")
    assert presets["ready"] and "local_check" not in presets, "ordinary presets expose the counter"
    assert must(api, "editor", "GET", path + "/review-brief")["report_markdown"] == report
    assert str(must(api, "editor", "POST", route, payload, 202)["run"]["id"]) == path.split("/")[-1]
    new_order = dict(payload, request_key="ordinary-new-request")
    assert must(api, "editor", "POST", route, new_order, 409)["reason"] == "local_check_unavailable"
    mismatch = dict(payload, local_check_ref="")
    assert must(api, "editor", "POST", route, mismatch, 409)["reason"] == "idempotency_conflict"
    assert before == table_counts(sql) and sent == len(calls)
    print("PASS default build hides fixture, rejects new selection and preserves authorized replay and report")


def nesting_fixture(wire, fixture, state, sources):
    fixture["turn"] += 1
    n, mode, control = fixture["turn"], fixture["scenario"], fixture["control"]
    assert state["goal"] == "Check sample " + mode
    if mode.startswith("program-") and n < 3:
        assert not state.get("completed_controls") and not state.get("observations")
        assert control in {c["control"] for c in state["available_controls"]}
        assert all("tool" not in c for c in state["available_controls"])
        step = dict(schema_version=1, kind="act", thought="Count")
        if n == 2:
            assert "样本动作名误填在程序参数中" in wire["messages"][-1]["content"]
            if mode == "program-stop":
                return step_response(wire["model"], dict(schema_version=1, kind="finish", thought="Stop",
                                                         summary="Not measured.", citations=[]))
            if mode == "program-name":
                return step_response(wire["model"], dict(**step, action=dict(tool=control, arguments={})))
            if mode == "program-mixed":
                return step_response(wire["model"], dict(**step, tool=control, arguments={}))
            assert mode == "program-twice"
        args = dict(control=control)
        if mode == "program-extra":
            args["extra"] = True
        return step_response(wire["model"], dict(**step, action=dict(tool=TOOL, arguments=args)))
    if mode in ("extra-content", "input-only", "length"):
        assert n in (1, 2)
        if n == 1 or mode == "extra-content":
            name = control if n == 1 else "read_" + fixture["sample_name"]
            assert name in {c["control"] for c in state["available_controls"]}
            reply = step_response(wire["model"], dict(schema_version=1, kind="act", thought="Check",
                                                     action=dict(tool=name, arguments={})))
            if n == 2:
                reply["choices"][0]["message"]["content"] += "\n\nA second reply is not a receipt."
            return reply
        sample, = [s for s in sources if s["role"] == control + "-input" and s["content"].encode() == SAMPLE]
        if mode == "length":
            return {"model": wire["model"], "choices": [{"finish_reason": "length", "message": {
                "content": "unreleased text"}}]}
        return step_response(wire["model"], dict(schema_version=1, kind="finish", thought="Compare",
                                                 summary=f'One sample #{sample["citation_index"]}「blue」.',
                                                 citations=[sample["citation_index"]]))
    if n <= 2:
        assert control in {c["control"] for c in state["available_controls"]}
        assert not state.get("completed_controls") and not state.get("observations")
        message = wire["messages"][-1]["content"]
        if n == 2:
            assert "误放在顶层" in message and state["executions_remaining"] == 1
        if n == 1 or mode == "twice":
            step = dict(schema_version=1, kind="act", thought="Count", tool="unlisted" if mode == "unknown" else control, arguments={})
            reply = step_response(wire["model"], step)
            if n == 1:
                fixture["first_sha"] = sha(reply["choices"][0]["message"]["content"].encode())
            return reply
        return step_response(wire["model"], dict(schema_version=1, kind="act", thought="Check",
                                                 action=dict(tool=control, arguments={})))
    assert n == 3 and mode in ("nesting", "program-name") and state["completed_controls"] == [control]
    sample, = [s for s in sources if s["role"] == control + "-input" and s["content"].encode() == SAMPLE]
    output, = [s for s in sources if s["role"] == control + "-stdout" and s["content"].encode() == STDOUT]
    return step_response(wire["model"], dict(schema_version=1, kind="finish", thought="Compare",
                                             summary="Two red, one blue.", citations=[sample["citation_index"], output["citation_index"]]))


def reply_for_classroom(wire, fixture):
    assert wire["reasoning_effort"] == "max" and wire["thinking"] == {"type": "enabled"}
    system = wire["messages"][0]["content"]
    assert '"action":{"tool":"<control>","arguments":{}}' in system and "act: {tool, arguments}" not in system
    state = state_from_wire(wire)
    sources = observation_sources(wire)
    if state.get("completed_controls") == [fixture["control"]]:
        guidance, = [json.loads(m["content"])["citation_use"] for m in wire["messages"]
                     if '"citation_use":' in m.get("content", "")]
        sample, = [s for s in sources if s["kind"] == "artifact" and s["content"].encode() == SAMPLE]
        output, = [s for s in sources if s["kind"] == "execution_output" and s["content"].encode() == STDOUT]
        assert "未送达完整材料原文" not in guidance and guidance.count(f'#{sample["citation_index"]} "') == 1, guidance
        assert f'实测输出 #{output["citation_index"]}，样本 #{sample["citation_index"]}' in guidance
    if fixture.get("scenario"):
        return nesting_fixture(wire, fixture, state, sources)
    controls = {choice["control"] for choice in state["available_controls"]}
    guide, = [row for row in sources if row["kind"] == "artifact" and row["content"].encode() == INSTRUCTIONS]
    originals = [row for row in sources if row["kind"] == "artifact" and int(row["id"]) == fixture["sample_id"]]
    assert originals and all(row["version"] == 1 and row["content"].encode() == SAMPLE and
                             row["original_sha256"] == sha(SAMPLE) for row in originals), originals
    control = fixture["control"]
    if state["goal"] == READ_GOAL:
        assert controls == fixture["read_controls"], state
        step = {"kind": "finish", "thought": "Use the supplied instructions.",
                "citations": [guide["citation_index"]], "summary": "Record each observed color separately."}
    else:
        assert state["goal"] == CHECK_GOAL, state
        if not state.get("completed_controls"):
            assert controls == fixture["read_controls"] | {control}, state
            step = {"kind": "act", "thought": "Count the approved fixed sample.",
                    "action": {"tool": control, "arguments": {}}}
        else:
            assert state["completed_controls"] == [control] and not controls, state
            stdout, = [row for row in sources if row["kind"] == "execution_output" and row["role"] == control + "-stdout"]
            assert stdout["content"].encode() == STDOUT and stdout["original_sha256"] == sha(STDOUT), stdout
            sample = next((row for row in originals if row["role"] == control + "-input"), None)
            if sample is None:
                sample, = [row for row in originals if row["role"] == "read_" + fixture["sample_name"] + "-input"]
            fixture["final_citations"] = [sample["citation_index"], stdout["citation_index"]]
            counts = json.loads(stdout["content"])
            step = {"kind": "finish", "thought": "Report the actual offline count.", "citations": fixture["final_citations"],
                    "summary": f"The measured sample has {counts['red']} red and {counts['blue']} blue records."}
    return step_response(wire["model"], dict(step, schema_version=1))


def main():
    env = {key: os.environ[key] for key in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if key in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false", CGO_ENABLED="0")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-commission-local-") as directory:
        tmp = Path(directory)
        binary, reader, counter = tmp / "aegis", tmp / "reader", tmp / "counter"
        ordinary = tmp / "aegis-ordinary"
        run(["go", "build", "-o", ordinary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-tags", "aegis_commission_fixture", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        for output, source in ((reader, "material_read.go"), (counter, "b_counter.go")):
            run(["go", "build", "-trimpath", "-o", output, f"./internal/r1fixture/testdata/{source}"], cwd=ROOT)
        registry = tmp / "local-tools.json"
        registry.write_text(json.dumps({
            "material-read": {
                "path": str(reader), "sha256": sha(reader.read_bytes()), "protocol": "material-read", "adapter": "r1@1",
                "mode": "capture", "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
            },
            TOOL: {"path": str(counter), "sha256": sha(counter.read_bytes())},
        }), encoding="utf-8")
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=65536, provider_max_generation_tokens=2048,
                          reasoning_effort="max")
        cloud = tmp / "providers.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}), encoding="utf-8")
        fixture = {}
        with database(tmp) as (dsn, sql, _), cloud_fixture(
            tmp, respond=lambda _payload, wire, _mode: reply_for_classroom(wire, fixture),
            request_mode=lambda _: "commission-local-check", provider="deepseek",
        ) as (proxy, cert, calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            settings.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registry),
                            AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1",
                            AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                            HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            with service(binary, settings) as base:
                api = Client(base, tokens)
                project, manifest = prepare_commissions(api, reader, deployment, prompt_version=6)
                payload = exercise(api, project, manifest, counter.read_bytes(), sql, calls, fixture)
            with service(ordinary, settings) as base:
                ordinary_after_upgrade(Client(base, tokens), project, payload, sql, calls, fixture["verified_report"])
            with service(binary, settings) as base:
                grant_rotation(Client(base, tokens), project, payload, sql, calls)
            # Same provider and model, different reasoning mode. An old pin must
            # not inherit the current deployment's label after restart.
            sent = len(calls)
            deployment.pop("reasoning_effort")
            cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}), encoding="utf-8")
            with service(binary, settings) as base:
                api = Client(base, tokens)
                route = project + "/research-commissions/presets"
                old = must(api, "editor", "GET", route)
                assert not old["ready"] and "commission_cloud_unavailable" in old["blockers"], old
                stale, = [p for p in old["manifests"] if int(p["id"]) == manifest]
                assert stale["blocker"] == "deployment_changed" and "reasoning_mode" not in stale, stale
                publication = {
                    "profile": "commission-fixture", "version": 1, "request_key": "same-model-new-deployment",
                    "contract_version": 2, "result_profile": "research-step", "prompt_profile_version": 6,
                    "provider_protocol": deployment["protocol"],
                }
                repeated = must(api, "owner", "POST", project + "/agent-manifests", publication, 201)
                assert int(repeated["id"]) == manifest
                profile = project + "/agent-configs/commission-fixture"
                config = must(api, "owner", "GET", profile)["config"]
                must(api, "owner", "PUT", profile, {"revision": 1, "config": config}, 200)
                current = must(api, "owner", "POST", project + "/agent-manifests",
                               dict(publication, version=2, request_key="newly-pinned-version"), 201)
                assert int(current["id"]) != manifest
                fresh = must(api, "editor", "GET", route)
                active, = [p for p in fresh["manifests"] if not p.get("blocker")]
                assert fresh["ready"] and int(active["id"]) == int(current["id"]), fresh
                assert active["reasoning_mode"] == "disabled" and active["model"] == stale["model"]
                path, previous = fixture["verified_report"]
                historical = must(api, "editor", "GET", path + "/review-brief")
                assert historical["report_markdown"] == previous, "deployment change rewrote the earlier report"
                assert len(calls) == sent
    print("PASS regression build, pinned sample, real program, one fresh decision after invalid output or "
          "misaddressed sample, unpaired input, interrupted request, second-error stop, voluntary stop, "
          "budget, unlisted control, revoked grant, replay, citations and same-model mode change")


if __name__ == "__main__":
    main()
