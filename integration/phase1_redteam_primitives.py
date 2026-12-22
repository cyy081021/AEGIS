"""Deterministic end-to-end regression for Phase 1 red-team primitives:
- 1B: material-query@1 batch (tree + symbols + regex_search)
- 1A: http-experiment@1 parameterized multi-step HTTP (http-probe + 3-identity POST authz-matrix)
      with server-side sealed identity_pool injection and zero cookie leakage into LLM wire
- 1C: per-delegation bounded 1-shot correction across two distinct Workers +
      sliding-window metadata folding for aged probe stdout (>6 window) + working_history dedupe

Run with python3 -B integration/phase1_redteam_primitives.py on non-root Linux/WSL.
"""
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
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
from question_context_evidence import step_response
from research_acceptance import environment


APP_PHP = """<?php
class Demo_API_Controller {
    public function register_routes() {
        register_rest_route('demo/v1', '/mutate', array(
            'permission_callback' => array($this, 'mutate_permissions_check'),
        ));
    }
    public function mutate_permissions_check($request) {
        return current_user_can('read');
    }
}
add_action('wp_ajax_demo_mutate', 'handle_demo_mutate');
"""

SECRET_SUB_COOKIE = "session=SEALED_SUBSCRIBER_COOKIE_DO_NOT_LEAK"
SECRET_ADMIN_COOKIE = "session=SEALED_ADMIN_COOKIE_DO_NOT_LEAK"
FRESH_NONCE = "nonce-live-step1-99"


class LabTarget:
    def __init__(self):
        self.hits = []
        outer = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, fmt, *args):
                pass

            def do_GET(self):
                cookie = self.headers.get("Cookie", "")
                outer.hits.append(("GET", self.path, cookie, "", ""))
                if self.path.startswith("/api/nonce") and SECRET_SUB_COOKIE in cookie:
                    tag = "AGED_PROBE_CANARY_ROUND_1" if "round=1" in self.path else f"probe-{self.path}"
                    body = json.dumps({"nonce": FRESH_NONCE, "tag": tag}).encode()
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.end_headers()
                    self.wfile.write(body)
                    return
                self.send_response(401)
                self.end_headers()
                self.wfile.write(b'{"error":"unauth"}')

            def do_POST(self):
                n = int(self.headers.get("Content-Length") or 0)
                raw = self.rfile.read(n).decode("utf-8", errors="replace")
                cookie = self.headers.get("Cookie", "")
                nonce = self.headers.get("X-Demo-Nonce", "")
                outer.hits.append(("POST", self.path, cookie, nonce, raw))
                if self.path == "/api/mutate?mode=fast" and nonce == FRESH_NONCE:
                    if SECRET_ADMIN_COOKIE in cookie:
                        self.send_response(200)
                        self.end_headers()
                        self.wfile.write(b'{"role":"admin","mutated":true}')
                        return
                    if SECRET_SUB_COOKIE in cookie:
                        self.send_response(200)
                        self.end_headers()
                        self.wfile.write(b'{"role":"subscriber","mutated":true}')
                        return
                    self.send_response(401)
                    self.end_headers()
                    self.wfile.write(b'{"role":"anon","mutated":false}')
                    return
                self.send_response(403)
                self.end_headers()
                self.wfile.write(b'{"error":"bad_nonce"}')

        self.server = HTTPServer(("127.0.0.1", 0), Handler)
        self.port = self.server.server_port
        self.hostport = f"127.0.0.1:{self.port}"
        self.base = f"http://{self.hostport}"
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)

    def start(self):
        self.thread.start()
        return self

    def close(self):
        self.server.shutdown()
        self.server.server_close()


def wait_terminal(api, project, run_id, timeout=60):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row["state"] in ("finished", "blocked", "cancelled"):
            return row
        time.sleep(0.15)
    raise AssertionError(f"run {run_id} did not terminate")


def current_sources(wire):
    messages = wire.get("messages") or []
    last_a = -1
    for i, m in enumerate(messages):
        if m.get("role") == "assistant":
            last_a = i
    out = []
    for m in messages[last_a + 1:]:
        if m.get("role") != "user":
            continue
        txt = str(m.get("content") or "")
        if txt.startswith("{"):
            try:
                obj = json.loads(txt)
                if isinstance(obj, dict) and "citation_index" in obj and "role" in obj:
                    out.append(obj)
            except json.JSONDecodeError:
                pass
    return out


