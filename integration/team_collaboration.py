"""Deterministic collaboration regression over the existing research core.

Run with python3 -B integration/team_collaboration.py on non-root Linux/WSL.
A local synthetic HTTP target and isolated PostgreSQL/service are used. The
fixture model drives a coordinator with documentation, source-static and
dynamic-HTTP Workers. It verifies actual tool executions, shared observations,
worker-attributed checks, a retained disagreement and the derived blackboard.
It is an engineering fixture, not a real-model or professional-quality result.
"""
import hashlib
import io
import json
import os
import threading
import time
import zipfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

from acceptance import ROOT, database, run, service
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c31 import freeze
from core_r1_slices import upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import observation_sources, state_from_wire, step_response
from research_acceptance import environment, node, prepare
from runtime_v030 import grant

MISSION = (
    "评估本地合成服务 /status 的访问控制是否符合文档。只使用已固定源码、手册和授权 HTTP 探测；"
    "各 Worker 检查自己的问题并返回原始观察，主研究 Agent 综合后判断。"
)
QUESTION = "本地合成服务的文档管理员策略在 /status 上得到了实现并在实际运行中执行。"
APP_SOURCE = '''import os

# /status is intended for administrators. The runtime can override this guard.
ADMIN_ONLY = os.environ.get("STATUS_ADMIN_ONLY", "1") == "1"

def authorized(request):
    if not ADMIN_ONLY:
        return True
    return request.headers.get("X-Admin") == os.environ.get("STATUS_ADMIN")
'''
DOCS = '''# Synthetic status service manual

`GET /status` is an administrative endpoint. Unauthenticated callers must receive 401.
The service must set STATUS_ADMIN_ONLY=1 in production.
'''


class StatusServer:
    def __init__(self):
        self.hits = 0
        parent = self

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                parent.hits += 1
                if self.path == "/status":
                    body = b'{"debug":true,"admin":false,"note":"synthetic public status"}'
                    self.send_response(200)
                else:
                    body = b'{"error":"not_found"}'
                    self.send_response(404)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *_):
                pass

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.hostport = "%s:%d" % self.server.server_address[:2]
        self.base = "http://" + self.hostport

    def start(self):
        self.thread.start()
        return self

    def close(self):
        self.server.shutdown()
        self.server.server_close()


