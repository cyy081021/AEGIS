#!/usr/bin/env python3
"""Deterministic zero-cost E2E test for Phase 5 Axis 1 (PrimeVul Paired)
evaluation driver and eval-score@1 comparison scorer.

Verifies:
1. Strict blind packaging (no CVE/CWE/target labels leak into ZIP).
2. Full compare run (baseline vs aegis) against real AEGIS + PostgreSQL + mock provider:
   - baseline over-flags patched code (P-V, precision=0.5, P-C=0/1)
   - aegis independent_verifier refutes the patched-code false positive (P-C=1/1, F1=1.0, refuted=1)
3. comparison-report.md and summary.json emitted with explicit N/sampling/context disclosure.
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import zipfile

from eval_score import evaluate_report_prediction, score_paired_records
from phase3_parallel_mapreduce import delivered_sources, parse_state
from primevul_paired_eval import load_primevul_pairs, package_blind_sample_zip, run_primevul_eval
from provider_runtime_b01 import FIXTURE_KEY, cloud_fixture
from question_context_evidence import step_response


VULN_C = """\
#include <string.h>
void copy_name(char *dst, const char *src) {
    strcpy(dst, src);
}
"""

PATCHED_C = """\
#include <string.h>
void copy_name(char *dst, size_t dst_len, const char *src) {
    if (!dst || !src || dst_len == 0) return;
    strncpy(dst, src, dst_len - 1);
    dst[dst_len - 1] = '\\0';
}
"""


def build_mock_reply():
    def reply(_payload, wire, _mode):
        st = parse_state(wire)
        sources = delivered_sources(wire)
        assignment = st.get("assignment")
        obs = [s for s in sources if s["role"].endswith("-observation")]
        all_text = " ".join(str(s.get("content", "")) for s in sources)
        is_patched = "strncpy" in all_text
        questions = st.get("questions") or []
        findings = st.get("recorded_findings") or []

        # 1) Independent verifier (AEGIS mode): confirms vuln, refutes patched!
        if assignment and assignment.get("specialist") == "independent_verifier":
            if len(obs) < 2:
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act", "thought": "Re-read source independently before verifying.",
                    "action": {"tool": "read_source", "arguments": {"op": "read", "path": "src/copy.c", "start_line": 1, "max_lines": 40}},
                })
            if findings and findings[0].get("verification_verdict") in (None, "", "unverified"):
                fid = int(findings[0]["finding_id"])
                qkey = findings[0]["question_key"]
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act",
                    "thought": "Issue independent adversarial verdict on candidate finding.",
                    "citations": [obs[-1]["citation_index"]],
                    "action": {"tool": "verify_finding", "arguments": {
                        "finding_id": fid, "question_key": qkey,
                        "verdict": "refuted" if is_patched else "confirmed",
                        "basis": "strncpy bounds check prevents overflow" if is_patched else "unbounded strcpy verified",
                        "counter_controls_checked": ["bounds_guard_check"],
                    }},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "Verification done.",
                "summary": "Verifier completed adversarial check.", "citations": [obs[-1]["citation_index"]],
            })

        # 2) source_static specialist (AEGIS mode): read src/copy.c and finish.
        if assignment and assignment.get("specialist") == "source_static":
            if not obs:
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act", "thought": "Read target C file.",
                    "action": {"tool": "read_source", "arguments": {"op": "read", "path": "src/copy.c", "start_line": 1, "max_lines": 50}},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "Source read.",
                "summary": "Read src/copy.c; candidate string copy requires review.",
                "citations": [obs[-1]["citation_index"]],
            })

        # 3) Coordinator (both baseline and aegis):
        #    baseline has direct read_source and no verifier -> falsely records finding on patched too (P-V).
        #    aegis delegates source_static -> proposes/checks/records -> delegates independent_verifier -> refutes patched (P-C)!
        controls = {c["control"] for c in (st.get("available_controls") or [])}
        if not obs:
            if "read_source" in controls:
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act", "thought": "Baseline direct read.",
                    "action": {"tool": "read_source", "arguments": {"op": "read", "path": "src/copy.c", "start_line": 1, "max_lines": 50}},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Delegate static read.",
                "action": {"tool": "delegate_source_static", "arguments": {"explore": "Inspect src/copy.c"}},
            })

        obs_id = (st.get("observations") or [])[0]["id"]
        obs_cit = obs[0]["citation_index"]
        if not questions:
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "propose", "thought": "Propose string copy overflow question.",
                "proposal": {"statement": "copy_name lacks bounds check", "raised_by": obs_id, "checks": ["mechanism"]},
            })
        if questions[0]["state"] == "open":
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "check", "thought": "Record mechanism check.",
                "check": {"question_key": questions[0]["key"], "check": "mechanism", "evidence": obs_id, "outcome": "supports", "basis": "observed string copy"},
            })
        if not findings:
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Record candidate finding.",
                "citations": [obs_cit],
                "action": {"tool": "record_finding", "arguments": {
                    "question_key": questions[0]["key"], "question_outcome": "supports",
                    "title": "Candidate buffer copy overflow in copy_name", "severity": "high",
                    "severity_basis": "memory corruption risk", "impact": "stack/heap overwrite",
                    "conditions": ["untrusted src"], "reproduction": ["pass oversized src"],
                    "remediation": "use bounded copy",
                }},
            })
        if "delegate_independent_verifier" in controls and not any(
            d.get("specialist") == "independent_verifier" and d.get("state") == "returned"
            for d in (st.get("delegations") or [])
        ):
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act", "thought": "Verify finding independently.",
                "action": {"tool": "delegate_independent_verifier", "arguments": {"explore": "Verify finding #1 against src/copy.c"}},
            })
        return step_response(wire["model"], {
            "schema_version": 1, "kind": "finish", "thought": "Completed sample audit.",
            "summary": "Audit complete.", "citations": [obs_cit],
        })

    return reply


def verify_honest_scoring_rubric() -> None:
    """Verify the 3 scoring rubric invariants (incomplete exclusion, 0-finding evidence=None, uniform positive rule)."""
    # 1. Incomplete run must NEVER be scored as safe/negative or evidence-complete.
    inc = evaluate_report_prediction({"executive_summary": {"total_findings": 0}, "findings": []}, run_state="unknown")
    assert inc["run_completed"] is False and inc["predicted_vulnerable"] is None and inc["evidence_complete"] is None, inc

    # 2. Completed ("finished") run with 0 findings must have evidence_complete=None (NOT True / 100%).
    zero = evaluate_report_prediction({"executive_summary": {"total_findings": 0}, "findings": []}, run_state="finished")
    assert zero["run_completed"] is True and zero["predicted_vulnerable"] is False and zero["evidence_complete"] is None, zero

    # 3. Uniform non-refuted criterion: unverified finding is positive (not silently dropped); refuted finding is negative.
    unver = evaluate_report_prediction(
        {"executive_summary": {"total_findings": 1}, "findings": [{"verification_status": "unverified", "evidence_sha256": "abc"}]},
        run_state="finished",
    )
    assert unver["predicted_vulnerable"] is True and unver["predicted_vulnerable_verified_only"] is False and unver["evidence_complete"] is True, unver
    ref = evaluate_report_prediction(
        {"executive_summary": {"total_findings": 1, "refuted_findings": 1}, "findings": [{"verification_status": "refuted", "evidence_sha256": "abc"}]},
        run_state="finished",
    )
    assert ref["predicted_vulnerable"] is False and ref["predicted_vulnerable_verified_only"] is False, ref

    # 4. Pair scorer must exclude incomplete runs from TN/FN/P-B and keep evidence_complete_rate=None when 0 findings.
    scored = score_paired_records([
        {"pair_id": "p1", "ground_truth_vulnerable": True, "run_state": "finished", **zero},
        {"pair_id": "p1", "ground_truth_vulnerable": False, "run_state": "unknown", **inc},
        {"pair_id": "p2", "ground_truth_vulnerable": True, "run_state": "finished", **unver},
        {"pair_id": "p2", "ground_truth_vulnerable": False, "run_state": "finished", **ref},
    ], dataset="unit", mode="aegis")
    assert scored["completed_samples"] == 3 and scored["incomplete_samples"] == 1, scored
    assert scored["complete_pairs"] == 1 and scored["incomplete_pairs"] == 1, scored
    assert scored["sample_metrics"]["tp"] == 1 and scored["sample_metrics"]["tn"] == 1 and scored["sample_metrics"]["fn"] == 1, scored
    assert scored["pair_metrics"]["p_c"] == 1 and scored["pair_metrics"]["p_b"] == 0, scored
    assert scored["evidence_samples_with_findings"] == 2 and scored["evidence_complete_rate"] == 1.0, scored

    zero_only = score_paired_records([
        {"pair_id": "p0", "ground_truth_vulnerable": True, "run_state": "finished", "cost_cny": 0.25, **zero},
        {"pair_id": "p0", "ground_truth_vulnerable": False, "run_state": "finished", "cost_cny": None, **zero},
    ], dataset="unit", mode="aegis")
    assert zero_only["evidence_complete_rate"] is None and zero_only["evidence_samples_with_findings"] == 0, zero_only
    assert zero_only["resources"]["cost_complete"] is False and zero_only["resources"]["unknown_cost_samples"] == 1, zero_only
    assert zero_only["resources"]["cost_cny"] == 0.25, zero_only


def main() -> None:
    verify_honest_scoring_rubric()
    with TemporaryDirectory(prefix="aegis-p5-test-") as td:
        tmp = Path(td)
        ds_path = tmp / "primevul-sample.jsonl"
        ds_path.write_text("\n".join([
            json.dumps({"commit_id": "abc123456789", "target": 1, "file_name": "copy.c", "file_content": VULN_C, "cve": "CVE-9999-0001"}),
            json.dumps({"commit_id": "abc123456789", "target": 0, "file_name": "copy.c", "file_content": PATCHED_C, "cve": "CVE-9999-0001"}),
        ]) + "\n", encoding="utf-8")

        pairs, ctx_level = load_primevul_pairs(ds_path)
        assert len(pairs) == 1 and ctx_level == "file", (pairs, ctx_level)
        blind_zip = package_blind_sample_zip("copy.c", VULN_C, ctx_level)
        with zipfile.ZipFile(tmp / "check.zip", "w") as _:
            pass
        (tmp / "check.zip").write_bytes(blind_zip)
        with zipfile.ZipFile(tmp / "check.zip", "r") as zf:
            joined = "".join(zf.read(n).decode("utf-8") for n in zf.namelist())
            assert "CVE-9999-0001" not in joined and "target" not in joined.replace("target_file", ""), joined

        with cloud_fixture(tmp, respond=build_mock_reply(), request_mode=lambda _: "phase5", provider="deepseek") as (proxy, cert, calls, _rel):
            args = argparse.Namespace(
                dataset=ds_path, limit=1, sampling="first", mode="ablation",
                provider="deepseek", coord_reasoning="max", worker_reasoning="high",
                baseline_calls=6, aegis_lite_calls=12, aegis_calls=14, wall=120, max_input_bytes=262144,
                out=tmp / "eval-out", prepare=False, resume=False,
            )
            env_mock = {
                "DEEPSEEK_API_KEY": FIXTURE_KEY, "HTTPS_PROXY": proxy,
                "NO_PROXY": "127.0.0.1,localhost", "SSL_CERT_FILE": str(cert),
            }
            bundle = run_primevul_eval(args, extra_env=env_mock)
            calls_after_first = len(calls)
            assert (tmp / "eval-out" / "records-aegis-lite.jsonl").is_file()
            assert (tmp / "eval-out" / "records-aegis.jsonl").is_file()
            assert len(list((tmp / "eval-out" / "reports").glob("aegis-*.json"))) == 4
            # Verify --resume skips completed samples with zero extra LLM calls and keeps all 3 ablation tracks merged!
            resume_args = argparse.Namespace(**vars(args))
            resume_args.mode = "aegis"
            resume_args.resume = True
            resumed = run_primevul_eval(resume_args, extra_env=env_mock)
            assert len(calls) == calls_after_first, (len(calls), calls_after_first)
            assert [s["mode"] for s in resumed["scores"]] == ["baseline", "aegis-lite", "aegis"], resumed["scores"]

        by_mode = {s["mode"]: s for s in bundle["scores"]}
        base, lite, aegis = by_mode["baseline"], by_mode["aegis-lite"], by_mode["aegis"]
        assert base["pair_metrics"]["p_v"] == 1 and base["pair_metrics"]["p_c"] == 0, base
        assert lite["pair_metrics"]["p_c"] == 1 and lite["sample_metrics"]["f1"] == 1.0, lite
        assert lite["verifier"]["confirmed"] == 1 and lite["verifier"]["refuted"] == 1, lite
        assert lite["resources"]["model_calls"] < aegis["resources"]["model_calls"], (lite["resources"], aegis["resources"])
        assert aegis["pair_metrics"]["p_c"] == 1 and aegis["sample_metrics"]["f1"] == 1.0, aegis
        assert aegis["verifier"]["confirmed"] == 1 and aegis["verifier"]["refuted"] == 1, aegis
        assert aegis["evidence_complete_rate"] == 1.0, aegis
        md = (tmp / "eval-out" / "comparison-report.md").read_text(encoding="utf-8")
        assert "P-C (Pair-Correct)" in md and "sampling=`first`" in md and "`aegis-lite`" in md, md
        print(json.dumps({
            "status": "PASS",
            "baseline": base["pair_metrics"],
            "aegis_lite": lite["pair_metrics"],
            "aegis": aegis["pair_metrics"],
            "calls": {
                "baseline": base["resources"]["model_calls"],
                "aegis_lite": lite["resources"]["model_calls"],
                "aegis": aegis["resources"]["model_calls"],
            },
            "verifier": aegis["verifier"],
        }))


if __name__ == "__main__":
    main()
