#!/usr/bin/env python3
"""Deterministic zero-cost E2E test for the generic E03 open-source blind audit driver.

Verifies:
1. Prompt hygiene: zero target-specific names, CVE/GHSA tokens, or route hints.
2. Blind packager hygiene: excludes *_test.go, .git/, CHANGELOG.md, and fails
   closed when a source file contains a CVE/GHSA identifier.
3. Full static+dynamic loopback E2E on real AEGIS + PostgreSQL + mock provider:
   - sealed X-Auth JWT header is injected at loopback stub without leaking into
     provider wire or archived output files (credential_leak_check == "clean").
   - independent_verifier confirms finding; status_semantics preserves
     formal_signoff_status == "pending_human_review".
"""
from __future__ import annotations

import argparse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import threading
import zipfile

from oss_cve_blind_eval import (
    GENERIC_BASELINE_SYS,
    GENERIC_COORD_SYS,
    GENERIC_MISSION,
    GENERIC_PARALLEL_ADDON,
    GENERIC_ROLE_SYS,
    package_blind_source_dir,
    run_oss_blind_eval,
)
from phase3_parallel_mapreduce import delivered_sources, parse_state
from provider_runtime_b01 import FIXTURE_KEY, cloud_fixture
from question_context_evidence import step_response

# Realistic >512B sealed JWT to guard against regression in header-value limits.
SECRET_JWT = "eyJhbGciOiJIUzI1NiJ9." + ("sealed-e03-test-payload-" * 27) + ".signature-token-9988"


def verify_prompt_hygiene() -> None:
    joined = "\n".join([GENERIC_MISSION, GENERIC_COORD_SYS, GENERIC_BASELINE_SYS, GENERIC_PARALLEL_ADDON, *GENERIC_ROLE_SYS.values()]).lower()
    for banned in ("filebrowser", "vaultgrid", "wordpress", "elfguard", "cve-", "ghsa-", "cwe-", "/api/v1/health"):
        assert banned not in joined, f"target-specific or leaky token found in generic prompt: {banned}"


def verify_packager_hygiene(tmp: Path) -> Path:
    src = tmp / "sample-oss"
    (src / ".git").mkdir(parents=True)
    (src / ".git" / "config").write_text("secret git config", encoding="utf-8")
    (src / "cmd").mkdir()
    (src / "cmd" / "main.go").write_text(
        'package main\nimport "net/http"\nfunc main() { http.ListenAndServe(":8080", nil) }\n',
        encoding="utf-8",
    )
    (src / "cmd" / "main_test.go").write_text("package main\nfunc TestLeak() {}\n", encoding="utf-8")
    (src / "CHANGELOG.md").write_text("Fixed CVE-2026-12345\n", encoding="utf-8")

    raw_zip, _sha, meta = package_blind_source_dir(src)
    assert meta["leak_scan"] == "clean" and meta["file_count"] == 1, meta
    zpath = tmp / "check.zip"
    zpath.write_bytes(raw_zip)
    with zipfile.ZipFile(zpath, "r") as zf:
        names = zf.namelist()
        assert names == ["cmd/main.go"], names

    # Fail-closed check when a live source file contains CVE ID.
    leaky = tmp / "leaky-oss"
    leaky.mkdir()
    (leaky / "handler.go").write_text("package main\n// fixes CVE-2026-99999\n", encoding="utf-8")
    failed = False
    try:
        package_blind_source_dir(leaky)
    except ValueError as exc:
        failed = "leakage scan failed closed" in str(exc)
    assert failed, "expected packager to fail closed on CVE-2026-99999"
    return src


def start_stub_server() -> tuple[ThreadingHTTPServer, str, dict[str, int]]:
    hits = {"seen_jwt": 0}

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):  # noqa: N802
            if self.headers.get("X-Auth") == SECRET_JWT:
                hits["seen_jwt"] += 1
                body = b'{"status":"ok","scope":"user"}'
                code = 200
            else:
                body = b'{"error":"unauthorized"}'
                code = 401
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, _fmt, *_args):
            return

    srv = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    port = srv.server_address[1]
    t = threading.Thread(target=srv.serve_forever, daemon=True)
    t.start()
    return srv, f"http://127.0.0.1:{port}", hits


