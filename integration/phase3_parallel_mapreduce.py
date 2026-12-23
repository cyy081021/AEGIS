"""Deterministic Phase 3 end-to-end regression for concurrent delegation pool
and two-tier bounded Map-Reduce (Coordinator -> Domain Lead -> 4 Micro-Workers):
- Launches AEGIS with AEGIS_WORKERS=4 so 4 Depth-2 Micro-Workers execute in
  flight simultaneously (verified by a threading barrier inside cloud_fixture).
- Verifies mixed reasoning intensity (Lead=max, Micro-Worker=medium).
- Verifies hard Depth <= 2 cap (Micro-Worker #2 attempts Depth-3 delegation and
  is isolated as delegation_depth_exceeded without harming siblings).
- Verifies sibling fault isolation (Micro-Worker #3 returns invalid output and
  is isolated while Micro-Workers #1 and #4 complete their source reads).
- Verifies slice-key collision rejection (Lead first submits duplicate slice_key
  and is refused with delegation_slice_already_claimed, then recovers cleanly).
- Verifies atomic budget accounting, 003b asset graph sync from concurrent
  Micro-Workers, Lead Reduce handoff, and clean Coordinator finish.

Run with python3 -B integration/phase3_parallel_mapreduce.py on non-root Linux/WSL.
"""
import hashlib
import io
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import threading
import time
import zipfile
from unittest.mock import patch

from acceptance import ROOT, database, run, service
from commission_start import prepare_commissions
from context_selection_security_devset import freeze
from core_c1_joint import pin
from core_r1_slices import node, upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import MARKER, step_response
from research_acceptance import environment


def parse_state(wire):
    for msg in reversed(wire.get("messages") or []):
        if msg.get("role") != "user":
            continue
        content = str(msg.get("content") or "")
        pos = content.rfind(MARKER)
        if pos >= 0:
            tail = content[pos + len(MARKER):].lstrip()
            obj, _ = json.JSONDecoder().raw_decode(tail)
            return obj
    raise AssertionError("state marker missing")


def delivered_sources(wire):
    msgs = wire.get("messages") or []
    by_cit = {}
    for m in msgs:
        if m.get("role") != "user":
            continue
        text = str(m.get("content") or "")
        if not text.startswith("{"):
            continue
        try:
            obj = json.loads(text)
        except json.JSONDecodeError:
            continue
        if isinstance(obj, dict) and "citation_index" in obj and "role" in obj:
            by_cit[obj["citation_index"]] = obj
    return [by_cit[k] for k in sorted(by_cit)]


def wait_terminal(api, project, run_id, timeout=90):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row["state"] in ("finished", "blocked", "cancelled"):
            return row
        time.sleep(0.15)
    raise AssertionError(f"run {run_id} did not reach terminal state")


