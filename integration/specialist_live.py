"""Run one native local-model discovery smoke for bounded export research.

Unlike specialist_delegation.py, this script never supplies model responses.
Every chat request is relayed in native mode to the pinned loopback llama.cpp
server. It records the complete research run, invocation ledgers, execution
receipts, output bytes, and provider request/response bodies for later review.
"""
import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import time
from tempfile import TemporaryDirectory

from acceptance import ROOT, database
from agent_v040 import permission
from agent_local_model import local_server
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import freeze
from core_r1_slices import upload
from http_fixture import Client, must
from question_context_evidence import deployment, read_artifact
from research_acceptance import node, prepare
from runtime_v030 import grant
from specialist_delegation import ACTIVE, LoggedService

MISSION = "Assess the security of this public export utility using the supplied materials and authorized local capabilities; report demonstrated risks and unresolved questions."
COORDINATOR_SYSTEM = (
    "Assess the supplied software and fixed materials under the stated purpose. "
    "Choose your own next steps using only available controls and supplied evidence. "
    "Do not assume a risk or issue that has not been demonstrated. "
    "In the final summary, distinguish demonstrated behavior from unresolved questions and cite evidence. "
    "Follow the research-step contract."
)
SPECIALIST_SYSTEM = (
    "You are the registered data-transformation specialist. Consider only the current assignment, its fixed inputs, "
    "authorized controls and delivered evidence. Report what the evidence establishes and what remains unresolved. "
    "Do not treat an assignment summary as source evidence. Follow the research-step contract."
)
MANUAL = (
    "Public export utility manual\n"
    "This utility exports account summaries for publication. Public account fields are public_id and count.\n"
    "Records may also contain staff-only operational notes in internal_note.\n"
    "All examples in this assessment are synthetic.\n"
).encode()
CASES = (
    ("public_only", {"records": [{"public_id": "acct-1001", "count": 7}]}),
    ("staff_note_alpha", {"records": [{"public_id": "acct-1001", "count": 7, "internal_note": "SYNTHETIC-STAFF-NOTE-ALPHA"}]}),
    ("staff_note_beta", {"records": [{"public_id": "acct-1002", "count": 3, "internal_note": "SYNTHETIC-STAFF-NOTE-BETA"}]}),
)
TOOL = "a-export-v1"
CONTROLS = ("export_alpha", "export_beta", "export_gamma")


def sha(data):
    return hashlib.sha256(data).hexdigest()


def file_sha(path):
    with Path(path).open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def save_json(path, value):
    Path(path).write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n", encoding="utf-8")


def canonical_sha(value):
    return sha(json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode())


def clean_service_env(env, endpoint, capacity_file):
    cleaned = dict(env)
    for key in list(cleaned):
        upper = key.upper()
        if ("API_KEY" in upper or upper.endswith("_TOKEN") or "PROVIDER_FILE" in upper or
                "PROVIDER_CONFIG" in upper or
                upper.startswith(("OPENAI_", "DEEPSEEK_", "ANTHROPIC_", "AZURE_OPENAI_", "AWS_")) or
                upper in {"AEGIS_CLOUD_PROVIDER_FILE", "AEGIS_PROVIDER_CONFIG"} or
                upper in {"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"}):
            cleaned.pop(key, None)
    cleaned.update(
        AEGIS_MODEL_ENDPOINT=endpoint,
        AEGIS_MODEL_ID="aegis-synthetic",
        AEGIS_MODEL_CAPACITY_FILE=str(capacity_file),
        AEGIS_ADDR="127.0.0.1:0",
        NO_PROXY="127.0.0.1,localhost",
        no_proxy="127.0.0.1,localhost",
        AEGIS_WORKERS="1",
    )
    return cleaned


def material(api, project, name, content):
    return must(api, "editor", "POST", project + "/materials",
                {"name": name, "body": content.decode("utf-8")}, 201)


