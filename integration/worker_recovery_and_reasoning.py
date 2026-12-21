"""Deterministic regression for bounded Worker/Coordinator output recovery and per-role reasoning effort.

Run with python3 -B integration/worker_recovery_and_reasoning.py on non-root Linux/WSL.
Uses an isolated PostgreSQL cluster, real AEGIS HTTP service, real material-read
execution, and a loopback DeepSeek Max cloud endpoint. Proves:
  1. Per-role reasoning_effort narrowing (coordinator max / worker medium) is reflected
     in presets, enforced on wire payloads, recorded in provider dispatches, and validated
     by specialist_deepseek.provider_accounting.
  2. A Worker truncated at finish_reason="length" receives exactly one bounded recovery
     turn (provider_output_truncated), retains its original invalid_output receipt, and
     returns a compact grounded summary to the coordinator.
  3. A second consecutive truncation on the corrective turn stops recovery immediately
     without looping, returning invalid_output cleanly to the coordinator.
  4. A Coordinator blank public reply (finish_reason="stop", whitespace content) receives
     one bounded recovery turn (provider_blank_output) and finishes cleanly.
  5. An opt-out plan without research-step-correction@1 stops immediately without recovery.
"""
import base64
import hashlib
import io
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time
import zipfile
from unittest.mock import patch

from acceptance import ROOT, database, run, service
from commission_start import prepare_commissions
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import observation_sources, state_from_wire, step_response
from research_acceptance import environment
import specialist_deepseek as ds


def wait_terminal(api, project, run_id, timeout=40):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row["state"] in ("finished", "blocked", "cancelled"):
            return row
        time.sleep(0.2)
    raise AssertionError(f"run {run_id} did not reach a terminal state")


def raw_envelope_response(model, content, *, finish_reason="stop", reasoning="thinking...", inp=120, out=64):
    return {
        "id": "fixture-recovery",
        "object": "chat.completion",
        "model": model,
        "choices": [{
            "index": 0,
            "finish_reason": finish_reason,
            "message": {"role": "assistant", "content": content, "reasoning_content": reasoning},
        }],
        "usage": {
            "prompt_tokens": inp,
            "completion_tokens": out,
            "prompt_cache_hit_tokens": 20,
            "prompt_cache_miss_tokens": inp - 20,
            "completion_tokens_details": {"reasoning_tokens": max(0, out - 4)},
        },
    }