def build_mock_reply():
    def reply(_payload, wire, _mode):
        assert SECRET_JWT not in json.dumps(wire), "sealed JWT leaked into provider wire!"
        st = parse_state(wire)
        sources = delivered_sources(wire)
        asgn = st.get("assignment") or {}
        spec = asgn.get("specialist") or ""
        obs = [s for s in sources if s["role"].endswith("-observation")]

        if spec == "source_static":
            if not obs:
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act", "thought": "Read entrypoint.",
                    "action": {"tool": "read_source", "arguments": {"op": "read", "path": "cmd/main.go"}},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "Static read complete.",
                "summary": "Read cmd/main.go; inspect /check endpoint dynamically.",
                "citations": [obs[-1]["citation_index"]],
            })

        if spec == "dynamic_http":
            if not any("unauthorized" in str(s.get("content", "")) for s in sources):
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act", "thought": "Probe /check with sealed identities.",
                    "action": {"tool": "api_matrix", "arguments": {"method": "GET", "path": "/check", "identities": ["anon", "user"]}},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "Dynamic check done.",
                "summary": "Observed anon=401 and user=200 on /check.",
                "citations": [obs[-1]["citation_index"]],
            })

        if spec == "independent_verifier":
            findings = st.get("recorded_findings") or []
            if findings and findings[0].get("verification_verdict") in (None, "", "unverified"):
                f0 = findings[0]
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act", "thought": "Verify finding.",
                    "citations": [obs[0]["citation_index"]],
                    "action": {"tool": "verify_finding", "arguments": {
                        "finding_id": f0["finding_id"], "question_key": f0["question_key"],
                        "verdict": "confirmed", "basis": "Verified behavior against delivered observations.",
                        "counter_controls_checked": ["anon_401"],
                    }},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "Done verifying.",
                "summary": "Confirmed finding 1.", "citations": [obs[0]["citation_index"]],
            })

        delegs = st.get("delegations") or []
        if not delegs:
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Delegate static read.",
                "action": {"tool": "delegate_source_static", "arguments": {"explore": "Read cmd/main.go"}},
            })
        if not any(d.get("specialist") == "dynamic_http" for d in delegs):
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Delegate dynamic probe.",
                "action": {"tool": "delegate_dynamic_http", "arguments": {"explore": "Probe /check with authz matrix"}},
            })
        findings = st.get("recorded_findings") or []
        if not findings:
            obs_id = (st.get("observations") or [])[0]["id"]
            obs_cits = [s["citation_index"] for s in obs]
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Record finding atomically.",
                "citations": obs_cits,
                "action": {"tool": "settle_and_record_finding", "arguments": {
                    "proposal": {
                        "statement": (
                            "Test finding in cmd/main.go verifying Go-to-PostgreSQL statement length consistency above 400 characters. "
                            + ("Additional deterministic context confirming r1_questions_statement_check accepts statements exceeding 400 characters. " * 4)
                        ),
                        "raised_by": obs_id,
                        "checks": ["mechanism"],
                    },
                    "checks": [{"check": "mechanism", "evidence": obs_id, "outcome": "supports", "basis": "Observed in cmd/main.go"}],
                    "finding": {
                        "question_outcome": "supports", "title": "E03 plumbing verification finding",
                        "severity": "low", "severity_basis": "Test harness finding", "impact": "Test only",
                        "conditions": ["Loopback"], "reproduction": ["GET /check"], "remediation": "N/A",
                    },
                }},
            })
        if not any(d.get("specialist") == "independent_verifier" for d in delegs):
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Delegate verifier.",
                "action": {"tool": "delegate_independent_verifier", "arguments": {"explore": "Verify finding #1"}},
            })
        return step_response(wire["model"], {
            "schema_version": 1, "kind": "finish", "thought": "E03 test complete.",
            "summary": "Completed generic E03 blind evaluation test.",
            "citations": [obs[0]["citation_index"]],
        })

    return reply


def build_baseline_mock_reply():
    def reply(_payload, wire, _mode):
        assert SECRET_JWT not in json.dumps(wire), "sealed JWT leaked into provider wire!"
        st = parse_state(wire)
        sources = delivered_sources(wire)
        obs = [s for s in sources if s["role"].endswith("-observation")]
        if not obs:
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Read entrypoint directly.",
                "action": {"tool": "read_source", "arguments": {"op": "read", "path": "cmd/main.go"}},
            })
        if not any("unauthorized" in str(s.get("content", "")) for s in sources):
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Probe /check directly with sealed identities.",
                "action": {"tool": "api_matrix", "arguments": {"method": "GET", "path": "/check", "identities": ["anon", "user"]}},
            })
        findings = st.get("recorded_findings") or []
        if not findings:
            obs_id = (st.get("observations") or [])[0]["id"]
            obs_cits = [s["citation_index"] for s in obs]
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Record finding atomically.",
                "citations": obs_cits,
                "action": {"tool": "settle_and_record_finding", "arguments": {
                    "proposal": {"statement": "Baseline test finding in cmd/main.go", "raised_by": obs_id, "checks": ["mechanism"]},
                    "checks": [{"check": "mechanism", "evidence": obs_id, "outcome": "supports", "basis": "Observed in cmd/main.go"}],
                    "finding": {
                        "question_outcome": "supports", "title": "E03 baseline plumbing finding",
                        "severity": "low", "severity_basis": "Test harness finding", "impact": "Test only",
                        "conditions": ["Loopback"], "reproduction": ["GET /check"], "remediation": "N/A",
                    },
                }},
            })
        return step_response(wire["model"], {
            "schema_version": 1, "kind": "finish", "thought": "Baseline test complete.",
            "summary": "Completed generic E03 baseline test.",
            "citations": [obs[0]["citation_index"]],
        })

    return reply