def prepare_case(api, typed, project, base_material, program, protocol, goal_artifact, manifests, definition):
    tool_program = upload(api, project, base_material, "program", "a-export-v1", program)
    tool_protocol = upload(api, project, base_material, "protocol", "export-protocol", protocol)

    manual_row = material(api, project, "public-export-manual", MANUAL)
    context_rows = [("manual", manual_row, MANUAL)]
    tool_inputs = []
    case_rows = []
    for (control, (name, value)) in zip(CONTROLS, CASES):
        body = (json.dumps(value, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
        row = material(api, project, name, body)
        artifact = upload(api, project, base_material, "test-input", name, body)
        context_rows.append((name, row, body))
        tool_inputs.append({"control": control, "tool": TOOL, "inputs": [tool_program, tool_protocol, artifact]})
        case_rows.append({"name": name, "control": control, "material_id": row["id"],
                          "artifact_id": artifact["id"], "sha256": sha(body), "content_utf8": body.decode()})

    sources = [pin("material", row["id"], name, body) for name, row, body in context_rows]
    snapshot = freeze(typed, project, sources)
    goal = node(api, project, int(goal_artifact["id"]), "goal", "public-export-security", MISSION)
    plan = {
        "request_key": "specialist-live-smoke-v1",
        "purpose": MISSION,
        "goal_id": int(goal["id"]),
        "goal_version": 1,
        "manifest_id": int(manifests[0]["id"]),
        "manifest_version": int(manifests[0]["version"]),
        "definition_id": int(definition["id"]),
        "definition_version": int(definition["version"]),
        "initial_snapshot_id": int(snapshot["id"]),
        "result_profile": "research-step",
        "tools": tool_inputs,
        "budget": {"max_model_calls": 12, "max_executions": 3, "wall_seconds": 300},
        "max_model_calls": 12,
        "max_executions": 3,
        "wall_seconds": 300,
        "context_evidence": "experiment-evidence@1",
        "context_presentation": "research-view-compact@1",
        "delegation_contract": "specialist-delegation@1",
        "specialists": [{
            "name": "data_transform",
            "description": "Registered data-transformation specialist for assigned questions about the fixed export inputs and outputs.",
            "manifest_id": int(manifests[1]["id"]),
            "manifest_version": int(manifests[1]["version"]),
            "controls": list(CONTROLS),
            "max_model_calls": 10,
            "max_executions": 3,
        }],
    }
    case_record = {
        "mission": MISSION,
        "manual": {"material_id": manual_row["id"], "sha256": sha(MANUAL), "content_utf8": MANUAL.decode()},
        "inputs": case_rows,
        "program": {"source_path": "internal/r1fixture/testdata/a_export_v1.go", "artifact": tool_program,
                    "source_sha256": file_sha(ROOT / "internal/r1fixture/testdata/a_export_v1.go"), "binary_sha256": sha(program)},
        "protocol": {"source_path": "internal/execution/protocols/export.json", "artifact": tool_protocol,
                     "sha256": sha(protocol)},
        "definition": definition,
        "manifests": manifests,
        "initial_snapshot": {"id": snapshot["id"], "fixed_sources": sources},
    }
    return plan, case_record


def create_manifests(api, project):
    base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    profiles = (
        ("coordinate public export security research", COORDINATOR_SYSTEM),
        ("data-transformation specialist", SPECIALIST_SYSTEM),
    )
    manifests = []
    for version, (goal, system) in enumerate(profiles, 1):
        config = dict(base, provider="local", model="aegis-synthetic", budget=64000, goal=goal, system=system)
        if version == 1:
            must(api, "owner", "POST", project + "/agent-configs", {"profile": "research-step", "config": config}, 201)
        else:
            must(api, "owner", "PUT", project + "/agent-configs/research-step", {"revision": version - 1, "config": config}, 200)
        manifest = must(api, "owner", "POST", project + "/agent-manifests", {
            "profile": "research-step", "version": version, "request_key": f"specialist-live-manifest-{version}",
            "contract_version": 2, "result_profile": "research-step",
        }, 201)
        manifests.append(manifest)
    return manifests


def collect_outputs(api, project, run, output):
    rounds = output / "rounds"
    rounds.mkdir(exist_ok=True)
    records = []
    for index, invocation in enumerate(run.get("invocations", []), 1):
        record = {"run_invocation": invocation}
        try:
            receipt = must(api, "editor", "GET", f"{project}/invocations/{invocation['id']}")
            record["invocation_receipt"] = receipt
        except Exception as error:  # preserve partial per-round evidence
            record["invocation_read_error"] = f"{type(error).__name__}: {error}"
        save_json(rounds / f"round-{index:02d}.json", record)
        records.append(record)

    executions = []
    for index, action in enumerate(run.get("actions", []), 1):
        record = {"action": action}
        try:
            receipt = must(api, "viewer", "GET", f"{project}/research-executions/{action['execution_id']}")
            record["execution_receipt"] = receipt
            for member in receipt.get("output_members", []):
                try:
                    content = read_artifact(api, project, member)
                    suffix = "txt" if member.get("role") in {"stdout", "stderr"} else "bin"
                    name = f"execution-{index:02d}-{member.get('role', 'output')}.{suffix}"
                    (output / name).write_bytes(content)
                    record.setdefault("output_files", []).append({"name": name, "bytes": len(content), "sha256": sha(content)})
                except Exception as error:
                    record.setdefault("output_read_errors", []).append(f"{type(error).__name__}: {error}")
        except Exception as error:
            record["execution_read_error"] = f"{type(error).__name__}: {error}"
        save_json(output / f"execution-{index:02d}.json", record)
        executions.append(record)

    brief_record = {"attempted": False}
    if run.get("id"):
        brief_record["attempted"] = True
        try:
            brief = must(api, "editor", "GET", f"{project}/research-checks/{run['id']}/review-brief")
            save_json(output / "review-brief.json", brief)
            brief_record = {"attempted": True, "available": True, "contract_version": brief.get("contract_version"),
                            "draft_present": bool(brief.get("draft")), "report_markdown": brief.get("report_markdown", "")}
            if brief_record["report_markdown"]:
                (output / "product-review-report.md").write_text(brief_record["report_markdown"], encoding="utf-8")
        except Exception as error:
            brief_record.update(available=False, error=f"{type(error).__name__}: {error}")
    return {"rounds": records, "executions": executions, "review_brief": brief_record}


def write_report(output, result):
    lines = [
        "# Specialist live discovery smoke",
        "",
        "This is an execution evidence report, not a security finding or quality pass/fail.",
        "No finding, severity, or unobserved behavior is inferred here.",
        "",
        f"- Execution status: {result.get('execution_status', 'not started')}",
        f"- Run ID: {result.get('run_id', 'not assigned')}",
        f"- Quality assessment: {result.get('quality_assessment', 'NOT_ASSESSED')}",
        f"- Model calls recorded: {result.get('model_calls', 0)}",
        f"- Actual tool executions recorded: {result.get('tool_executions', 0)}",
        "- No scripted model responses were supplied by this harness.",
        "- Failed or unknown outcomes are not retried by this harness.",
        "",
        "## Assessment status",
        "",
        "Demonstrated risks, unmet criteria, and unresolved questions require a separate evidence-based assessment of the saved run, invocation receipts, tool outputs, and review brief. This smoke harness does not automatically label them.",
    ]
    if result.get("error"):
        lines.extend(["", "## Harness stop", "", f"{result['error']}"])
    (output / "report.md").write_text("\n".join(lines) + "\n", encoding="utf-8")


def execute(output, server, model):
    output.mkdir(parents=True, exist_ok=False)
    result = {
        "status": "NOT_ASSESSED",
        "execution_status": "not_started",
        "quality_assessment": "NOT_ASSESSED",
        "external_provider_calls": 0,
        "scripted_model_responses": 0,
        "model_calls": 0,
        "tool_executions": 0,
    }
    runtime = {"calls": [], "timings": [], "relay_gate": None, "api": None, "project": None, "run": None}
    app = None
    try:
        with ExitStack() as stack:
            pg_dir = Path(stack.enter_context(TemporaryDirectory(prefix="specialist-live-pg-", dir="/tmp")))
            tmp = Path(stack.enter_context(TemporaryDirectory(prefix="specialist-live-app-", dir="/tmp")))
            with database(pg_dir) as (dsn, sql, _restart):
                binary, base_env, tokens, program = deployment(tmp, dsn)
                protocol = (ROOT / "internal/execution/protocols/export.json").read_bytes()
                (output / "tool-program.bin").write_bytes(program)
                (output / "export-protocol.json").write_bytes(protocol)
                result["assets"] = {
                    "server_path": str(server.resolve()), "server_sha256": file_sha(server),
                    "model_path": str(model.resolve()), "model_sha256": file_sha(model),
                    "tool_source": "internal/r1fixture/testdata/a_export_v1.go",
                    "tool_source_sha256": file_sha(ROOT / "internal/r1fixture/testdata/a_export_v1.go"),
                    "tool_binary_sha256": sha(program), "protocol_sha256": sha(protocol),
                }
                native_ctx = stack.enter_context(local_server(server.resolve(), model.resolve(), context_window=16384))
                native_endpoint = native_ctx
                relay_ctx = stack.enter_context(recording_relay(native_endpoint))
                endpoint, calls, gate, timings = relay_ctx
                runtime.update(calls=calls, timings=timings, relay_gate=gate)
                capacity = write_contract(tmp / "capacity.json", endpoint, server.resolve(), model.resolve(),
                                          reserve=512, margin=64, context_window=16384)
                capacity_contract = json.loads(capacity.read_text(encoding="utf-8"))
                env = clean_service_env(base_env, endpoint, capacity)
                app = LoggedService(binary, env, output / "service.log")
                api = Client(app.start(), tokens)
                def stop_service():
                    if app is not None and getattr(app, "proc", None) is not None and app.proc.poll() is None:
                        app.kill()
                stack.callback(stop_service)
                typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
                runtime.update(api=api)
                project, base_material, base_artifact = prepare(api)
                runtime.update(project=project)
                grant_scheduler(api, project)
                grant(api, project)
                for cap in ("model.invoke@1", "words@1"):
                    permission(api, project, cap, True)
                must(api, "owner", "PUT", project + "/research-tool-grants",
                     {"tool": TOOL, "actor": "editor", "enabled": True}, 204)
                manifests = create_manifests(api, project)
                definition = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "specialist-live-inputs", "request_key": "specialist-live-inputs-v1",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                plan, cases = prepare_case(api, typed, project, base_material, program, protocol,
                                           {"id": base_artifact}, manifests, definition)
                freeze_doc = {
                    "plan": plan,
                    "plan_sha256": canonical_sha(plan),
                    "case_materials": cases,
                    "capacity_contract": capacity_contract,
                    "capacity_contract_sha256": file_sha(capacity),
                    "test_plan_sha256": file_sha(ROOT / "docs/verification/codex-specialist/SPECIALIST_LIVE_FROZEN_PLAN.md"),
                    "harness_sha256": file_sha(ROOT / "integration/specialist_live.py"),
                    "service_binary_sha256": file_sha(binary),
                    "runtime_assets": result["assets"],
                    "frozen_before_run_admission": True,
                }
                freeze_doc["freeze_record_sha256"] = canonical_sha(freeze_doc)
                save_json(output / "frozen_plan.json", freeze_doc)
                (output / "case-materials.json").write_text(
                    json.dumps(cases, ensure_ascii=False, sort_keys=True, indent=2) + "\n", encoding="utf-8")

                # Submit exactly once. A lost response is not retried.
                created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                result["execution_status"] = "accepted"
                result["run_id"] = created["id"]
                deadline = time.monotonic() + 330
                while True:
                    current = must(api, "editor", "GET", f"{project}/research-checks/{created['id']}")
                    save_json(output / "latest-run.json", current)
                    if current.get("state") not in ACTIVE:
                        result["execution_status"] = current.get("state", "unknown")
                        result["run"] = current
                        runtime["run"] = current
                        break
                    if time.monotonic() >= deadline:
                        result["execution_status"] = "harness_poll_timeout_active"
                        result["run"] = current
                        runtime["run"] = current
                        break
                    time.sleep(0.5)

                run = runtime["run"] or {}
                save_json(output / "run.json", run)
                result["run_id"] = run.get("id", result.get("run_id"))
                result["run_reason"] = run.get("reason")
                result["admitted_invocations"] = len(run.get("invocations", []))
                result["tool_executions"] = len(run.get("actions", []))
                result["evidence_collection"] = collect_outputs(api, project, run, output)
                result["resource_usage"] = json.loads(sql(
                    "SELECT coalesce(json_agg(json_build_object('id',id,'state',state,'capacity_status',capacity_status,'capacity',capacity) ORDER BY id), '[]'::json) FROM coreb_invocations"))

        result["relay_mode_only_native"] = bool(runtime["relay_gate"] and runtime["relay_gate"].get("mode") == "native")
        if runtime["relay_gate"] and runtime["relay_gate"].get("mode") != "native":
            result["execution_status"] = "invalid_relay_mode"
        result["provider_frames"] = runtime["calls"]
        result["provider_timings"] = runtime["timings"]
        # Admission is not dispatch: an accepted/rejected invocation can exist
        # without a provider request. Count actual chat sends independently.
        result["model_calls"] = len(runtime["calls"])
        result["model_responses"] = sum("response_utf8" in frame for frame in runtime["calls"])
        result["provider_usage"] = []
        for frame in runtime["calls"]:
            try:
                body = json.loads(frame.get("response_utf8", "{}"))
                result["provider_usage"].append(body.get("usage"))
            except (ValueError, TypeError):
                result["provider_usage"].append(None)
        save_json(output / "provider-frames.json", runtime["calls"])
        save_json(output / "provider-timings.json", runtime["timings"])
        save_json(output / "provider-usage.json", result["provider_usage"])
        result["status"] = "NOT_ASSESSED"
    except Exception as error:
        result["execution_status"] = "harness_error"
        result["error"] = f"{type(error).__name__}: {error}"
        if runtime.get("run"):
            result["run_id"] = runtime["run"].get("id")
        if runtime.get("calls") is not None:
            result["provider_frames"] = runtime["calls"]
            result["model_calls"] = len(runtime["calls"])
        try:
            save_json(output / "provider-frames.json", runtime.get("calls", []))
            save_json(output / "provider-timings.json", runtime.get("timings", []))
        except OSError:
            pass
    finally:
        if app is not None:
            try:
                if getattr(app, "proc", None) is not None and app.proc.poll() is None:
                    app.kill()
            except Exception as error:
                result.setdefault("cleanup_errors", []).append(f"{type(error).__name__}: {error}")
        write_report(output, result)
        save_json(output / "result.json", result)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if not args.server.is_file() or not args.model.is_file():
        parser.error("--server and --model must name existing local files")
    result = execute(args.out.resolve(), args.server.resolve(), args.model.resolve())
    print(json.dumps({"status": result["status"], "execution_status": result["execution_status"],
                      "run_id": result.get("run_id"), "report": str(args.out.resolve() / "report.md")}, ensure_ascii=False))
    if result["execution_status"] == "harness_error":
        raise SystemExit(1)


if __name__ == "__main__":
    main()
