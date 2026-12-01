"""Deterministic PostgreSQL/service acceptance for model-selected candidate Findings.

This reuses the specialist-delegation fixture's fixed local exporter and scripted
Provider. It exercises plumbing and transaction recovery, not model judgment.
No external provider or real model is contacted.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
from tempfile import TemporaryDirectory
import time
import urllib.request

from acceptance import ROOT, database
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, require, state_from_wire, step_response
from specialist_delegation import LoggedService, prepare_case

MARKER = "State and constraints: "
TRACE = []


def current_sources(wire):
    marker = max((i for i, message in enumerate(wire["messages"])
                  if MARKER in str(message.get("content", ""))), default=-1)
    if marker < 0:
        raise AssertionError("provider request did not carry the current research marker")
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


def citation_for(rows, kind, role, content_fragment=None):
    for source in rows:
        if source.get("kind") != kind or source.get("role") != role:
            continue
        if content_fragment is not None and content_fragment not in str(source.get("content", "")):
            continue
        return source["citation_index"]
    return None


def reply(_payload, wire, _mode):
    state = state_from_wire(wire)
    assignment = state.get("assignment")
    questions = state.get("questions") or []
    observations = state.get("observations") or []
    completed = state.get("completed_controls") or []
    sources = current_sources(wire)
    base = {"schema_version": 1, "thought": "Deterministic candidate Finding acceptance fixture."}

    if assignment:
        allowed = [item["control"] for item in state.get("available_controls", [])]
        require(allowed == ["second_sample"], "worker received controls outside its pinned subset")
        require(not state.get("available_specialists"), "worker was offered nested delegation")
        if "second_sample" not in completed:
            step = dict(base, kind="act", action={"tool": "second_sample", "arguments": {}})
        elif questions[0]["state"] == "open":
            second_output = citation_for(sources, "execution_output", "second_sample-stdout", '"count":9')
            second_observation = citation_for(sources, "observation", "second_sample-observation")
            require(second_output is not None and second_observation is not None,
                    "worker did not receive the second stdout and its committed observation")
            step = dict(base, kind="check", citations=[second_observation], check={
                "question_key": questions[0]["key"], "check": "reproduce",
                "evidence": observations[-1]["id"], "outcome": "supports",
                "basis": "The second actual export preserved the positive count value 9.",
            })
        else:
            cite = citation_for(sources, "observation", "second_sample-observation")
            output = citation_for(sources, "execution_output", "second_sample-stdout", '"count":9')
            require(cite is not None and output is not None, "worker did not retain second output and observation evidence")
            step = dict(base, kind="finish", summary="Both fixed exports preserved their positive count values.", citations=[cite])
    elif not observations:
        step = dict(base, kind="act", action={"tool": "first_sample", "arguments": {}})
    elif not questions:
        step = dict(base, kind="propose", proposal={
            "statement": "The fixed exporter preserves positive count values in the authorized samples.",
            "raised_by": observations[0]["id"], "checks": ["reproduce"],
        })
    elif not state.get("delegations"):
        step = dict(base, kind="act", action={
            "tool": "delegate_output_reader", "arguments": {"question_key": questions[0]["key"]},
        })
    else:
        require(state["delegations"][-1]["state"] == "returned", "worker result was not returned")
        require(questions[0]["state"] == "answered", "supporting observation did not answer the question")
        first_citation = citation_for(sources, "observation", "first_sample-observation")
        second_citation = citation_for(sources, "observation", "second_sample-observation")
        first_output = citation_for(sources, "execution_output", "first_sample-stdout", '"count":7')
        second_output = citation_for(sources, "execution_output", "second_sample-stdout", '"count":9')
        require(first_citation is not None and second_citation is not None and first_output is not None and second_output is not None,
                "main agent did not receive both observations and their actual stdout sources")
        selected = [first_citation, second_citation]
        if not (state.get("recorded_findings") or []):
            step = dict(base, kind="act", citations=selected, action={
                "tool": "record_finding",
                "arguments": {
                    "question_key": questions[0]["key"],
                    "title": "Positive count values remain intact in the fixed exporter",
                    "severity": "informational",
                    "severity_basis": "Two supported deterministic samples preserve their original positive values; no harmful impact was demonstrated.",
                    "impact": "The tested path preserved data in both authorized samples.",
                    "conditions": ["The behavior was observed with the pinned exporter and the two supplied JSON inputs."],
                    "reproduction": [
                        "Run the pinned exporter with the first supplied JSON input containing count 7.",
                        "Run the pinned exporter with the second supplied JSON input containing count 9.",
                        "Compare each actual stdout value with its input value.",
                    ],
                    "remediation": "No change is indicated by these observations; review this candidate if broader samples show a discrepancy.",
                },
            })
        else:
            step = dict(base, kind="finish", citations=selected,
                        summary="The two fixed samples preserved counts 7 and 9. The resulting candidate is limited to these pinned inputs and does not establish a vulnerability.")

    TRACE.append({"kind": step["kind"], "worker": bool(assignment), "action": step.get("action"),
                  "source_indices": step.get("citations", []),
                  "question_states": [q.get("state") for q in questions],
                  "observations": [o.get("id") for o in observations],
                  "current_sources": [{"index": s.get("citation_index"), "kind": s.get("kind"), "role": s.get("role")}
                                      for s in sources]})
    return step_response(wire["model"], step)


def request_mode(content):
    if MARKER not in content:
        raise AssertionError("fixture request lacks the research state payload")
    state = json.loads(content[content.rfind(MARKER) + len(MARKER):])
    if state.get("assignment"):
        return "worker-" + str(len(state.get("completed_controls") or []))
    if state.get("findings"):
        return "main-finish"
    if state.get("delegations") and state.get("questions") and state["questions"][0].get("state") == "answered":
        return "main-record-finding"
    return "main-research"


def wait_for_audit_failure(pgdir, api, path, sql, project, run_id, goal_id, timeout=45):
    pglog = pgdir / "pg.log"
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if pglog.exists() and "finding.create audit failure" in pglog.read_text(errors="replace"):
            return
        current = must(api, "editor", "GET", path)
        if current["state"] not in {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow", "awaiting_execution", "cancelling"}:
            raise AssertionError(f"run became terminal before injected audit failure: {current['state']}")
        if len(TRACE) >= 7:
            counts = no_partial_counts(sql, project, run_id, goal_id)
            if any(counts[key] != 0 for key in ("assessment_artifacts", "finding_nodes", "findings", "evidence_sets", "finding_create_audits")):
                raise AssertionError(f"write became visible despite the audit fault: {counts}")
        time.sleep(.05)
    raise TimeoutError("PostgreSQL did not record the expected finding.create audit failure")


def no_partial_counts(sql, project, run_id, goal_id):
    p, g = int(project[1:]), int(goal_id)
    return {
        "assessment_artifacts": int(sql(f"SELECT count(*) FROM artifacts WHERE project_id={p} AND name LIKE 'agent-finding-assessment-%'")),
        "finding_nodes": int(sql(f"SELECT count(*) FROM graph_nodes WHERE project_id={p} AND graph='exploration' AND kind='conclusion' AND node_key LIKE 'agent-finding/%'")),
        "findings": int(sql(f"SELECT count(*) FROM findings WHERE project_id={p} AND goal_id={g}")),
        "evidence_sets": int(sql(f"SELECT count(*) FROM finding_evidence_sets s JOIN findings f ON (f.project_id,f.id)=(s.project_id,s.finding_id) WHERE f.project_id={p} AND f.goal_id={g}")),
        "finding_create_audits": int(sql(f"SELECT count(*) FROM audit_events WHERE project_id={p} AND action='finding.create'")),
        "run_model_findings": sql(f"SELECT coalesce(checkpoint->'model_findings','[]'::jsonb)::text FROM export_check_runs WHERE project_id={p} AND id={int(run_id)}"),
        "run_invocations": int(sql(f"SELECT jsonb_array_length(checkpoint->'invocations') FROM export_check_runs WHERE project_id={p} AND id={int(run_id)}")),
    }


def capture_terminal(out, api, project, path, result, sql):
    (out / "terminal-run.json").write_text(json.dumps(result, indent=2), encoding="utf-8")
    (out / "terminal-review-brief.json").write_text(
        json.dumps(must(api, "editor", "GET", path + "/review-brief"), indent=2), encoding="utf-8")
    project_id = int(project[1:])
    (out / "terminal-capacity-states.json").write_text(sql(
        "SELECT coalesce(json_agg(json_build_object('id',id,'state',state,'capacity_status',capacity_status,'capacity',capacity)), '[]'::json) FROM coreb_invocations"
    ), encoding="utf-8")
    receipts = [must(api, "editor", "GET", project + "/invocations/" + str(call["id"]))
                for call in result.get("invocations", [])]
    (out / "terminal-invocations.json").write_text(json.dumps(receipts, indent=2), encoding="utf-8")
    (out / "terminal-audit.json").write_text(sql(
        f"SELECT coalesce(json_agg(json_build_object('id',id,'action',action,'object_id',object_id) ORDER BY id), '[]'::json) FROM audit_events WHERE project_id={project_id}"
    ), encoding="utf-8")


def exercise(tmp, pgdir, dsn, sql, out):
    binary, env, tokens, program = deployment(tmp, dsn)
    cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=32768, provider_max_generation_tokens=1024)
    provider_file = tmp / "providers.json"
    provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}), encoding="utf-8")
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(provider_file), OPENAI_API_KEY=FIXTURE_KEY, DEEPSEEK_API_KEY="")
    out.mkdir(parents=True, exist_ok=False)
    app = LoggedService(binary, env, out / "service.log")
    with cloud_fixture(tmp, respond=reply, request_mode=request_mode) as (proxy, cert, frames, release):
        env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        try:
            api = Client(app.start(), tokens)
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
            project, plan = prepare_case(api, typed, program, cfg)
            plan["findings_contract"] = "finding-assessment@1"
            created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
            run_id = int(created["id"])
            path = project + "/research-checks/" + str(run_id)
            goal_id = int(plan["goal_id"])

            sql("""CREATE FUNCTION codex_reject_finding_audit() RETURNS trigger LANGUAGE plpgsql AS $$
                BEGIN IF NEW.action='finding.create' THEN RAISE EXCEPTION 'finding.create audit failure'; END IF; RETURN NEW; END $$;
                CREATE TRIGGER codex_reject_finding_audit BEFORE INSERT ON audit_events
                FOR EACH ROW EXECUTE FUNCTION codex_reject_finding_audit()""")

            deadline = time.monotonic() + 240
            fault_snapshot = None
            while time.monotonic() < deadline:
                result = must(api, "editor", "GET", path)
                if len(TRACE) >= 7 and fault_snapshot is None:
                    # Keep the first fault-state evidence before changing the
                    # database constraint. Repeated retry failures are useful
                    # evidence too, so do not clear or replace the log.
                    try:
                        wait_for_audit_failure(pgdir, api, path, sql, project, run_id, goal_id, timeout=1.0)
                    except TimeoutError:
                        pass
                    else:
                        pglog = pgdir / "pg.log"
                        fault_snapshot = {
                            "fixture_requests": len(frames),
                            "trace": list(TRACE),
                            "persisted_before_retry": no_partial_counts(sql, project, run_id, goal_id),
                            "run": result,
                            "pg_log_tail": pglog.read_text(errors="replace")[-8000:] if pglog.exists() else "",
                        }
                        require(len(frames) == 7, "expected one failed record_finding response and no retry dispatch")
                        require(result["state"] in {"awaiting_model", "pending_model"}, "failed write did not preserve a retryable run")
                        counts = fault_snapshot["persisted_before_retry"]
                        for key in ("assessment_artifacts", "finding_nodes", "findings", "evidence_sets", "finding_create_audits"):
                            require(counts[key] == 0, f"audit failure left a partial {key} write: {counts}")
                        require(counts["run_invocations"] == 7 and counts["run_model_findings"] in ("[]", "null"),
                                "original successful model receipt or pre-fault checkpoint did not remain intact")
                        (out / "fault-before-retry.json").write_text(json.dumps(fault_snapshot, indent=2), encoding="utf-8")
                        break
                if result["state"] not in {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow", "awaiting_execution", "cancelling"}:
                    (out / "terminal-run.json").write_text(json.dumps(result, indent=2), encoding="utf-8")
                    (out / "terminal-review-brief.json").write_text(
                        json.dumps(must(api, "editor", "GET", path + "/review-brief"), indent=2), encoding="utf-8")
                    project_id = int(project[1:])
                    (out / "terminal-capacity-states.json").write_text(sql(
                        "SELECT coalesce(json_agg(json_build_object('id',id,'state',state,'capacity_status',capacity_status,'capacity',capacity)), '[]'::json) FROM coreb_invocations"
                    ), encoding="utf-8")
                    terminal_receipts = []
                    for call in result.get("invocations", []):
                        terminal_receipts.append(must(api, "editor", "GET", project + "/invocations/" + str(call["id"])))
                    (out / "terminal-invocations.json").write_text(json.dumps(terminal_receipts, indent=2), encoding="utf-8")
                    (out / "terminal-audit.json").write_text(sql(
                        f"SELECT coalesce(json_agg(json_build_object('id',id,'action',action,'object_id',object_id) ORDER BY id), '[]'::json) FROM audit_events WHERE project_id={project_id}"
                    ), encoding="utf-8")
                    raise AssertionError(f"run terminated before audit fault could be captured: {result['state']}")
                if time.monotonic() > deadline:
                    break
                time.sleep(.05)
            if fault_snapshot is None:
                raise TimeoutError("record_finding did not reach the injected audit fault")

            sql("DROP TRIGGER codex_reject_finding_audit ON audit_events; DROP FUNCTION codex_reject_finding_audit()")
            while time.monotonic() < deadline:
                result = must(api, "editor", "GET", path)
                if result["state"] == "finished":
                    break
                if result["state"] not in {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow", "awaiting_execution", "cancelling"}:
                    capture_terminal(out, api, project, path, result, sql)
                    raise AssertionError(f"run terminated after audit trigger removal: {result['state']}: {result.get('reason')}")
                time.sleep(.1)
            require(result["state"] == "finished", "scheduler did not retry and finish within deadline")
            require(len(frames) == 8, f"expected exactly one new finish round after local retry; got {len(frames)} Provider requests")
            require(len(result["invocations"]) == 8, "expected eight persisted model invocation receipts")
            require(len(result.get("actions", [])) == 2, "expected exactly two fixed native executions")
            findings = result.get("model_findings") or []
            require(len(findings) == 1, "checkpoint did not persist exactly one model finding")
            finding = findings[0]
            record = finding["record"]
            require(finding["assessment"]["severity"] == "informational", "checkpoint lost the severity")
            require(finding["evidence"] and len(finding["evidence"]) == 2, "candidate evidence did not bind both question observations")

            brief = must(api, "editor", "GET", path + "/review-brief")
            require(brief["model_findings"] == findings, "ReviewBrief differs from the saved run checkpoint")
            report = brief["report_markdown"]
            for phrase in ("Agent-assessed candidate findings", finding["assessment"]["title"], "Severity: informational", "Reproduction"):
                require(phrase in report, f"ReviewBrief report omitted {phrase!r}")
            (out / "run.json").write_text(json.dumps(result, indent=2), encoding="utf-8")
            (out / "review-brief.json").write_text(json.dumps(brief, indent=2), encoding="utf-8")
            (out / "decision-trace.json").write_text(json.dumps(TRACE, indent=2), encoding="utf-8")

            artifact_path = project + f"/artifacts/{record['artifact_id']}/versions/{record['artifact_version']}/content"
            request = urllib.request.Request(api.base + artifact_path, headers={"Authorization": "Bearer " + tokens["viewer"]})
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(request, timeout=20) as response:
                artifact_body = response.read()
            assessment_doc = json.loads(artifact_body)
            require(assessment_doc["assessment"]["severity"] == "informational", "artifact omitted the model severity")
            require(assessment_doc["assessment"]["reproduction"], "artifact omitted reproduction steps")
            serialized = artifact_body.decode("utf-8").lower()
            for private in ("invocation_id", "conversation_id", "snapshot_id", "member_generation"):
                require(private not in serialized, f"public assessment artifact leaked {private}")
            require(record["assessment_sha256"] == hashlib.sha256(artifact_body).hexdigest(), "artifact digest differs from saved Finding record")
            (out / "assessment-artifact.json").write_bytes(artifact_body)

            project_id = int(project[1:])
            finding_id = int(record["finding_id"])
            db_status = sql(f"SELECT status || ':' || evidence_set_version FROM findings WHERE project_id={project_id} AND id={finding_id}")
            require(db_status == "candidate:1", f"Finding was not a candidate with evidence-set version 1: {db_status}")
            review_count = int(sql(f"SELECT count(*) FROM finding_reviews WHERE project_id={project_id} AND finding_id={finding_id}"))
            acceptance_count = int(sql(f"SELECT count(*) FROM goal_acceptances WHERE project_id={project_id} AND finding_id={finding_id}"))
            require(review_count == 0 and acceptance_count == 0, "automated Finding created a review or acceptance")
            before_restart = {
                "fixture_requests": len(frames),
                "findings": int(sql(f"SELECT count(*) FROM findings WHERE project_id={project_id} AND goal_id={goal_id}")),
                "assessment_artifacts": int(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project_id} AND name LIKE 'agent-finding-assessment-%'")),
                "assessment_nodes": int(sql(f"SELECT count(*) FROM graph_nodes WHERE project_id={project_id} AND node_key LIKE 'agent-finding/%'")),
            }
            same_run = must(api, "editor", "GET", path)
            brief_again = must(api, "editor", "GET", path + "/review-brief")
            require(same_run == result and brief_again == brief, "same-run reads changed checkpoint or brief")
            app.kill()
            api = Client(app.start(), tokens)
            restarted = must(api, "editor", "GET", path)
            brief_restarted = must(api, "editor", "GET", path + "/review-brief")
            time.sleep(.5)
            after_restart = {
                "fixture_requests": len(frames),
                "findings": int(sql(f"SELECT count(*) FROM findings WHERE project_id={project_id} AND goal_id={goal_id}")),
                "assessment_artifacts": int(sql(f"SELECT count(*) FROM artifacts WHERE project_id={project_id} AND name LIKE 'agent-finding-assessment-%'")),
                "assessment_nodes": int(sql(f"SELECT count(*) FROM graph_nodes WHERE project_id={project_id} AND node_key LIKE 'agent-finding/%'")),
            }
            require(restarted == result and brief_restarted == brief, "restart changed the saved run or review brief")
            require(after_restart == before_restart, "restart or reread duplicated a Finding/artifact or dispatched another request")

            summary = {
                "status": "PASS", "scenario": "finding-audit-failure-retry",
                "provider": "deterministic local fixture", "real_model_calls": 0, "external_provider_calls": 0,
                "failed_record_write_left_no_partial_rows": True,
                "retry_used_original_successful_receipt": True,
                "fixture_requests_total": len(frames), "model_invocations": len(result["invocations"]),
                "native_tool_executions": len(result["actions"]), "model_findings": len(findings),
                "finding_status": db_status, "finding_reviews": review_count, "finding_acceptances": acceptance_count,
                "evidence_set_version": record["evidence_set_version"], "artifact_sha256": record["assessment_sha256"],
                "public_artifact_private_id_scan": "passed", "same_run_idempotency": "passed",
                "restart_additional_sends": after_restart["fixture_requests"] - before_restart["fixture_requests"],
                "restart_persistence_counts": after_restart,
                "limitations": ["Scripted decisions verify wiring and persistence, not autonomous discovery or severity quality."],
            }
            (out / "result.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")
            return summary
        finally:
            app.kill()
            (out / "decision-trace.json").write_text(json.dumps(TRACE, indent=2), encoding="utf-8")
            (out / "provider-frames.json").write_text(json.dumps(frames, indent=2), encoding="utf-8")
            pglog = pgdir / "pg.log"
            if pglog.exists():
                shutil.copyfile(pglog, out / "postgres.log")
            if app.log.exists():
                shutil.copyfile(app.log, out / "service-final.log")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if args.out.exists():
        raise FileExistsError(args.out)
    with TemporaryDirectory(prefix="codex-finding-pg-", dir="/tmp") as pgdir, TemporaryDirectory(prefix="codex-finding-app-", dir="/tmp") as tmp:
        with database(Path(pgdir)) as (dsn, sql, _restart):
            result = exercise(Path(tmp), Path(pgdir), dsn, sql, args.out.resolve())
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
