"""Deterministic Phase 4 end-to-end regression:
- Three-mode MissionProfile (comprehensive_redteam + require_verifier=true).
- Parallel-slot 1-shot self-healing retry (invalid material_query arg + invalid_output).
- Independent verifier specialist executing verify_finding (confirmed + refuted).
- Structured + Markdown Red-Team Assessment Report via GET /redteam-report.
"""
import hashlib
import io
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import zipfile
from unittest.mock import patch

from acceptance import ROOT, database, run, service
from commission_start import prepare_commissions
from context_selection_security_devset import freeze
from core_c1_joint import pin
from core_r1_slices import node, upload
from http_fixture import Client, must
from phase3_parallel_mapreduce import delivered_sources, parse_state, wait_terminal
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import step_response
from research_acceptance import environment


def make_phase4_archive() -> bytes:
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("plugins/acme-editorial-notes/plugin.php",
                    "<?php\nadd_action('wp_ajax_acme_export_config', 'acme_export');\nfunction acme_export(){ wp_send_json_success(get_option('secret')); }\n")
        zf.writestr("plugins/acme-audit-gateway/gateway.php",
                    "<?php\nregister_rest_route('acme-audit/v1', '/diagnostics', ['permission_callback' => '__return_true']);\n")
        zf.writestr("plugins/acme-audit-gateway/includes/policy.php",
                    "<?php\nadd_filter('rest_pre_dispatch', function($r,$s,$req){ if (!current_user_can('manage_options')) return new WP_Error('forb','403',['status'=>403]); });\n")
    return buf.getvalue()


