"""Deterministic PostgreSQL acceptance for Finding correction and revision.

The local Provider fixture exercises bounded correction, scope revision, and
counter-observation scenarios. It checks runtime plumbing and persistence, not
autonomous discovery, model judgment, or vulnerability quality.
"""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time
from tempfile import TemporaryDirectory
import urllib.request

from acceptance import ROOT, database
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, read_artifact as read_execution_member, require, state_from_wire, step_response
from specialist_delegation import LoggedService, prepare_case
import specialist_initial_source as initial

MISSION = "Compare two fixed export samples."
CLAIM = (
    b"FIXTURE_CASE=specialist-revision\n"
    b"Claim: every fixed sample preserves count=9.\n"
)
SCENARIO = "counter-observation"
ACTIVE = {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow",
          "awaiting_execution", "cancelling"}
TRACE = []


def source(sources, *, kind=None, role=None, contains=None, ref_id=None):
    expected_id = str(ref_id) if ref_id is not None else None
    if expected_id is not None and expected_id.startswith("obs:"):
        expected_id = expected_id[4:]
    for item in sources:
        if kind is not None and item.get("kind") != kind:
            continue
        if role is not None and item.get("role") != role:
            continue
        if contains is not None and contains not in str(item.get("content", "")):
            continue
        if expected_id is not None:
            actual_id = str(item.get("id", ""))
            if actual_id.startswith("obs:"):
                actual_id = actual_id[4:]
            if actual_id != expected_id:
                continue
        return item
    return None