def step_with_usage(model, step, inp=120, out=48):
    body = step_response(model, step)
    body["usage"] = {
        "prompt_tokens": inp,
        "completion_tokens": out,
        "prompt_cache_hit_tokens": 20,
        "prompt_cache_miss_tokens": inp - 20,
        "completion_tokens_details": {"reasoning_tokens": 12},
    }
    return body


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-worker-recovery-") as directory:
        tmp = Path(directory)
        binary, reader = tmp / "aegis", tmp / "material-read"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT)
        registration = tmp / "reader.json"
        registration.write_text(json.dumps({"material-read": {
            "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
            "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
            "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
        }}))
        deployment = dict(
            DEPLOYMENTS["deepseek"],
            reasoning_effort="max",
            max_input_bytes=65536,
            provider_max_generation_tokens=16384,
            timeout_seconds=240,
        )
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))

        state_tracker = {"seen_wires": [], "scenario": "recover_worker"}

        def reply(_payload, wire, _mode):
            state_tracker["seen_wires"].append({
                "scenario": state_tracker["scenario"],
                "reasoning_effort": wire.get("reasoning_effort"),
                "max_tokens": wire.get("max_tokens"),
                "thinking": wire.get("thinking"),
                "last_user": (wire.get("messages") or [{}])[-1].get("content", ""),
            })
            state = state_from_wire(wire)
            last_user = (wire.get("messages") or [{}])[-1].get("content", "")
            complete = state.get("completed_controls") or []
            worker = state.get("assignment")
            scenario = state_tracker["scenario"]

            if scenario == "recover_worker":
                if worker:
                    if "read_source" not in complete:
                        return step_with_usage(wire["model"], {
                            "schema_version": 1, "kind": "act", "thought": "List source files.",
                            "action": {"tool": "read_source", "arguments": {"op": "list"}},
                        })
                    if "达到输出长度上限被截断" not in last_user:
                        return raw_envelope_response(
                            wire["model"],
                            '{"schema_version":1,"kind":"finish","summary":"truncated',
                            finish_reason="length",
                            reasoning="long reasoning exhausted token budget",
                            inp=200, out=16384,
                        )
                    observed = [item["citation_index"] for item in observation_sources(wire)
                                if "archive_sha256" in str(item.get("content", ""))]
                    return step_with_usage(wire["model"], {
                        "schema_version": 1, "kind": "finish",
                        "thought": "Compact finish after truncation recovery.",
                        "summary": "Recovered worker listed src/hello.php from the pinned snapshot.",
                        "citations": observed[:1],
                    })
                if not state.get("delegations"):
                    return step_with_usage(wire["model"], {
                        "schema_version": 1, "kind": "act", "thought": "Delegate source review.",
                        "action": {"tool": "delegate_source_review", "arguments": {
                            "explore": "List files in the pinned source snapshot."}},
                    })
                return step_with_usage(wire["model"], {
                    "schema_version": 1, "kind": "finish",
                    "thought": "Worker recovered and returned grounded summary.",
                    "summary": "Coordinator received the recovered worker listing.",
                })

            if scenario == "double_truncate":
                if worker:
                    if "read_source" not in complete:
                        return step_with_usage(wire["model"], {
                            "schema_version": 1, "kind": "act", "thought": "List source files.",
                            "action": {"tool": "read_source", "arguments": {"op": "list"}},
                        })
                    return raw_envelope_response(
                        wire["model"],
                        '{"schema_version":1,"kind":"finish","summary":"truncated again',
                        finish_reason="length",
                        inp=200, out=16384,
                    )
                if not state.get("delegations"):
                    return step_with_usage(wire["model"], {
                        "schema_version": 1, "kind": "act", "thought": "Delegate source review.",
                        "action": {"tool": "delegate_source_review", "arguments": {
                            "explore": "List files in the pinned source snapshot."}},
                    })
                return step_with_usage(wire["model"], {
                    "schema_version": 1, "kind": "finish",
                    "thought": "Worker remained invalid after single recovery turn.",
                    "summary": "Coordinator stopped honestly after worker double truncation.",
                })

            if scenario == "blank_coordinator":
                if "公开回复为空白内容" not in last_user:
                    return raw_envelope_response(
                        wire["model"],
                        "   \n\t  ",
                        finish_reason="stop",
                        reasoning="forgot to emit public json",
                        inp=150, out=300,
                    )
                return step_with_usage(wire["model"], {
                    "schema_version": 1, "kind": "finish",
                    "thought": "Recovered from blank reply.",
                    "summary": "Coordinator emitted valid JSON after blank-content recovery.",
                })

            if scenario == "invalid_json_coordinator":
                if "不是合法 JSON" not in last_user:
                    return raw_envelope_response(
                        wire["model"],
                        '{"schema_version":1,"kind":"finish","thought":"bad quote","summary":"body {"debug":true}"}',
                        finish_reason="stop",
                        reasoning="forgot to escape inner quotes",
                        inp=160, out=280,
                    )
                return step_with_usage(wire["model"], {
                    "schema_version": 1, "kind": "finish",
                    "thought": "Escaped inner quotes properly.",
                    "summary": 'Coordinator emitted valid JSON with escaped body {"debug":true}.',
                })

            if scenario == "opt_out_blank":
                return raw_envelope_response(
                    wire["model"],
                    "   \n  ",
                    finish_reason="stop",
                    reasoning="blank on opt-out plan",
                    inp=150, out=200,
                )

            raise AssertionError("unknown scenario: " + scenario)

        with database(tmp) as (dsn, sql, _restart), cloud_fixture(
            tmp, respond=reply, request_mode=lambda _: "recovery", provider="deepseek",
        ) as (proxy, cert, calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            settings.update(
                AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registration),
                AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1",
                AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert),
            )
            with service(binary, settings) as base:
                api = Client(base, tokens)
                project, coord_manifest = prepare_commissions(api, reader, deployment, prompt_version=5)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]

                # Worker manifest narrows reasoning_effort from deployment max -> medium
                worker_cfg = dict(
                    base_cfg,
                    provider=deployment["provider"], model=deployment["model"],
                    reasoning_effort="medium",
                    budget=64000, goal="Read the assigned source question.",
                    system="Read only the assigned source archive and cite supplied evidence.",
                )
                must(api, "owner", "POST", project + "/agent-configs",
                     {"profile": "source-worker-medium", "config": worker_cfg}, 201)
                worker = must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "source-worker-medium", "version": 1,
                    "request_key": "source-worker-medium-manifest", "contract_version": 2,
                    "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                    "prompt_profile_version": 5,
                }, 201)

                # Verify presets surface coordinator="max" and worker="medium"
                route = project + "/research-commissions"
                presets = must(api, "editor", "GET", route + "/presets", None, 200)
                modes = {int(m["id"]): m.get("reasoning_mode") for m in presets["manifests"]}
                assert modes.get(coord_manifest) == "max", modes
                assert modes.get(int(worker["id"])) == "medium", modes

                # Reject invalid reasoning effort at config creation
                bad_cfg = dict(worker_cfg, reasoning_effort="extreme")
                must(api, "owner", "POST", project + "/agent-configs",
                     {"profile": "bad-reasoning", "config": bad_cfg}, 400)

                material = must(api, "editor", "POST", project + "/materials",
                                {"name": "Source archive container", "body": "Source snapshot."}, 201)["id"]
                buf = io.BytesIO()
                with zipfile.ZipFile(buf, "w") as archive:
                    archive.writestr("src/hello.php", "<?php\necho 'hello';\n")
                artifact = must(api, "editor", "POST", project + "/artifacts", {
                    "material_id": int(material), "name": "Source snapshot", "filename": "source.zip",
                    "content_base64": base64.b64encode(buf.getvalue()).decode(),
                }, 201)["id"]

                def commission(key, goal, max_calls=8, max_exec=2):
                    return must(api, "editor", "POST", route, {
                        "request_key": key,
                        "goal": goal,
                        "authorization_scope": "Read only the selected source archive.",
                        "materials": [],
                        "source_archive": {"material_id": int(material), "artifact_id": int(artifact), "version": 1},
                        "specialist_manifest_id": int(worker["id"]),
                        "manifest_id": coord_manifest,
                        "budget": {"max_model_calls": max_calls, "max_executions": max_exec, "wall_seconds": 300},
                    }, 202)["run"]

                def run_correction(run_id):
                    raw = sql(f"SELECT checkpoint::text FROM export_check_runs WHERE id={int(run_id)}")
                    return json.loads(raw).get("correction")

                # Scenario 1 & 2: Worker truncation recovers in one bounded turn + per-role wire shapes
                state_tracker["scenario"] = "recover_worker"
                r1_start = commission("worker-truncate-recover", "Delegate source inspection and recover on truncation.")
                r1 = wait_terminal(api, project, r1_start["id"])
                assert r1["state"] == "finished", r1
                d1 = (r1.get("delegations") or [{}])[0]
                assert d1.get("state") == "returned", d1
                assert "Recovered worker" in (d1.get("summary") or ""), d1
                inv_states = [inv["state"] for inv in r1.get("invocations", [])]
                assert "invalid_output" in inv_states, inv_states
                c1 = run_correction(r1["id"]) or {}
                assert c1.get("reason") == "provider_output_truncated" and c1.get("outcome") == "accepted", c1
                assert c1.get("delegation") == 1, c1
                w1 = [w for w in state_tracker["seen_wires"] if w["scenario"] == "recover_worker"]
                # Coordinator calls (0 and last) use max / 16384; Worker calls (1, 2, 3) use medium / 8192
                assert w1[0]["reasoning_effort"] == "max" and w1[0]["max_tokens"] == 16384, w1[0]
                assert w1[1]["reasoning_effort"] == "medium" and w1[1]["max_tokens"] == 8192, w1[1]
                assert w1[2]["reasoning_effort"] == "medium" and w1[2]["max_tokens"] == 8192, w1[2]
                assert w1[3]["reasoning_effort"] == "medium" and w1[3]["max_tokens"] == 8192, w1[3]
                assert w1[-1]["reasoning_effort"] == "max" and w1[-1]["max_tokens"] == 16384, w1[-1]

                # Scenario 3: Double truncation stops after single corrective turn
                state_tracker["scenario"] = "double_truncate"
                r2_start = commission("worker-double-truncate", "Verify double truncation stops without looping.")
                r2 = wait_terminal(api, project, r2_start["id"])
                assert r2["state"] == "finished", r2
                d2 = (r2.get("delegations") or [{}])[0]
                assert d2.get("state") == "invalid_output", d2
                c2 = run_correction(r2["id"]) or {}
                assert c2.get("reason") == "provider_output_truncated" and c2.get("outcome") == "rejected", c2
                assert sum(1 for inv in r2.get("invocations", []) if inv["state"] == "invalid_output") == 2, r2

                # Scenario 4: Coordinator blank public content recovers in one turn
                state_tracker["scenario"] = "blank_coordinator"
                r3_start = commission("coordinator-blank-recover", "Verify coordinator blank reply recovers once.")
                r3 = wait_terminal(api, project, r3_start["id"])
                assert r3["state"] == "finished", r3
                c3 = run_correction(r3["id"]) or {}
                assert c3.get("reason") == "provider_blank_output" and c3.get("outcome") == "accepted", c3
                assert len(r3.get("invocations", [])) == 2, r3

                # Scenario 5: Coordinator malformed JSON syntax (unescaped quotes) recovers in one turn
                state_tracker["scenario"] = "invalid_json_coordinator"
                r3b_start = commission("coordinator-invalid-json-recover", "Verify unescaped quotes recover once.")
                r3b = wait_terminal(api, project, r3b_start["id"])
                assert r3b["state"] == "finished", r3b
                c3b = run_correction(r3b["id"]) or {}
                assert c3b.get("reason") == "provider_invalid_json" and c3b.get("outcome") == "accepted", c3b
                assert len(r3b.get("invocations", [])) == 2, r3b

                # Scenario 6: Opt-out plan (no correction_contract) stops immediately on blank content
                state_tracker["scenario"] = "opt_out_blank"
                opt_out_plan = dict(r3["plan"])
                opt_out_plan["request_key"] = "opt-out-blank-run"
                opt_out_plan.pop("correction_contract", None)
                r4_start = must(api, "editor", "POST", project + "/research-checks", opt_out_plan, 202)
                r4 = wait_terminal(api, project, r4_start["id"])
                assert r4["state"] == "blocked" and r4.get("reason") == "invocation_invalid_output", r4
                assert len(r4.get("invocations", [])) == 1 and run_correction(r4["id"]) is None, r4

                # Verify SQL provider ledger passes Step 1 mode-aware wire validation across BOTH max & medium
                sql_rows = ds.sql_provider_dispatches(sql, int(project.rsplit("/", 1)[1]))
                ds.MAX_MODEL_CALLS = len(sql_rows) + 5
                accounting = ds.provider_accounting(sql_rows)
                assert accounting["all_request_wires_valid"] is True, accounting["request_checks"]
                assert accounting["usage_complete_for_all_possible_sends"] is True, accounting

                print(json.dumps({
                    "status": "PASS",
                    "preset_modes": modes,
                    "worker_recovery": {"run_state": r1["state"], "delegation": d1["state"], "correction": c1["outcome"]},
                    "double_truncate": {"run_state": r2["state"], "delegation": d2["state"], "correction": c2["outcome"]},
                    "coordinator_blank": {"run_state": r3["state"], "correction": c3["outcome"]},
                    "coordinator_invalid_json": {"run_state": r3b["state"], "correction": c3b["outcome"]},
                    "opt_out_blank": {"run_state": r4["state"], "reason": r4["reason"], "calls": len(r4["invocations"])},
                    "sql_rows_checked": len(sql_rows),
                    "all_request_wires_valid": accounting["all_request_wires_valid"],
                }, ensure_ascii=False))


if __name__ == "__main__":
    main()
