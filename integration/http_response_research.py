"""HTTP-to-follow-up-input engineering acceptance using real loopback targets.

The scripted local Provider is only a deterministic decision fixture. It checks
that a real HTTP response delivered to a research-step round can be referenced
by a later action, which derives a fixed-template request artifact and executes
it through the existing WorkUnit/Workflow/Execution path. It does not test model
discovery or professional security judgment.
"""
import argparse
import base64
import copy
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
from tempfile import TemporaryDirectory
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from acceptance import ROOT, database, run
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c31 import freeze
from core_r1_faults import Service
from core_r1_slices import upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, observation_sources, read_artifact, state_from_wire, step_response
from specialist_deepseek import git_source_stamp
from research_acceptance import node, prepare
from runtime_v030 import grant


PROFILE = "research-step"
MARKER = "State and constraints: "
MISSION = "Inspect the actual local catalog response, select one returned resource ID, and compare the pinned two-identity responses."
RESPONSE_PROTOCOL = "http-response-body-v2"
ACTIVE = {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow",
          "awaiting_execution", "cancelling"}


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n", encoding="utf-8")


def step_base():
    return {"schema_version": 1, "thought": "Deterministic integration fixture; choices are derived from delivered records."}


def source_for(sources, *, kind, role):
    return next((row for row in sources if row.get("kind") == kind and row.get("role") == role), None)


def observation_id_for(state, control):
    for row in state.get("observations") or []:
        if row.get("control") == control:
            return str(row.get("id", ""))
    return ""


def parse_probe_body(stdout_source):
    envelope = json.loads(stdout_source["content"])
    require(envelope.get("response_body_contract") == "http-response-body@1",
            "probe stdout omitted the pinned response-body contract")
    require(envelope.get("body_complete") is True and envelope.get("body_truncated") is False,
            "positive response is incomplete or truncated")
    body_text = envelope.get("response_body_utf8")
    require(isinstance(body_text, str), "probe stdout lacks the complete UTF-8 response")
    raw = base64.b64decode(envelope["response_body_base64"], validate=True)
    require(raw.decode("utf-8") == body_text and sha(raw) == envelope.get("body_sha256"),
            "probe response body representations or digest disagree")
    return envelope, json.loads(body_text), raw


class TargetServer:
    """Self-contained loopback catalog and object endpoint with request receipts."""
    def __init__(self, padding=0):
        self.padding = padding
        self.lock = threading.Lock()
        self.requests = []
        self.all_requests = []
        self.resources = {}
        outer = self

        class Handler(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *_):
                return

            def reply(self, status, body):
                raw = body if isinstance(body, bytes) else json.dumps(body, ensure_ascii=False, separators=(",", ":")).encode()
                self.send_response(status)
                self.send_header("Content-Type", "application/json; charset=utf-8")
                self.send_header("Content-Length", str(len(raw)))
                self.send_header("Connection", "close")
                self.end_headers()
                if self.command != "HEAD":
                    self.wfile.write(raw)

            def do_GET(self):
                identity = self.headers.get("X-Identity", "")
                with outer.lock:
                    received = {"method": self.command, "path": self.path, "identity": identity}
                    outer.requests.append(received)
                    outer.all_requests.append(received)
                if self.path == "/catalog":
                    target_id = secrets.token_hex(7)
                    decoy_id = secrets.token_hex(7)
                    items = [
                        {"id": decoy_id, "class": "decoy", "label": "unrelated synthetic object"},
                        {"id": target_id, "class": "private-record", "label": "synthetic private record"},
                    ]
                    # Each GET creates fresh opaque IDs; the plan contains only
                    # /catalog and a separate {resource_id} template.
                    outer.resources[target_id] = "private-record"
                    outer.resources[decoy_id] = "decoy"
                    catalog = {"items": items}
                    if outer.padding:
                        catalog["padding"] = "x" * outer.padding
                    self.reply(200, catalog)
                    return
                prefix = "/resource/"
                if self.path.startswith(prefix) and self.path.count("/") == 2:
                    resource_id = self.path[len(prefix):]
                    kind = outer.resources.get(resource_id)
                    if kind is None:
                        self.reply(404, {"error": "unknown synthetic resource"})
                    elif kind == "private-record" and identity == "alice":
                        self.reply(200, {"id": resource_id, "owner": "alice", "secret": "SYNTHETIC-PRIVATE"})
                    elif kind == "private-record":
                        self.reply(403, {"error": "forbidden", "id": resource_id})
                    else:
                        self.reply(200, {"id": resource_id, "class": "decoy", "public": True})
                    return
                self.reply(404, {"error": "not found"})

            def do_HEAD(self):
                self.do_GET()

        self.httpd = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.httpd.daemon_threads = True
        self.thread = threading.Thread(target=self.httpd.serve_forever, daemon=True)
        self.thread.start()
        self.base = f"http://127.0.0.1:{self.httpd.server_address[1]}"
        self.hostport = f"127.0.0.1:{self.httpd.server_address[1]}"

    def reset_receipts(self):
        with self.lock:
            self.requests.clear()

    def receipt(self):
        with self.lock:
            return list(self.requests)

    def all_receipts(self):
        with self.lock:
            return list(self.all_requests)

    def close(self):
        self.httpd.shutdown()
        self.thread.join(timeout=5)
        self.httpd.server_close()


