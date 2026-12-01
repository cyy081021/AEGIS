"""Deterministic service acceptance for questions raised from fixed source text.

The scripted Provider is a plumbing fixture, not a model quality test. It
records an initial question from a delivered material citation, delegates the
question to one pinned specialist, and verifies the specialist's real exporter
receipt. No external provider or real model is contacted.
"""
import argparse
import copy
import hashlib
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import database
from core_c1_joint import pin
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, require, state_from_wire, step_response
from specialist_delegation import LoggedService, prepare_case

MARKER = "State and constraints: "
SOURCE_BODY = (
    b"FIXTURE_CASE=initial-source\n"
    b"Testable claim: running the pinned a-export-v1 with the supplied second "
    b"sample should preserve public_id=ordinary and count=9 in its actual output.\n"
)
NEGATIVE_SOURCE_BODY = (
    b"FIXTURE_CASE=legacy-negative\n"
    b"This source is present, but the first round has no observation.\n"
)
MISSION = "Test the claim in the fixed source using one delegated, authorized export."
TRACE = []


def current_sources(wire):
    marker = max((i for i, message in enumerate(wire["messages"])
                  if MARKER in str(message.get("content", ""))), default=-1)
    if marker < 0:
        raise AssertionError("provider request did not carry current research state")
    start = marker - 1
    found = []
    while start >= 0:
        try:
            item = json.loads(str(wire["messages"][start].get("content", "")))
        except (ValueError, TypeError):
            break
        if not isinstance(item, dict) or not isinstance(item.get("citation_index"), int) or "content" not in item:
            break
        found.append(item)
        start -= 1
    return list(reversed(found))


def citation(sources, *, kind=None, role=None, contains=None):
    for source in sources:
        if kind is not None and source.get("kind") != kind:
            continue
        if role is not None and source.get("role") != role:
            continue
        if contains is not None and contains not in str(source.get("content", "")):
            continue
        return source["citation_index"]
    return None


def reply(_payload, wire, mode):
    state = state_from_wire(wire)
    assignment = state.get("assignment")
    questions = state.get("questions") or []
    observations = state.get("observations") or []
    completed = state.get("completed_controls") or []
    sources = current_sources(wire)
    base = {"schema_version": 1, "thought": "Deterministic initial-source acceptance fixture."}

    if mode == "legacy-negative":
        require(assignment is None and not observations and not state.get("actions"),
                "legacy-label negative must start with no observation or completed action")
        source = citation(sources, kind="material", contains="FIXTURE_CASE=legacy-negative")
        require(source is not None, "negative fixture's fixed source was not delivered")
        # This is the old DeepSeek-style display label. It must not resolve to
        # the unrelated material at the same visible citation index.
        step = dict(base, kind="propose", citations=[source], proposal={
            "statement": "The unsupported observation label should be rejected.",
            "raised_by": "obs:1", "checks": ["reproduce"],
        })
    elif assignment:
        controls = [item["control"] for item in state.get("available_controls", [])]
        require(controls == ["second_sample"], "worker received a control outside its pinned subset")
        require(not state.get("available_specialists"), "worker was offered nested delegation")
        if "second_sample" not in completed:
            step = dict(base, kind="act", action={"tool": "second_sample", "arguments": {}})
        elif questions and questions[0]["state"] == "open":
            output = citation(sources, kind="execution_output", role="second_sample-stdout", contains='"count":9')
            observation = citation(sources, kind="observation", role="second_sample-observation")
            require(output is not None and observation is not None,
                    "worker did not receive actual stdout and its committed observation")
            step = dict(base, kind="check", citations=[observation], check={
                "question_key": questions[0]["key"], "check": "reproduce",
                "evidence": observations[-1]["id"], "outcome": "supports",
                "basis": "The authorized second export returned the supplied positive count 9 unchanged.",
            })
        else:
            observation = citation(sources, kind="observation", role="second_sample-observation")
            require(observation is not None, "worker result lacks its actual observation citation")
            step = dict(base, kind="finish", summary="The actual second export preserved count 9.", citations=[observation])
    else:
        require(mode == "initial-source", "unexpected provider fixture mode")
        if not questions:
            require(not observations and not state.get("actions"),
                    "the initial source proposal must precede every action and observation")
            source = citation(sources, kind="material", role="initial-claim", contains="count=9")
            require(source is not None, "initial material with the testable claim was not delivered")
            step = dict(base, kind="propose", citations=[source], proposal={
                "statement": "The pinned exporter preserves count=9 for the supplied second sample.",
                "raised_by": str(source), "checks": ["reproduce"],
            })
        elif not state.get("delegations"):
            step = dict(base, kind="act", action={
                "tool": "delegate_output_reader", "arguments": {"question_key": questions[0]["key"]},
            })
        else:
            require(state["delegations"][-1]["state"] == "returned", "worker result was not returned")
            require(questions[0]["state"] == "answered", "real worker observation did not answer the question")
            observation = citation(sources, kind="observation", role="second_sample-observation")
            output = citation(sources, kind="execution_output", role="second_sample-stdout", contains='"count":9')
            require(observation is not None and output is not None,
                    "main agent did not receive the worker's actual output and observation")
            step = dict(base, kind="finish", summary="The delegated real export supports the source claim for this pinned sample.",
                        citations=[observation, output])

    TRACE.append({
        "mode": mode, "worker": bool(assignment), "kind": step["kind"],
        "action": step.get("action"), "proposal": step.get("proposal"),
        "citations_available": [
            {"citation_index": item["citation_index"], "kind": item.get("kind"), "id": item.get("id"),
             "role": item.get("role"), "content_sha256": hashlib.sha256(str(item["content"]).encode("utf-8")).hexdigest()}
            for item in sources
        ],
        "request_sha256": hashlib.sha256(json.dumps(wire, sort_keys=True).encode("utf-8")).hexdigest(),
    })
    return step_response(wire["model"], step)


