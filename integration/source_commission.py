"""Deterministic regression for an ordinary commission over a source archive.

Run with python3 -B integration/source_commission.py on non-root Linux/WSL.
The fixture uses a disposable PostgreSQL cluster, an isolated service and a
loopback cloud endpoint. It proves admission, the pinned material-query
control, one real material-query execution, replay, and one Worker delegation
with a returned result. It is not a real-model or professional-quality result.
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


def wait_terminal(api, project, run_id, timeout=40):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row["state"] in ("finished", "blocked", "cancelled"):
            return row
        time.sleep(0.2)
    raise AssertionError(f"source commission {run_id} did not reach a terminal state")


def main():
    env = {name: os.environ[name] for name in
           ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if name in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-source-commission-") as directory:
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
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=65536, provider_max_generation_tokens=2048)
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))

        def reply(_payload, wire, _mode):
            state = state_from_wire(wire)
            complete = state.get("completed_controls") or []
            worker = state.get("assignment")
            if worker:
                if "read_source" not in complete:
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act", "thought": "List the pinned source snapshot.",
                        "action": {"tool": "read_source", "arguments": {"op": "list"}},
                    })
                observed = [item["citation_index"] for item in observation_sources(wire)
                            if "archive_sha256" in str(item.get("content", ""))]
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "finish", "thought": "The assigned snapshot listing was observed.",
                    "summary": "The pinned source snapshot listing was delivered to this worker.", "citations": observed[:1],
                })
            if "worker" in str(state.get("goal", "")).lower():
                if not state.get("delegations"):
                    return step_response(wire["model"], {
                        "schema_version": 1, "kind": "act", "thought": "Delegate source inspection.",
                        "action": {"tool": "delegate_source_review", "arguments": {
                            "explore": "List the pinned source snapshot and report what was actually observed."}},
                    })
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "finish", "thought": "The worker observed the pinned snapshot listing.",
                    "summary": "A source worker listed the pinned snapshot and returned its observation.",
                })
            if "read_source" not in complete:
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act", "thought": "List the pinned source snapshot.",
                    "action": {"tool": "read_source", "arguments": {"op": "list"}},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "The pinned source snapshot listed its files.",
                "summary": "The source query completed with a real observation.", "citations": [],
            })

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
                worker_cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                                  budget=64000, goal="Read the assigned source question.",
                                  system="Read only the assigned source archive and cite supplied evidence.")
                must(api, "owner", "POST", project + "/agent-configs",
                     {"profile": "source-worker-fixture", "config": worker_cfg}, 201)
                worker = must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "source-worker-fixture", "version": 1,
                    "request_key": "source-worker-manifest", "contract_version": 2,
                    "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                    "prompt_profile_version": 5,
                }, 201)
                material = must(api, "editor", "POST", project + "/materials",
                                {"name": "Source archive container", "body": "Source snapshot for read-only research."}, 201)["id"]
                buf = io.BytesIO()
                with zipfile.ZipFile(buf, "w") as archive:
                    archive.writestr("src/hello.php", "<?php\necho 'hello';\n")
                artifact = must(api, "editor", "POST", project + "/artifacts", {
                    "material_id": int(material), "name": "Source snapshot", "filename": "source.zip",
                    "content_base64": base64.b64encode(buf.getvalue()).decode(),
                }, 201)["id"]
                payload = {
                    "request_key": "source-admission-1",
                    "goal": "Read the pinned source snapshot and answer a grounded question.",
                    "authorization_scope": "Read only the selected source archive.",
                    "materials": [],
                    "source_archive": {"material_id": int(material), "artifact_id": int(artifact), "version": 1},
                    "specialist_manifest_id": int(worker["id"]),
                    "manifest_id": manifest,
                    "budget": {"max_model_calls": 3, "max_executions": 1, "wall_seconds": 120},
                }
                route = project + "/research-commissions"
                presets = must(api, "editor", "GET", route + "/presets", None, 200)
                manifest_versions = {int(m["id"]): m.get("prompt_profile_version") for m in presets["manifests"]}
                assert manifest_versions.get(manifest) == 5, manifest_versions
                assert manifest_versions.get(int(worker["id"])) == 5, manifest_versions
                first = must(api, "editor", "POST", route, payload, 202)
                plan = first["run"]["plan"]
                assert plan["tools"][0]["control"] == "read_source", plan
                assert plan["tools"][0]["material_query"]["contract"] == "material-query@1", plan
                assert plan["tools"][0]["material_query"]["archive"]["id"] == str(artifact), plan
                assert plan["specialists"][0]["manifest_id"] == int(worker["id"]), plan
                assert plan["delegation_contract"] == "specialist-delegation@1", plan
                assert plan["control_inputs_contract"] == "fixed-control-inputs@1", plan
                assert plan["tools"][0]["inputs"][2]["role"] == "target", plan
                replay = must(api, "editor", "POST", route, payload, 202)
                assert replay["run"]["id"] == first["run"]["id"], (replay["run"]["id"], first["run"]["id"])
                final = wait_terminal(api, project, first["run"]["id"])
                actions = final.get("actions") or []
                assert final["state"] == "finished", final
                assert actions and actions[0]["control"] == "read_source", actions
                assert actions[0]["material_query"]["query"] == {"op": "list"}, actions
                assert actions[0]["state"] == "observed", actions
                assert len(calls) == 2, (len(calls), actions)
                worker_payload = dict(payload, request_key="source-worker-run-1",
                                      goal="Delegate source inspection to one source worker.",
                                      budget={"max_model_calls": 6, "max_executions": 2, "wall_seconds": 300})
                delegated_start = must(api, "editor", "POST", route, worker_payload, 202)["run"]
                delegated = wait_terminal(api, project, delegated_start["id"])
                assert delegated["state"] == "finished", delegated
                delegation = (delegated.get("delegations") or [{}])[0]
                assert delegation.get("state") == "returned", delegation
                assert delegation.get("conversation_id") != delegation.get("parent_conversation_id"), delegation
                assert len(calls) == 6, (len(calls), delegated.get("actions"))
                bad_material = must(api, "editor", "POST", project + "/materials",
                                    {"name": "Not a source archive", "body": "Negative archive fixture."}, 201)["id"]
                bad_artifact = must(api, "editor", "POST", project + "/artifacts", {
                    "material_id": int(bad_material), "name": "Not a ZIP", "filename": "not-a-zip.bin",
                    "content_base64": base64.b64encode(b"not a zip").decode(),
                }, 201)["id"]
                bad = dict(worker_payload, request_key="source-invalid",
                           source_archive={"material_id": int(bad_material),
                                           "artifact_id": int(bad_artifact), "version": 1})
                rejected = must(api, "editor", "POST", route, bad, 400)
                assert rejected.get("reason") == "source_archive_invalid", rejected
                assert len(calls) == 6, len(calls)
                print(json.dumps({
                    "status": "PASS",
                    "run_id": first["run"]["id"],
                    "run_state": final["state"],
                    "calls_observed": len(calls),
                    "plan_control": plan["tools"][0]["control"],
                    "specialist": plan["specialists"][0]["name"],
                    "archive_sha256": plan["tools"][0]["material_query"]["archive"]["sha256"],
                    "actions": [{"control": a["control"], "state": a["state"],
                                 "query": a.get("material_query", {}).get("query")} for a in actions],
                    "worker_run_id": delegated_start["id"],
                    "worker_run_state": delegated["state"],
                    "delegation_state": delegation.get("state"),
                }, ensure_ascii=False))


if __name__ == "__main__":
    main()