def build_fixture_binaries(tmp):
    binaries = {}
    for name, source in (("http-probe", "http_probe.go"), ("authz-matrix", "authz_matrix.go")):
        path = tmp / name
        run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", path,
             ROOT / "internal/r1fixture/testdata" / source], cwd=ROOT,
            env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
        data = path.read_bytes()
        binaries[name] = {"path": str(path), "bytes": data, "sha256": sha(data)}
    return binaries


def registry_for(binaries):
    registry = {}
    for name, item in binaries.items():
        registry[name] = {
            "path": item["path"], "sha256": item["sha256"],
            "protocol": RESPONSE_PROTOCOL, "adapter": "probe@1", "mode": "capture",
            "roles": ["program", "protocol", "target"], "format": "raw",
            "observation": "json",
        }
    return registry


def make_plan(api, typed, project, material, binaries, server, cfg, key):
    goal_artifact = upload(api, project, material, "goal-source", "research-goal", MISSION.encode())
    goal = node(api, project, int(goal_artifact["id"]), "goal", "http-response-goal-" + key, MISSION)
    objective = must(api, "editor", "POST", project + "/materials", {"name": "objective-" + key, "body": MISSION}, 201)
    snapshot = freeze(typed, project, [pin("material", int(objective["id"]), "objective", MISSION.encode())])
    protocol_bytes = (ROOT / "internal/execution/protocols" / (RESPONSE_PROTOCOL + ".json")).read_bytes()
    catalog_protocol = upload(api, project, material, "protocol", "http-response-body-protocol", protocol_bytes)
    matrix_protocol = dict(catalog_protocol)
    catalog_program = upload(api, project, material, "program", "http-probe", binaries["http-probe"]["bytes"])
    matrix_program = upload(api, project, material, "program", "authz-matrix", binaries["authz-matrix"]["bytes"])
    catalog_target_raw = json.dumps({
        "url": server.base + "/catalog", "method": "GET", "timeout_ms": 2000,
        "allow": [server.hostport], "response_body_contract": "http-response-body@1",
    }, separators=(",", ":")).encode()
    template_raw = json.dumps({
        "url": server.base + "/resource/{resource_id}", "method": "GET", "timeout_ms": 2000,
        "allow": [server.hostport], "response_body_contract": "http-response-body@1",
        "identities": [
            {"name": "alice", "headers": {"X-Identity": "alice"}},
            {"name": "bob", "headers": {"X-Identity": "bob"}},
        ],
    }, separators=(",", ":")).encode()
    catalog_target = upload(api, project, material, "target", "catalog-target", catalog_target_raw)
    template_target = upload(api, project, material, "target", "resource-template", template_raw)

    base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    base.update(provider="openai", model=cfg["model"], budget=64000, goal=MISSION,
                system="Use the delivered HTTP response and the fixed controls to compare only the listed synthetic object. "
                       "Select an ID from a complete response; do not invent IDs or endpoints.", capability="words@1")
    must(api, "owner", "POST", project + "/agent-configs", {"profile": PROFILE, "config": base}, 201)
    main_manifest = must(api, "owner", "POST", project + "/agent-manifests", {
        "profile": PROFILE, "version": 1, "request_key": "http-response-main-" + key,
        "contract_version": 2, "result_profile": PROFILE, "provider_protocol": cfg["protocol"], "prompt_profile_version": 5,
    }, 201)
    worker_config = dict(base, system="Review a delegated fixed HTTP comparison.")
    must(api, "owner", "PUT", project + "/agent-configs/research-step", {"revision": 1, "config": worker_config}, 200)
    worker_manifest = must(api, "owner", "POST", project + "/agent-manifests", {
        "profile": PROFILE, "version": 2, "request_key": "http-response-specialist-" + key,
        "contract_version": 2, "result_profile": PROFILE, "provider_protocol": cfg["protocol"], "prompt_profile_version": 5,
    }, 201)
    definition = must(api, "owner", "POST", project + "/workflow-definitions", {
        "contract_version": 2, "key": "http-response-workflow-" + key,
        "request_key": "http-response-workflow-key-" + key,
        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
    }, 201)
    return {
        "request_key": "http-response-run-" + key, "purpose": MISSION,
        "goal_id": int(goal["id"]), "goal_version": 1,
        "manifest_id": int(main_manifest["id"]), "manifest_version": int(main_manifest["version"]),
        "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
        "initial_snapshot_id": int(snapshot["id"]), "result_profile": PROFILE,
        "tools": [
            {"control": "catalog", "tool": "http-probe", "inputs": [catalog_program, catalog_protocol, catalog_target]},
            {"control": "compare_record", "tool": "authz-matrix", "inputs": [matrix_program, matrix_protocol, template_target],
             "response_input": {"contract": "http-response-input@1"}},
        ],
        "budget": {"max_model_calls": 4, "max_executions": 3}, "max_model_calls": 4, "max_executions": 3, "wall_seconds": 180,
        "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
        "control_inputs_contract": "fixed-control-inputs@1", "delegation_contract": "specialist-delegation@1",
        "specialists": [{"name": "http_review", "description": "Review the fixed two-identity HTTP response comparison.",
                         "manifest_id": int(worker_manifest["id"]), "manifest_version": int(worker_manifest["version"]),
                         "controls": ["compare_record"], "max_model_calls": 1, "max_executions": 1}],
    }, {"catalog_target": catalog_target, "template_target": template_target,
        "catalog_program": catalog_program, "catalog_protocol": catalog_protocol,
        "matrix_program": matrix_program, "matrix_protocol": matrix_protocol,
        "template_bytes": template_raw}