def make_source(api, typed, project, body, role):
    material = must(api, "editor", "POST", project + "/materials", {
        "name": role, "body": body.decode("utf-8"),
    }, 201)
    snapshot = must(typed, "editor", "POST", project + "/fixed-context-snapshots", {
        "contract_version": 2,
        "sources": [pin("material", int(material["id"]), role, body)],
        "optional_source_roles": [],
    }, 201)
    return material, snapshot


def create_v2_manifests(api, project, plan, cfg):
    base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    profiles = (
        (3, "coordinate evidence review", "initial-source-main-v2"),
        (4, "examine the assigned export question", "initial-source-worker-v2"),
    )
    manifests = []
    for profile_version, role, label in profiles:
        config = dict(base, provider=cfg["provider"], model=cfg["model"], budget=64000,
                      goal=MISSION, system=role, capability="words@1")
        must(api, "owner", "PUT", project + "/agent-configs/research-step", {
            "revision": profile_version - 1, "config": config,
        }, 200)
        manifests.append(must(api, "owner", "POST", project + "/agent-manifests", {
            "profile": "research-step", "version": profile_version,
            "request_key": "fixed-source-questions-" + label,
            "contract_version": 2, "result_profile": "research-step",
            "provider_protocol": cfg["protocol"], "prompt_profile_version": 2,
        }, 201))
    # Create a distinct immutable config/manifest revision; profile versions 1
    # and 2 from prepare_case remain intact as the v1 compatibility fixtures.
    # The loop above intentionally publishes each successive profile version.
    main = manifests[0]
    worker = manifests[1]
    plan["manifest_id"], plan["manifest_version"] = int(main["id"]), int(main["version"])
    plan["specialists"][0]["manifest_id"] = int(worker["id"])
    plan["specialists"][0]["manifest_version"] = int(worker["version"])
    return main, worker


def prepare_plans(api, typed, project, base_plan, cfg):
    plan = copy.deepcopy(base_plan)
    plan["purpose"] = MISSION
    plan["question_sources_contract"] = "fixed-source-questions@1"
    plan["tools"] = [tool for tool in plan["tools"] if tool["control"] == "second_sample"]
    plan["max_executions"] = 1
    plan["budget"]["max_executions"] = 1

    source, snapshot = make_source(api, typed, project, SOURCE_BODY, "initial-claim")
    plan["initial_snapshot_id"] = int(snapshot["id"])
    old_plan = copy.deepcopy(plan)
    old_plan["manifest_id"] = int(base_plan["manifest_id"])
    old_plan["manifest_version"] = int(base_plan["manifest_version"])
    old_plan["specialists"][0]["manifest_id"] = int(base_plan["specialists"][0]["manifest_id"])
    old_plan["specialists"][0]["manifest_version"] = int(base_plan["specialists"][0]["manifest_version"])
    main_manifest, worker_manifest = create_v2_manifests(api, project, plan, cfg)
    return plan, old_plan, source, snapshot, main_manifest, worker_manifest


