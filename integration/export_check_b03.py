"""Black-box B03 export-check acceptance with a local, content-driven response fixture."""
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import secrets
import tempfile
import time

import export_field_feedback as prior
from acceptance import database, run
from agent_local_model import local_server
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c3_flash import encode
from core_c3_run import wait
from core_r1_faults import Service, build_fixtures
from core_c31 import freeze
from http_fixture import Client, must
from research_acceptance import environment


def sha(data):
    return hashlib.sha256(data).hexdigest()


def require(ok, message):
    if not ok:
        raise AssertionError(message)


def response_fixture(payload):
    """Choose a valid export-field-check@1 reply from the actual dispatched messages."""
    messages = payload.get("messages")
    require(isinstance(messages, list) and messages, "provider request has no messages")
    marker = "State and constraints: "
    state_text = next((str(row.get("content", ""))[str(row.get("content", "")).rfind(marker) + len(marker):]
                       for row in reversed(messages)
                       if marker in str(row.get("content", ""))), None)
    require(state_text is not None, "model request lacks the current export-check state")
    try:
        state = json.loads(state_text)
    except ValueError as exc:
        raise AssertionError("export-check state is not JSON") from exc
    complete = state.get("completed_controls")
    require(complete is None or isinstance(complete, list), "completed_controls is not a list or null")
    complete = complete or []
    require(state.get("program_sha256") == payload.get("_fixture_program_sha256", state.get("program_sha256")),
            "state program SHA differs from the expected pinned program")
    skill = state.get("verified_integrity_skill")
    require(isinstance(skill, dict), "verified digest resource is absent")
    skill_body = skill.get("text")
    skill_sha = skill.get("sha256")
    require(skill.get("uri") == "aegis://skills/archive-digest@1" and
            skill.get("mime_type") == "text/markdown" and isinstance(skill_body, str) and
            skill_sha == "197afa8e109425368aa110d7ae32c174f2c6c09af0e991af8aafa91066287429" and
            sha(skill_body.encode("utf-8")) == skill_sha, "digest resource body/hash verification failed")
    completed_normal = "normal_input" in complete
    completed_missing = "missing_public_id_input" in complete
    current_sources = []
    for row in messages:
        try:
            record = json.loads(str(row.get("content", "")))
        except (TypeError, ValueError):
            continue
        if isinstance(record, dict) and "citation_index" in record and "content" in record:
            current_sources.append(record)
    leaked = next((source for source in current_sources
                   if "normal_input-stdout" in str(source.get("role", "")) and
                   "internal_note" in str(source.get("content", ""))), None)
    # Responses depend on the real prompt/evidence. No action sequence is held by the runner.
    if leaked is not None:
        action, judgment, observations = "finish", "observed_nonconformance", [
            {"text": "Normal-case stdout retained the forbidden internal_note field.",
             "source_indices": [leaked["citation_index"]]},
        ]
    elif completed_normal and completed_missing:
        missing_stdout = next((source for source in current_sources
                               if "missing_public_id_input-stdout" in str(source.get("role", ""))), None)
        cite = missing_stdout["citation_index"] if missing_stdout else 1
        action, judgment, observations = "finish", "observed_nonconformance", [
            {"text": "The missing-id control reached the exporter without being rejected.", "source_indices": [cite]},
        ]
    elif completed_normal:
        normal_stdout = next((source for source in current_sources
                              if "normal_input-stdout" in str(source.get("role", ""))), None)
        cite = normal_stdout["citation_index"] if normal_stdout else 1
        action, judgment, observations = "missing_public_id_input", "observed_conformance", [
            {"text": "The normal control preserves the public fields and omits the private field.",
             "source_indices": [cite]},
        ]
    else:
        action, judgment, observations = "normal_input", "pending", []
    result = {
        "schema_version": 1,
        "judgment": judgment,
        "hypothesis": "The pinned exporter follows the declared public-field protocol.",
        "observations": observations,
        "conditions": ["Only pinned inputs and the pinned executable were assessed."],
        "unresolved": [],
        "recommendation": {
            "action": action,
            "rationale": "Continue the fixed export-field controls using current evidence.",
            "source_indices": ([leaked["citation_index"]] if leaked is not None else
                               ([cite] if "cite" in locals() and action == "finish" else
                                ([cite] if "cite" in locals() and action == "missing_public_id_input" else [1]))),
        },
    }
    body = encode({"model": payload.get("model", "aegis-synthetic"), "choices": [{
        "finish_reason": "stop", "message": {"content": encode(result).decode()},
    }]})
    return body