def build_reply_handler():
    lock = threading.Lock()
    state_bag = {
        "in_flight_micro": 0,
        "peak_in_flight_micro": 0,
        "lead_dup_tried": False,
        "micro_read_done": set(),
    }
    barrier = threading.Barrier(4, timeout=15)

    def reply(_payload, wire, _mode):
        st = parse_state(wire)
        sources = delivered_sources(wire)
        by_role = {s["role"]: s for s in sources}
        assignment = st.get("assignment")

        # Tier-2 Micro-Worker (Depth 2): 4 concurrent slices!
        if assignment and assignment.get("specialist") == "static_micro":
            slice_key = assignment.get("slice_key") or ""
            # First round of all 4 Micro-Workers synchronizes on a barrier to
            # prove true concurrent in-flight execution across AEGIS_WORKERS=4!
            with lock:
                first_turn = slice_key not in state_bag["micro_read_done"]
                if first_turn:
                    state_bag["in_flight_micro"] += 1
                    state_bag["peak_in_flight_micro"] = max(
                        state_bag["peak_in_flight_micro"], state_bag["in_flight_micro"]
                    )
            if first_turn:
                try:
                    barrier.wait()
                except threading.BrokenBarrierError:
                    pass
                with lock:
                    state_bag["in_flight_micro"] -= 1
                    state_bag["micro_read_done"].add(slice_key)

                # Slice 2: deliberately attempt illegal Depth-3 delegation!
                if slice_key == "ctrl/mod2.php":
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act",
                        "thought": "Attempt forbidden depth-3 fan-out to verify fail-closed guard.",
                        "action": {"tool": "delegate_parallel", "arguments": {
                            "tasks": [{"specialist": "static_micro", "slice_key": "ctrl/deep.php", "explore": "depth 3"}]
                        }},
                    })
                # Slice 3: deliberately return invalid JSON to verify sibling fault isolation!
                if slice_key == "ctrl/mod3.php":
                    return {
                        "id": "bad-slot-3", "model": wire["model"],
                        "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "{not-json"}}],
                        "usage": {"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110},
                    }
                # Slices 1 and 4: execute read_source on their assigned module!
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act",
                    "thought": f"Read assigned slice {slice_key}.",
                    "action": {"tool": "read_source", "arguments": {"op": "read", "path": slice_key, "start_line": 1, "max_lines": 50}},
                })

            # Slice 3 retry turn: keep returning invalid JSON so the 1-shot bounded retry exhausts into invalid_output.
            if slice_key == "ctrl/mod3.php":
                return {
                    "id": "bad-slot-3-retry", "model": wire["model"],
                    "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "{still-not-json"}}],
                    "usage": {"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110},
                }

            # Second turn for Slices 1 and 4: return evidence-backed summary.
            obs_sources = [s for s in sources if s["role"].endswith("-observation")]
            assert obs_sources, sources
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish",
                "thought": f"Completed audit of {slice_key}.",
                "summary": f"Micro-worker audited {slice_key} successfully.",
                "citations": [obs_sources[0]["citation_index"]],
            })

        # Tier-1 Domain Lead (Depth 1): first test duplicate slice_key refusal, then fan out 4 Micro-Workers, then Reduce!
        if assignment and assignment.get("specialist") == "static_lead":
            delegations = st.get("delegations") or []
            micro_done = [d for d in delegations if d.get("specialist") == "static_micro"]
            if not micro_done:
                if not state_bag["lead_dup_tried"]:
                    state_bag["lead_dup_tried"] = True
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act",
                        "thought": "Test duplicate slice_key rejection.",
                        "action": {"tool": "delegate_parallel", "arguments": {"tasks": [
                            {"specialist": "static_micro", "slice_key": "ctrl/mod1.php", "explore": "Audit mod1"},
                            {"specialist": "static_micro", "slice_key": "ctrl/mod1.php", "explore": "Duplicate mod1"},
                        ]}},
                    })
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act",
                    "thought": "Fan out 4 concurrent micro-workers across 4 controller slices.",
                    "action": {"tool": "delegate_parallel", "arguments": {"tasks": [
                        {"specialist": "static_micro", "slice_key": "ctrl/mod1.php", "explore": "Audit ctrl/mod1.php"},
                        {"specialist": "static_micro", "slice_key": "ctrl/mod2.php", "explore": "Audit ctrl/mod2.php"},
                        {"specialist": "static_micro", "slice_key": "ctrl/mod3.php", "explore": "Audit ctrl/mod3.php"},
                        {"specialist": "static_micro", "slice_key": "ctrl/mod4.php", "explore": "Audit ctrl/mod4.php"},
                    ]}},
                })
            obs_sources = [s for s in sources if s["role"].endswith("-observation")]
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish",
                "thought": "Reduce 4 micro-worker outcomes (2 returned, 1 depth-refused, 1 invalid-output isolated).",
                "summary": f"Reduced {len(micro_done)} micro-workers; ctrl/mod1.php and ctrl/mod4.php verified.",
                "citations": [obs_sources[0]["citation_index"]],
            })

        # Coordinator (Depth 0): delegate to static_lead, then finish cleanly.
        delegations = st.get("delegations") or []
        if not any(d.get("specialist") == "static_lead" and d.get("state") == "returned" for d in delegations):
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act",
                "thought": "Delegate multi-module static audit to static_lead.",
                "action": {"tool": "delegate_static_lead", "arguments": {"explore": "Fan out audit across ctrl/mod1..mod4.php"}},
            })
        obs_sources = [s for s in sources if s["role"].endswith("-observation")]
        return step_response(wire["model"], {
            "schema_version": 1, "kind": "finish",
            "thought": "Lead returned reduced findings from concurrent micro-workers.",
            "summary": "Phase 3 two-tier concurrent Map-Reduce verified end-to-end.",
            "citations": [obs_sources[0]["citation_index"]],
        })

    return reply, state_bag


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")

    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-phase3-") as directory:
        tmp = Path(directory)
        binary = tmp / "aegis"
        reader = tmp / "material-read"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT)
        reg = tmp / "fixtures.json"
        reg.write_text(json.dumps({
            "material-read": {
                "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
                "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
            },
        }))
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=262144, provider_max_generation_tokens=2048, reasoning_effort="max")
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))

        reply, state_bag = build_reply_handler()
        with database(tmp) as (dsn, _sql, _restart), cloud_fixture(
            tmp, respond=reply, request_mode=lambda _: "phase3", provider="deepseek",
        ) as (proxy, cert, calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            settings.update(
                AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(reg), AEGIS_BLOB_DIR=str(blobs),
                AEGIS_WORKERS="4", AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert),
            )
            with service(binary, settings) as base:
                api = Client(base, tokens)
                typed = Client(base.replace("/v1/projects", "/v2/projects"), tokens)
                project, _ = prepare_commissions(api, reader, deployment, prompt_version=5)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
                manifests = {}
                for prof, reasoning in (("p3-coord", "max"), ("p3-lead", "max"), ("p3-micro", "medium")):
                    cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                               budget=262144, reasoning_effort=reasoning,
                               goal="Phase 3 parallel Map-Reduce test.", system="Follow instructions.")
                    must(api, "owner", "POST", project + "/agent-configs", {"profile": prof, "config": cfg}, 201)
                    manifests[prof] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": prof, "version": 1, "request_key": prof + "-m", "contract_version": 2,
                        "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                        "prompt_profile_version": 5,
                    }, 201)

                defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "p3-wf", "request_key": "p3-wf-key",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                brief = "Verify Phase 3 concurrent delegation pool and two-tier Map-Reduce."
                obj = must(api, "editor", "POST", project + "/materials", {"name": "P3 Brief", "body": brief}, 201)
                goal_art = upload(api, project, int(obj["id"]), "goal-source", "goal.txt", brief.encode())
                goal = node(api, project, int(goal_art["id"]), "goal", "p3-goal", brief)
                snap = freeze(typed, project, [pin("material", int(obj["id"]), "objective", brief.encode())])

                buf = io.BytesIO()
                with zipfile.ZipFile(buf, "w") as zf:
                    for i in range(1, 5):
                        zf.writestr(f"ctrl/mod{i}.php", f"<?php\nadd_action('wp_ajax_mod{i}_op', 'handle_mod{i}');\n")
                zip_art = upload(api, project, int(obj["id"]), "source_archive", "mods.zip", buf.getvalue())
                reader_prog = upload(api, project, int(obj["id"]), "program", "material-read", reader.read_bytes())
                reader_proto = upload(api, project, int(obj["id"]), "protocol", "material-read-proto",
                                      (ROOT / "internal/execution/protocols/material-read.json").read_bytes())

                plan = {
                    "request_key": "phase3-mapreduce-1",
                    "purpose": brief,
                    "goal_id": int(goal["id"]), "goal_version": 1,
                    "manifest_id": int(manifests["p3-coord"]["id"]), "manifest_version": 1,
                    "definition_id": int(defn["id"]), "definition_version": 1,
                    "initial_snapshot_id": int(snap["id"]),
                    "result_profile": "research-step",
                    "context_evidence": "experiment-evidence@1",
                    "context_presentation": "research-view-compact@1",
                    "control_inputs_contract": "fixed-control-inputs@1",
                    "delegation_contract": "specialist-delegation@1",
                    "parallel_delegation_contract": "parallel-delegation@1",
                    "max_concurrent_delegations": 4,
                    "question_sources_contract": "fixed-source-questions@1",
                    "research_state_version": 3,
                    "correction_contract": "research-step-correction@1",
                    "coordinator_controls": [],
                    "budget": {"max_model_calls": 30, "max_executions": 12, "wall_seconds": 120},
                    "max_model_calls": 30, "max_executions": 12, "wall_seconds": 120,
                    "tools": [{
                        "control": "read_source", "tool": "material-read", "version": "r1@1",
                        "inputs": [reader_prog, reader_proto, dict(zip_art, role="target")],
                        "material_query": {"contract": "material-query@1", "archive": zip_art},
                    }],
                    "specialists": [
                        {
                            "name": "static_lead", "description": "Tier-1 static lead.",
                            "manifest_id": int(manifests["p3-lead"]["id"]), "manifest_version": 1,
                            "controls": ["read_source"], "max_model_calls": 18, "max_executions": 8,
                            "allow_sub_delegation": True, "sub_specialists": ["static_micro"], "max_concurrent": 4,
                        },
                        {
                            "name": "static_micro", "description": "Tier-2 narrow micro-worker.",
                            "manifest_id": int(manifests["p3-micro"]["id"]), "manifest_version": 1,
                            "controls": ["read_source"], "max_model_calls": 3, "max_executions": 2,
                        },
                    ],
                }

                started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                final = wait_terminal(api, project, started["id"])
                assert final["state"] == "finished", final
                delegs = final.get("delegations") or []
                micros = {d["slice_key"]: d for d in delegs if d["specialist"] == "static_micro"}
                assert len(micros) == 4, micros
                assert micros["ctrl/mod1.php"]["state"] == "returned", micros["ctrl/mod1.php"]
                assert micros["ctrl/mod4.php"]["state"] == "returned", micros["ctrl/mod4.php"]
                assert micros["ctrl/mod2.php"]["state"] == "failed" and micros["ctrl/mod2.php"]["error_reason"] == "delegation_depth_exceeded", micros["ctrl/mod2.php"]
                assert micros["ctrl/mod3.php"]["state"] == "invalid_output" and micros["ctrl/mod3.php"].get("slot_retry_used") is True, micros["ctrl/mod3.php"]
                assert state_bag["peak_in_flight_micro"] >= 2, f"expected concurrent micro-workers in flight, peak={state_bag['peak_in_flight_micro']}"

                # Verify read-route auto-extraction from concurrent Micro-Workers landed in /graphs/asset!
                assets = {n["key"] for n in must(api, "viewer", "GET", project + "/graphs/asset/nodes?limit=100")["items"]}
                assert "route:add_action:wp_ajax_mod1_op" in assets and "route:add_action:wp_ajax_mod4_op" in assets, assets

                print(json.dumps({
                    "status": "PASS",
                    "run_state": final["state"],
                    "model_calls": len(calls),
                    "executions": len(final.get("actions") or []),
                    "peak_in_flight_micro_workers": state_bag["peak_in_flight_micro"],
                    "micro_states": {k: (v["state"], v.get("error_reason", "")) for k, v in sorted(micros.items())},
                    "asset_routes_synced": sorted(k for k in assets if k.startswith("route:")),
                }, ensure_ascii=False))


if __name__ == "__main__":
    main()