def make_zip(entries):
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as z:
        for name, text in entries.items():
            z.writestr(name, text)
    return buf.getvalue()


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-team-") as directory:
        tmp = Path(directory)
        binary, reader, probe = tmp / "aegis", tmp / "material-read", tmp / "http-probe"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", probe, "./internal/r1fixture/testdata/http_probe.go"], cwd=ROOT)
        registry = tmp / "tools.json"
        registry.write_text(json.dumps({
            "material-read": {"path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                              "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
                              "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json"},
            "http-probe": {"path": str(probe), "sha256": hashlib.sha256(probe.read_bytes()).hexdigest(),
                           "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                           "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json"},
        }))
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=131072, provider_max_generation_tokens=2048)
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))
        status = StatusServer().start()
        choices = {"last": None}

        def act(tool, args=None):
            return {"schema_version": 1, "kind": "act", "thought": "fixture action",
                    "action": {"tool": tool, "arguments": args or {}}}

        def propose(index):
            return {"schema_version": 1, "kind": "propose", "thought": "fixture question",
                    "citations": [index],
                    "proposal": {"statement": QUESTION, "raised_by": str(index),
                                 "checks": ["mechanism", "reproduce"]}}

        def check(qkey, kind, evidence, outcome, basis):
            return {"schema_version": 1, "kind": "check", "thought": "fixture check",
                    "check": {"question_key": qkey, "check": kind, "evidence": evidence,
                              "outcome": outcome, "basis": basis}}

        def finish(summary, citations=None):
            return {"schema_version": 1, "kind": "finish", "thought": "fixture finish",
                    "summary": summary, "citations": citations or []}

        def done(state, control):
            return control in (state.get("completed_controls") or [])

        def observation_id(state, control):
            rows = [row for row in (state.get("observations") or []) if row.get("control") == control]
            require(rows, "no observation for " + control)
            return rows[-1]["id"]

        def check_done(state, kind):
            for q in state.get("questions") or []:
                for c in q.get("completed_checks") or []:
                    if c.get("check") == kind:
                        return True
            return False

        def current_question(state):
            qs = state.get("questions") or []
            return qs[-1] if qs else None

        def delegation_for(state, specialist):
            return [d for d in (state.get("delegations") or []) if d.get("specialist") == specialist]

        def source_index_with(wire, needle):
            for row in observation_sources(wire):
                if needle in str(row.get("content", "")):
                    return row["citation_index"]
            return None

        def reply(_payload, wire, _mode):
            state = state_from_wire(wire)
            # The order here is determined by the assignment controls, which
            # the runtime scopes per specialist.
            controls = [c["control"] for c in (state.get("available_controls") or [])]
            worker = state.get("assignment")
            if worker:
                if "read_docs" in controls:
                    if not done(state, "read_docs"):
                        return step_response(wire["model"], act("read_docs", {
                            "op": "read", "path": "manual.md", "start_line": 1, "max_lines": 20}))
                    idx = source_index_with(wire, "manual.md")
                    return step_response(wire["model"], finish(
                        "The manual marks /status as administrative and requires an authenticated caller.",
                        [idx] if idx else []))
                if "read_source" in controls:
                    if not done(state, "read_source"):
                        return step_response(wire["model"], act("read_source", {
                            "op": "read", "path": "app.py", "start_line": 1, "max_lines": 40}))
                    q = current_question(state)
                    if q is None or not check_done(state, "mechanism"):
                        require(q and q.get("state") == "open", state)
                        return step_response(wire["model"], check(
                            q["key"], "mechanism", observation_id(state, "read_source"), "supports",
                            "The route source calls the authorization guard before writing the status response. "
                            "This supports the guard mechanism; it does not establish the deployed environment."))
                    return step_response(wire["model"], finish(
                        "The source contains an administrator guard; runtime configuration still needs verification."))
                if "probe" in controls:
                    if not done(state, "probe"):
                        return step_response(wire["model"], act("probe"))
                    q = current_question(state)
                    if q is None or not check_done(state, "reproduce"):
                        require(q and q.get("state") == "open", state)
                        return step_response(wire["model"], check(
                            q["key"], "reproduce", observation_id(state, "probe"), "contradicts",
                            "An unauthenticated GET /status returned the synthetic debug body with status 200, "
                            "contradicting enforced admin-only access."))
                    return step_response(wire["model"], finish(
                        "An unauthenticated call returned status 200 and debug content."))
                raise AssertionError("unknown worker controls: " + repr(controls))
            # Coordinator. It has no tool controls; it directs the three roles.
            if not state.get("delegations"):
                return step_response(wire["model"], act("delegate_docs_logic", {
                    "explore": "Read the fixed manual and report the documented /status access policy."}))
            q = current_question(state)
            if q is None:
                index = source_index_with(wire, "manual.md")
                require(index is not None, "manual evidence was not delivered to the coordinator")
                return step_response(wire["model"], propose(index))
            if q.get("state") != "open":
                return step_response(wire["model"], finish(
                    "The worker checks disagree: the manual and source guard support the policy mechanism, "
                    "while the dynamic probe returned /status without authentication. The documented "
                    "admin-only requirement is not enforced in the observed runtime."))
            if not delegation_for(state, "source_static"):
                return step_response(wire["model"], act("delegate_source_static", {"question_key": q["key"]}))
            if not delegation_for(state, "dynamic_http"):
                return step_response(wire["model"], act("delegate_dynamic_http", {"question_key": q["key"]}))
            return step_response(wire["model"], finish(
                "The mechanisms were inspected; no worker verdict is available yet."))

        def require(value, message):
            if not value:
                raise AssertionError(message)

        with database(tmp) as (dsn, _sql, _restart), cloud_fixture(
            tmp, respond=reply, request_mode=lambda _: "team-fixture", provider="deepseek",
        ) as (proxy, cert, calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            settings.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registry),
                            AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1",
                            AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                            HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            with service(binary, settings) as base:
                api = Client(base, tokens)
                project, material, _ = prepare(api)
                grant_scheduler(api, project)
                grant(api, project)
                for capability in ("model.invoke@1", "words@1"):
                    permission(api, project, capability)
                for tool in ("material-read", "http-probe"):
                    must(api, "owner", "PUT", project + "/research-tool-grants",
                         {"tool": tool, "actor": "editor", "enabled": True}, 204)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
                base_cfg.update(provider=deployment["provider"], model=deployment["model"],
                                budget=131072, goal=MISSION, capability="words@1")
                manifests = {}
                for profile, system in (
                    ("team-coordinator", "Coordinate source, dynamic and documentation researchers."),
                    ("team-docs", "Read the fixed documentation and report the policy."),
                    ("team-static", "Read the fixed source and check the mechanism."),
                    ("team-dynamic", "Probe the authorized local target and report actual behavior."),
                ):
                    cfg = dict(base_cfg, system=system)
                    must(api, "owner", "POST", project + "/agent-configs",
                         {"profile": profile, "config": cfg}, 201)
                    manifests[profile] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": profile, "version": 1, "request_key": "team-manifest-" + profile,
                        "contract_version": 2, "result_profile": "research-step",
                        "provider_protocol": deployment["protocol"], "prompt_profile_version": 5,
                    }, 201)
                definition = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "team-workflow", "request_key": "team-workflow-key",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
                objective = must(api, "editor", "POST", project + "/materials",
                                 {"name": "Team mission", "body": MISSION}, 201)
                snapshot = freeze(typed, project, [pin("material", int(objective["id"]), "objective", MISSION.encode())])
                goal_art = upload(api, project, material, "goal-source", "team-goal", MISSION.encode())
                goal = node(api, project, int(goal_art["id"]), "goal", "team-goal", MISSION)
                reader_program = upload(api, project, material, "program", "material-read", reader.read_bytes())
                reader_protocol = upload(api, project, material, "protocol", "material-read-protocol",
                                         (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
                probe_program = upload(api, project, material, "program", "http-probe", probe.read_bytes())
                probe_protocol = upload(api, project, material, "protocol", "http-probe-protocol",
                                        (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())
                source_archive = upload(api, project, material, "source_archive", "team-source",
                                        make_zip({"app.py": APP_SOURCE}))
                docs_archive = upload(api, project, material, "source_archive", "team-docs",
                                      make_zip({"manual.md": DOCS}))
                target_bytes = json.dumps({
                    "url": status.base + "/status", "method": "GET", "timeout_ms": 2000,
                    "allow": [status.hostport], "response_body_contract": "http-response-body@1",
                }, separators=(",", ":")).encode()
                target = upload(api, project, material, "target", "status-target", target_bytes)
                source_target = dict(source_archive, role="target")
                docs_target = dict(docs_archive, role="target")
                plan = {
                    "request_key": "team-collab-1", "purpose": MISSION,
                    "goal_id": int(goal["id"]), "goal_version": 1,
                    "manifest_id": int(manifests["team-coordinator"]["id"]),
                    "manifest_version": int(manifests["team-coordinator"]["version"]),
                    "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
                    "initial_snapshot_id": int(snapshot["id"]), "result_profile": "research-step",
                    "tools": [
                        {"control": "read_docs", "tool": "material-read", "version": "r1@1",
                         "inputs": [reader_program, reader_protocol, docs_target],
                         "material_query": {"contract": "material-query@1", "archive": docs_archive}},
                        {"control": "read_source", "tool": "material-read", "version": "r1@1",
                         "inputs": [reader_program, reader_protocol, source_target],
                         "material_query": {"contract": "material-query@1", "archive": source_archive}},
                        {"control": "probe", "tool": "http-probe", "version": "probe@1",
                         "inputs": [probe_program, probe_protocol, target]},
                    ],
                    "budget": {"max_model_calls": 24, "max_executions": 6, "wall_seconds": 300},
                    "max_model_calls": 24, "max_executions": 6, "wall_seconds": 300,
                    "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
                    "control_inputs_contract": "fixed-control-inputs@1",
                    "delegation_contract": "specialist-delegation@1",
                    "question_sources_contract": "fixed-source-questions@1",
                    "findings_contract": "finding-assessment@2", "research_state_version": 3,
                    "correction_contract": "research-step-correction@1",
                    "coordinator_controls": [],
                    "specialists": [
                        {"name": "docs_logic", "description": "Reads the fixed documentation and reports its policy.",
                         "manifest_id": int(manifests["team-docs"]["id"]),
                         "manifest_version": int(manifests["team-docs"]["version"]),
                         "controls": ["read_docs"], "max_model_calls": 6, "max_executions": 2},
                        {"name": "source_static", "description": "Reads the fixed source and tests its mechanism.",
                         "manifest_id": int(manifests["team-static"]["id"]),
                         "manifest_version": int(manifests["team-static"]["version"]),
                         "controls": ["read_source"], "max_model_calls": 6, "max_executions": 2},
                        {"name": "dynamic_http", "description": "Probes the authorized local target.",
                         "manifest_id": int(manifests["team-dynamic"]["id"]),
                         "manifest_version": int(manifests["team-dynamic"]["version"]),
                         "controls": ["probe"], "max_model_calls": 6, "max_executions": 2},
                    ],
                }
                started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                run_id = started["id"]
                deadline = time.monotonic() + 60
                final = None
                while time.monotonic() < deadline:
                    final = must(api, "editor", "GET", project + "/research-checks/" + str(run_id))
                    if final["state"] in ("finished", "blocked", "cancelled"):
                        break
                    time.sleep(0.2)
                require(final and final["state"] == "finished", "team run did not finish")
                actions = final.get("actions") or []
                require([a["control"] for a in actions] == ["read_docs", "read_source", "probe"], actions)
                require(all(a["state"] == "observed" for a in actions), actions)
                require(status.hits == 1, "the dynamic probe did not reach the local target once")
                require(len(calls) == 13, len(calls))
                delegations = final.get("delegations") or []
                require({d["specialist"] for d in delegations} == {"docs_logic", "source_static", "dynamic_http"},
                        delegations)
                require(all(d["state"] == "returned" for d in delegations), delegations)

                brief = must(api, "editor", "GET", project + "/research-checks/" + str(run_id) + "/review-brief")
                questions = (brief.get("draft") or {}).get("questions") or []
                require(len(questions) == 1 and questions[0].get("state") == "refuted", questions)
                checks = {c.get("kind"): c for c in questions[0].get("checks") or []}
                require(checks.get("mechanism", {}).get("outcome") == "supports", checks)
                require(checks.get("reproduce", {}).get("outcome") == "contradicts", checks)

                board = must(api, "editor", "GET",
                             project + "/research-checks/" + str(run_id) + "/blackboard")
                require(board.get("contract_version") == 1 and board.get("run", {}).get("state") == "finished", board)
                workers = {w["name"]: w for w in board.get("workers") or []}
                require(set(workers) == {"docs_logic", "source_static", "dynamic_http"}, workers)
                require(all(w.get("state") == "returned" and w.get("assignments") for w in workers.values()), workers)
                board_checks = board["questions"][0]["checks"]
                attributed = {c.get("check"): c.get("worker") for c in board_checks}
                require(attributed.get("mechanism") == "source_static", attributed)
                require(attributed.get("reproduce") == "dynamic_http", attributed)
                require(len(board.get("disagreements") or []) == 1, board.get("disagreements"))
                require({e.get("control") for e in board.get("evidence") or []} == {"read_docs", "read_source", "probe"},
                        board.get("evidence"))
                print(json.dumps({
                    "status": "PASS",
                    "state": final["state"], "calls": len(calls),
                    "actions": [(a["control"], a["state"]) for a in actions],
                    "delegations": [(d["specialist"], d["state"]) for d in delegations],
                    "question_state": questions[0]["state"],
                    "disagreement_workers": [attributed],
                    "hits": status.hits,
                }, ensure_ascii=False))
        status.close()


if __name__ == "__main__":
    main()