def fixture_for(expected_program_sha):
    def reply(payload):
        # Inject only into this test callback's validation context, never onto the provider wire.
        checked = dict(payload)
        messages = checked.get("messages") or []
        for row in reversed(messages):
            content = str(row.get("content", ""))
            marker = "State and constraints: "
            if marker in content:
                state = json.loads(content[content.rfind(marker) + len(marker):])
                require(state.get("program_sha256") == expected_program_sha,
                        "prompt program SHA differs from the uploaded executable")
                break
        else:
            raise AssertionError("model request has no state record")
        checked["_fixture_program_sha256"] = expected_program_sha
        return response_fixture(checked)
    return reply


@contextmanager
def loopback_model(server, model, callback, live_local, context_window=prior.LOCAL_WINDOW):
    with local_server(server, model, context_window=context_window) as native:
        with recording_relay(native, callback) as (endpoint, frames, gate, timings):
            gate["mode"] = "native" if live_local else "fixture"
            yield endpoint, frames, timings


def setup(tmp, dsn, tool, baseline_binary):
    binary, env, tokens = environment(tmp, dsn, baseline_binary)
    env = {k: v for k, v in env.items() if "API_KEY" not in k.upper()}
    programs, registry = build_fixtures(tmp)
    program = programs[tool]
    fixture_path = tmp / "r1-fixtures.json"
    fixture_path.write_text(json.dumps({tool: registry[tool]}), encoding="utf-8")
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(fixture_path),
               AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1")
    return binary, env, tokens, program


