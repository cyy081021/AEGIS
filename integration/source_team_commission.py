"""Ordinary source commission with the optional three-Worker HTTP team.

Run with python3 -B integration/source_team_commission.py on non-root Linux/WSL.
The fixture uses a disposable PostgreSQL cluster, an isolated service, a
loopback model and a loopback synthetic HTTP target. It proves the ordinary
commission path, pinned material-query and http-probe controls, three Worker
delegations, shared checks, disagreement and the derived blackboard. It is not
a real-model or professional-quality result.
"""
import base64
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
from commission_start import prepare_commissions
from core_r1_slices import upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import observation_sources, state_from_wire, step_response
from research_acceptance import environment

MISSION = (
    "使用已固定的手册、源码和一次授权 HTTP GET，评估本地合成服务 /status 的访问控制是否符合文档。"
)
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


def require(value, message):
    if not value:
        raise AssertionError(message)


def wait_terminal(api, project, run_id, timeout=60):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", project + "/research-checks/" + str(run_id))
        if row["state"] in ("finished", "blocked", "cancelled"):
            return row
        time.sleep(0.2)
    raise AssertionError(f"source team commission {run_id} did not reach a terminal state")


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-source-team-") as directory:
        tmp = Path(directory)
        binary, reader, probe = tmp / "aegis", tmp / "material-read", tmp / "http-probe"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", probe, "./internal/r1fixture/testdata/http_probe.go"], cwd=ROOT)
        registration = tmp / "tools.json"
        registration.write_text(json.dumps({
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
        }))
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=65536, provider_max_generation_tokens=2048)
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))
        status = StatusServer().start()
        progress = {}

        def act(tool, arguments=None):
            return {"schema_version": 1, "kind": "act", "thought": "fixture action",
                    "action": {"tool": tool, "arguments": arguments or {}}}

        def finish(summary, citations=None):
            return {"schema_version": 1, "kind": "finish", "thought": "fixture finish",
                    "summary": summary, "citations": citations or []}

        def check(question_key, kind, evidence, outcome, basis):
            return {"schema_version": 1, "kind": "check", "thought": "fixture check",
                    "check": {"question_key": question_key, "check": kind, "evidence": evidence,
                              "outcome": outcome, "basis": basis}}

        def observation_sources_by(wire, needle):
            for item in observation_sources(wire):
                if needle in str(item.get("content", "")):
                    return item["citation_index"]
            return None

        def observation_id(state, control):
            rows = [row for row in (state.get("observations") or []) if row.get("control") == control]
            require(rows, "no observation for " + control)
            return rows[-1]["id"]

        def current_question(state):
            questions = state.get("questions") or []
            return questions[-1] if questions else None

        def check_done(state, kind):
            for question in state.get("questions") or []:
                for item in question.get("completed_checks") or []:
                    if item.get("check") == kind:
                        return True
            return False

        def delegated(state, specialist):
            return [item for item in (state.get("delegations") or [])
                    if item.get("specialist") == specialist]

        def reply(_payload, wire, _mode):
            state = state_from_wire(wire)
            assignment = state.get("assignment")
            if assignment:
                specialist = assignment.get("specialist")
                key = (specialist, assignment.get("question_key") or assignment.get("scope") or "")
                require(specialist in ("docs_logic", "source_static", "dynamic_http"), assignment)
                if specialist == "docs_logic":
                    if key not in progress:
                        progress[key] = True
                        return step_response(wire["model"], act("read_source", {
                            "op": "read", "path": "manual.md", "start_line": 1, "max_lines": 20}))
                    index = observation_sources_by(wire, "manual.md")
                    return step_response(wire["model"], finish(
                        "The manual marks /status as administrative and requires an authenticated caller.",
                        [index] if index is not None else []))
                if specialist == "source_static":
                    if key not in progress:
                        progress[key] = True
                        return step_response(wire["model"], act("read_source", {
                            "op": "read", "path": "app.py", "start_line": 1, "max_lines": 40}))
                    question = current_question(state)
                    if question and not check_done(state, "mechanism"):
                        return step_response(wire["model"], check(
                            question["key"], "mechanism", observation_id(state, "read_source"), "supports",
                            "The route source calls the authorization guard before writing the status response. "
                            "This supports the guard mechanism; it does not establish the deployed environment."))
                    return step_response(wire["model"], finish(
                        "The source contains an administrator guard; runtime configuration still needs verification."))
                if key not in progress:
                    progress[key] = True
                    return step_response(wire["model"], act("probe"))
                question = current_question(state)
                if question and not check_done(state, "reproduce"):
                    return step_response(wire["model"], check(
                        question["key"], "reproduce", observation_id(state, "probe"), "contradicts",
                        "An unauthenticated GET /status returned the synthetic debug body with status 200, "
                        "contradicting enforced admin-only access."))
                return step_response(wire["model"], finish(
                    "An unauthenticated call returned status 200 and debug content."))
            # The coordinator has no tool controls; it only delegates and judges.
            if not state.get("delegations"):
                return step_response(wire["model"], act("delegate_docs_logic", {
                    "explore": "Read the fixed manual and report the documented /status access policy."}))
            question = current_question(state)
            if question is None:
                index = observation_sources_by(wire, "manual.md")
                require(index is not None, "manual evidence was not delivered to the coordinator")
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "propose", "thought": "fixture question",
                    "citations": [index],
                    "proposal": {
                        "statement": "本地合成服务的文档管理员策略在 /status 上得到了实现并在实际运行中执行。",
                        "raised_by": str(index), "checks": ["mechanism", "reproduce"],
                    },
                })
            if question.get("state") != "open":
                return step_response(wire["model"], finish(
                    "The worker checks disagree: the manual and source guard support the policy mechanism, "
                    "while the dynamic probe returned /status without authentication. The documented "
                    "admin-only requirement is not enforced in the observed runtime."))
            if not delegated(state, "source_static"):
                return step_response(wire["model"], act("delegate_source_static", {"question_key": question["key"]}))
            if not delegated(state, "dynamic_http"):
                return step_response(wire["model"], act("delegate_dynamic_http", {"question_key": question["key"]}))
            return step_response(wire["model"], finish("No worker verdict is available yet."))

        with database(tmp) as (dsn, _sql, _restart), cloud_fixture(
            tmp, respond=reply, request_mode=lambda _: "commission", provider="deepseek",
        ) as (proxy, cert, calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            settings.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registration),
                            AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1",
                            AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                            HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            with service(binary, settings) as base:
                api = Client(base, tokens)
                project, manifest = prepare_commissions(api, reader, deployment, prompt_version=5)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
                role_prompts = {
                    "docs_logic": "Read the fixed manual and report documented policies with exact citations.",
                    "source_static": "Inspect the pinned source for guards and call paths; distinguish source claims from runtime fact.",
                    "dynamic_http": "Use only the one authorized GET probe and report the actual status, body and errors.",
                }
                workers = {}
                for role, prompt in role_prompts.items():
                    profile = "source-team-" + role + "-fixture"
                    worker_cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                                      budget=64000, goal=MISSION, system=prompt)
                    must(api, "owner", "POST", project + "/agent-configs",
                         {"profile": profile, "config": worker_cfg}, 201)
                    workers[role] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": profile, "version": 1,
                        "request_key": "source-team-" + role + "-manifest", "contract_version": 2,
                        "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                        "prompt_profile_version": 5,
                    }, 201)
                must(api, "owner", "PUT", project + "/research-tool-grants",
                     {"tool": "http-probe", "actor": "editor", "enabled": True}, 204)
                fixtures = must(api, "editor", "POST", project + "/materials",
                                {"name": "Team tool fixtures", "body": "Local parse-only tool fixture."}, 201)["id"]
                upload(api, project, int(fixtures), "program", "http-probe", probe.read_bytes())
                upload(api, project, int(fixtures), "protocol", "http-probe-protocol",
                       (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())
                material = must(api, "editor", "POST", project + "/materials",
                                {"name": "Source archive with manual", "body": "Read-only source and manual."}, 201)["id"]
                buf = io.BytesIO()
                with zipfile.ZipFile(buf, "w") as archive:
                    archive.writestr("app.py", APP_SOURCE)
                    archive.writestr("manual.md", DOCS)
                artifact = must(api, "editor", "POST", project + "/artifacts", {
                    "material_id": int(material), "name": "Team source snapshot", "filename": "source.zip",
                    "content_base64": base64.b64encode(buf.getvalue()).decode(),
                }, 201)["id"]
                payload = {
                    "request_key": "source-team-commission-1",
                    "goal": MISSION,
                    "authorization_scope": "Read the pinned source and manual; make one GET to the fixed local /status target.",
                    "materials": [],
                    "source_archive": {"material_id": int(material), "artifact_id": int(artifact), "version": 1},
                    "specialist_manifest_id": int(workers["source_static"]["id"]),
                    "manifest_id": manifest,
                    "team_mode": True,
                    "team_workers": {role: int(item["id"]) for role, item in workers.items()},
                    "probe_url": status.base + "/status",
                    "budget": {"max_model_calls": 24, "max_executions": 6, "wall_seconds": 300},
                }
                route = project + "/research-commissions"
                started = must(api, "editor", "POST", route, payload, 202)
                plan = started["run"]["plan"]
                require([tool["control"] for tool in plan["tools"]] == ["read_source", "probe"], plan["tools"])
                require(plan.get("coordinator_controls") == [], plan.get("coordinator_controls"))
                require({item["name"] for item in plan["specialists"]} ==
                        {"docs_logic", "source_static", "dynamic_http"}, plan["specialists"])
                role_manifests = {item["name"]: int(item["manifest_id"]) for item in plan["specialists"]}
                require(role_manifests == {name: int(workers[name]["id"]) for name in workers},
                        (role_manifests, workers))
                replay = must(api, "editor", "POST", route, payload, 202)
                require(replay["run"]["id"] == started["run"]["id"], "source team replay did not return the same run")
                final = wait_terminal(api, project, started["run"]["id"])
                require(final["state"] == "finished", final)
                actions = final.get("actions") or []
                require([item["control"] for item in actions] == ["read_source", "read_source", "probe"], actions)
                require(all(item["state"] == "observed" for item in actions), actions)
                require(status.hits == 1, status.hits)
                require(len(calls) == 13, len(calls))
                delegations = final.get("delegations") or []
                require({item["specialist"] for item in delegations} ==
                        {"docs_logic", "source_static", "dynamic_http"}, delegations)
                require(all(item["state"] == "returned" for item in delegations), delegations)

                brief = must(api, "editor", "GET", project + "/research-checks/" + str(started["run"]["id"]) + "/review-brief")
                questions = (brief.get("draft") or {}).get("questions") or []
                require(len(questions) == 1 and questions[0].get("state") == "refuted", questions)
                checks = {item.get("kind"): item for item in questions[0].get("checks") or []}
                require(checks.get("mechanism", {}).get("outcome") == "supports", checks)
                require(checks.get("reproduce", {}).get("outcome") == "contradicts", checks)

                board = must(api, "editor", "GET",
                             project + "/research-checks/" + str(started["run"]["id"]) + "/blackboard")
                require(board.get("run", {}).get("state") == "finished", board)
                workers = {item["name"]: item for item in board.get("workers") or []}
                require(set(workers) == {"docs_logic", "source_static", "dynamic_http"}, workers)
                require(all(item.get("state") == "returned" for item in workers.values()), workers)
                attributed = {item.get("check"): item.get("worker") for item in board["questions"][0]["checks"]}
                require(attributed.get("mechanism") == "source_static", attributed)
                require(attributed.get("reproduce") == "dynamic_http", attributed)
                require(len(board.get("disagreements") or []) == 1, board.get("disagreements"))

                missing_probe = dict(payload, request_key="source-team-missing-probe")
                missing_probe.pop("probe_url")
                rejected = must(api, "editor", "POST", route, missing_probe, 400)
                require(rejected.get("reason") == "source_team_probe_url_invalid", rejected)
                credential_probe = dict(payload, request_key="source-team-credential-probe",
                                        probe_url="http://user:pass@127.0.0.1:1/status")
                rejected = must(api, "editor", "POST", route, credential_probe, 400)
                require(rejected.get("reason") == "source_team_probe_url_invalid", rejected)
                tiny_budget = dict(payload, request_key="source-team-tiny-budget",
                                   budget={"max_model_calls": 4, "max_executions": 2, "wall_seconds": 300})
                rejected = must(api, "editor", "POST", route, tiny_budget, 400)
                require(rejected.get("reason") == "source_team_budget_insufficient", rejected)
                changed_target = dict(payload, probe_url=status.base + "/status?changed=1")
                conflict = must(api, "editor", "POST", route, changed_target, 409)
                require(conflict.get("reason") == "idempotency_conflict", conflict)
                main_as_worker = dict(payload, request_key="source-team-main-role",
                                      team_workers=dict(payload["team_workers"], dynamic_http=int(manifest)))
                rejected = must(api, "editor", "POST", route, main_as_worker, 400)
                require(rejected.get("reason") == "source_worker_manifest_same", rejected)
                require(len(calls) == 13 and status.hits == 1, (len(calls), status.hits))
                print(json.dumps({
                    "status": "PASS",
                    "run_id": started["run"]["id"],
                    "plan_controls": [tool["control"] for tool in plan["tools"]],
                    "coordinator_controls": plan["coordinator_controls"],
                    "workers": sorted(workers),
                    "calls": len(calls),
                    "actions": [item["control"] for item in actions],
                    "hits": status.hits,
                    "question_state": questions[0]["state"],
                    "checks": checks,
                    "disagreement": board["disagreements"],
                }, ensure_ascii=False))
        status.close()


if __name__ == "__main__":
    main()
