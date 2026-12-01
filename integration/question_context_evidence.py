"""End-to-end provenance check for question ledger evidence on a local fixture."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import time
from tempfile import TemporaryDirectory
import urllib.error
import urllib.request

from acceptance import ROOT, database
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c31 import freeze
from core_r1_faults import Service
from core_r1_slices import upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from research_acceptance import environment, node, prepare
from runtime_v030 import grant

PROFILE = "research-step"
TOOL = "a-export-v1"
CONTROL = "export_once"
INPUT = b'{"records":[{"public_id":"paper","count":7,"internal_note":"TEST-ONLY"}]}'
EXPECTED_STDOUT = b'[{"public_id":"paper","count":7,"internal_note":"TEST-ONLY"}]\n'
MISSION = "Run the one fixed ordinary JSON export, then record a question only if its actual output supports the concern."
MARKER = "State and constraints: "
FIXTURE_STEPS = []


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def state_from_wire(wire):
    for message in reversed(wire["messages"]):
        content = str(message.get("content", ""))
        if MARKER in content:
            return json.loads(content[content.rfind(MARKER) + len(MARKER):])
    raise AssertionError("provider request did not carry current research state")


def observation_sources(wire):
    found = []
    for message in wire["messages"]:
        try:
            value = json.loads(str(message.get("content", "")))
        except (ValueError, TypeError):
            continue
        if isinstance(value, dict) and isinstance(value.get("citation_index"), int) and "content" in value:
            found.append(value)
    return found


def step_response(model, step):
    return {"model": model, "choices": [{"finish_reason": "stop", "message": {
        "content": json.dumps(step, ensure_ascii=False, separators=(",", ":"))
    }}]}


def reply(_payload, wire, mode):
    state = state_from_wire(wire)
    complete = state.get("completed_controls") or []
    observations = state.get("observations") or []
    questions = state.get("questions") or []
    if "negative citation" in str(state.get("goal", "")).lower():
        step = {"schema_version": 1, "kind": "propose", "thought": "This control must reject an absent source.",
                "proposal": {"statement": "This unsupported claim must not enter the ledger.",
                             "raised_by": "obs:999999", "checks": ["reproduce"]}}
        expected_mode = "invalid-reference"
    elif not complete:
        require(CONTROL in [item.get("control") for item in state.get("available_controls", [])],
                "fixed exporter control is not present in the admitted action space")
        step = {"schema_version": 1, "kind": "act", "thought": "Run the sole prebound ordinary JSON input.",
                "citations": [1], "action": {"tool": CONTROL, "arguments": {}}}
        expected_mode = "fixed-export"
    elif not questions:
        require(len(observations) == 1, "expected one committed observation after the fixed export")
        rows = observation_sources(wire)
        output = next((row for row in rows if row.get("role") == CONTROL + "-stdout"), None)
        require(output is not None and output.get("content") == EXPECTED_STDOUT.decode(),
                "actual stdout was not delivered to the proposal invocation")
        observation = next((row for row in rows if row.get("role") == CONTROL + "-observation"), None)
        expected_label = f"Exporter process state: succeeded; process exit code: 0; stdout bytes: {len(EXPECTED_STDOUT)}"
        require(observation is not None and observation.get("content") == expected_label,
                "proposal source is not the actual committed observation body")
        require("internal_note" in output["content"] and sha(output["content"].encode()) == sha(EXPECTED_STDOUT),
                "stdout cross-check differs from the fixed ordinary export")
        observation_index = observation["citation_index"]
        observation_id = observations[0]["id"]
        require(observation_index == next(item["citation_index"] for item in rows
                                          if item.get("role") == CONTROL + "-observation"),
                "observation source index changed during proposal fixture selection")
        step = {"schema_version": 1, "kind": "propose", "thought": "Record the observed process status and byte count.",
                "citations": [observation_index], "proposal": {
                    "statement": f"The exporter ended with exit code 0 and produced {len(EXPECTED_STDOUT)} stdout bytes.",
                    "raised_by": str(observation_index), "checks": ["reproduce"]}}
        FIXTURE_STEPS.append({"mode": mode, "kind": "propose", "raised_by": str(observation_index),
                              "source_index": observation_index, "source_id": observation_id,
                              "statement": step["proposal"]["statement"]})
        expected_mode = "proposal-from-stdout"
    elif any(q.get("pending_checks") for q in questions):
        require(len(observations) == 1, "check must use the same committed observation batch")
        pending = next(q for q in questions if q.get("pending_checks"))
        rows = observation_sources(wire)
        observation = next((row for row in rows if row.get("role") == CONTROL + "-observation"), None)
        require(observation is not None and observation.get("content", "").startswith("Exporter process state: succeeded; process exit code: 0; stdout bytes: "),
                "check fixture did not receive the actual observation body")
        observation_index = observation["citation_index"]
        step = {"schema_version": 1, "kind": "check", "thought": "Confirm the recorded process status and byte count.",
                "citations": [observation_index], "check": {"question_key": pending["key"],
                "check": pending["pending_checks"][0], "evidence": observations[0]["id"],
                "outcome": "supports", "basis": f"The observation body records succeeded, exit code 0, and {len(EXPECTED_STDOUT)} stdout bytes."}}
        FIXTURE_STEPS.append({"mode": mode, "kind": "check", "evidence": observations[0]["id"],
                              "source_index": observation_index,
                              "basis": step["check"]["basis"]})
        expected_mode = "check-from-observation"
    else:
        step = {"schema_version": 1, "kind": "finish", "thought": "The status and byte count are recorded.",
                "summary": f"The exporter succeeded, exited with code 0, and produced {len(EXPECTED_STDOUT)} stdout bytes."}
        FIXTURE_STEPS.append({"mode": mode, "kind": "finish", "summary": step["summary"]})
        expected_mode = "stop-after-recording"
    require(mode == expected_mode, f"unexpected fixture dispatch order: {mode} != {expected_mode}")
    return step_response(wire["model"], step)


def classify(question):
    if MARKER not in question:
        raise AssertionError("request classifier did not receive the state payload")
    state = json.loads(question[question.rfind(MARKER) + len(MARKER):])
    complete = state.get("completed_controls") or []
    questions = state.get("questions") or []
    if "negative citation" in str(state.get("goal", "")).lower():
        return "invalid-reference"
    if not complete:
        return "fixed-export"
    if not questions:
        return "proposal-from-stdout"
    if any(q.get("pending_checks") for q in questions):
        return "check-from-observation"
    return "stop-after-recording"


def read_artifact(api, project, member):
    req = urllib.request.Request(api.base + f"{project}/artifacts/{member['artifact_id']}/versions/{member['artifact_version']}/content",
                                 headers={"Authorization": "Bearer " + api.tokens["editor"]})
    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=20) as response:
        return response.read()


def deployment(tmp, dsn):
    binary, env, tokens = environment(tmp, dsn)
    program_path = tmp / "a-export-v1"
    from acceptance import run
    run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", program_path,
         "./internal/r1fixture/testdata/a_export_v1.go"], cwd=ROOT,
        env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    program = program_path.read_bytes()
    registry = tmp / "r1.json"
    registry.write_text(json.dumps({TOOL: {"path": str(program_path), "sha256": sha(program)}}), encoding="utf-8")
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env = {k: v for k, v in env.items() if "API_KEY" not in k.upper()}
    env.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registry), AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1")
    return binary, env, tokens, program


def run_case(tmp, dsn, sql, out):
    binary, env, tokens, program = deployment(tmp, dsn)
    deployment_cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=32768,
                          provider_max_generation_tokens=1024, timeout_seconds=60)
    cloud_cfg = tmp / "providers.json"
    cloud_cfg.write_text(json.dumps({"version": 1, "providers": [deployment_cfg]}), encoding="utf-8")
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(cloud_cfg), OPENAI_API_KEY=FIXTURE_KEY,
               DEEPSEEK_API_KEY="", AEGIS_WORKERS="1")

    app = Service(binary, env)
    with cloud_fixture(tmp, respond=reply, request_mode=classify) as (proxy, cert, frames, release):
        env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        url = app.start()
        try:
            api = Client(url, tokens)
            typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
            project, material, _ = prepare(api)
            grant_scheduler(api, project)
            grant(api, project)
            permission(api, project, "model.invoke@1", True)
            permission(api, project, "words@1", True)
            must(api, "owner", "PUT", project + "/research-tool-grants",
                 {"tool": TOOL, "actor": "editor", "enabled": True}, 204)
            config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
            config.update(provider="openai", model=deployment_cfg["model"], budget=64000,
                          goal=MISSION, system=MISSION)
            must(api, "owner", "POST", project + "/agent-configs", {"profile": PROFILE, "config": config}, 201)
            manifest = must(api, "owner", "POST", project + "/agent-manifests", {
                "profile": PROFILE, "version": 1, "request_key": "question-context-evidence",
                "contract_version": 2, "result_profile": PROFILE,
                "provider_protocol": deployment_cfg["protocol"],
            }, 201)
            definition = must(api, "owner", "POST", project + "/workflow-definitions", {
                "contract_version": 2, "key": "question-context-evidence", "request_key": "question-context-definition",
                "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
            }, 201)
            protocol = (ROOT / "internal/execution/protocols/export.json").read_bytes()
            program_b = upload(api, project, material, "program", "a-export-v1", program)
            protocol_b = upload(api, project, material, "protocol", "export-protocol", protocol)
            input_b = upload(api, project, material, "test-input", "ordinary-json", INPUT)
            goal = node(api, project, int(program_b["id"]), "goal", "question-evidence-goal", MISSION)
            conclusion = node(api, project, int(program_b["id"]), "conclusion", "question-evidence-draft",
                              "A bounded export observation is awaiting review.")
            must(api, "editor", "POST", project + "/findings", {
                "goal_id": goal["id"], "goal_version": 1,
                "conclusion_id": conclusion["id"], "conclusion_version": 1,
            }, 201)
            objective = must(api, "editor", "POST", project + "/materials", {"name": "scope", "body": MISSION}, 201)
            snap = freeze(typed, project, [pin("material", objective["id"], "objective", MISSION.encode())])
            plan = {
                "request_key": "question-context-evidence-run", "purpose": MISSION,
                "goal_id": int(goal["id"]), "goal_version": 1,
                "manifest_id": int(manifest["id"]), "manifest_version": int(manifest["version"]),
                "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
                "initial_snapshot_id": int(snap["id"]),
                "tools": [{"control": CONTROL, "tool": TOOL, "inputs": [program_b, protocol_b, input_b]}],
                "result_profile": PROFILE, "max_model_calls": 4, "max_executions": 1, "wall_seconds": 120,
            }
            route = project + "/research-checks"
            accepted = must(api, "editor", "POST", route, plan, 202)
            path = route + "/" + str(accepted["id"])
            deadline = time.monotonic() + 160
            while True:
                result = must(api, "editor", "GET", path)
                if result["state"] not in {"pending_model", "awaiting_model", "pending_work", "awaiting_work",
                                            "awaiting_workflow", "awaiting_execution", "cancelling"}:
                    break
                if time.monotonic() > deadline:
                    raise TimeoutError("research-check did not terminate")
                time.sleep(.05)
            require(result["state"] == "finished", f"research run did not finish: {result['state']} {result.get('reason')}")
            require(len(result["actions"]) == 1 and result["actions"][0]["control"] == CONTROL,
                    "run must perform exactly the one prebound export")
            require(len(result["invocations"]) == 4 and len(frames) == 4,
                    "expected act, proposal, check and stop fixture dispatches")
            action = result["actions"][0]
            receipt = must(api, "viewer", "GET", f"{project}/research-executions/{action['execution_id']}")
            require(receipt["state"] == "succeeded" and receipt["tool"] == TOOL, "fixed export did not succeed")
            stdout_member = next(row for row in receipt["output_members"] if row["role"] == "stdout")
            stdout = read_artifact(api, project, stdout_member)
            require(stdout == EXPECTED_STDOUT and sha(stdout) == stdout_member["sha256"], "captured stdout differs from fixed program result")

            qrow = sql("SELECT key FROM r1_questions")
            require(qrow == "obs:" + str(action["observation"]["observation_id"]), "question did not use the actual observation identity")
            raised_raw = sql(f"SELECT raised_ref::text FROM r1_questions WHERE key='{qrow}'")
            checks_raw = sql(f"SELECT checks::text FROM r1_questions WHERE key='{qrow}'")
            events_raw = sql("SELECT coalesce(json_agg(evidence_ref ORDER BY seq)::text,'[]') FROM r1_question_events")
            raised = json.loads(raised_raw)
            checks = json.loads(checks_raw)
            events = json.loads(events_raw)
            require(raised and checks and checks[0]["ref"] and any(events), "question/check/event evidence refs missing")
            source_refs_by_invocation = {}
            invocation_rows = []
            for inv in result["invocations"]:
                row = must(api, "editor", "GET", f"{project}/invocations/{inv['id']}")
                source_refs_by_invocation[str(inv["id"])] = row["source_refs"]
                invocation_rows.append(row)
            for ref in (raised, checks[0]["ref"], *(e for e in events if e is not None)):
                invocation_id = str(ref["invocation_id"])
                require(invocation_id in source_refs_by_invocation, "evidence ref invocation missing from run")
                found = [s for s in source_refs_by_invocation[invocation_id]
                         if s["kind"] == ref["kind"] and int(s["id"]) == ref["id"] and s["version"] == ref["version"]]
                require(len(found) == 1, "ledger ref does not resolve to exactly one invocation source")
                source = found[0]
                require(source["original_sha256"] == ref["sha256"] and source["excerpt_sha256"] == ref["excerpt_sha256"] and
                        source["range"]["start"] == ref["offset"] and source["range"]["end"] - source["range"]["start"] == ref["length"],
                        "ledger ref differs from successful invocation source provenance")
                messages = json.loads(next(i for i in invocation_rows if str(i["id"]) == invocation_id)["effective_messages_utf8"])
                delivered = [json.loads(m["content"]) for m in messages if m.get("content", "").startswith("{")]
                body = next((d for d in delivered if d.get("role") == CONTROL + "-observation"), None)
                require(body is not None and body["content"] == sql(
                    f"SELECT label FROM graph_node_versions WHERE node_id={ref['id']} AND version={ref['version']}"),
                    "effective message observation body differs from persisted graph label")
                require(sha(body["content"].encode()) == ref["sha256"], "graph label SHA does not match ledger source SHA")
            require(raised["project_id"] == checks[0]["ref"]["project_id"] and raised["run_id"] == checks[0]["ref"]["run_id"] and
                    raised["snapshot_id"] == checks[0]["ref"]["snapshot_id"], "check left the question's source batch")
            require(raised["invocation_id"] != checks[0]["ref"]["invocation_id"], "expected independent proposal/check invocations")
            require(raised["snapshot_id"] == checks[0]["ref"]["snapshot_id"], "proposal/check did not use the same pinned snapshot")
            require(len(stdout) != raised["length"] or raised["sha256"] != sha(stdout),
                    "stdout digest was confused with observation-label digest")
            proposal_step = next(s for s in FIXTURE_STEPS if s["kind"] == "propose")
            check_step = next(s for s in FIXTURE_STEPS if s["kind"] == "check")
            proposal_observation = next(s for s in source_refs_by_invocation[str(raised["invocation_id"])]
                                        if s["kind"] == "observation" and int(s["id"]) == raised["id"])
            check_observation = next(s for s in source_refs_by_invocation[str(checks[0]["ref"]["invocation_id"])]
                                     if s["kind"] == "observation" and int(s["id"]) == checks[0]["ref"]["id"])
            require(proposal_step["raised_by"] == str(proposal_observation["citation_index"]) and
                    proposal_step["source_index"] == proposal_observation["citation_index"],
                    "proposal did not use current observation citation_index as decimal raised_by and outer citation")
            require(check_step["evidence"] == "obs:" + str(raised["id"]) and
                    check_step["source_index"] == check_observation["citation_index"],
                    "check did not preserve the legacy obs:id locator with the current observation citation")

            require(result.get("reason") == "model_finished",
                    f"research run finished for an unexpected reason: {result.get('reason')}")
            brief_path = path + "/review-brief"
            brief_request = urllib.request.Request(
                api.base + brief_path,
                headers={"Authorization": "Bearer " + tokens["editor"]},
                method="GET")
            try:
                brief_response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(
                    brief_request, timeout=20)
            except urllib.error.HTTPError as exc:
                brief_response = exc
            with brief_response:
                brief_status = brief_response.status
                brief_raw = brief_response.read()
                brief_content_type = brief_response.headers.get("Content-Type", "")
            require(brief_status == 200, f"review-brief returned HTTP {brief_status}")
            brief = json.loads(brief_raw)
            draft = brief.get("draft") or {}
            require(brief.get("run", {}).get("state") == "finished" and
                    brief.get("run", {}).get("reason") == "model_finished",
                    "review brief did not report the expected finished/model_finished run")
            require(len(draft.get("questions", [])) == 1,
                    "review brief did not expose the single ledger question")
            brief_question = draft["questions"][0]
            require(brief_question.get("state") == "answered" and len(brief_question.get("checks", [])) == 1,
                    "review brief omitted the recorded settled question/check")
            brief_check = brief_question["checks"][0]
            require(brief_check.get("outcome") == "supports" and brief_check.get("evidence") == checks[0]["ref"],
                    "review brief check verdict or fixed evidence reference differs from ledger")
            require(not draft.get("sources") and "reviewer" not in brief and "reviewer" not in draft,
                    "review brief unexpectedly exposed full source entries or a named human reviewer")
            out.mkdir(parents=True, exist_ok=True)
            (out / "review-brief.http.json").write_bytes(brief_raw)
            (out / "review-brief.http-meta.json").write_text(json.dumps({
                "status": brief_status,
                "content_type": brief_content_type,
                "authorization_header_saved": False,
                "sha256": sha(brief_raw),
            }, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

            app.kill()
            url = app.start()
            api = Client(url, tokens)
            restored = must(api, "editor", "GET", path)
            restored_ref = json.loads(sql(f"SELECT raised_ref::text FROM r1_questions WHERE key='{qrow}'"))
            require(restored["state"] == "finished" and restored_ref == raised and
                    json.loads(sql(f"SELECT checks::text FROM r1_questions WHERE key='{qrow}'")) == checks and
                    json.loads(sql("SELECT coalesce(json_agg(evidence_ref ORDER BY seq)::text,'[]') FROM r1_question_events")) == events,
                    "restart changed question evidence or history")

            negative_goal = node(api, project, int(program_b["id"]), "goal", "question-evidence-negative-goal",
                                 "Negative citation control: absent evidence must be rejected.")
            negative_conclusion = node(api, project, int(program_b["id"]), "conclusion", "question-evidence-negative-draft",
                                       "Negative citation control draft.")
            must(api, "editor", "POST", project + "/findings", {
                "goal_id": negative_goal["id"], "goal_version": 1,
                "conclusion_id": negative_conclusion["id"], "conclusion_version": 1,
            }, 201)
            negative_plan = dict(plan, request_key="question-context-evidence-invalid-ref",
                                 goal_id=int(negative_goal["id"]), max_model_calls=1)
            negative = must(api, "editor", "POST", route, negative_plan, 202)
            negative_path = route + "/" + str(negative["id"])
            negative_deadline = time.monotonic() + 60
            while True:
                negative_result = must(api, "editor", "GET", negative_path)
                if negative_result["state"] not in {"pending_model", "awaiting_model", "pending_work", "awaiting_work",
                                                     "awaiting_workflow", "awaiting_execution", "cancelling"}:
                    break
                if time.monotonic() > negative_deadline:
                    raise TimeoutError("negative citation run did not terminate")
                time.sleep(.05)
            require(negative_result["state"] == "blocked" and negative_result.get("reason") == "question_step_rejected",
                    "an absent observation citation was not rejected")
            require(not negative_result["actions"] and sql("SELECT count(*) FROM r1_questions") == "1" and
                    sql("SELECT count(*) FROM executions") == "1" and len(frames) == 5,
                    "negative citation control wrote a question, executed a tool, or skipped its fixture response")
            invocation_path = f"{project}/invocations/{raised['invocation_id']}"
            require(must(api, "editor", "GET", invocation_path)["id"] == raised["invocation_id"],
                    "original editor could not read its invocation before membership withdrawal")
            sql(f"BEGIN; DELETE FROM execution_grants WHERE project_id={int(project[1:])} AND actor='editor'; "
                f"DELETE FROM members WHERE project_id={int(project[1:])} AND actor='editor'; COMMIT;")
            withdrawn_status, withdrawn_body = api.request("editor", "GET", invocation_path)
            require(withdrawn_status == 403,
                    f"former editor read the private invocation after membership withdrawal: HTTP {withdrawn_status}")
            withdrawn_json = json.dumps(withdrawn_body, ensure_ascii=False, sort_keys=True) if withdrawn_body is not None else ""
            private_invocation = invocation_rows[0]
            require(private_invocation["effective_messages_utf8"] not in withdrawn_json and
                    json.dumps(private_invocation["source_refs"], ensure_ascii=False, sort_keys=True) not in withdrawn_json,
                    "withdrawal denial response leaked the invocation's private messages or source references")
            report = {
                "status": "PASS", "backend": "Go + disposable PostgreSQL",
                "provider": "deterministic local HTTPS receiver via existing B01 fixture", "external_model_calls": 0,
                "program": {"tool": TOOL, "sha256": sha(program)}, "input_sha256": sha(INPUT),
                "execution": {"id": action["execution_id"], "state": receipt["state"], "stdout": stdout.decode(),
                              "stdout_sha256": sha(stdout)},
                "invocations": [{"id": i["id"], "snapshot_id": i.get("context_snapshot_id"), "source_refs": i["source_refs"],
                                 "effective_messages_utf8": i["effective_messages_utf8"]} for i in invocation_rows],
                "question": {"row": qrow, "raised_ref": raised, "checks": checks, "events_evidence_refs": events},
                "fixture_requests": frames, "restart_state": restored["state"],
                "review_brief": {
                    "http_status": brief_status,
                    "content_type": brief_content_type,
                    "raw_response_sha256": sha(brief_raw),
                    "raw_response_path": str(out / "review-brief.http.json"),
                    "metadata_path": str(out / "review-brief.http-meta.json"),
                    "result_reason": result["reason"],
                    "question_state": brief_question["state"],
                    "check_outcome": brief_check["outcome"],
                    "evidence_ref": brief_check["evidence"],
                    "source_bytes_or_full_source_list_exposed": bool(draft.get("sources")),
                    "evidence_reference_fields": sorted(brief_check.get("evidence", {}).keys()),
                    "named_reviewer_exposed": "reviewer" in brief or "reviewer" in draft,
                },
                "fixture_steps": FIXTURE_STEPS,
                "negative_control": {"state": negative_result["state"], "reason": negative_result["reason"],
                                     "actions": negative_result["actions"], "question_rows_after": 1,
                                     "executions_after": 1},
                "membership_withdrawal": {"method": "isolated fixture SQL transaction deletes editor execution_grants then members (no public DELETE /members route)",
                                           "invocation_id": raised["invocation_id"],
                                           "former_editor_get_status": withdrawn_status,
                                           "response_body": withdrawn_body,
                                           "private_messages_or_source_refs_leaked": False},
                "limitations": ["This is one deterministic fixture scenario, not a model quality assessment."],
            }
            out.mkdir(parents=True, exist_ok=True)
            (out / "result.json").write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            return report
        finally:
            app.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="question-context-evidence-pg-", dir="/tmp") as pg, \
         TemporaryDirectory(prefix="question-context-evidence-app-", dir="/tmp") as app:
        with database(Path(pg)) as (dsn, sql, _restart):
            result = run_case(Path(app), dsn, sql, args.out.resolve())
    print(json.dumps({"status": result["status"], "path": str(args.out.resolve() / "result.json")}, ensure_ascii=False))


if __name__ == "__main__":
    main()