def wait_run(api, path, seconds=180):
    deadline = time.monotonic() + seconds
    active = {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow",
              "awaiting_execution", "cancelling"}
    while True:
        result = must(api, "editor", "GET", path)
        if result["state"] not in active:
            return result
        if time.monotonic() > deadline:
            raise TimeoutError("fixed-source research run did not terminate")
        time.sleep(0.08)


def save_run(api, project, run, out, prefix):
    (out / f"{prefix}-run.json").write_text(json.dumps(run, indent=2), encoding="utf-8")
    for ordinal, call in enumerate(run.get("invocations", []), 1):
        receipt = must(api, "editor", "GET", project + "/invocations/" + str(call["id"]))
        (out / f"{prefix}-invocation-{ordinal}.json").write_text(json.dumps(receipt, indent=2), encoding="utf-8")
    brief = must(api, "editor", "GET", project + "/research-checks/" + str(run["id"]) + "/review-brief")
    (out / f"{prefix}-review-brief.json").write_text(json.dumps(brief, indent=2), encoding="utf-8")
    return brief


def exercise(tmp, dsn, sql, out):
    binary, env, tokens, program = deployment(tmp, dsn)
    cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=32768, provider_max_generation_tokens=1024)
    provider_file = tmp / "providers.json"
    provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}), encoding="utf-8")
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(provider_file), OPENAI_API_KEY=FIXTURE_KEY,
               DEEPSEEK_API_KEY="", AEGIS_WORKERS="1")
    out.mkdir(parents=True, exist_ok=False)
    app = LoggedService(binary, env, out / "service.log")

    fixture_case = {"mode": "initial-source"}

    def request_mode(_content):
        return fixture_case["mode"]

    with cloud_fixture(tmp, respond=reply, request_mode=request_mode) as (proxy, cert, frames, release):
        env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        try:
            api = Client(app.start(), tokens)
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
            project, base_plan = prepare_case(api, typed, program, cfg)

            # A prompt-v2 request cannot silently reuse an immutable v1 config
            # version. The service must reject that request without adding a
            # second interpretation of the old profile revision.
            project_id = int(project[1:])
            before_manifests = int(sql(f"SELECT count(*) FROM coreb_manifests WHERE project_id={project_id}"))
            conflict_status, conflict_body = api.request("owner", "POST", project + "/agent-manifests", {
                "profile": "research-step", "version": int(base_plan["manifest_version"]),
                "request_key": "fixed-source-prompt-v2-on-old-config-negative",
                "contract_version": 2, "result_profile": "research-step",
                "provider_protocol": cfg["protocol"], "prompt_profile_version": 2,
            })
            require(conflict_status == 409 and conflict_body.get("reason") == "manifest_prompt_profile_changed",
                    f"old config version reused a new prompt instead of conflicting: {conflict_status} {conflict_body}")
            after_manifests = int(sql(f"SELECT count(*) FROM coreb_manifests WHERE project_id={project_id}"))
            require(after_manifests == before_manifests, "prompt-version conflict inserted a manifest")
            (out / "prompt-profile-reuse-rejection.json").write_text(json.dumps({
                "status": conflict_status, "response": conflict_body,
                "manifests_before_after": [before_manifests, after_manifests],
                "existing_config_version": base_plan["manifest_version"], "requested_prompt_profile_version": 2,
            }, indent=2), encoding="utf-8")
            plan, old_plan, source, snapshot, main_manifest, worker_manifest = prepare_plans(api, typed, project, base_plan, cfg)
            manifests = [
                must(api, "editor", "GET", project + "/agent-manifests/" + str(item["id"]))
                for item in (main_manifest, worker_manifest)
            ]
            (out / "manifests-v2.json").write_text(json.dumps(manifests, indent=2), encoding="utf-8")

            # Opting into fixed-source proposal citations requires Manifest prompt
            # v2. The old v1 manifests remain available as a compatibility negative.
            before_runs = int(sql(f"SELECT count(*) FROM export_check_runs WHERE project_id={int(project[1:])}"))
            before_invocations = int(sql(f"SELECT count(*) FROM coreb_invocations WHERE project_id={int(project[1:])}"))
            status, rejected = api.request("editor", "POST", project + "/research-checks", old_plan)
            require(status == 400, f"fixed-source plan with v1 manifests was not rejected: HTTP {status} {rejected}")
            require(int(sql(f"SELECT count(*) FROM export_check_runs WHERE project_id={int(project[1:])}")) == before_runs,
                    "v1 compatibility rejection inserted a run")
            require(int(sql(f"SELECT count(*) FROM coreb_invocations WHERE project_id={int(project[1:])}")) == before_invocations,
                    "v1 compatibility rejection inserted an Invocation")
            (out / "manifest-v1-rejection.json").write_text(json.dumps({
                "status": status, "response": rejected, "runs_before_after": [before_runs, before_runs],
                "invocations_before_after": [before_invocations, before_invocations],
                "old_main_manifest": base_plan["manifest_id"],
                "old_worker_manifest": base_plan["specialists"][0]["manifest_id"],
            }, indent=2), encoding="utf-8")

            # Prove an old observation display label is not accepted just because
            # the first request has a fixed material at citation index 1.
            negative_source, negative_snapshot = make_source(api, typed, project, NEGATIVE_SOURCE_BODY, "negative-source")
            negative_plan = copy.deepcopy(plan)
            negative_plan["purpose"] = "Legacy citation label negative fixture."
            negative_plan["request_key"] = "fixed-source-legacy-label-negative"
            negative_plan["initial_snapshot_id"] = int(negative_snapshot["id"])
            fixture_case["mode"] = "legacy-negative"
            negative = must(api, "editor", "POST", project + "/research-checks", negative_plan, 202)
            negative_path = project + "/research-checks/" + str(negative["id"])
            negative_result = wait_run(api, negative_path)
            save_run(api, project, negative_result, out, "legacy-label-negative")
            require(negative_result["state"] == "blocked" and negative_result.get("reason") == "question_step_rejected",
                    f"obs:1 with no observations was not rejected: {negative_result.get('state')} {negative_result.get('reason')}")
            require(not negative_result.get("actions"), "invalid legacy citation caused a tool action")
            require(int(sql(f"SELECT count(*) FROM r1_questions WHERE project={int(project[1:])} AND run_id={int(negative['id'])}")) == 0,
                    "invalid legacy citation inserted a question")
            require(int(sql(f"SELECT count(*) FROM executions WHERE project_id={int(project[1:])}")) == 0,
                    "legacy-label negative unexpectedly executed a tool")
            TRACE.append({"mode": "legacy-negative", "state": negative_result["state"],
                          "reason": negative_result["reason"], "actions": 0, "questions": 0})

            fixture_case["mode"] = "initial-source"
            created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
            path = project + "/research-checks/" + str(created["id"])
            result = wait_run(api, path)
            brief = save_run(api, project, result, out, "initial-source")
            require(result["state"] == "finished", f"positive run ended {result['state']}: {result.get('reason')}")
            require(len(result.get("invocations", [])) == 6 and len(frames) == 7,
                    "expected six successful provider rounds plus one rejected legacy-label round")
            require(len(result.get("actions", [])) == 1, "expected exactly one real authorized exporter action")
            action = result["actions"][0]
            require(action["control"] == "second_sample" and action.get("delegation") == 1,
                    "the only real tool execution was not performed by the assigned worker")
            require(result["delegations"][0]["state"] == "returned", "worker did not return a completed result")
            require([call.get("delegation", 0) for call in result["invocations"]] == [0, 0, 1, 1, 1, 0],
                    "main/worker Invocation lineage is incorrect")
            question = brief["draft"]["questions"][0]
            require(question["state"] == "answered", "ReviewBrief did not retain the worker's supported result")
            raised_raw = sql(
                "SELECT raised_ref::text FROM r1_questions WHERE project=" + str(int(project[1:])) +
                " AND run_id=" + str(int(result["id"])) + " AND key='" + question["key"] + "'"
            )
            require(bool(raised_raw), "question ledger omitted the persisted fixed-source reference")
            raised = json.loads(raised_raw)
            (out / "initial-source-raised-ref.json").write_text(json.dumps(raised, indent=2), encoding="utf-8")
            require(raised.get("kind") == "material" and int(raised.get("id")) == int(source["id"]),
                    "initial question was not bound to its actual fixed material")
            require(raised.get("invocation_id") == result["invocations"][0]["id"] and
                    raised.get("snapshot_id") == snapshot["id"], "raised reference lost its initial Invocation/snapshot provenance")
            require(result.get("actions") and len(result["actions"]) == 1,
                    "question was not proposed before any control/execution")
            first_trace = next(row for row in TRACE if row.get("mode") == "initial-source" and row.get("kind") == "propose")
            require(first_trace["worker"] is False and first_trace["action"] is None,
                    "initial proposal was not a main-agent, no-action turn")
            require(first_trace["proposal"]["raised_by"].isdigit(),
                    "initial question did not use a decimal fixed-source citation index")
            first_receipt = must(api, "editor", "GET", project + "/invocations/" + str(result["invocations"][0]["id"]))
            actual_material = next((ref for ref in first_receipt.get("source_refs", [])
                                    if ref.get("kind") == "material" and int(ref.get("id", 0)) == int(source["id"])), None)
            require(actual_material is not None and actual_material.get("citation_index") == int(first_trace["proposal"]["raised_by"]),
                    "proposal's citation index did not identify the actually delivered fixed material")
            require(question["checks"] and question["checks"][0].get("evidence", {}).get("kind") == "observation",
                    "completed check was grounded in material rather than actual tool observation")

            execution = must(api, "viewer", "GET", project + "/research-executions/" + str(action["execution_id"]))
            (out / "worker-execution.json").write_text(json.dumps(execution, indent=2), encoding="utf-8")
            stdout = next(member for member in execution["output_members"] if member["role"] == "stdout")
            import urllib.request
            req = urllib.request.Request(api.base + f"{project}/artifacts/{stdout['artifact_id']}/versions/{stdout['artifact_version']}/content",
                                         headers={"Authorization": "Bearer " + tokens["viewer"]})
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=20) as response:
                raw_stdout = response.read()
            require(json.loads(raw_stdout)[0]["count"] == 9, "worker's actual exporter output did not contain count 9")
            (out / "worker-stdout.bin").write_bytes(raw_stdout)

            # Prove recovery of a terminal run does not produce another provider
            # request or exporter execution.
            before_frames = len(frames)
            before_execs = int(sql(f"SELECT count(*) FROM executions WHERE project_id={int(project[1:])}"))
            app.kill()
            api = Client(app.start(), tokens)
            restored = must(api, "editor", "GET", path)
            time.sleep(0.7)
            require(restored == result and len(frames) == before_frames,
                    "finished run recovery sent an additional Provider request")
            require(int(sql(f"SELECT count(*) FROM executions WHERE project_id={int(project[1:])}")) == before_execs == 1,
                    "finished run recovery repeated the native tool execution")
            TRACE.append({"mode": "recovery", "additional_provider_requests": 0, "additional_executions": 0})

            (out / "provider-frames.json").write_text(json.dumps(frames, indent=2), encoding="utf-8")
            (out / "decision-trace.json").write_text(json.dumps(TRACE, indent=2), encoding="utf-8")
            summary = {
                "status": "PASS", "provider": "deterministic local fixture", "real_model_calls": 0,
                "external_provider_calls": 0, "provider_requests": len(frames), "actual_tool_executions": 1,
                "tool_actor": "worker", "initial_source_kind": raised["kind"],
                "initial_source_id": raised["id"], "initial_question_state": question["state"],
                "v1_manifest_rejected_before_run": True, "legacy_obs_label_rejected_without_observation": True,
                "restart_additional_provider_requests": 0, "restart_additional_executions": 0,
                "limitations": ["Scripted sequence validates plumbing and provenance, not model discovery or judgment."],
            }
            (out / "result.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")
            return summary
        finally:
            app.kill()
            (out / "provider-frames.json").write_text(json.dumps(frames, indent=2), encoding="utf-8")
            (out / "decision-trace.json").write_text(json.dumps(TRACE, indent=2), encoding="utf-8")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="codex-initial-source-pg-", dir="/tmp") as pg, \
            TemporaryDirectory(prefix="codex-initial-source-app-", dir="/tmp") as tmp:
        with database(Path(pg)) as (dsn, sql, _restart):
            result = exercise(Path(tmp), dsn, sql, args.out.resolve())
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
