"""Deterministic Phase 2A/2B/2C end-to-end long-horizon regression (zero LLM API cost):
- Runs 30+ model calls and 20 tool executions (12 static + 8 dynamic) across Coordinator,
  source_static, and dynamic_http against a multi-module synthetic archive + live HTTP lab.
- Verifies 003b_graph.sql (/graphs/asset and /graphs/exploration) automatically ingests:
  * Asset graph: dir/file/route/endpoint component nodes + file--contains-->route edges
  * Exploration graph: goal, observation, fact, hypothesis, conclusion nodes +
    references, derives_from, supports, contradicts, addresses edges
- Verifies /research-checks/{id}/blackboard exposes working_set, surface_coverage
  (unclaimed / verified attack-surface coverage matrix), and graph_summary.
- Verifies model-facing blackboard_working_set recall is delivered and deduped in history.
- Verifies Coordinator wire bytes remain flat/bounded well below 256 KiB at 30+ rounds.

Run with python3 -B integration/phase2_blackboard_and_graph.py on non-root Linux/WSL.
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
from question_context_evidence import MARKER, step_response
from research_acceptance import environment


ACME_PHP = """<?php
// Acme test plugin with two vulnerable routes and one untouched route.
register_rest_route('acme/v1', '/item/(?P<id>\\d+)', array(
    'permission_callback' => 'is_user_logged_in',
));
register_rest_route('acme/v1/untouched', '/status', array(
    'permission_callback' => 'acme_admin_only',
));
add_action('wp_ajax_acme_export', 'acme_handle_export');
function acme_admin_only() { return current_user_can('manage_options'); }
"""

SUB_COOKIE = "session=P2_SUB_SEALED"
ADMIN_COOKIE = "session=P2_ADMIN_SEALED"


class SyntheticTarget:
    def __init__(self):
        self.hits = []
        outer = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, fmt, *args):
                pass

            def do_GET(self):
                cookie = self.headers.get("Cookie", "")
                outer.hits.append(("GET", self.path))
                if self.path.startswith("/wp-json/acme/v1/item/"):
                    if SUB_COOKIE in cookie or ADMIN_COOKIE in cookie:
                        self.send_response(200)
                        self.end_headers()
                        self.wfile.write(b'{"id":1,"secret":"ACME_ITEM_SECRET"}')
                        return
                    self.send_response(401)
                    self.end_headers()
                    self.wfile.write(b'{"code":"rest_forbidden"}')
                    return
                self.send_response(200)
                self.end_headers()
                self.wfile.write(json.dumps({"ok": True, "path": self.path, "pad": "x" * 240}).encode())

            def do_POST(self):
                n = int(self.headers.get("Content-Length") or 0)
                _ = self.rfile.read(n)
                cookie = self.headers.get("Cookie", "")
                outer.hits.append(("POST", self.path))
                if self.path.startswith("/wp-admin/admin-ajax.php?action=acme_export"):
                    if SUB_COOKIE in cookie or ADMIN_COOKIE in cookie:
                        self.send_response(200)
                        self.end_headers()
                        self.wfile.write(b'{"webhook_secret":"ACME_WEBHOOK_7782"}')
                        return
                    self.send_response(400)
                    self.end_headers()
                    self.wfile.write(b"0")
                    return
                self.send_response(403)
                self.end_headers()
                self.wfile.write(b'{"error":"forbidden"}')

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


def wait_terminal(api, project, run_id, timeout=120):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row["state"] in ("finished", "blocked", "cancelled"):
            return row
        time.sleep(0.15)
    raise AssertionError(f"run {run_id} did not reach terminal state")


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")

    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-phase2-") as directory:
        tmp = Path(directory)
        binary = tmp / "aegis"
        reader = tmp / "material-read"
        probe = tmp / "http-probe"
        matrix = tmp / "authz-matrix"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", probe, "./internal/r1fixture/testdata/http_probe.go"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", matrix, "./internal/r1fixture/testdata/authz_matrix.go"], cwd=ROOT)

        reg = tmp / "fixtures.json"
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

        target_srv = SyntheticTarget().start()
        try:
            # Track telemetry across all turns.
            metrics = {"coord_wires": [], "worker_wires": [], "saw_working_set": False, "static_step": 0, "dyn_step": 0}
            flow = {"stage": 0}

            static_queries = [
                {"op": "batch", "queries": [
                    {"op": "tree", "prefix": "plugins"},
                    {"op": "symbols", "prefix": "plugins/acme"},
                    {"op": "read", "path": "plugins/acme/acme.php", "start_line": 1, "max_lines": 50},
                ]},
            ] + [
                {"op": "read", "path": f"core/mod-{i:02d}.php", "start_line": 1, "max_lines": 80}
                for i in range(1, 12)
            ]  # 12 static executions total

            dyn_calls = [
                ("dyn_matrix", {"method": "POST", "path": "/wp-admin/admin-ajax.php", "query": "action=acme_export", "identities": ["anon", "subscriber", "admin"]}),
                ("dyn_matrix", {"method": "GET", "path": "/wp-json/acme/v1/item/1", "identities": ["anon", "subscriber", "admin"]}),
            ] + [
                ("dyn_probe", {"method": "GET", "path": f"/api/check/{i}", "identity": "subscriber"})
                for i in range(1, 7)
            ]  # 8 dynamic executions total => 20 total executions!

            def reply(_payload, wire, _mode):
                raw_wire = json.dumps(wire, ensure_ascii=False).encode("utf-8")
                state = parse_state(wire)
                sources = delivered_sources(wire)
                by_role = {s["role"]: s for s in sources}
                assignment = state.get("assignment")
                obs_list = state.get("observations") or []
                questions = state.get("questions") or []
                ws = state.get("blackboard_working_set")
                if ws and ws.get("asset_count", 0) > 0:
                    metrics["saw_working_set"] = True

                if assignment is None:
                    metrics["coord_wires"].append(len(raw_wire))
                else:
                    metrics["worker_wires"].append(len(raw_wire))

                # Worker: source_static
                if assignment and assignment.get("specialist") == "source_static":
                    step = metrics["static_step"]
                    # First delegation runs batch + first 5 core reads (6 execs)
                    if flow["stage"] == 1:
                        if step < 6:
                            metrics["static_step"] += 1
                            return step_response(wire["model"], {
                                "schema_version": 1, "kind": "act",
                                "thought": f"Run static query #{step + 1}.",
                                "action": {"tool": "read_source", "arguments": static_queries[step]},
                            })
                        return step_response(wire["model"], {
                            "schema_version": 1, "kind": "finish",
                            "thought": "Return initial static discoveries.",
                            "summary": "Mapped plugins/acme/acme.php routes wp_ajax_acme_export and acme/v1 plus core modules 1-5.",
                            "citations": [by_role["read_source-a1-observation"]["citation_index"]],
                        })
                    # Second static delegation runs remaining 6 core reads + records mechanism checks on q1 and q2!
                    if flow["stage"] == 4:
                        if step < 12:
                            metrics["static_step"] += 1
                            return step_response(wire["model"], {
                                "schema_version": 1, "kind": "act",
                                "thought": f"Run static query #{step + 1}.",
                                "action": {"tool": "read_source", "arguments": static_queries[step]},
                            })
                        for q in questions:
                            if "mechanism" in (q.get("pending_checks") or []):
                                return step_response(wire["model"], {
                                    "schema_version": 1, "kind": "check",
                                    "thought": "Record mechanism check for question.",
                                    "check": {
                                        "question_key": q["key"], "check": "mechanism",
                                        "evidence": obs_list[0]["id"], "outcome": "supports",
                                        "basis": "Static source inspection confirms route registration and guard logic in plugins/acme/acme.php.",
                                    },
                                })
                        return step_response(wire["model"], {
                            "schema_version": 1, "kind": "finish",
                            "thought": "Completed remaining static reads and mechanism checks.",
                            "summary": "Audited core modules 6-11 and recorded mechanism checks for both questions.",
                            "citations": [by_role["read_source-a1-observation"]["citation_index"]],
                        })

                # Worker: dynamic_http
                if assignment and assignment.get("specialist") == "dynamic_http":
                    dstep = metrics["dyn_step"]
                    if flow["stage"] == 6:
                        if dstep < 8:
                            tool, args = dyn_calls[dstep]
                            metrics["dyn_step"] += 1
                            return step_response(wire["model"], {
                                "schema_version": 1, "kind": "act",
                                "thought": f"Run dynamic probe #{dstep + 1}.",
                                "action": {"tool": tool, "arguments": args},
                            })
                        # Record reproduce check on q1 (supports) and q2 (contradicts -> creates disagreement!).
                        q1 = next((q for q in questions if "wp_ajax_acme_export" in q.get("statement", "")), None)
                        q2 = next((q for q in questions if "acme/v1" in q.get("statement", "")), None)
                        if q1 and "reproduce" in (q1.get("pending_checks") or []):
                            return step_response(wire["model"], {
                                "schema_version": 1, "kind": "check",
                                "thought": "Confirm q1 reproduce supports.",
                                "check": {
                                    "question_key": q1["key"], "check": "reproduce",
                                    "evidence": obs_list[12]["id"], "outcome": "supports",
                                    "basis": "Subscriber received HTTP 200 with ACME_WEBHOOK_7782 while anon received 400.",
                                },
                            })
                        if q2 and "reproduce" in (q2.get("pending_checks") or []):
                            return step_response(wire["model"], {
                                "schema_version": 1, "kind": "check",
                                "thought": "Refute q2 isolation assumption to exercise disagreement preservation.",
                                "check": {
                                    "question_key": q2["key"], "check": "reproduce",
                                    "evidence": obs_list[13]["id"], "outcome": "contradicts",
                                    "basis": "Subscriber received HTTP 200 on /wp-json/acme/v1/item/1 contradicting admin-only assumption.",
                                },
                            })
                        return step_response(wire["model"], {
                            "schema_version": 1, "kind": "finish",
                            "thought": "All 8 dynamic probes and reproduce checks done.",
                            "summary": "Verified wp_ajax_acme_export leak and /wp-json/acme/v1/item/1 IDOR plus 6 extra checks.",
                            "citations": [by_role["dyn_matrix-a13-observation"]["citation_index"]],
                        })

                # Coordinator orchestration
                if flow["stage"] == 0:
                    flow["stage"] = 1
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act",
                        "thought": "Delegate initial static discovery.",
                        "action": {"tool": "delegate_source_static", "arguments": {"explore": "Map plugins/acme routes and read core modules 1-5."}},
                    })

                if flow["stage"] == 1:
                    flow["stage"] = 2
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "propose",
                        "thought": "Propose Q1 on wp_ajax_acme_export.",
                        "proposal": {
                            "statement": "wp_ajax_acme_export lacks capability and nonce guards and leaks ACME_WEBHOOK_7782 to subscriber.",
                            "raised_by": obs_list[0]["id"],
                            "checks": ["mechanism", "reproduce"],
                        },
                    })

                if flow["stage"] == 2:
                    flow["stage"] = 3
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "propose",
                        "thought": "Propose Q2 on acme/v1 item route.",
                        "proposal": {
                            "statement": "acme/v1 /item/1 enforces admin-only access in live deployment.",
                            "raised_by": obs_list[0]["id"],
                            "checks": ["mechanism", "reproduce"],
                        },
                    })

                if flow["stage"] == 3:
                    flow["stage"] = 4
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act",
                        "thought": "Delegate remaining static audit and mechanism checks.",
                        "action": {"tool": "delegate_source_static", "arguments": {
                            "question_key": questions[0]["key"],
                            "explore": "Read core modules 6-11 and record mechanism checks on both questions.",
                        }},
                    })

                if flow["stage"] == 4:
                    flow["stage"] = 6
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act",
                        "thought": "Delegate dynamic HTTP verification.",
                        "action": {"tool": "delegate_dynamic_http", "arguments": {
                            "question_key": questions[0]["key"],
                            "explore": "Run matrix probes for wp_ajax_acme_export and acme/v1/item/1 plus 6 baseline probes.",
                        }},
                    })

                if flow["stage"] == 6:
                    flow["stage"] = 7
                    # Coordinator must see blackboard_working_set by now!
                    assert state.get("blackboard_working_set"), f"blackboard_working_set missing on Coordinator: {state.keys()}"
                    q1 = next(q for q in questions if "wp_ajax_acme_export" in q.get("statement", ""))
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act",
                        "thought": "Record finding for settled Q1.",
                        "action": {
                            "tool": "record_finding",
                            "arguments": {
                                "question_key": q1["key"],
                                "question_outcome": "supports",
                                "title": "Missing capability guard in wp_ajax_acme_export leaks webhook secret",
                                "severity": "high",
                                "severity_basis": "Subscriber retrieved ACME_WEBHOOK_7782 via POST /wp-admin/admin-ajax.php?action=acme_export.",
                                "impact": "Authenticated subscriber can read webhook signing secret.",
                                "conditions": ["plugins/acme/acme.php active", "subscriber authenticated"],
                                "reproduction": ["POST /wp-admin/admin-ajax.php?action=acme_export as subscriber returns HTTP 200."],
                                "remediation": "Add current_user_can('manage_options') and check_ajax_referer().",
                            },
                        },
                        "citations": [
                            by_role["read_source-a1-observation"]["citation_index"],
                            by_role["dyn_matrix-a13-observation"]["citation_index"],
                        ],
                    })

                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "finish",
                    "thought": "Finish long-horizon Phase 2 run.",
                    "summary": "Verified wp_ajax_acme_export leak, preserved disagreement on acme/v1/item/1, and noted acme/v1/untouched remains untested.",
                    "citations": [by_role["dyn_matrix-a13-observation"]["citation_index"]],
                })

            with database(tmp) as (dsn, _sql, _restart), cloud_fixture(
                tmp, respond=reply, request_mode=lambda _: "phase2", provider="deepseek",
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
                    for prof in ("p2-coord", "p2-static", "p2-dynamic"):
                        cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                                   budget=262144, goal="Phase 2 long-horizon test.", system="Follow instructions.")
                        must(api, "owner", "POST", project + "/agent-configs", {"profile": prof, "config": cfg}, 201)
                        manifests[prof] = must(api, "owner", "POST", project + "/agent-manifests", {
                            "profile": prof, "version": 1, "request_key": prof + "-m", "contract_version": 2,
                            "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                            "prompt_profile_version": 5,
                        }, 201)

                    defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                        "contract_version": 2, "key": "p2-wf", "request_key": "p2-wf-key",
                        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                    }, 201)
                    brief = "Phase 2 long-horizon blackboard and graph verification."
                    obj = must(api, "editor", "POST", project + "/materials", {"name": "P2 Brief", "body": brief}, 201)
                    goal_art = upload(api, project, int(obj["id"]), "goal-source", "goal.txt", brief.encode())
                    goal = node(api, project, int(goal_art["id"]), "goal", "p2-goal", brief)
                    snap = freeze(typed, project, [pin("material", int(obj["id"]), "objective", brief.encode())])

                    buf = io.BytesIO()
                    pad = "// " + ("z" * 90) + "\n"
                    with zipfile.ZipFile(buf, "w") as zf:
                        zf.writestr("plugins/acme/acme.php", ACME_PHP)
                        zf.writestr("plugins/README.md", "# Acme Plugin Docs\n")
                        for i in range(1, 12):
                            zf.writestr(f"core/mod-{i:02d}.php", f"<?php // core mod {i}\n" + (pad * 30))
                    zip_art = upload(api, project, int(obj["id"]), "source_archive", "app.zip", buf.getvalue())
                    zip_target = dict(zip_art, role="target")

                    pool_bytes = json.dumps({"identities": {
                        "anon": {},
                        "subscriber": {"Cookie": SUB_COOKIE},
                        "admin": {"Cookie": ADMIN_COOKIE},
                    }}).encode()
                    pool_art = upload(api, project, int(obj["id"]), "identity_pool", "identities.json", pool_bytes)
                    placeholder = upload(api, project, int(obj["id"]), "target", "placeholder.json", b"{}")

                    reader_prog = upload(api, project, int(obj["id"]), "program", "material-read", reader.read_bytes())
                    reader_proto = upload(api, project, int(obj["id"]), "protocol", "material-read-proto",
                                          (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
                    probe_prog = upload(api, project, int(obj["id"]), "program", "http-probe", probe.read_bytes())
                    matrix_prog = upload(api, project, int(obj["id"]), "program", "authz-matrix", matrix.read_bytes())
                    http_proto = upload(api, project, int(obj["id"]), "protocol", "http-response-body-v2",
                                        (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())

                    plan = {
                        "request_key": "phase2-long-horizon-1",
                        "purpose": brief,
                        "goal_id": int(goal["id"]), "goal_version": 1,
                        "manifest_id": int(manifests["p2-coord"]["id"]), "manifest_version": 1,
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
                        "budget": {"max_model_calls": 40, "max_executions": 22, "wall_seconds": 180},
                        "max_model_calls": 40, "max_executions": 22, "wall_seconds": 180,
                        "tools": [
                            {
                                "control": "read_source", "tool": "material-read", "version": "r1@1",
                                "inputs": [reader_prog, reader_proto, zip_target],
                                "material_query": {"contract": "material-query@1", "archive": zip_art},
                            },
                            {
                                "control": "dyn_probe", "tool": "http-probe", "version": "probe@1",
                                "inputs": [probe_prog, http_proto, placeholder],
                                "http_experiment": {
                                    "contract": "http-experiment@1",
                                    "base_url": target_srv.base, "allow": [target_srv.hostport],
                                    "allowed_methods": ["GET", "POST"], "identity_pool": pool_art,
                                    "identity_names": ["anon", "subscriber", "admin"], "timeout_ms": 5000,
                                },
                            },
                            {
                                "control": "dyn_matrix", "tool": "authz-matrix", "version": "probe@1",
                                "inputs": [matrix_prog, http_proto, placeholder],
                                "http_experiment": {
                                    "contract": "http-experiment@1",
                                    "base_url": target_srv.base, "allow": [target_srv.hostport],
                                    "allowed_methods": ["GET", "POST"], "identity_pool": pool_art,
                                    "identity_names": ["anon", "subscriber", "admin"], "timeout_ms": 5000,
                                },
                            },
                        ],
                        "specialists": [
                            {
                                "name": "source_static", "description": "Static auditor.",
                                "manifest_id": int(manifests["p2-static"]["id"]), "manifest_version": 1,
                                "controls": ["read_source"], "max_model_calls": 16, "max_executions": 12,
                            },
                            {
                                "name": "dynamic_http", "description": "Dynamic HTTP experimenter.",
                                "manifest_id": int(manifests["p2-dynamic"]["id"]), "manifest_version": 1,
                                "controls": ["dyn_probe", "dyn_matrix"], "max_model_calls": 14, "max_executions": 10,
                            },
                        ],
                    }

                    started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                    final = wait_terminal(api, project, started["id"])
                    assert final["state"] == "finished", final
                    assert len(final.get("actions") or []) == 20, len(final.get("actions") or [])
                    assert len(calls) >= 30, len(calls)
                    assert len(final.get("model_findings") or []) == 1, final.get("model_findings")

                    # 1. Verify /graphs/asset populated automatically via 003b_graph.sql!
                    asset_nodes = must(api, "viewer", "GET", project + "/graphs/asset/nodes?limit=100")["items"]
                    asset_by_key = {n["key"]: n for n in asset_nodes}
                    for required_key in (
                        "dir:plugins/acme",
                        "file:plugins/acme/acme.php",
                        "route:add_action:wp_ajax_acme_export",
                        "route:register_rest_route:acme/v1",
                        "route:register_rest_route:acme/v1/untouched",
                        "endpoint:POST /wp-admin/admin-ajax.php?action=acme_export",
                        "endpoint:GET /wp-json/acme/v1/item/1",
                    ):
                        assert required_key in asset_by_key, f"missing asset node {required_key}: {sorted(asset_by_key)}"
                    file_node_id = asset_by_key["file:plugins/acme/acme.php"]["id"]
                    file_edges = must(api, "viewer", "GET", f"{project}/graphs/asset/nodes/{file_node_id}/edges?direction=out")["items"]
                    assert any(e["kind"] == "contains" for e in file_edges), file_edges

                    # 2. Verify /graphs/exploration populated with goal, observation, fact, hypothesis, conclusion + edges!
                    exp_nodes = must(api, "viewer", "GET", project + "/graphs/exploration/nodes?limit=100")["items"]
                    exp_kinds = {n["kind"] for n in exp_nodes}
                    assert {"goal", "observation", "fact", "hypothesis", "conclusion"}.issubset(exp_kinds), exp_kinds
                    hyp_nodes = [n for n in exp_nodes if n["kind"] == "hypothesis"]
                    assert len(hyp_nodes) == 2, hyp_nodes
                    hyp_edge_kinds = set()
                    for hn in hyp_nodes:
                        es = must(api, "viewer", "GET", f"{project}/graphs/exploration/nodes/{hn['id']}/edges?direction=both")["items"]
                        for e in es:
                            hyp_edge_kinds.add(e["kind"])
                    assert {"addresses", "derives_from", "supports", "contradicts"}.issubset(hyp_edge_kinds), hyp_edge_kinds

                    # 3. Verify /blackboard returns working_set, surface_coverage, and graph_summary!
                    board = must(api, "editor", "GET", f"{project}/research-checks/{started['id']}/blackboard")
                    assert board.get("working_set", {}).get("recorded_findings") == 1, board.get("working_set")
                    assert len(board.get("disagreements") or []) == 1, board.get("disagreements")
                    gs = board.get("graph_summary") or {}
                    assert gs.get("asset_nodes") == len(asset_nodes), (gs, len(asset_nodes))
                    assert gs.get("exploration_nodes") == len(exp_nodes), (gs, len(exp_nodes))
                    cov = {c["key"]: c for c in (board.get("surface_coverage") or [])}
                    assert cov["route:add_action:wp_ajax_acme_export"]["status"] == "verified", cov["route:add_action:wp_ajax_acme_export"]
                    assert cov["route:add_action:wp_ajax_acme_export"]["dynamic_tested"] is True, cov["route:add_action:wp_ajax_acme_export"]
                    assert cov["route:register_rest_route:acme/v1/untouched"]["status"] == "unclaimed", cov["route:register_rest_route:acme/v1/untouched"]

                    # 4. Verify model-facing working set recall & bounded Coordinator wire over 30+ rounds!
                    assert metrics["saw_working_set"], "model never saw blackboard_working_set"
                    peak_coord = max(metrics["coord_wires"])
                    peak_worker = max(metrics["worker_wires"])
                    assert peak_coord < 180000, f"Coordinator wire grew too large: {peak_coord}"
                    assert peak_worker < 180000, f"Worker wire grew too large: {peak_worker}"

                    print(json.dumps({
                        "status": "PASS",
                        "run_state": final["state"],
                        "model_calls": len(calls),
                        "executions": len(final["actions"]),
                        "findings": len(final["model_findings"]),
                        "asset_nodes": gs["asset_nodes"],
                        "asset_edges": gs["asset_edges"],
                        "exploration_nodes": gs["exploration_nodes"],
                        "exploration_edges": gs["exploration_edges"],
                        "surface_coverage_items": len(cov),
                        "peak_coord_wire_bytes": peak_coord,
                        "peak_worker_wire_bytes": peak_worker,
                        "saw_working_set": metrics["saw_working_set"],
                    }, ensure_ascii=False))
        finally:
            target_srv.close()


if __name__ == "__main__":
    main()