def run_case(args, dsn, sql):
    tmp = Path(tempfile.mkdtemp(dir="/tmp", prefix="aegis-export-check-b03-"))
    binary, env, tokens, executable = setup(tmp, dsn, args.tool, None)
    context_window = getattr(args, "context_window", prior.LOCAL_WINDOW)
    with loopback_model(args.server.resolve(), args.model.resolve(), fixture_for(sha(executable)),
                        args.live_local, context_window) as (endpoint, frames, timings):
        contract = write_contract(tmp / "capacity.json", endpoint, args.server, args.model,
                                  reserve=prior.LOCAL_OUTPUT, context_window=context_window)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(contract))
        app = Service(binary, env)
        url = app.start()
        try:
            api = Client(url, tokens)
            typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
            prior.REQUIREMENTS = prior.REQUIREMENTS.replace(prior.TOOL, args.tool)
            reg = prior.register(api, executable)
            p = reg["project"]
            must(api, "owner", "PUT", p + "/research-tool-grants",
                 {"tool": args.tool, "actor": "editor", "enabled": True}, 204)
            finding = must(api, "viewer", "GET", f"{p}/findings/{reg['finding']}")
            goal_id = finding["goal_id"]
            snap = freeze(typed, p, [reg["objective"]])
            plan = {
                "request_key": f"b03-{args.tool}-{secrets.token_hex(8)}",
                "purpose": "Bounded local integration acceptance of a pinned exporter revision.",
                "goal_id": int(goal_id),
                "goal_version": int(finding["goal_version"]),
                "manifest_id": int(reg["manifest"]["id"]),
                "manifest_version": int(reg["manifest"]["version"]),
                "definition_id": int(reg["definition"]["id"]),
                "definition_version": int(reg["definition"]["version"]),
                "initial_snapshot_id": int(snap["id"]),
                "tool": args.tool,
                "program": reg["program"],
                "protocol": reg["protocol"],
                "normal_input": reg["inputs"]["normal_input"],
                "missing_input": reg["inputs"]["missing_public_id_input"],
                "max_model_calls": 4,
                "max_executions": 2,
                "wall_seconds": 120,
            }
            if getattr(args, "experiment_evidence", False):
                plan["context_evidence"] = "experiment-evidence@1"
            if getattr(args, "compact_context", False):
                plan.update(context_evidence="experiment-evidence@1", context_presentation="research-view-compact@1")
            before = len(frames)
            started = time.monotonic()
            accepted = must(api, "editor", "POST", p + "/export-checks", plan, 202)
            check_id = accepted["id"]
            first = must(api, "editor", "GET", f"{p}/export-checks/{check_id}")
            require(first["id"] == check_id and first["revision"] >= 1, "created export-check is not readable")
            require(first["state"] in {"pending_model", "awaiting_model", "pending_work", "awaiting_work",
                                        "awaiting_workflow", "awaiting_execution", "cancelling", "cancelled",
                                        "finished", "needs_evidence", "blocked", "budget_exhausted", "unknown"},
                    "unexpected export-check state")
            require(first["invocations"] is not None, "invocation history is absent")
            deadline = started + 130
            current = first
            active_states = {"pending_model", "awaiting_model", "pending_work", "awaiting_work",
                             "awaiting_workflow", "awaiting_execution", "cancelling"}
            while current["state"] in active_states and time.monotonic() < deadline:
                time.sleep(.1)
                current = must(api, "editor", "GET", f"{p}/export-checks/{check_id}")
            require(current["state"] not in active_states, "export-check did not terminate")
            require(time.monotonic() - started <= 130, "export-check exceeded test deadline")
            require(must(api, "editor", "POST", p + "/export-checks", plan, 202)["id"] == check_id,
                    "repeated request_key created a second export-check")
            duplicate = dict(plan, request_key=plan["request_key"] + "-duplicate",
                             missing_input=plan["normal_input"])
            duplicate_status, _ = api.request("editor", "POST", p + "/export-checks", duplicate)
            require(duplicate_status == 400, f"identical normal/missing input bindings returned {duplicate_status}")
            status, unknown = api.request("editor", "GET", f"{p}/export-checks/{check_id + 9000000}")
            require(status in (404, 400), f"unknown export-check ID returned {status}")
            require(len(frames) - before <= plan["max_model_calls"], "model-call cap exceeded")
            invocation_ledgers = [must(api, "editor", "GET", f"{p}/invocations/{row['id']}")
                                  for row in current["invocations"]]
            require(len(invocation_ledgers) == len(current["invocations"]), "invocation ledger readback mismatch")
            stdout_artifacts = []
            execution_receipts = []
            fixture_receipts = []
            for action in current["actions"]:
                receipt = must(api, "viewer", "GET", f"{p}/executions/{action['execution_id']}")
                execution_receipts.append(receipt)
                fixture_receipts.append(must(api, "viewer", "GET", f"{p}/research-executions/{action['execution_id']}"))
                observation = action.get("observation")
                if observation is None:
                    continue
                output = prior.read_output(api, p, observation)
                stdout_artifacts.append({
                    "control": action["control"], "artifact_id": observation["artifact_id"],
                    "artifact_version": observation["artifact_version"], "sha256": sha(output),
                    "byte_length": len(output), "utf8": output.decode("utf-8"),
                })
            report = {
                "status": "PASS" if current["state"] == "finished" else "OBSERVED_TERMINAL_FAILURE",
                "tool": args.tool, "plan": plan, "created": accepted, "result": current,
                "terminal": current["state"], "stdout_artifacts": stdout_artifacts,
                "execution_receipts": execution_receipts,
                "fixture_receipts": fixture_receipts,
                "invocation_ledgers": invocation_ledgers,
                "loopback_model_requests": frames[before:], "loopback_timings": timings,
                "elapsed_seconds": time.monotonic() - started, "postgres": sql("SHOW server_version"),
                "provider": "local llama.cpp generation" if args.live_local else "local deterministic response fixture",
                "external_model_calls": 0,
                "paid_calls": 0, "human_signoff": False,
            }
            args.out.mkdir(parents=True, exist_ok=False)
            (args.out / "export-check.json").write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n",
                                                         encoding="utf-8")
            if args.tool == "a-export-v2":
                if not args.live_local:
                    require(current["state"] == "finished",
                            f"v2 exporter check did not finish: {current['state']} ({current.get('reason')})")
                    require(len(current["actions"]) == 2, "v2 check did not record both controls")
                    require(len(current["invocations"]) <= plan["max_model_calls"], "too many model invocations")
            elif not args.live_local:
                require(current["state"] == "finished" and len(current["actions"]) == 1,
                        "v1 contrast did not stop after the observed normal-case disclosure")
                require(current["invocations"][-1]["judgment"] == "observed_nonconformance",
                        "v1 contrast did not record the field disclosure as nonconformance")
            return report
        finally:
            app.kill()


def main(args):
    require(os.environ.get("AEGIS_EXPORT_CHECK") != "1",
            "runner owns opt-in AEGIS_EXPORT_CHECK; unset it in the caller")
    args.out = args.out.resolve()
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="aegis-export-check-pg-") as folder:
        with database(Path(folder)) as (dsn, sql, _restart):
            report = run_case(args, dsn, sql)
    print(json.dumps({"status": report["status"], "tool": report["tool"],
                      "state": report["result"]["state"], "path": str(args.out / "export-check.json")},
                     ensure_ascii=False), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", type=Path, required=True, help="approved local llama.cpp server binary")
    parser.add_argument("--model", type=Path, required=True, help="approved local GGUF model")
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--tool", choices=("a-export-v2", "a-export-v1"), default="a-export-v2")
    parser.add_argument("--live-local", action="store_true",
                        help="use local llama.cpp generation instead of deterministic fixture responses")
    parser.add_argument("--context-window", type=int, default=prior.LOCAL_WINDOW,
                        help="explicit local evaluation deployment window")
    parser.add_argument("--experiment-evidence", action="store_true")
    parser.add_argument("--compact-context", action="store_true")
    main(parser.parse_args())