def response(_payload, wire, _mode):
    state = state_from_wire(wire)
    questions = state.get("questions") or []
    observations = state.get("observations") or []
    completed = state.get("completed_controls") or []
    findings = state.get("recorded_findings") or []
    sources = initial.current_sources(wire)
    base = {"schema_version": 1, "thought": "Fixture."}
    require(not state.get("assignment"), "revision fixture must exercise one main Agent only")

    def material():
        return source(sources, kind="material", role="revision-claim")

    if not questions:
        require(not observations and not completed and not findings,
                "the source question must precede all executions and Findings")
        item = material()
        require(item is not None, "fixed claim material was not delivered")
        statement = {
            "counter-observation": "Every fixed sample outputs count=9.",
            "correction": "Sample 1 outputs count=9.",
            "scope": "Sample 2 outputs count=9.",
        }[SCENARIO]
        step = dict(base, kind="propose", citations=[item["citation_index"]], proposal={
            "statement": statement, "raised_by": str(item["citation_index"]), "checks": ["reproduce"],
        })
    elif SCENARIO == "counter-observation":
        q = questions[0]
        if "second_sample" not in completed:
            step = dict(base, kind="act", action={"tool": "second_sample", "arguments": {}})
        elif q["state"] == "open" and "first_sample" not in completed:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":9')
            require(obs and output, "count-9 check lacks actual observation/stdout sources")
            step = dict(base, kind="check", citations=[obs["citation_index"], output["citation_index"]], check={
                "question_key": q["key"], "check": "reproduce", "evidence": observation["id"],
                "outcome": "supports", "basis": "Sample 2 output contains count 9.",
            })
        elif q["state"] == "answered" and not findings:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            item = material()
            output = source(sources, kind="execution_output", contains='"count":9')
            require(obs and item and output, "initial assessment lacks fixed material and count-9 evidence")
            assessment = {
                "question_key": q["key"], "question_outcome": "supports",
                "title": "All fixed samples output count 9", "severity": "informational",
                "severity_basis": "Only sample 2 was tested; this claim generalizes beyond it.",
                "impact": "Sample 2 returned 9; sample 1 is untested. No vulnerability is established.",
                "conditions": ["Before sample 1 is tested."],
                "reproduction": ["Run second_sample.", "Read stdout count."],
                "remediation": "Reassess after another sample.",
            }
            citations = [item["citation_index"], obs["citation_index"], output["citation_index"]]
            step = dict(base, kind="act", citations=citations, action={"tool": "record_finding", "arguments": assessment})
        elif q["state"] == "answered" and "first_sample" not in completed:
            step = dict(base, kind="act", action={"tool": "first_sample", "arguments": {}})
        elif q["state"] == "answered" and "first_sample" in completed:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":7')
            require(obs and output, "counter-check lacks actual count-7 observation/stdout")
            citations = [obs["citation_index"], output["citation_index"]]
            step = dict(base, kind="act", citations=citations, action={"tool": "reopen_question", "arguments": {
                "question_key": q["key"], "evidence": observation["id"],
                "reason": "Sample 1 returned 7, challenging the universal claim.",
            }})
        elif q["state"] == "open" and "first_sample" in completed:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":7')
            require(obs and output, "counter-check lacks actual count-7 observation/stdout")
            step = dict(base, kind="check", citations=[obs["citation_index"], output["citation_index"]], check={
                "question_key": q["key"], "check": "reproduce", "evidence": observation["id"],
                "outcome": "contradicts", "basis": "Sample 1 output contains 7, contradicting the universal claim.",
            })
        elif q["state"] == "refuted" and findings and findings[-1].get("disposition") != "withdrawn":
            finding = findings[-1]
            item = material()
            obs_sources = [source(sources, kind="observation", ref_id=x["id"]) for x in observations]
            outputs = [source(sources, kind="execution_output", contains='"count":9'),
                       source(sources, kind="execution_output", contains='"count":7')]
            require(item and all(obs_sources) and all(outputs), "withdrawal lacks original material and both actual observations")
            citations = [item["citation_index"]] + [x["citation_index"] for x in obs_sources + outputs]
            step = dict(base, kind="act", citations=citations, action={"tool": "revise_finding", "arguments": {
                "question_key": q["key"], "finding_id": finding["finding_id"],
                "expected_revision": finding["finding_revision"],
                "expected_conclusion_version": finding["conclusion_version"],
                "disposition": "withdrawn", "reason": "Sample 1 contradicts the universal claim; withdraw the overbroad assessment.",
            }})
        else:
            require(q["state"] == "refuted" and findings and findings[-1].get("disposition") == "withdrawn",
                    "counter-observation did not reach an accepted withdrawn state")
            step = dict(base, kind="finish", summary="Sample 1 refuted the universal count-9 claim. The prior assessment was withdrawn; no vulnerability is established.")
    elif SCENARIO == "correction":
        q = questions[0]
        if "first_sample" not in completed:
            step = dict(base, kind="act", action={"tool": "first_sample", "arguments": {}})
        elif q["state"] == "open" and not findings:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":7')
            require(obs and output, "intentional misread needs the actual count-7 observation/stdout")
            step = dict(base, kind="check", citations=[obs["citation_index"], output["citation_index"]], check={
                "question_key": q["key"], "check": "reproduce", "evidence": observation["id"],
                "outcome": "supports", "basis": "The output is read as count 9 (intentional fixture misread).",
            })
        elif q["state"] == "answered" and not findings:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            item = material()
            output = source(sources, kind="execution_output", contains='"count":7')
            require(obs and item and output, "misread Finding lacks its bound observation/stdout")
            args = {
                "question_key": q["key"], "question_outcome": "supports",
                "title": "Sample 1 preserves count 9", "severity": "informational",
                "severity_basis": "The initial reading of Sample 1 was mistaken.",
                "impact": "A single sample was misread; no vulnerability is established.",
                "conditions": ["Initial assessment based on the misread Sample 1 output."],
                "reproduction": ["Run first_sample.", "Read its stdout count."],
                "remediation": "Correct the check using the same observation.",
            }
            step = dict(base, kind="act", citations=[item["citation_index"], obs["citation_index"], output["citation_index"]],
                        action={"tool": "record_finding", "arguments": args})
        elif q["state"] == "answered" and findings:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":7')
            require(obs and output, "correction must cite the same bound observation and its count-7 stdout")
            step = dict(base, kind="act", citations=[obs["citation_index"], output["citation_index"]],
                        action={"tool": "correct_question_check", "arguments": {
                            "question_key": q["key"], "check": "reproduce", "outcome": "contradicts",
                            "basis": "The same Sample 1 stdout contains count 7, not count 9.",
                            "reason": "Correct the original misreading of this same observation.",
                        }})
        elif q["state"] == "refuted" and findings and findings[-1].get("disposition") != "withdrawn":
            finding = findings[-1]
            item = material()
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":7')
            require(item and obs and output, "withdrawal needs the corrected check's same evidence")
            step = dict(base, kind="act", citations=[item["citation_index"], obs["citation_index"], output["citation_index"]],
                        action={"tool": "revise_finding", "arguments": {
                            "question_key": q["key"], "finding_id": finding["finding_id"],
                            "expected_revision": finding["finding_revision"],
                            "expected_conclusion_version": finding["conclusion_version"],
                            "disposition": "withdrawn", "reason": "The corrected same observation refutes the original assessment.",
                        }})
        else:
            require(q["state"] == "refuted" and findings and findings[-1].get("disposition") == "withdrawn",
                    "correction was not reflected in the accepted question and Finding state")
            step = dict(base, kind="finish", summary="The original check was corrected using the same Sample 1 evidence; the prior Finding was withdrawn.")
    else:  # scope
        q = questions[0]
        if "second_sample" not in completed:
            step = dict(base, kind="act", action={"tool": "second_sample", "arguments": {}})
        elif q["state"] == "open" and not findings:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":9')
            require(obs and output, "scope check lacks actual Sample 2 observation/stdout")
            step = dict(base, kind="check", citations=[obs["citation_index"], output["citation_index"]], check={
                "question_key": q["key"], "check": "reproduce", "evidence": observation["id"],
                "outcome": "supports", "basis": "Sample 2 output contains count 9.",
            })
        elif q["state"] == "answered" and not findings:
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            item = material()
            output = source(sources, kind="execution_output", contains='"count":9')
            require(obs and item and output, "scope Finding lacks actual Sample 2 evidence")
            args = {
                "question_key": q["key"], "question_outcome": "supports",
                "title": "Both samples preserve count 9", "severity": "informational",
                "severity_basis": "Only Sample 2 was inspected; the title overstates coverage.",
                "impact": "The available observation supports Sample 2 only; Sample 1 is untested.",
                "conditions": ["Only Sample 2 has been checked."],
                "reproduction": ["Run second_sample.", "Read its stdout count."],
                "remediation": "Restrict the conclusion to Sample 2 unless more evidence is collected.",
            }
            step = dict(base, kind="act", citations=[item["citation_index"], obs["citation_index"], output["citation_index"]],
                        action={"tool": "record_finding", "arguments": args})
        elif q["state"] == "answered" and findings and findings[-1].get("disposition") != "revised":
            finding = findings[-1]
            item = material()
            observation = observations[-1]
            obs = source(sources, kind="observation", ref_id=observation["id"])
            output = source(sources, kind="execution_output", contains='"count":9')
            require(item and obs and output, "scope revision must reuse the recorded Sample 2 evidence")
            revised = {
                "question_key": q["key"], "question_outcome": "supports",
                "title": "Sample 2 preserves count 9", "severity": "informational",
                "severity_basis": "One observed sample supports only its own measured output.",
                "impact": "Sample 2 returned 9. No conclusion is drawn about Sample 1 or untested samples.",
                "conditions": ["The observation is limited to Sample 2."],
                "reproduction": ["Run second_sample.", "Read the recorded stdout count."],
                "remediation": "Test additional samples before making a broader claim.",
            }
            step = dict(base, kind="act", citations=[item["citation_index"], obs["citation_index"], output["citation_index"]],
                        action={"tool": "revise_finding", "arguments": {
                            "question_key": q["key"], "finding_id": finding["finding_id"],
                            "expected_revision": finding["finding_revision"],
                            "expected_conclusion_version": finding["conclusion_version"],
                            "disposition": "revised", "reason": "Narrow the assessment to the only checked object.",
                            "assessment": revised,
                        }})
        else:
            require(q["state"] == "answered" and findings and findings[-1].get("disposition") == "revised",
                    "scope narrowing was not reflected in the accepted Finding state")
            step = dict(base, kind="finish", summary="The finding is limited to Sample 2; Sample 1 and other samples remain untested.")

    TRACE.append({"kind": step["kind"], "action": step.get("action"), "proposal": step.get("proposal"),
                  "check": step.get("check"), "questions": questions,
                  "findings": findings,
                  "request_sha256": hashlib.sha256(json.dumps(wire, sort_keys=True).encode()).hexdigest()})
    return step_response(wire["model"], step)