def blank_envelope(model):
    return {
        "id": "chatcmpl-blank",
        "object": "chat.completion",
        "model": model,
        "choices": [{"index": 0, "message": {"role": "assistant", "content": "   "}, "finish_reason": "stop"}],
        "usage": {"prompt_tokens": 100, "completion_tokens": 1, "total_tokens": 101},
    }


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")

    target_srv = LabTarget().start()
    try:
        with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-phase1-") as directory:
            tmp = Path(directory)
            binary = tmp / "aegis"
            reader = tmp / "material-read"
            probe = tmp / "http-probe"
            matrix = tmp / "authz-matrix"
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
            run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"],
                cwd=ROOT, env=dict(os.environ, CGO_ENABLED="0"))
            run(["go", "build", "-trimpath", "-o", probe, "./internal/r1fixture/testdata/http_probe.go"],
                cwd=ROOT, env=dict(os.environ, CGO_ENABLED="0"))
            run(["go", "build", "-trimpath", "-o", matrix, "./internal/r1fixture/testdata/authz_matrix.go"],
                cwd=ROOT, env=dict(os.environ, CGO_ENABLED="0"))

            reg = tmp / "tools.json"
            reg.write_text(json.dumps({
                "material-read": {
                    "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                    "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
                "http-probe": {
                    "path": str(probe), "sha256": hashlib.sha256(probe.read_bytes()).hexdigest(),
                    "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
                "authz-matrix": {
                    "path": str(matrix), "sha256": hashlib.sha256(matrix.read_bytes()).hexdigest(),
                    "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
            }))
            deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=262144, provider_max_generation_tokens=2048)
            cloud = tmp / "cloud.json"
            cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))

            st = {
                "static_blanked": False,
                "dyn_blanked": False,
                "coord_refused": False,
                "dyn_bad_tool_tried": False,
                "folded_stdout_verified": False,
            }
            seen_secret_in_wire = []

            def reply(_payload, wire, _mode):
                wire_str = json.dumps(wire, ensure_ascii=False)
                if SECRET_SUB_COOKIE in wire_str or SECRET_ADMIN_COOKIE in wire_str:
                    seen_secret_in_wire.append("LEAKED_SEALED_COOKIE")
                sources = current_sources(wire)
                by_role = {s["role"]: s for s in sources}
                last_user = str((wire.get("messages") or [{}])[-1].get("content") or "")

                # Delegation 1: source_static (tests blank recovery #1 + batch[tree, symbols, regex_search])
                if '"assignment":{"specialist":"source_static"' in last_user:
                    if not st["static_blanked"]:
                        st["static_blanked"] = True
                        return blank_envelope(wire["model"])
                    if "read_source-a1-input" not in by_role:
                        return step_response(wire["model"], {
                            "schema_version": 1, "kind": "act", "thought": "Batch tree, symbols, and regex_search in one call.",
                            "action": {"tool": "read_source", "arguments": {
                                "op": "batch",
                                "queries": [
                                    {"op": "tree", "prefix": ""},
                                    {"op": "symbols", "prefix": "src/"},
                                    {"op": "regex_search", "prefix": "src/", "query": "wp_ajax_[a-z_]+"},
                                ],
                            }},
                        })
                    a1 = json.loads(by_role["read_source-a1-input"]["content"])
                    assert a1["operation"] == "batch" and a1["count"] == 3, a1
                    assert a1["results"][0]["operation"] == "tree" and a1["results"][0]["total"] == 1, a1
                    assert a1["results"][1]["operation"] == "symbols" and a1["results"][1]["total"] >= 4, a1
                    assert a1["results"][2]["operation"] == "regex_search" and a1["results"][2]["total"] == 1, a1
                    obs1 = by_role["read_source-a1-observation"]
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "finish", "thought": "Static batch audit completed after recovery.",
                        "summary": "Found /mutate permission_callback using read capability and wp_ajax_demo_mutate.",
                        "citations": [obs1["citation_index"]],
                    })

                # Delegation 2: dynamic_http (tests blank recovery #2 + wrong control-name refusal recovery + 9 dynamic probes > 8 window)
                if '"assignment":{"specialist":"dynamic_http"' in last_user:
                    if not st["dyn_blanked"]:
                        st["dyn_blanked"] = True
                        return blank_envelope(wire["model"])
                    # Run 8 GET /api/nonce?round=1..8 probes (actions a2..a9) then 1 POST authz-matrix (action a10)
                    for step_idx in range(1, 9):
                        role = f"dyn_probe-a{step_idx + 1}-stdout"
                        if role not in by_role:
                            if step_idx == 2 and not st["dyn_bad_tool_tried"]:
                                st["dyn_bad_tool_tried"] = True
                                # Simulate real-model slip on a normal turn: emitting "authz-matrix" instead of "dyn_matrix".
                                return step_response(wire["model"], {
                                    "schema_version": 1, "kind": "act", "thought": "Try wrong underlying tool name to verify per-scope refusal recovery.",
                                    "action": {"tool": "authz-matrix", "arguments": {
                                        "method": "GET", "path": "/api/nonce", "identities": ["anon", "subscriber"],
                                    }},
                                })
                            if step_idx == 2:
                                assert "available_controls" in last_user and "control_arguments_unsupported" in last_user, last_user[:500]
                                assert by_role["dyn_probe-a2-input"]["representation"] == "metadata", by_role["dyn_probe-a2-input"]
                                assert "AGED_PROBE_CANARY_ROUND_1" in by_role["dyn_probe-a2-stdout"]["content"]
                            return step_response(wire["model"], {
                                "schema_version": 1, "kind": "act", "thought": f"Fetch nonce round {step_idx} as subscriber.",
                                "action": {"tool": "dyn_probe", "arguments": {
                                    "method": "GET", "path": "/api/nonce", "query": f"round={step_idx}", "identity": "subscriber",
                                }},
                            })
                    if "dyn_matrix-a10-stdout" not in by_role:
                        step1 = json.loads(by_role["dyn_probe-a9-stdout"]["content"])
                        nonce = json.loads(step1["response_body_utf8"])["nonce"]
                        assert nonce == FRESH_NONCE, step1
                        return step_response(wire["model"], {
                            "schema_version": 1, "kind": "act", "thought": "Run 3-identity POST with extracted nonce (9th dynamic probe).",
                            "action": {"tool": "dyn_matrix", "arguments": {
                                "method": "POST", "path": "/api/mutate", "query": "mode=fast",
                                "headers": {"Content-Type": "application/json", "X-Demo-Nonce": nonce},
                                "body": '{"promote":true}',
                                "identities": ["anon", "subscriber", "admin"],
                            }},
                        })
                    # After 9 dynamic probes (a2..a10), a2 stdout MUST be folded to metadata and absent from wire!
                    assert by_role["dyn_matrix-a10-input"]["representation"] == "metadata", by_role["dyn_matrix-a10-input"]
                    assert by_role["dyn_probe-a2-stdout"]["representation"] == "metadata", by_role["dyn_probe-a2-stdout"]
                    assert by_role["dyn_probe-a2-observation"]["representation"] == "original_excerpt", by_role["dyn_probe-a2-observation"]
                    assert by_role["dyn_probe-a3-stdout"]["representation"] == "original_excerpt", by_role["dyn_probe-a3-stdout"]
                    assert "AGED_PROBE_CANARY_ROUND_1" not in wire_str, "folded aged probe stdout leaked in working history wire"
                    st["folded_stdout_verified"] = True
                    step2 = json.loads(by_role["dyn_matrix-a10-stdout"]["content"])
                    assert step2["identities"]["anon"]["status"] == 401, step2
                    assert step2["identities"]["subscriber"]["status"] == 200, step2
                    assert step2["identities"]["admin"]["status"] == 200, step2
                    obs10 = by_role["dyn_matrix-a10-observation"]
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "finish", "thought": "Multi-step dynamic experiment confirmed subscriber mutation.",
                        "summary": "Subscriber succeeded on POST /api/mutate?mode=fast with status 200.",
                        "citations": [obs10["citation_index"]],
                    })

                # Coordinator flow
                if "read_source-a1-observation" not in by_role:
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act", "thought": "Delegate static batch audit first.",
                        "action": {"tool": "delegate_source_static", "arguments": {"explore": "Map routes and guards with batch(tree, symbols, regex_search)."}},
                    })
                if "dyn_matrix-a10-observation" not in by_role:
                    if not st["coord_refused"]:
                        st["coord_refused"] = True
                        # Coordinator spends scope-0 refusal (invalid extra key in delegation args) before Delegation 2 spends scope-2 refusal.
                        return step_response(wire["model"], {
                            "schema_version": 1, "kind": "act", "thought": "Trigger scope-0 delegation refusal first.",
                            "action": {"tool": "delegate_dynamic_http", "arguments": {"question_key": "q-nonexistent", "explore": "both keys"}},
                        })
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act", "thought": "Delegate dynamic multi-step verification.",
                        "action": {"tool": "delegate_dynamic_http", "arguments": {"explore": "Fetch nonces and test POST /api/mutate across 3 identities."}},
                    })
                assert by_role["dyn_probe-a2-stdout"]["representation"] == "metadata", by_role["dyn_probe-a2-stdout"]
                assert "AGED_PROBE_CANARY_ROUND_1" not in wire_str, "folded aged probe stdout leaked into coordinator wire"
                obs10 = by_role["dyn_matrix-a10-observation"]
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "finish", "thought": "Both static and dynamic workers recovered and returned real evidence.",
                    "summary": "Phase 1 primitives verified end to end.",
                    "citations": [obs10["citation_index"]],
                })

            with database(tmp) as (dsn, sql, _restart), cloud_fixture(
                tmp, respond=reply, request_mode=lambda _: "phase1", provider="deepseek",
            ) as (proxy, cert, calls, _release):
                binary, settings, tokens = environment(tmp, dsn, binary)
                blobs = tmp / "blobs"
                blobs.mkdir(mode=0o700)
                settings.update(
                    AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(reg), AEGIS_BLOB_DIR=str(blobs),
                    AEGIS_WORKERS="1", AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                    HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert),
                )
                with service(binary, settings) as base:
                    api = Client(base, tokens)
                    typed = Client(base.replace("/v1/projects", "/v2/projects"), tokens)
                    project, _ = prepare_commissions(api, reader, deployment, prompt_version=5)
                    for tool_name in ("http-probe", "authz-matrix"):
                        must(api, "owner", "PUT", project + "/research-tool-grants",
                             {"tool": tool_name, "actor": "editor", "enabled": True}, 204)

                    base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
                    manifests = {}
                    for prof in ("p1-coord", "p1-static", "p1-dynamic"):
                        cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                                   budget=262144, goal="Phase 1 verification.", system="Follow instructions.")
                        must(api, "owner", "POST", project + "/agent-configs", {"profile": prof, "config": cfg}, 201)
                        manifests[prof] = must(api, "owner", "POST", project + "/agent-manifests", {
                            "profile": prof, "version": 1, "request_key": prof + "-m", "contract_version": 2,
                            "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                            "prompt_profile_version": 5,
                        }, 201)

                    defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                        "contract_version": 2, "key": "p1-wf", "request_key": "p1-wf-key",
                        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                    }, 201)
                    brief = "Verify Phase 1 symbols, regex_search, http-experiment@1, and per-scope correction."
                    obj = must(api, "editor", "POST", project + "/materials", {"name": "P1 Brief", "body": brief}, 201)
                    goal_art = upload(api, project, int(obj["id"]), "goal-source", "goal.txt", brief.encode())
                    goal = node(api, project, int(goal_art["id"]), "goal", "p1-goal", brief)
                    snap = freeze(typed, project, [pin("material", int(obj["id"]), "objective", brief.encode())])

                    buf = io.BytesIO()
                    with zipfile.ZipFile(buf, "w") as zf:
                        zf.writestr("src/controller.php", APP_PHP)
                    zip_art = upload(api, project, int(obj["id"]), "source_archive", "app.zip", buf.getvalue())
                    zip_target = dict(zip_art, role="target")

                    pool_bytes = json.dumps({"identities": {
                        "anon": {},
                        "subscriber": {"Cookie": SECRET_SUB_COOKIE},
                        "admin": {"Cookie": SECRET_ADMIN_COOKIE},
                    }}).encode()
                    pool_art = upload(api, project, int(obj["id"]), "identity_pool", "identities.json", pool_bytes)
                    placeholder_target = upload(api, project, int(obj["id"]), "target", "placeholder.json", b"{}")

                    reader_prog = upload(api, project, int(obj["id"]), "program", "material-read", reader.read_bytes())
                    reader_proto = upload(api, project, int(obj["id"]), "protocol", "material-read-proto",
                                          (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
                    probe_prog = upload(api, project, int(obj["id"]), "program", "http-probe", probe.read_bytes())
                    matrix_prog = upload(api, project, int(obj["id"]), "program", "authz-matrix", matrix.read_bytes())
                    http_proto = upload(api, project, int(obj["id"]), "protocol", "http-response-body-v2",
                                        (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())

                    plan = {
                        "request_key": "phase1-e2e-1",
                        "purpose": brief,
                        "goal_id": int(goal["id"]), "goal_version": 1,
                        "manifest_id": int(manifests["p1-coord"]["id"]), "manifest_version": 1,
                        "definition_id": int(defn["id"]), "definition_version": 1,
                        "initial_snapshot_id": int(snap["id"]),
                        "result_profile": "research-step",
                        "findings_contract": "finding-assessment@2",
                        "context_evidence": "experiment-evidence@1",
                        "context_presentation": "research-view-compact@1",
                        "control_inputs_contract": "fixed-control-inputs@1",
                        "delegation_contract": "specialist-delegation@1",
                        "question_sources_contract": "fixed-source-questions@1",
                        "research_state_version": 3,
                        "correction_contract": "research-step-correction@1",
                        "coordinator_controls": [],
                        "budget": {"max_model_calls": 24, "max_executions": 12, "wall_seconds": 120},
                        "max_model_calls": 24, "max_executions": 12, "wall_seconds": 120,
                        "tools": [
                            {
                                "control": "read_source", "tool": "material-read", "version": "r1@1",
                                "inputs": [reader_prog, reader_proto, zip_target],
                                "material_query": {"contract": "material-query@1", "archive": zip_art},
                            },
                            {
                                "control": "dyn_probe", "tool": "http-probe", "version": "probe@1",
                                "inputs": [probe_prog, http_proto, placeholder_target],
                                "http_experiment": {
                                    "contract": "http-experiment@1",
                                    "base_url": target_srv.base,
                                    "allow": [target_srv.hostport],
                                    "allowed_methods": ["GET", "POST", "PUT", "DELETE"],
                                    "identity_pool": pool_art,
                                    "identity_names": ["anon", "subscriber", "admin"],
                                    "timeout_ms": 5000,
                                },
                            },
                            {
                                "control": "dyn_matrix", "tool": "authz-matrix", "version": "probe@1",
                                "inputs": [matrix_prog, http_proto, placeholder_target],
                                "http_experiment": {
                                    "contract": "http-experiment@1",
                                    "base_url": target_srv.base,
                                    "allow": [target_srv.hostport],
                                    "allowed_methods": ["GET", "POST", "PUT", "DELETE"],
                                    "identity_pool": pool_art,
                                    "identity_names": ["anon", "subscriber", "admin"],
                                    "timeout_ms": 5000,
                                },
                            },
                        ],
                        "specialists": [
                            {
                                "name": "source_static", "description": "Static code auditor.",
                                "manifest_id": int(manifests["p1-static"]["id"]), "manifest_version": 1,
                                "controls": ["read_source"], "max_model_calls": 6, "max_executions": 4,
                            },
                            {
                                "name": "dynamic_http", "description": "Dynamic HTTP experimenter.",
                                "manifest_id": int(manifests["p1-dynamic"]["id"]), "manifest_version": 1,
                                "controls": ["dyn_probe", "dyn_matrix"], "max_model_calls": 15, "max_executions": 10,
                            },
                        ],
                    }
                    started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                    final = wait_terminal(api, project, started["id"])
                    assert final["state"] == "finished", final
                    assert not seen_secret_in_wire, seen_secret_in_wire
                    assert st["folded_stdout_verified"], "aged probe stdout folding was not verified"
                    assert len(target_srv.hits) == 11, target_srv.hits  # 8 GET + 3 POST identities
                    cp = json.loads(sql(f"SELECT checkpoint::text FROM export_check_runs WHERE id={int(started['id'])}"))
                    assert cp["correction"]["delegation"] == 2 and cp["correction"]["outcome"] == "accepted", cp["correction"]
                    assert len(cp.get("correction_history") or []) == 1, cp.get("correction_history")
                    assert cp["correction_history"][0]["delegation"] == 1 and cp["correction_history"][0]["outcome"] == "accepted", cp["correction_history"]
                    assert cp.get("refusal_scopes") == [0, 2], cp.get("refusal_scopes")

                    print(json.dumps({
                        "status": "PASS",
                        "run_state": final["state"],
                        "executions": len(final["actions"]),
                        "target_hits": len(target_srv.hits),
                        "sealed_cookies_in_wire": len(seen_secret_in_wire),
                        "aged_probe_stdout_folded": st["folded_stdout_verified"],
                        "corrections_accepted": 1 + len(cp.get("correction_history") or []),
                        "refusal_scopes_recovered": cp.get("refusal_scopes"),
                    }, ensure_ascii=False))
    finally:
        target_srv.close()


if __name__ == "__main__":
    main()