ACTIVE_CASE = {"name": "", "foreign_observation": None, "pointer_mode": "select"}
DECISION_TRACE = []


def provider_reply(_payload, wire, _mode):
    # Inspect the actual serialized messages, including the higher-priority
    # system contract. An application-only hint cannot override its old ban.
    system = "\n".join(str(m.get("content", "")) for m in wire["messages"] if m.get("role") == "system")
    # Follow-up rounds intentionally retain the initial instructions in history
    # and send only changed state. Check the effective application instructions,
    # not that the complete rules are redundantly repeated in the final message.
    application = "\n".join(str(m.get("content", "")) for m in wire["messages"]
                            if m.get("role") == "user" and MARKER in str(m.get("content", "")))
    for message in (system, application):
        require("A response_input control may test a different observed resource ID even after it has run" in message and
                "an identical derived request is refused" in message and
                "A completed control with no observation-derived input cannot run again" in message,
                "system/application messages disagree about execution-control reuse")
        require("Cite the controls you already ran and do not repeat them" not in message and
                "Do not repeat a completed control." not in message,
                "blanket no-repeat instruction survived in the current execution contract")
    state = state_from_wire(wire)
    sources = observation_sources(wire)
    completed = state.get("completed_controls") or []
    base = step_base()
    if "catalog" not in completed:
        require(any(item.get("control") == "catalog" for item in state.get("available_controls", [])),
                "catalog control is missing from actual provider prompt")
        step = dict(base, kind="act", citations=[1], action={"tool": "catalog", "arguments": {}})
        label = "catalog"
    elif "compare_record" not in completed:
        stdout = source_for(sources, kind="execution_output", role="catalog-stdout")
        observation = source_for(sources, kind="observation", role="catalog-observation")
        require(stdout is not None and observation is not None, "catalog stdout and observation were not delivered")
        envelope = json.loads(stdout["content"])
        if ACTIVE_CASE["pointer_mode"] == "select" and envelope.get("body_complete") is True:
            _, catalog, _ = parse_probe_body(stdout)
            selected = next(i for i, item in enumerate(catalog["items"]) if item.get("class") == "private-record")
            pointer = f"/items/{selected}/id"
        elif ACTIVE_CASE["pointer_mode"] == "missing":
            pointer = "/items/999999/id"
        else:
            pointer = "/items/0/id"
        numeric_observation = observation_id_for(state, "catalog")
        require(numeric_observation and numeric_observation == "obs:" + str(observation["id"]),
                "catalog observation source does not match current research state")
        source_observation = ACTIVE_CASE.get("foreign_observation") or numeric_observation
        require(source_observation.startswith("obs:"), "source observation has an unexpected wire identity")
        step = dict(base, kind="act", citations=[stdout["citation_index"], observation["citation_index"]],
                    action={"tool": "compare_record", "arguments": {
                        "source_observation": source_observation, "json_pointer": pointer,
                    }})
        label = "derive-and-compare"
        DECISION_TRACE.append({"case": ACTIVE_CASE["name"], "selected_source": source_observation,
                               "pointer": pointer, "stdout_sha256": sha(stdout["content"].encode()),
                               "response_body_complete": envelope.get("body_complete"),
                               "response_body_truncated": envelope.get("body_truncated")})
        if ACTIVE_CASE["pointer_mode"] == "select" and envelope.get("body_complete") is True:
            selected_number = int(pointer.split("/")[2])
            ACTIVE_CASE["selected_ids"].append(catalog["items"][selected_number]["id"])
    else:
        matrix_outputs = sorted((row for row in sources if row.get("kind") == "execution_output" and
                                 str(row.get("role", "")).startswith("compare_record-a") and
                                 str(row.get("role", "")).endswith("-stdout")),
                                key=lambda row: row["role"])
        catalog_stdout = source_for(sources, kind="execution_output", role="catalog-stdout")
        require(catalog_stdout is not None, "the first HTTP response was not retained in the current research context")
        _, catalog, _ = parse_probe_body(catalog_stdout)
        for matrix_stdout in matrix_outputs:
            envelope = json.loads(matrix_stdout["content"])
            require(envelope.get("response_body_contract") == "http-response-body@1",
                    "authz-matrix stdout omitted response body contract")
            identities = envelope.get("identities") or {}
            for identity in ("alice", "bob"):
                row = identities.get(identity) or {}
                require(row.get("response_body_utf8") is not None and row.get("body_truncated") is False,
                        f"complete actual response for {identity} was not delivered to this follow-up round")
            ACTIVE_CASE["delivered_matrix_outputs"].add(matrix_stdout["role"])
        if len(matrix_outputs) < 2:
            tested = set(ACTIVE_CASE["selected_ids"])
            candidates = [(index, item) for index, item in enumerate(catalog["items"])
                          if item.get("id") not in tested]
            require(candidates, "catalog has no untested response-selected resource")
            selected, item = candidates[0]
            pointer = f"/items/{selected}/id"
            observation = source_for(sources, kind="observation", role="catalog-observation")
            require(observation is not None, "the same-run catalog Observation was not delivered")
            numeric_observation = observation_id_for(state, "catalog")
            require(numeric_observation and numeric_observation == "obs:" + str(observation["id"]),
                    "catalog observation source does not match current research state")
            source_observation = ACTIVE_CASE.get("foreign_observation") or numeric_observation
            ACTIVE_CASE["selected_ids"].append(item["id"])
            step = dict(base, kind="act", citations=[catalog_stdout["citation_index"], observation["citation_index"]],
                        action={"tool": "compare_record", "arguments": {
                            "source_observation": source_observation, "json_pointer": pointer,
                        }})
            label = "derive-and-compare"
        else:
            require(len(ACTIVE_CASE["delivered_matrix_outputs"]) == 2,
                    "the finish round did not receive both actual authz-matrix responses")
            latest = matrix_outputs[-1]
            observation_role = latest["role"].removesuffix("-stdout") + "-observation"
            observation = source_for(sources, kind="observation", role=observation_role)
            require(observation is not None, "the last authz-matrix Observation was not delivered")
            step = dict(base, kind="finish", citations=[latest["citation_index"], observation["citation_index"]],
                        summary="The returned private-record ID produced distinct scoped responses for alice and bob; the decoy ID produced its own comparison. This fixture verifies only the bounded HTTP plumbing.")
            label = "finish"
    DECISION_TRACE.append({"case": ACTIVE_CASE["name"], "step": label,
                           "request_sha256": sha(json.dumps(wire, sort_keys=True, ensure_ascii=False).encode())})
    return step_response(wire["model"], step)