def save_run(api, project, result, out, prefix):
    (out / f"{prefix}-run.json").write_text(json.dumps(result, indent=2), encoding="utf-8")
    capacities = []
    for ordinal, call in enumerate(result.get("invocations", []), 1):
        receipt = must(api, "editor", "GET", project + "/invocations/" + str(call["id"]))
        (out / f"{prefix}-invocation-{ordinal}.json").write_text(json.dumps(receipt, indent=2), encoding="utf-8")
        capacity = receipt.get("capacity") or {}
        capacities.append({"ordinal": ordinal, "invocation_id": call["id"], "state": receipt.get("state"),
                           "capacity_status": receipt.get("capacity_status"),
                           "input_bytes": capacity.get("input_bytes"),
                           "max_input_bytes": capacity.get("max_input_bytes"),
                           "count_mode": capacity.get("count_mode")})
    (out / f"{prefix}-capacity-by-round.json").write_text(json.dumps(capacities, indent=2), encoding="utf-8")
    return result


def read_artifact(api, project, tokens, record):
    path = f"{project}/artifacts/{record['artifact_id']}/versions/{record['artifact_version']}/content"
    req = urllib.request.Request(api.base + path, headers={"Authorization": "Bearer " + tokens["viewer"]})
    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=20) as response:
        return response.read()