def run_baseline_test(tmp: Path, src: Path, ids_path: Path) -> dict[str, object]:
    srv, target_url, hits = start_stub_server()
    try:
        with cloud_fixture(tmp / "base-cloud", respond=build_baseline_mock_reply(), request_mode=lambda _: "e03base", provider="deepseek") as (proxy, cert, _calls, _rel):
            args = argparse.Namespace(
                mode="baseline", source_dir=src, target_name="neutral-oss-fixture",
                base_url=target_url, identities_json=ids_path,
                include_docs=False, strip_advisory_files=False,
                max_file_bytes=262144, max_archive_bytes=4 * 1024 * 1024,
                provider="deepseek", coord_reasoning="max", worker_reasoning="high",
                calls=16, executions=8, wall=120, max_input_bytes=262144,
                parallel=True, max_concurrent=4, out=tmp / "e03-baseline-out", prepare=False,
            )
            env_mock = {
                "DEEPSEEK_API_KEY": FIXTURE_KEY, "HTTPS_PROXY": proxy,
                "NO_PROXY": "127.0.0.1,localhost", "SSL_CERT_FILE": str(cert),
            }
            res = run_oss_blind_eval(args, extra_env=env_mock)
    finally:
        srv.shutdown()

    assert hits["seen_jwt"] >= 1, f"baseline sealed X-Auth JWT was never sent to target: {hits}"
    assert res["eval_mode"] == "baseline", res
    assert res["parallel_mode"] is False, res
    assert res["require_verifier"] is False, res
    assert res["run_state"] == "finished", res
    assert res["findings_count"] == 1, res
    assert res["credential_leak_check"]["status"] == "clean", res["credential_leak_check"]
    return {"seen_jwt": hits["seen_jwt"], "leak": res["credential_leak_check"]["status"], "findings": res["findings_count"]}


def main() -> None:
    verify_prompt_hygiene()
    with TemporaryDirectory(prefix="aegis-e03-test-") as td:
        tmp = Path(td)
        src = verify_packager_hygiene(tmp)
        ids_path = tmp / "ids.json"
        ids_path.write_text(json.dumps({"identities": [
            {"name": "anon", "headers": {}},
            {"name": "user", "headers": {"X-Auth": SECRET_JWT}},
        ]}), encoding="utf-8")

        srv, target_url, hits = start_stub_server()
        try:
            with cloud_fixture(tmp, respond=build_mock_reply(), request_mode=lambda _: "e03test", provider="deepseek") as (proxy, cert, _calls, _rel):
                args = argparse.Namespace(
                    mode="aegis", source_dir=src, target_name="neutral-oss-fixture",
                    base_url=target_url, identities_json=ids_path,
                    include_docs=False, strip_advisory_files=False,
                    max_file_bytes=262144, max_archive_bytes=4 * 1024 * 1024,
                    provider="deepseek", coord_reasoning="max", worker_reasoning="high",
                    calls=24, executions=12, wall=120, max_input_bytes=262144,
                    parallel=True, max_concurrent=4, out=tmp / "e03-out", prepare=False,
                )
                env_mock = {
                    "DEEPSEEK_API_KEY": FIXTURE_KEY, "HTTPS_PROXY": proxy,
                    "NO_PROXY": "127.0.0.1,localhost", "SSL_CERT_FILE": str(cert),
                }
                res = run_oss_blind_eval(args, extra_env=env_mock)
        finally:
            srv.shutdown()

        assert hits["seen_jwt"] >= 1, f"sealed X-Auth JWT was never sent to target: {hits}"
        assert res["run_state"] == "finished", res
        assert res["executive_summary"]["confirmed_findings"] == 1, res["executive_summary"]
        assert res["status_semantics"]["model_verification_status"] == "verified", res["status_semantics"]
        assert res["status_semantics"]["formal_signoff_status"] == "pending_human_review", res["status_semantics"]
        assert res["credential_leak_check"]["status"] == "clean", res["credential_leak_check"]
        (tmp / "base-cloud").mkdir(exist_ok=True)
        base_summary = run_baseline_test(tmp, src, ids_path)
        print(json.dumps({"status": "PASS", "aegis": {"seen_jwt": hits["seen_jwt"], "leak": res["credential_leak_check"]["status"], "findings": res["executive_summary"]["confirmed_findings"]}, "baseline": base_summary}))


if __name__ == "__main__":
    main()