def request_mode(_content):
    return ACTIVE_CASE["name"] or "http-response-fixture"


def wait_run(api, path, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        result = must(api, "editor", "GET", path)
        if result.get("state") not in ACTIVE:
            return result
        if time.monotonic() >= deadline:
            raise TimeoutError("HTTP response research run did not terminate")
        time.sleep(.05)


def save_run_receipts(api, project, result, out):
    save(out / "run.json", result)
    for n, invocation in enumerate(result.get("invocations", []), 1):
        receipt = must(api, "editor", "GET", f"{project}/invocations/{invocation['id']}")
        save(out / f"invocation-{n}.json", receipt)
    for n, action in enumerate(result.get("actions", []), 1):
        receipt = must(api, "viewer", "GET", f"{project}/research-executions/{action['execution_id']}")
        save(out / f"execution-{n}.json", receipt)
        member = next(row for row in receipt["output_members"] if row["role"] == "stdout")
        body = read_artifact(api, project, member)
        (out / f"stdout-{n}.bin").write_bytes(body)


def run_positive(api, sql, project, typed, plan, refs, server, out):
    out.mkdir(parents=True, exist_ok=False)
    server.padding = 0
    server.reset_receipts()
    ACTIVE_CASE.update(name="positive", foreign_observation=None, pointer_mode="select", selected_ids=[],
                       delivered_matrix_outputs=set())
    plan = copy.deepcopy(plan)
    plan["request_key"] = "http-response-run-positive"
    save(out / "admitted-plan.json", plan)
    (out / "request-template.json").write_bytes(refs["template_bytes"])
    accepted = must(api, "editor", "POST", project + "/research-checks", plan, 202)
    path = project + "/research-checks/" + str(accepted["id"])
    result = wait_run(api, path)
    save_run_receipts(api, project, result, out)
    require(result.get("state") == "finished", f"positive run ended {result.get('state')}: {result.get('reason')}")
    actions = result.get("actions") or []
    require(len(actions) == 3 and [a["control"] for a in actions] == ["catalog", "compare_record", "compare_record"],
            "positive run did not execute one catalog probe and two response-derived comparisons")
    first = actions[0]
    first_receipt = must(api, "viewer", "GET", f"{project}/research-executions/{first['execution_id']}")
    first_member = next(item for item in first_receipt["output_members"] if item["role"] == "stdout")
    derived_ids = []
    for action in actions[1:]:
        provenance = action.get("response_input") or {}
        require(provenance.get("contract") == "http-response-input@1" and
                provenance.get("source_observation_id") == first["observation"]["observation_id"] and
                provenance.get("source_execution_id") == first["execution_id"],
                "derived action provenance is not bound to the same-run catalog observation/execution")
        require(provenance.get("template") == refs["template_target"], "provenance template differs from fixed plan target")
        require(int(provenance.get("source_output", {}).get("id", 0)) == int(first_member["artifact_id"]) and
                provenance.get("source_output", {}).get("version") == first_member["artifact_version"] and
                provenance.get("source_output", {}).get("sha256") == first_member["sha256"],
                "provenance source output differs from the recorded stdout Artifact")
        require(provenance.get("json_pointer", "").startswith("/items/") and provenance["json_pointer"].endswith("/id"),
                "recorded pointer is not the model fixture's catalog ID selection")
        derived = next(item for item in action["inputs"] if item["role"] == "target")
        request_body = read_artifact(api, project, {"artifact_id": derived["id"], "artifact_version": derived["version"]})
        (out / f"derived-request-{action['ordinal']}.json").write_bytes(request_body)
        require(sha(request_body) == derived["sha256"] == provenance.get("request_sha256"),
                "derived request bytes, Action input binding, and provenance SHA differ")
        target_value = json.loads(request_body)
        resource_id = target_value["url"].rsplit("/", 1)[-1]
        require("{resource_id}" not in target_value["url"] and resource_id in target_value["url"],
                "target URL placeholder was not replaced by the response scalar")
        derived_ids.append(resource_id)
        receipt = must(api, "viewer", "GET", f"{project}/research-executions/{action['execution_id']}")
        target_input = next(item for item in receipt["input_members"] if item["role"] == "target")
        require(target_input["artifact_id"] == int(derived["id"]) and target_input["artifact_version"] == derived["version"] and
                target_input["sha256"] == derived["sha256"] == sha(request_body),
                "Workflow/Execution target digest differs from derived Action Artifact")
    require(len(set(derived_ids)) == 2, "same control did not admit two distinct response-selected targets")
    request_log = server.receipt()
    require(len(request_log) == 5 and request_log[0]["path"] == "/catalog" and
            all(sum(row["path"] == "/resource/" + rid and row["identity"] == identity
                    for row in request_log) == 1 for rid in derived_ids for identity in ("alice", "bob")),
            f"expected five scoped loopback requests for two distinct IDs, got {request_log}")

    # A process restart after successful completion must not replay a provider
    # decision, a WorkUnit, an execution, or any target request.
    frame_count = len(PROVIDER_FRAMES)
    execution_count = int(sql("SELECT count(*) FROM executions"))
    http_before = server.receipt()
    APP.kill()
    restored_api = Client(APP.start(), TOKENS)
    restored = must(restored_api, "editor", "GET", path)
    time.sleep(.5)
    require(restored == result and len(PROVIDER_FRAMES) == frame_count and
            int(sql("SELECT count(*) FROM executions")) == execution_count and server.receipt() == http_before,
            "completed-run recovery caused duplicate work or network requests")
    save(out / "target-http-requests.json", http_before)
    save(out / "restart-receipt.json", {"provider_frames_before_after": [frame_count, len(PROVIDER_FRAMES)],
                                         "executions_before_after": [execution_count, int(sql("SELECT count(*) FROM executions"))],
                                         "http_requests_before_after": [len(http_before), len(server.receipt())],
                                         "restored_run_equal": restored == result})
    return result, plan, refs, restored_api


def run_rejected_case(api, project, plan_template, server, out, name,
                      *, padding=0, pointer_mode="select", foreign_observation=None):
    out.mkdir(parents=True, exist_ok=False)
    server.padding = padding
    server.reset_receipts()
    ACTIVE_CASE.update(name=name, foreign_observation=foreign_observation, pointer_mode=pointer_mode,
                       selected_ids=[], delivered_matrix_outputs=set())
    plan = copy.deepcopy(plan_template)
    plan["request_key"] = "http-response-run-" + name
    before_derived = int(SQL("SELECT count(*) FROM artifacts WHERE name LIKE 'http-derived-request-%'"))
    before_executions = int(SQL("SELECT count(*) FROM executions"))
    accepted = must(api, "editor", "POST", project + "/research-checks", plan, 202)
    path = project + "/research-checks/" + str(accepted["id"])
    result = wait_run(api, path)
    save_run_receipts(api, project, result, out)
    require(result.get("state") == "blocked" and result.get("reason") == "response_input_admission",
            f"{name} did not fail closed at response input admission: {result.get('state')} {result.get('reason')}")
    require(len(result.get("actions") or []) == 1 and result["actions"][0]["control"] == "catalog",
            f"{name} unexpectedly admitted the derived target action")
    after_derived = int(SQL("SELECT count(*) FROM artifacts WHERE name LIKE 'http-derived-request-%'"))
    after_executions = int(SQL("SELECT count(*) FROM executions"))
    require(after_derived == before_derived and after_executions == before_executions + 1,
            f"{name} left a derived Artifact or unexpected execution: derived artifacts {before_derived}->{after_derived}, executions {before_executions}->{after_executions}")
    requests = server.receipt()
    require(len(requests) == 1 and requests[0]["path"] == "/catalog",
            f"{name} reached the authz-matrix target despite rejection: {requests}")
    save(out / "negative-receipt.json", {"case": name, "state": result["state"], "reason": result["reason"],
                                           "derived_artifact_count_before_after": [before_derived, after_derived],
                                           "execution_count_before_after": [before_executions, after_executions],
                                           "target_requests": requests,
                                           "fixture_source_observation": foreign_observation,
                                           "pointer_mode": pointer_mode, "padding": padding})
    return result


def run_permission_negative(api, project, plan_template, server, out):
    out.mkdir(parents=True, exist_ok=False)
    server.reset_receipts()
    before_frames = len(PROVIDER_FRAMES)
    before_executions = int(SQL("SELECT count(*) FROM executions"))
    must(api, "owner", "PUT", project + "/research-tool-grants",
         {"tool": "authz-matrix", "actor": "editor", "enabled": False}, 204)
    ACTIVE_CASE.update(name="permission-negative", foreign_observation=None, pointer_mode="select",
                       selected_ids=[], delivered_matrix_outputs=set())
    plan = copy.deepcopy(plan_template)
    plan["request_key"] = "http-response-run-permission"
    status, body = api.request("editor", "POST", project + "/research-checks", plan)
    require(status == 403, f"missing authz-matrix grant did not reject plan, HTTP {status}: {body}")
    require(len(PROVIDER_FRAMES) == before_frames and int(SQL("SELECT count(*) FROM executions")) == before_executions and
            server.receipt() == [], "permission negative caused model, execution or target traffic")
    save(out / "permission-negative.json", {"status": status, "response": body, "provider_frames_before_after":
                                               [before_frames, len(PROVIDER_FRAMES)],
                                               "execution_count_before_after": [before_executions, int(SQL("SELECT count(*) FROM executions"))],
                                               "target_requests": server.receipt()})


def identity_report(out, filename="source-identity.json"):
    files = {"integration/http_response_research.py", "integration/specialist_deepseek.py",
             "internal/r1fixture/testdata/http_probe.go", "internal/r1fixture/testdata/authz_matrix.go",
             "go.mod", "go.sum"}
    for tree in ("cmd", "internal"):
        files.update(str(path.relative_to(ROOT)) for path in (ROOT / tree).rglob("*")
                     if path.is_file() and path.suffix in (".go", ".sql", ".json"))
    identities = {}
    for name in files:
        path = ROOT / name
        if path.exists():
            identities[name] = {"sha256": sha(path.read_bytes()), "bytes": path.stat().st_size}
    stamp = git_source_stamp()
    save(out / filename, {**stamp, "files": identities})


PROVIDER_FRAMES = []
APP = None
TOKENS = None
SQL = None


def exercise(tmp, dsn, sql, out):
    global PROVIDER_FRAMES, APP, TOKENS, SQL, DECISION_TRACE
    if out.exists():
        raise SystemExit(f"Refusing to overwrite existing evidence directory: {out}")
    out.mkdir(parents=True)
    (out / "cases").mkdir()
    # Freeze HEAD/tracked diff and all relevant source hashes before starting
    # the service or making any HTTP request. The new driver hash is included
    # even though this file is not yet tracked.
    identity_report(out)
    SQL = sql
    DECISION_TRACE = []
    server = TargetServer()
    try:
        binary, env, TOKENS, _unused_exporter = deployment(tmp, dsn)
        binaries = build_fixture_binaries(tmp)
        save(out / "binaries.json", {
            "service": {"sha256": sha(binary.read_bytes()), "bytes": binary.stat().st_size},
            "tools": {name: {"sha256": item["sha256"], "bytes": len(item["bytes"])} for name, item in binaries.items()},
            "go_version": run(["go", "version"]).stdout.strip(),
            "research_tool_build": "CGO_ENABLED=0 go build -trimpath -ldflags=-s -w -buildid=",
        })
        registry_path = tmp / "r1-response-fixtures.json"
        registry_path.write_text(json.dumps(registry_for(binaries), sort_keys=True, indent=2) + "\n", encoding="utf-8")
        blobs = tmp / "blobs"
        blobs.mkdir(mode=0o700, exist_ok=True)
        env.update(AEGIS_R1_FIXTURES=str(registry_path), AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1")
        cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=49152, provider_max_generation_tokens=1024, timeout_seconds=60)
        provider_file = tmp / "providers.json"
        provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}, sort_keys=True), encoding="utf-8")
        save(out / "provider-deployment.json", cfg)
        env.update(AEGIS_CLOUD_PROVIDER_FILE=str(provider_file), OPENAI_API_KEY=FIXTURE_KEY,
                   DEEPSEEK_API_KEY="", AEGIS_WORKERS="1")
        from specialist_delegation import LoggedService
        APP = LoggedService(binary, env, out / "service.log")
        with cloud_fixture(tmp, respond=provider_reply, request_mode=request_mode) as (proxy, cert, PROVIDER_FRAMES, _release):
            env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            api = Client(APP.start(), TOKENS)
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), TOKENS)
            project, material, _ = prepare(api)
            grant_scheduler(api, project)
            grant(api, project)
            permission(api, project, "model.invoke@1", True)
            permission(api, project, "words@1", True)
            for tool in ("http-probe", "authz-matrix"):
                must(api, "owner", "PUT", project + "/research-tool-grants",
                     {"tool": tool, "actor": "editor", "enabled": True}, 204)
            plan, refs = make_plan(api, typed, project, material, binaries, server, cfg, "suite")
            result, plan, refs, api = run_positive(api, sql, project, typed, plan, refs, server,
                                                  out / "cases" / "positive")
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), TOKENS)
            positive_observation = result["actions"][0]["observation"]["observation_id"]
            if str(positive_observation).startswith("obs:"):
                positive_observation = str(positive_observation).split(":", 1)[1]
            # The target fixture starts a fresh catalog response for every run;
            # IDs remain opaque and absent from the immutable ToolPlan.
            run_rejected_case(api, project, plan, server,
                              out / "cases" / "incomplete-response", "incomplete-response", padding=7000)
            run_rejected_case(api, project, plan, server,
                              out / "cases" / "missing-pointer", "missing-pointer", pointer_mode="missing")
            run_rejected_case(api, project, plan, server,
                              out / "cases" / "foreign-observation", "foreign-observation",
                              foreign_observation=f"obs:{positive_observation}")
            run_permission_negative(api, project, plan, server, out / "cases" / "permission-negative")
            summary = {
                "status": "PASS", "source_head": git_source_stamp()["head"],
                "provider": "deterministic local fixture", "real_model_calls": 0,
                "prompt_profile_version": 5, "system_and_application_reuse_rules_checked": True,
                "provider_fixture_requests": len(PROVIDER_FRAMES), "external_provider_requests": 0,
                "positive_run_state": result["state"], "positive_execution_count": len(result["actions"]),
                "positive_loopback_http_request_count": 5,
                "total_tool_executions": int(sql("SELECT count(*) FROM executions")),
                "total_loopback_http_request_count": len(server.all_receipts()),
                "negative_cases": ["incomplete-response", "missing-pointer", "foreign-observation", "permission-negative"],
                "network_scope": {"provider": "existing deterministic local fixture relay", "target_host": "127.0.0.1",
                                  "target_port": server.httpd.server_address[1], "external_target_requests": 0},
                "limitations": ["This validates engineering plumbing with a scripted Provider; it does not measure AI discovery, reasoning, or security judgment."],
            }
            save(out / "result.json", summary)
            save(out / "provider-frames.json", PROVIDER_FRAMES)
            save(out / "decision-trace.json", DECISION_TRACE)
            save(out / "target-http-final.json", server.receipt())
            save(out / "fixture-binaries.json", {k: {"sha256": v["sha256"], "bytes": len(v["bytes"])} for k, v in binaries.items()})
            identity_report(out, "source-identity-final.json")
            return summary
    except Exception as exc:
        save(out / "failure.json", {"error_type": type(exc).__name__, "error": str(exc),
                                     "trace": DECISION_TRACE, "provider_frames": PROVIDER_FRAMES,
                                     "target_http_requests": server.receipt()})
        raise
    finally:
        if APP is not None:
            APP.kill()
        save(out / "decision-trace-final.json", DECISION_TRACE)
        if PROVIDER_FRAMES:
            save(out / "provider-frames-final.json", PROVIDER_FRAMES)
        save(out / "target-http-final.json", server.receipt())
        save(out / "all-target-http.json", server.all_receipts())
        server.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=lambda value: Path(value).resolve(),
                        default=ROOT / "work/http-response-engineering-001")
    args = parser.parse_args()
    if args.out.exists():
        raise SystemExit("Choose a new output directory; evidence is never overwritten")
    with TemporaryDirectory(prefix="http-response-pg-", dir="/tmp") as pg:
        with TemporaryDirectory(prefix="http-response-app-", dir="/tmp") as tmp:
            with database(Path(pg)) as (dsn, sql, _restart):
                result = exercise(Path(tmp), dsn, sql, args.out)
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