def source_sha_manifest():
    files = [ROOT / "go.mod", ROOT / "go.sum"]
    for dirname in ("cmd", "internal"):
        root = ROOT / dirname
        if root.exists():
            files.extend(root.rglob("*.go"))
    unique = sorted({item.resolve() for item in files if item.is_file()})
    return [{"path": str(item.relative_to(ROOT)).replace("\\", "/"),
             "sha256": hashlib.sha256(item.read_bytes()).hexdigest()} for item in unique]


def exercise(tmp, dsn, sql, out, *, max_input_bytes=32768, scenario="counter-observation"):
    global TRACE
    TRACE = []
    global SCENARIO
    SCENARIO = scenario
    profiles = {
        "counter-observation": {"calls": 9, "fault_calls": 8, "executions": 2},
        "correction": {"calls": 7, "fault_calls": 6, "executions": 1},
        "scope": {"calls": 6, "fault_calls": 5, "executions": 1},
    }
    expected = profiles[scenario]
    claim = {
        "counter-observation": CLAIM,
        "correction": b"FIXTURE_CASE=specialist-revision-correction\nClaim: sample 1 outputs count=9.\n",
        "scope": b"FIXTURE_CASE=specialist-revision-scope\nClaim: sample 2 outputs count=9.\n",
    }[scenario]
    mission = {
        "counter-observation": MISSION,
        "correction": "Correct a misread of the first fixed sample using the same observation.",
        "scope": "Limit the assessment to the second fixed sample that was actually checked.",
    }[scenario]
    binary, env, tokens, program = deployment(tmp, dsn)
    binary_sha256 = hashlib.sha256(Path(binary).read_bytes()).hexdigest()
    cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=max_input_bytes, provider_max_generation_tokens=1024)
    provider_file = tmp / "providers.json"
    provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}), encoding="utf-8")
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(provider_file), OPENAI_API_KEY=FIXTURE_KEY,
               DEEPSEEK_API_KEY="", AEGIS_WORKERS="1")
    out.mkdir(parents=True, exist_ok=False)
    source_manifest = source_sha_manifest()
    (out / "source-sha256.json").write_text(json.dumps({
        "service_binary_sha256": binary_sha256, "go_sources": source_manifest,
    }, indent=2), encoding="utf-8")
    app = LoggedService(binary, env, out / "service.log")
    with cloud_fixture(tmp, respond=response, request_mode=lambda _content: "revision-fixture") as (proxy, cert, frames, _release):
        env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        try:
            api = Client(app.start(), tokens)
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
            project, plan = prepare_case(api, typed, program, cfg)
            source_material, source_snapshot = initial.make_source(api, typed, project, claim, "revision-claim")
            plan["initial_snapshot_id"] = int(source_snapshot["id"])
            plan["purpose"] = mission
            plan["request_key"] = "specialist-finding-revision-001"
            plan["revision_contract"] = "research-revision@1"
            plan["findings_contract"] = "finding-assessment@2"
            plan["question_sources_contract"] = "fixed-source-questions@1"
            allowed_controls = {"first_sample", "second_sample"}
            # The inherited (unused) Worker profile names second_sample. Keep
            # that declared control for correction; the one-execution budget
            # and assertions still enforce first_sample as its sole experiment.
            selected_control = {"scope": "second_sample"}.get(scenario)
            if selected_control:
                allowed_controls = {selected_control}
            plan["tools"] = [tool for tool in plan["tools"] if tool["control"] in allowed_controls]
            plan["max_model_calls"] = expected["calls"]
            plan["budget"] = {"max_model_calls": expected["calls"]}
            plan["max_executions"] = expected["executions"]
            plan["wall_seconds"] = 240
            main_manifest, _worker_manifest = initial.create_v2_manifests(api, project, plan, cfg, mission=mission)
            plan["manifest_id"], plan["manifest_version"] = int(main_manifest["id"]), int(main_manifest["version"])
            (out / "plan.json").write_text(json.dumps(plan, indent=2), encoding="utf-8")
            manifests = [must(api, "owner", "GET", project + "/agent-manifests/" + str(item["id"]))
                         for item in (main_manifest, _worker_manifest)]
            (out / "manifests.json").write_text(json.dumps(manifests, indent=2), encoding="utf-8")
            if max_input_bytes != 32768:
                (out / "capacity-contrast.json").write_text(json.dumps({
                    "purpose": f"explicit existing capacity for the deterministic {scenario} revision test; no production limit change",
                    "previous_attempt": {"directory": "work/specialist-revision-003", "input_bytes": 34395,
                                         "max_input_bytes": 32768, "result": "round-6 input_rejected; run blocked before reopen"},
                    "current_profile": {"max_input_bytes": max_input_bytes,
                                        "provider_max_generation_tokens": 1024,
                                        "budget_calls": expected["calls"], "budget_executions": expected["executions"]},
                    "scenario": scenario,
                    "unchanged": ["deterministic local provider", "fixed sample bytes", "Context algorithm", "production capacity"],
                    "capacity_sha256": main_manifest.get("capacity_sha256"),
                    "manifest_digest": main_manifest.get("digest"),
                }, indent=2), encoding="utf-8")
            (out / "initial-source.json").write_text(json.dumps({"material": source_material, "snapshot": source_snapshot}, indent=2), encoding="utf-8")

            sql("""CREATE FUNCTION codex_reject_finding_revision_audit() RETURNS trigger LANGUAGE plpgsql AS $$
                BEGIN IF NEW.action='finding.agent_assessment.revise' THEN RAISE EXCEPTION 'injected revision audit failure'; END IF; RETURN NEW; END $$;
                CREATE TRIGGER codex_reject_finding_revision_audit BEFORE INSERT ON audit_events
                FOR EACH ROW EXECUTE FUNCTION codex_reject_finding_revision_audit()""")

            created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
            run_id = int(created["id"])
            path = project + "/research-checks/" + str(run_id)
            project_id = int(project[1:])
            trigger_active = True
            fault = None
            result = None
            deadline = time.monotonic() + 240

            while time.monotonic() < deadline:
                result = must(api, "editor", "GET", path)
                log_text = app.log.read_text(errors="replace") if app.log.exists() else ""
                # The database trigger only emits this text for the revision audit
                # insert, so this is server-side evidence that the action reached it.
                if "injected revision audit failure" in log_text:
                    result = must(api, "editor", "GET", path)
                    current = json.loads(sql(f"SELECT to_jsonb(f)::text FROM findings f WHERE project_id={project_id} LIMIT 1"))
                    checkpoint_count = int(sql(f"SELECT jsonb_array_length(checkpoint->'model_findings') FROM export_check_runs WHERE project_id={project_id} AND id={run_id}"))
                    versions = int(sql(f"SELECT count(*) FROM graph_node_versions WHERE project_id={project_id} AND node_id={current['conclusion_id']}"))
                    sets = int(sql(f"SELECT count(*) FROM finding_evidence_sets WHERE project_id={project_id} AND finding_id={current['id']}"))
                    artifacts = int(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project_id} AND name LIKE 'agent-finding-assessment-%'"))
                    audits = int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={project_id} AND action='finding.agent_assessment.revise'"))
                    executions = int(sql(f"SELECT count(*) FROM executions WHERE project_id={project_id}"))
                    event_rows = sql(
                        "SELECT coalesce(json_agg(json_build_object('seq',seq,'kind',kind,'check_kind',check_kind,'outcome',outcome,'reason',reason,'caused_by',caused_by,'evidence_ref',evidence_ref) ORDER BY seq),'[]'::json)::text "
                        f"FROM r1_question_events WHERE project={project_id} AND run_id={run_id}")
                    question_checks = sql(f"SELECT checks::text FROM r1_questions WHERE project={project_id} AND run_id={run_id} LIMIT 1")
                    fault = {"scenario": scenario, "run": result, "finding": current,
                             "question_checks": json.loads(question_checks), "question_events": json.loads(event_rows),
                             "model_findings_checkpoint_count": checkpoint_count,
                             "conclusion_versions": versions, "evidence_sets": sets, "assessment_artifacts": artifacts,
                             "revision_audit_events": audits, "executions": executions,
                             "provider_requests": len(frames), "service_log_tail": log_text[-10000:]}
                    # Preserve the observation before any assertion can abort this attempt.
                    (out / "fault-before-retry.json").write_text(json.dumps(fault, indent=2), encoding="utf-8")
                    save_run(api, project, result, out, "before-retry")
                    require(result["state"] in {"awaiting_model", "pending_model"},
                            f"audit failure left revision receipt nonretryable: {result['state']} {result.get('reason')}")
                    require(checkpoint_count == 1 and current["status"] == "candidate" and current["revision"] == 1 and
                            current["conclusion_version"] == 1 and current["evidence_set_version"] == 1,
                            "failed revision partially changed checkpoint or current Finding")
                    require(versions == sets == artifacts == 1 and audits == 0 and
                            executions == expected["executions"] and len(frames) == expected["fault_calls"],
                            "failed revision left partial persistent rows or unexpectedly redispatched")
                    app.kill()
                    sql("DROP TRIGGER codex_reject_finding_revision_audit ON audit_events; DROP FUNCTION codex_reject_finding_revision_audit()")
                    trigger_active = False
                    api = Client(app.start(), tokens)
                    fault["service_restarted_after_trigger_removed"] = True
                    (out / "fault-before-retry.json").write_text(json.dumps(fault, indent=2), encoding="utf-8")
                    break
                if result["state"] not in ACTIVE:
                    save_run(api, project, result, out, "unexpected-terminal")
                    raise AssertionError(f"run terminated before finding revision audit fault: {result['state']} {result.get('reason')}")
                time.sleep(0.08)

            require(fault is not None, "did not capture the injected Finding revision audit failure")
            deadline = time.monotonic() + 180
            while time.monotonic() < deadline:
                result = must(api, "editor", "GET", path)
                if result["state"] == "finished":
                    break
                if result["state"] not in ACTIVE:
                    save_run(api, project, result, out, "restart-terminal")
                    raise AssertionError(f"restarted run terminated unexpectedly: {result['state']} {result.get('reason')}")
                time.sleep(0.08)
            require(result["state"] == "finished", "restart did not retry the original revise_finding response")
            save_run(api, project, result, out, "final")
            (out / "provider-frames.json").write_text(json.dumps(frames, indent=2), encoding="utf-8")
            (out / "decision-trace.json").write_text(json.dumps(TRACE, indent=2), encoding="utf-8")
            require(len(frames) == len(result.get("invocations", [])) == expected["calls"],
                    f"expected {expected['calls']} decisions with no redispatched revision receipt: {len(frames)} frames / {len(result.get('invocations', []))} rounds")
            require(len(result.get("actions", [])) == expected["executions"] and
                    int(sql(f"SELECT count(*) FROM executions WHERE project_id={project_id}")) == expected["executions"],
                    f"expected exactly {expected['executions']} native export executions")
            require([call.get("id") for call in result["invocations"][:expected["fault_calls"]]] ==
                    [item["id"] for item in fault["run"]["invocations"]],
                    "restart changed Invocation identities before the injected audit failure")
            require((TRACE[-1]["kind"] == "finish"), "only the final finish decision should be new after recovery")

            brief = must(api, "editor", "GET", path + "/review-brief")
            (out / "review-brief.json").write_text(json.dumps(brief, indent=2), encoding="utf-8")
            (out / "review-brief-report.md").write_text(brief["report_markdown"], encoding="utf-8")
            findings = result.get("model_findings") or []
            require(len(findings) == 2 and findings[0]["record"]["finding_id"] == findings[1]["record"]["finding_id"],
                    "revision created a duplicate Finding or dropped immutable assessment history")
            old, revised = findings
            expected_disposition = "revised" if scenario == "scope" else "withdrawn"
            require(old["record"]["conclusion_version"] == 1 and revised["record"]["conclusion_version"] == 2 and
                    revised["revision"]["disposition"] == expected_disposition and
                    revised["revision"]["previous"]["finding_id"] == old["record"]["finding_id"],
                    "revision did not point to the original candidate and append conclusion version 2")
            expected_question_state = "answered" if scenario == "scope" else "refuted"
            require(brief["model_findings"] == findings and brief["draft"]["questions"][0]["state"] == expected_question_state,
                    "ReviewBrief disagrees with the run checkpoint or final counter-observation")
            report = brief["report_markdown"].lower()
            if scenario == "counter-observation":
                require("withdrawn" in report and "not a current active finding" in report and
                        "sample 1 output contains 7" in report and "state: refuted" in report,
                        "report does not clearly present the withdrawal and counterexample")
            elif scenario == "correction":
                require("correction" in report and "withdrawn" in report and "sample 1" in report,
                        "report does not present the correction and resulting withdrawal")
            else:
                require("sample 2 preserves count 9" in report and "sample 1" in report and "untested" in report,
                        "report does not limit the revised assessment to Sample 2")

            project_findings = must(api, "viewer", "GET", project + "/findings")
            public_row = must(api, "viewer", "GET", project + "/findings/" + str(old["record"]["finding_id"]))
            list_row = next((item for item in project_findings["items"] if item["id"] == old["record"]["finding_id"]), None)
            require(list_row is not None, "public Finding list omitted the revised candidate")
            for view in (public_row, list_row):
                metadata = view.get("agent_assessment", {})
                require(metadata.get("contract") == "finding-revision@1" and metadata.get("disposition") == expected_disposition,
                        "public Finding projection did not expose the latest revision disposition")
                text = json.dumps(view).lower()
                require("invocation_id" not in text and "conversation_id" not in text and "snapshot_id" not in text,
                        "public Finding view exposed private invocation/conversation/snapshot IDs")
            viewer_status, _ = api.request("viewer", "GET", path)
            require(viewer_status != 200, "viewer unexpectedly read the private owner run and Invocation ledger")

            history = json.loads(sql(
                "SELECT coalesce(json_agg(json_build_object('seq',seq,'kind',kind,'check_kind',check_kind,'outcome',outcome,'reason',reason,'caused_by',caused_by,'evidence_ref',evidence_ref) ORDER BY seq),'[]'::json)::text "
                f"FROM r1_question_events WHERE project={project_id} AND run_id={run_id}"))
            (out / "question-events.json").write_text(json.dumps(history, indent=2), encoding="utf-8")
            kinds_outcomes = [(item["kind"], item["outcome"]) for item in history]
            if scenario == "counter-observation":
                require(any(kind == "reopened" for kind, _ in kinds_outcomes) and
                        sum(1 for kind, outcome in kinds_outcomes if kind == "checked" and outcome == "supports") >= 1 and
                        any(kind == "checked" and outcome == "contradicts" for kind, outcome in kinds_outcomes),
                        "question event history did not retain support, reopen, and counter-observation")
            elif scenario == "correction":
                corrected = [item for item in history if item["kind"] == "corrected"]
                original = [item for item in history if item["kind"] == "checked" and item["outcome"] == "supports"]
                require(len(corrected) == 1 and len(original) == 1 and not any(item["kind"] == "reopened" for item in history) and
                        corrected[0]["outcome"] == "contradicts" and
                        corrected[0]["evidence_ref"] == original[0]["evidence_ref"] and
                        corrected[0]["caused_by"] == original[0]["caused_by"],
                        "correction did not preserve the same bound check evidence without reopening")
            else:
                require(sum(1 for kind, outcome in kinds_outcomes if kind == "checked" and outcome == "supports") == 1 and
                        not any(kind in {"reopened", "corrected"} for kind, _ in kinds_outcomes),
                        "scope revision changed the original question checks or event history")
                final_checks = json.loads(sql(f"SELECT checks::text FROM r1_questions WHERE project={project_id} AND run_id={run_id} LIMIT 1"))
                final_events = history
                require(final_checks == fault["question_checks"] and final_events == fault["question_events"],
                        "scope-only revision mutated question checks or events")

            finding_id = int(old["record"]["finding_id"])
            row = json.loads(sql(f"SELECT to_jsonb(f)::text FROM findings f WHERE project_id={project_id} AND id={finding_id}"))
            versions = int(sql(f"SELECT count(*) FROM graph_node_versions WHERE project_id={project_id} AND node_id={row['conclusion_id']}"))
            sets = int(sql(f"SELECT count(*) FROM finding_evidence_sets WHERE project_id={project_id} AND finding_id={finding_id}"))
            reviews = int(sql(f"SELECT count(*) FROM finding_reviews WHERE project_id={project_id} AND finding_id={finding_id}"))
            acceptances = int(sql(f"SELECT count(*) FROM goal_acceptances WHERE project_id={project_id} AND finding_id={finding_id}"))
            require(row["status"] == "candidate" and row["revision"] == 2 and row["conclusion_version"] == 2 and
                    row["evidence_set_version"] == 2 and versions == sets == 2 and reviews == acceptances == 0,
                    "Finding current pointers/history or human-decision separation is incorrect")
            evidence_by_version = {}
            for version in (1, 2):
                evidence_by_version[str(version)] = json.loads(sql(
                    "SELECT coalesce(json_agg(json_build_object('observation_id',l.observation_id,'observation_version',l.observation_version) ORDER BY l.observation_id),'[]'::json)::text "
                    "FROM finding_evidence_set_items i JOIN observation_evidence l ON (l.project_id,l.id)=(i.project_id,i.link_id) "
                    f"WHERE i.project_id={project_id} AND i.finding_id={finding_id} AND i.version={version}"))
            expected_v2_evidence = 2 if scenario == "counter-observation" else 1
            require(len(evidence_by_version["1"]) == 1 and len(evidence_by_version["2"]) == expected_v2_evidence,
                    "immutable v1 evidence or scenario-specific v2 evidence set was lost")
            (out / "finding-history.json").write_text(json.dumps({"finding": row, "conclusion_versions": versions,
                "evidence_sets": sets, "evidence_by_version": evidence_by_version,
                "reviews": reviews, "acceptances": acceptances}, indent=2), encoding="utf-8")

            old_body = read_artifact(api, project, tokens, old["record"])
            old_body_again = read_artifact(api, project, tokens, old["record"])
            new_body = read_artifact(api, project, tokens, revised["record"])
            require(old_body == old_body_again and hashlib.sha256(old_body).hexdigest() == old["record"]["assessment_sha256"],
                    "old assessment Artifact bytes changed after revision")
            new_doc = json.loads(new_body)
            require(new_doc["contract"] == "finding-revision@1" and new_doc["revision"]["disposition"] == expected_disposition and
                    new_doc["revision"]["previous"]["conclusion_version"] == 1,
                    "new public Artifact does not preserve the revision and prior assessment link")
            if scenario == "scope":
                old_doc = json.loads(old_body)
                require(old_doc["assessment"]["title"] == "Both samples preserve count 9" and
                        new_doc["assessment"]["title"] == "Sample 2 preserves count 9" and
                        "Sample 1" in new_doc["assessment"]["impact"] and
                        old_doc["assessment"]["title"] != new_doc["assessment"]["title"],
                        "scope Artifact did not preserve broad history and narrow current assessment")
            private_artifact = new_body.decode("utf-8").lower()
            for field in ("invocation_id", "conversation_id", "snapshot_id", "member_generation"):
                require(field not in private_artifact, f"public revision Artifact leaked {field}")
            (out / "old-assessment-artifact.json").write_bytes(old_body)
            (out / "withdrawal-artifact.json").write_bytes(new_body)

            for ordinal, action in enumerate(result["actions"], 1):
                receipt = must(api, "viewer", "GET", project + "/research-executions/" + str(action["execution_id"]))
                (out / f"execution-{ordinal}.json").write_text(json.dumps(receipt, indent=2), encoding="utf-8")
                member = next(item for item in receipt["output_members"] if item["role"] == "stdout")
                raw = read_execution_member(api, project, member)
                count = json.loads(raw)[0]["count"]
                expected_count = {"counter-observation": (9, 7), "correction": (7,), "scope": (9,)}[scenario][ordinal - 1]
                require(count == expected_count, "actual exporter stdout did not match scenario-specific input count")
                (out / f"stdout-{ordinal}-count-{count}.bin").write_bytes(raw)

            # The optional package integration checks the SQL helper against this
            # same live temporary database and rolls its writes back.
            app.kill()
            test_env = dict(os.environ, AEGIS_FIXTURE_DSN=dsn, AEGIS_FIXTURE_PROJECT=str(project_id), AEGIS_FIXTURE_RUN=str(run_id))
            integration = subprocess.run(["go", "test", "-tags", "integration", "-count=1", "-run",
                                          "TestAgentFindingRevisionStoredReplay", "-v", "./internal/research"],
                                         cwd=ROOT, env=test_env, capture_output=True, text=True, timeout=120)
            (out / "revision-helper-integration-test.log").write_text(integration.stdout + integration.stderr, encoding="utf-8")
            require(integration.returncode == 0, f"revision helper integration test failed: {integration.stdout} {integration.stderr}")

            result_summary = {
                "status": "PASS", "scenario": scenario,
                "provider": "deterministic local fixture", "real_model_calls": 0, "external_provider_calls": 0,
                "provider_requests": len(frames), "actual_tool_executions": expected["executions"],
                "max_input_bytes": max_input_bytes, "provider_max_generation_tokens": 1024,
                "question_state": brief["draft"]["questions"][0]["state"], "question_events": kinds_outcomes,
                "same_finding_id": finding_id, "conclusion_versions": versions, "evidence_sets": sets,
                "evidence_links_by_version": evidence_by_version, "latest_disposition": public_row["agent_assessment"]["disposition"],
                "human_reviews": reviews, "goal_acceptances": acceptances,
                "revision_audit_failure_rolled_back": True, "restart_reused_original_revision_receipt": True,
                "restart_new_requests": 1, "restart_new_request_was_finish": TRACE[-1]["kind"] == "finish",
                "restart_new_executions": 0, "viewer_private_run_read_status": viewer_status,
                "historical_assessment_bytes_unchanged": True,
                "limitations": ["Synthetic deterministic flow validates persistence and provenance only, not model discovery, judgment quality, or vulnerability presence."],
            }
            (out / "result.json").write_text(json.dumps(result_summary, indent=2), encoding="utf-8")
            return result_summary
        finally:
            app.kill()
            (out / "provider-frames.json").write_text(json.dumps(frames, indent=2), encoding="utf-8")
            (out / "decision-trace.json").write_text(json.dumps(TRACE, indent=2), encoding="utf-8")


def main():
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--scenario", choices=("counter-observation", "correction", "scope"),
                        default=os.environ.get("AEGIS_SCENARIO", "counter-observation"),
                        help="deterministic revision path; defaults to the legacy counter-observation case")
    parser.add_argument("--max-input-bytes", type=int, default=32768,
                        help="deterministic fixture deployment input cap; default remains 32768")
    args = parser.parse_args()
    if args.max_input_bytes <= 0:
        parser.error("--max-input-bytes must be positive")
    with TemporaryDirectory(prefix="codex-specialist-revision-pg-", dir="/tmp") as pg, \
            TemporaryDirectory(prefix="codex-specialist-revision-app-", dir="/tmp") as tmp:
        with database(Path(pg)) as (dsn, sql, _restart):
            summary = exercise(Path(tmp), dsn, sql, args.out.resolve(), max_input_bytes=args.max_input_bytes,
                               scenario=args.scenario)
    print(json.dumps(summary, indent=2))


if __name__ == "__main__":
    main()