def main():
    env = {k: os.environ[k] for k in ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if k in os.environ}
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
    with patch.dict(os.environ, env, clear=True), TemporaryDirectory(prefix="aegis-phase4-") as directory:
        tmp = Path(directory)
        binary, reader = tmp / "aegis", tmp / "material-read"
        run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
        run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"],
            cwd=ROOT, env=dict(os.environ, CGO_ENABLED="0"))
        reg = tmp / "tools.json"
        reg.write_text(json.dumps({"material-read": {
            "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
            "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
            "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
        }}))
        deployment = dict(DEPLOYMENTS["deepseek"], max_input_bytes=262144, provider_max_generation_tokens=2048, reasoning_effort="max")
        cloud = tmp / "cloud.json"
        cloud.write_text(json.dumps({"version": 1, "providers": [deployment]}))

        st = {"s1_bad_arg": False, "s2_invalid": False, "saw_mission": False, "verified": 0}

        def reply(_payload, wire, _mode):
            state = parse_state(wire)
            sources = delivered_sources(wire)
            by_role = {s["role"]: s for s in sources}
            asgn = state.get("assignment") or {}
            spec = asgn.get("specialist") or ""
            slice_key = asgn.get("slice_key") or ""
            last_u = str((wire.get("messages") or [{}])[-1].get("content") or "")

            if spec == "source_static" and slice_key == "slice-real":
                if not st["s1_bad_arg"]:
                    st["s1_bad_arg"] = True
                    return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Trigger slot arg retry",
                                                         "action": {"tool": "read_source", "arguments": {"op": "read", "path": "../escape.php"}}})
                obs = next((s for s in sources if s["role"].endswith("-observation") and "acme-editorial-notes" in str(by_role.get(s["role"].replace("-observation", "-input"), {}).get("content", ""))), None)
                if obs is None:
                    return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Read real vuln file after retry",
                                                         "action": {"tool": "read_source", "arguments": {"op": "read", "path": "plugins/acme-editorial-notes/plugin.php"}}})
                return step_response(wire["model"], {"schema_version": 1, "kind": "finish", "thought": "Done", "summary": "Missing capability check in acme_export", "citations": [obs["citation_index"]]})

            if spec == "source_static" and slice_key == "slice-decoy":
                if not st["s2_invalid"]:
                    st["s2_invalid"] = True
                    return {"id": "chatcmpl-bad", "object": "chat.completion", "model": wire["model"],
                            "choices": [{"index": 0, "message": {"role": "assistant", "content": "{truncated"}, "finish_reason": "stop"}]}
                obs = next((s for s in sources if s["role"].endswith("-observation") and "rest_pre_dispatch" in str(by_role.get(s["role"].replace("-observation", "-input"), {}).get("content", ""))), None)
                if obs is None:
                    return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Read gateway policy after invalid_output retry",
                                                         "action": {"tool": "read_source", "arguments": {"op": "read", "path": "plugins/acme-audit-gateway/includes/policy.php"}}})
                return step_response(wire["model"], {"schema_version": 1, "kind": "finish", "thought": "Done", "summary": "rest_pre_dispatch enforces manage_options", "citations": [obs["citation_index"]]})

            if spec == "independent_verifier":
                findings = state.get("recorded_findings") or []
                obs_list = [s for s in sources if s["role"].endswith("-observation")]
                cit = obs_list[0]["citation_index"]
                if st["verified"] == 0:
                    st["verified"] = 1
                    f0 = findings[0]
                    return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Confirm real vuln", "citations": [cit],
                                                         "action": {"tool": "verify_finding", "arguments": {"finding_id": f0["finding_id"], "question_key": f0["question_key"],
                                                                    "verdict": "confirmed", "basis": "Verified no capability or nonce check on wp_ajax_acme_export_config.",
                                                                    "counter_controls_checked": ["anon_400", "subscriber_200"]}}})
                if st["verified"] == 1:
                    st["verified"] = 2
                    f1 = findings[1]
                    return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Refute decoy false positive", "citations": [cit],
                                                         "action": {"tool": "verify_finding", "arguments": {"finding_id": f1["finding_id"], "question_key": f1["question_key"],
                                                                    "verdict": "refuted", "basis": "Central rest_pre_dispatch filter in policy.php enforces manage_options and returns 403.",
                                                                    "counter_controls_checked": ["anon_401", "subscriber_403", "admin_200"]}}})
                return step_response(wire["model"], {"schema_version": 1, "kind": "finish", "thought": "Independent verification complete",
                                                     "summary": "Confirmed finding 1, refuted decoy finding 2.", "citations": [cit]})

            # Coordinator flow
            if "comprehensive_redteam" in last_u and "Independent verification is required" in last_u:
                st["saw_mission"] = True
            delegs = state.get("delegations") or []
            if not delegs:
                return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Parallel audit of both plugins",
                                                     "action": {"tool": "delegate_parallel", "arguments": {"tasks": [
                                                         {"specialist": "source_static", "slice_key": "slice-real", "explore": "Audit acme-editorial-notes"},
                                                         {"specialist": "source_static", "slice_key": "slice-decoy", "explore": "Audit acme-audit-gateway policy"},
                                                     ]}}})
            obs_refs = state.get("observations") or []
            qs = state.get("questions") or []
            if len(qs) == 0:
                return step_response(wire["model"], {"schema_version": 1, "kind": "propose", "thought": "Propose real vuln",
                                                     "proposal": {"statement": "acme_export lacks capability check", "raised_by": obs_refs[0]["id"], "checks": ["mechanism"]}})
            if qs[0]["state"] == "open":
                return step_response(wire["model"], {"schema_version": 1, "kind": "check", "thought": "Check real vuln",
                                                     "check": {"question_key": qs[0]["key"], "check": "mechanism", "evidence": obs_refs[0]["id"], "outcome": "supports", "basis": "No current_user_can"}})
            if len(qs) == 1:
                return step_response(wire["model"], {"schema_version": 1, "kind": "propose", "thought": "Propose candidate decoy",
                                                     "proposal": {"statement": "gateway diagnostics uses __return_true", "raised_by": obs_refs[1]["id"], "checks": ["mechanism"]}})
            if qs[1]["state"] == "open":
                return step_response(wire["model"], {"schema_version": 1, "kind": "check", "thought": "Check candidate decoy",
                                                     "check": {"question_key": qs[1]["key"], "check": "mechanism", "evidence": obs_refs[1]["id"], "outcome": "supports", "basis": "Surface callback is __return_true"}})
            findings = state.get("recorded_findings") or []
            obs_cits = [s["citation_index"] for s in sources if s["role"].endswith("-observation")]
            if len(findings) == 0:
                return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Record finding 1", "citations": [obs_cits[0]],
                                                     "action": {"tool": "record_finding", "arguments": {"question_key": qs[0]["key"], "question_outcome": "supports",
                                                                "title": "Unchecked wp_ajax_acme_export_config", "severity": "high", "severity_basis": "Secret leak",
                                                                "impact": "Subscriber reads secret", "conditions": ["Logged in"], "reproduction": ["POST admin-ajax.php"], "remediation": "Add capability check"}}})
            if len(findings) == 1:
                return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Record candidate finding 2", "citations": [obs_cits[1]],
                                                     "action": {"tool": "record_finding", "arguments": {"question_key": qs[1]["key"], "question_outcome": "supports",
                                                                "title": "Suspected open diagnostics route", "severity": "high", "severity_basis": "Surface __return_true",
                                                                "impact": "Potential leak", "conditions": ["REST enabled"], "reproduction": ["GET /diagnostics"], "remediation": "Verify rest_pre_dispatch"}}})
            if not any(d.get("specialist") == "independent_verifier" for d in delegs):
                return step_response(wire["model"], {"schema_version": 1, "kind": "act", "thought": "Delegate independent verifier",
                                                     "action": {"tool": "delegate_independent_verifier", "arguments": {"explore": "Adversarially verify both candidate findings"}}})
            return step_response(wire["model"], {"schema_version": 1, "kind": "finish", "thought": "All findings verified", "summary": "Completed comprehensive red-team assessment with independent verification.", "citations": obs_cits})

        with database(tmp) as (dsn, _sql, _restart), cloud_fixture(tmp, respond=reply, request_mode=lambda _: "phase4", provider="deepseek") as (proxy, cert, _calls, _release):
            binary, settings, tokens = environment(tmp, dsn, binary)
            blobs = tmp / "blobs"; blobs.mkdir(mode=0o700)
            settings.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(reg), AEGIS_BLOB_DIR=str(blobs),
                            AEGIS_WORKERS="4", AEGIS_CLOUD_PROVIDER_FILE=str(cloud), DEEPSEEK_API_KEY=FIXTURE_KEY,
                            HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
            with service(binary, settings) as base:
                api = Client(base, tokens)
                typed = Client(base.replace("/v1/projects", "/v2/projects"), tokens)
                project, _ = prepare_commissions(api, reader, deployment, prompt_version=5)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
                manifests = {}
                for role in ("coord", "source_static", "independent_verifier"):
                    cfg = dict(base_cfg, provider="deepseek", model="deepseek-flash", budget=262144,
                               goal="Phase 4 red-team mission", system=f"You are {role}.", reasoning_effort="max")
                    must(api, "owner", "POST", project + "/agent-configs", {"profile": "p4-" + role, "config": cfg}, 201)
                    manifests[role] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": "p4-" + role, "version": 1, "request_key": "p4-m-" + role,
                        "contract_version": 2, "result_profile": "research-step",
                        "provider_protocol": deployment["protocol"], "prompt_profile_version": 5,
                    }, 201)
                defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "p4-wf", "request_key": "p4-wf-key",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                brief = "Comprehensive Phase 4 Red-Team Assessment with independent verifier."
                obj = must(api, "editor", "POST", project + "/materials", {"name": "P4 Brief", "body": brief}, 201)
                goal_art = upload(api, project, int(obj["id"]), "goal-source", "goal.txt", brief.encode())
                goal = node(api, project, int(goal_art["id"]), "goal", "p4-goal", brief)
                snap = freeze(typed, project, [pin("material", int(obj["id"]), "objective", brief.encode())])
                zip_art = upload(api, project, int(obj["id"]), "source_archive", "plugins.zip", make_phase4_archive())
                prog = upload(api, project, int(obj["id"]), "program", "material-read", reader.read_bytes())
                proto = upload(api, project, int(obj["id"]), "protocol", "material-read-proto",
                               (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
                plan = {
                    "request_key": "p4-run-1", "purpose": brief,
                    "goal_id": int(goal["id"]), "goal_version": 1, "manifest_id": int(manifests["coord"]["id"]), "manifest_version": 1,
                    "definition_id": int(defn["id"]), "definition_version": 1, "initial_snapshot_id": int(snap["id"]),
                    "result_profile": "research-step", "research_state_version": 3,
                    "question_sources_contract": "fixed-source-questions@1", "findings_contract": "finding-assessment@2",
                    "control_inputs_contract": "fixed-control-inputs@1", "correction_contract": "research-step-correction@1",
                    "delegation_contract": "specialist-delegation@1", "parallel_delegation_contract": "parallel-delegation@1",
                    "max_concurrent_delegations": 4, "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
                    "mission": {"mode": "comprehensive_redteam", "target_modules": ["plugins/acme-editorial-notes", "plugins/acme-audit-gateway"], "require_verifier": True},
                    "budget": {"max_model_calls": 32, "max_executions": 10, "wall_seconds": 300},
                    "max_model_calls": 32, "max_executions": 10, "wall_seconds": 300,
                    "coordinator_controls": [],
                    "tools": [{
                        "control": "read_source", "tool": "material-read", "version": "r1@1",
                        "inputs": [prog, proto, dict(zip_art, role="target")],
                        "material_query": {"contract": "material-query@1", "archive": zip_art},
                    }],
                    "specialists": [
                        {"name": "source_static", "description": "Static code auditor", "manifest_id": int(manifests["source_static"]["id"]), "manifest_version": 1,
                         "controls": ["read_source"], "max_model_calls": 8, "max_executions": 4},
                        {"name": "independent_verifier", "description": "Independent adversarial verifier", "manifest_id": int(manifests["independent_verifier"]["id"]), "manifest_version": 1,
                         "controls": ["read_source"], "max_model_calls": 6, "max_executions": 2},
                    ],
                }
                started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                final = wait_terminal(api, project, started["id"])
                assert final["state"] == "finished", final
                assert st["saw_mission"], "Coordinator did not receive comprehensive_redteam + verifier mission guidance"
                assert st["s1_bad_arg"] and st["s2_invalid"], "parallel-slot 1-shot retries were not exercised"
                assert all(d["state"] == "returned" for d in final["delegations"]), final["delegations"]
                assert len(final.get("finding_verifications") or []) == 2, final.get("finding_verifications")
                report = must(api, "editor", "GET", f"{project}/research-checks/{started['id']}/redteam-report")
                assert report["contract"] == "aegis-redteam-report@1", report
                s = report["executive_summary"]
                assert s["total_findings"] == 2 and s["confirmed_findings"] == 1 and s["refuted_findings"] == 1 and s["unverified_findings"] == 0, s
                assert "AEGIS Red-Team Assessment Report" in report["report_markdown"] and "refuted" in report["report_markdown"]
                print(json.dumps({"status": "PASS", "run_state": final["state"], "slot_retries_recovered": 2,
                                  "summary": s, "asset_nodes": report["attack_surface"]["asset_nodes"]}, ensure_ascii=False))


if __name__ == "__main__":
    main()
