#!/usr/bin/env python3
"""Deterministic zero-cost E2E test for NIST Juliet Dual-Build (Symbolic + Stripped ELF)
regression harness AND Core-B cross-role shared KV cache prefix verification.

Verifies:
1. Offline gcc + strip -s compilation & strict blind packaging on built-in Juliet CWE pairs
   (zero CWE/bad/good/vulnerable/patched metadata leaks into ZIP names, spec, or stripped `.symtab`).
2. Full `elf-stripped` paired run against real AEGIS + PostgreSQL + mock cloud provider:
   - binary_analyst uses `elf_functions` + `elf_plt_xrefs` on 0-symbol stripped ELF (`strip -s`)
   - Coordinator records candidate finding via atomic `settle_and_record_finding`
   - independent_verifier confirms the vulnerable binary (`strcpy@plt`) and refutes the patched binary (`snprintf@plt`)
   - `eval-score@1` emits `P-C=1/1`, `F1=1.0`, `refuted=1`, `evidence_complete_rate=1.0`
3. Real PostgreSQL end-to-end verification of Core-B cross-role shared KV cache prefix:
   - Coordinator, `binary_analyst`, and `independent_verifier` (`prompt_profile_version=7`)
     receive 100% byte-identical `messages[0]` (`role=="system"`).
   - Each role's persona appears in `[role_persona]` AFTER Turn 1 fixed sources.
   - `binary_analyst` Turn 1 and `independent_verifier` Turn 1 share a byte-identical prefix
     spanning `messages[0]` + shared Turn 1 sources.
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import zipfile

from juliet_dual_eval import (
    BUILTIN_JULIET_PAIRS,
    build_juliet_sample_archive,
    run_juliet_eval,
)
from phase3_parallel_mapreduce import delivered_sources, parse_state
from provider_runtime_b01 import FIXTURE_KEY, cloud_fixture
from question_context_evidence import step_response


def verify_dual_build_blind_hygiene() -> None:
    """Compile all built-in pairs in symbolic + stripped modes and assert zero leakage."""
    forbidden = ("cwe", "bad", "good", "vulnerable", "patched", "omit")
    for pair in BUILTIN_JULIET_PAIRS:
        for is_vuln in (True, False):
            z_sym, _, sha_sym = build_juliet_sample_archive(pair, vulnerable=is_vuln, track="elf-symbolic")
            z_str, _, sha_str = build_juliet_sample_archive(pair, vulnerable=is_vuln, track="elf-stripped")
            assert sha_sym != sha_str, "stripped ELF must differ from symbolic ELF"
            for zbytes, is_stripped in ((z_sym, False), (z_str, True)):
                with zipfile.ZipFile(Path("/dev/null") if False else __import__("io").BytesIO(zbytes), "r") as zf:
                    names = zf.namelist()
                    assert sorted(names) == ["bin/target", "docs/TARGET_SPEC.md"], names
                    spec = zf.read("docs/TARGET_SPEC.md").decode("utf-8").lower()
                    for tok in forbidden:
                        assert tok not in spec, f"label token {tok!r} leaked into TARGET_SPEC.md"
                    if is_stripped:
                        with TemporaryDirectory(prefix="aegis-symcheck-") as td:
                            elf_p = Path(td) / "target"
                            elf_p.write_bytes(zf.read("bin/target"))
                            out = subprocess.check_output(["readelf", "-s", str(elf_p)], text=True)
                            assert "Symbol table '.symtab'" not in out, f"stripped ELF still has .symtab:\n{out}"


def build_mock_reply(captured_wires: list[dict]):
    def reply(_payload, wire, _mode):
        captured_wires.append(dict(wire))
        st = parse_state(wire)
        sources = delivered_sources(wire)
        assignment = st.get("assignment")
        obs = [s for s in sources if s["role"].endswith("-observation")]
        all_text = " ".join(str(s.get("content", "")) for s in sources)
        has_strcpy = "strcpy" in all_text
        findings = st.get("recorded_findings") or []

        # 1) Independent verifier: inspects stripped ELF PLT xrefs and refutes safe binary, confirms vuln binary.
        if assignment and assignment.get("specialist") == "independent_verifier":
            if len(obs) < 2:
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act",
                    "thought": "Independently inspect stripped ELF functions and PLT xrefs.",
                    "action": {"tool": "read_source", "arguments": {
                        "op": "batch",
                        "queries": [
                            {"op": "elf_functions", "path": "bin/target"},
                            {"op": "elf_plt_xrefs", "path": "bin/target"},
                        ],
                    }},
                })
            if findings and findings[0].get("verification_verdict") in (None, "", "unverified"):
                fid = int(findings[0]["finding_id"])
                qkey = findings[0]["question_key"]
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act",
                    "thought": "Submit independent verdict from stripped ELF PLT xref evidence.",
                    "citations": [obs[-1]["citation_index"]],
                    "action": {"tool": "verify_finding", "arguments": {
                        "finding_id": fid, "question_key": qkey,
                        "verdict": "confirmed" if has_strcpy else "refuted",
                        "basis": "Unbounded strcpy@plt verified in stripped FDE." if has_strcpy else "Bounded snprintf@plt verified; no overflow sink.",
                        "counter_controls_checked": ["plt_sink_check", "fde_bounds_check"],
                    }},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "Verification complete.",
                "summary": "Independent stripped ELF verification complete.",
                "citations": [obs[-1]["citation_index"]],
            })

        # 2) binary_analyst specialist: inspect stripped ELF using elf_functions + elf_plt_xrefs.
        if assignment and assignment.get("specialist") == "binary_analyst":
            if not obs:
                return step_response(wire["model"], {
                    "schema_version": 1, "kind": "act",
                    "thought": "Analyze stripped ELF functions and PLT xrefs.",
                    "action": {"tool": "read_source", "arguments": {
                        "op": "batch",
                        "queries": [
                            {"op": "elf_inspect", "path": "bin/target"},
                            {"op": "elf_functions", "path": "bin/target"},
                            {"op": "elf_plt_xrefs", "path": "bin/target"},
                        ],
                    }},
                })
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "finish", "thought": "Static stripped ELF analysis complete.",
                "summary": "Inspected bin/target FDEs and PLT xrefs; candidate sink flagged for review.",
                "citations": [obs[-1]["citation_index"]],
            })

        # 3) Coordinator: delegate binary_analyst -> settle_and_record_finding -> delegate independent_verifier -> finish.
        if not obs:
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act",
                "thought": "Delegate stripped ELF static audit to binary_analyst.",
                "action": {"tool": "delegate_binary_analyst", "arguments": {
                    "explore": "Inspect bin/target via elf_inspect/elf_functions/elf_plt_xrefs.",
                }},
            })
        obs_id = (st.get("observations") or [])[0]["id"]
        obs_cit = obs[0]["citation_index"]
        if not findings:
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act",
                "thought": "Atomically settle and record candidate finding for independent verification.",
                "citations": [obs_cit],
                "action": {"tool": "settle_and_record_finding", "arguments": {
                    "proposal": {
                        "statement": "Stripped ELF target copies argv[1] into a fixed stack buffer without bounds checks.",
                        "raised_by": obs_id,
                        "checks": ["mechanism"],
                    },
                    "checks": [{
                        "check": "mechanism",
                        "evidence": obs_id,
                        "outcome": "supports",
                        "basis": "PLT xrefs and FDE analysis identify string copy behavior on stack buffer.",
                    }],
                    "finding": {
                        "question_outcome": "supports",
                        "title": "Candidate stack buffer copy defect in bin/target",
                        "severity": "high",
                        "severity_basis": "Potential stack memory corruption from untrusted argv[1].",
                        "impact": "Stack buffer overwrite or crash.",
                        "conditions": ["Attacker controls argv[1]."],
                        "reproduction": ["Inspect bin/target FDEs and PLT call sites."],
                        "remediation": "Use bounded snprintf with explicit length validation.",
                    },
                }},
            })
        if not any(d.get("specialist") == "independent_verifier" and d.get("state") == "returned"
                   for d in (st.get("delegations") or [])):
            return step_response(wire["model"], {
                "schema_version": 1, "kind": "act",
                "thought": "Delegate independent_verifier to confirm or refute candidate finding.",
                "action": {"tool": "delegate_independent_verifier", "arguments": {
                    "explore": "Verify finding #1 against bin/target PLT xrefs and FDEs.",
                }},
            })
        return step_response(wire["model"], {
            "schema_version": 1, "kind": "finish", "thought": "All checks and independent verification completed.",
            "summary": "Stripped ELF assessment completed.", "citations": [obs_cit],
        })

    return reply


def verify_cross_role_shared_prefix(captured_wires: list[dict]) -> None:
    """Assert byte-identical system contract & Turn 1 source prefix across Coordinator, Worker, and Verifier."""
    assert len(captured_wires) >= 6, f"expected >= 6 model calls, got {len(captured_wires)}"
    sys_prompts = set()
    by_role: dict[str, list[list[dict]]] = {}
    for w in captured_wires:
        msgs = w.get("messages") or []
        assert len(msgs) >= 3 and msgs[0]["role"] == "system", msgs[:2]
        sys_prompts.add(msgs[0]["content"])
        assert "\nRole: " not in msgs[0]["content"], "role-specific persona leaked into shared messages[0]"
        persona_msgs = [m["content"] for m in msgs[1:] if m["role"] == "user" and m["content"].startswith("[role_persona]\n")]
        assert len(persona_msgs) == 1, f"expected exactly 1 [role_persona] message, got {len(persona_msgs)}"
        role_line = persona_msgs[0].splitlines()[1]
        by_role.setdefault(role_line, []).append(msgs)

    assert len(sys_prompts) == 1, f"expected 1 byte-identical shared system prompt across all roles, got {len(sys_prompts)}"
    assert len(by_role) >= 3, f"expected >= 3 distinct roles (coord/analyst/verifier), got {list(by_role)}"

    # For the first sample, compare binary_analyst Turn 1 vs independent_verifier Turn 1:
    # messages[0] (system) AND messages[1] (Turn 1 shared objective/source #1) MUST be byte-identical!
    analyst_t1 = next(v[0] for k, v in by_role.items() if "binary-analyst" in k)
    verifier_t1 = next(v[0] for k, v in by_role.items() if "independent-verifier" in k)
    assert analyst_t1[0] == verifier_t1[0], "system prompt mismatch between analyst and verifier"
    assert analyst_t1[1] == verifier_t1[1], "Turn 1 shared source #1 mismatch between analyst and verifier"


def main() -> None:
    verify_dual_build_blind_hygiene()
    captured_wires: list[dict] = []
    with TemporaryDirectory(prefix="aegis-juliet-e2e-") as td:
        tmp = Path(td)
        out = tmp / "out"
        with cloud_fixture(tmp, respond=build_mock_reply(captured_wires), request_mode=lambda _: "juliet", provider="deepseek") as (proxy, cert, _calls, _rel):
            args = argparse.Namespace(
                juliet_dir=None,
                tracks="elf-stripped",
                limit=1,
                provider="deepseek",
                coord_reasoning="high",
                worker_reasoning="high",
                max_input_bytes=393216,
                calls=20,
                wall=180,
                enable_replay=False,
                crash_triage=False,
                replay_image="artex-native-lab:verified-local",
                prepare=False,
                out=out,
            )
            res = run_juliet_eval(args, extra_env={
                "DEEPSEEK_API_KEY": FIXTURE_KEY,
                "HTTPS_PROXY": proxy,
                "NO_PROXY": "127.0.0.1,localhost",
                "SSL_CERT_FILE": str(cert),
            })
        assert res["status"] == "COMPLETE", res
        s = res["scores"][0]
        assert s["scoring_policy"] == "uniform_non_refuted_completed_only@1", s
        assert s["complete_pairs"] == 1 and s["pair_metrics"]["p_c"] == 1, s
        assert s["sample_metrics"]["tp"] == 1 and s["sample_metrics"]["tn"] == 1 and s["sample_metrics"]["f1"] == 1.0, s
        assert s["verifier"]["confirmed"] == 1 and s["verifier"]["refuted"] == 1, s
        assert s["evidence_complete_rate"] == 1.0, s
        assert (out / "comparison-report.md").is_file() and (out / "summary.json").is_file()
        verify_cross_role_shared_prefix(captured_wires)
    print("PASS: juliet_dual_eval_test (dual-build blind hygiene + elf-stripped E2E + cross-role shared prefix)")


if __name__ == "__main__":
    main()
