#!/usr/bin/env python3
"""Lightweight unified scorer (eval-score@1) for AEGIS Axis 1 (PrimeVul Paired)
and Axis 2 (end-to-end static+dynamic red-team archives).

Strictly discloses sample count N, sampling rule, context granularity, and
separates static pair-wise discrimination from end-to-end red-team results.
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path
from typing import Any


def _safe_div(num: float, den: float) -> float:
    return round(num / den, 4) if den > 0 else 0.0


def score_paired_records(
    records: list[dict[str, Any]],
    *,
    dataset: str,
    mode: str,
    sampling_rule: str = "unspecified",
    context_level: str = "unknown",
) -> dict[str, Any]:
    """Compute PrimeVul pair-wise (P-C/P-V/P-B/P-R) and sample-level metrics.

    Each record requires: pair_id, ground_truth_vulnerable (bool),
    predicted_vulnerable (bool). Optional: verifier_verdicts (list[str]),
    evidence_complete (bool), cost_cny (float), wall_seconds (float),
    input_tokens (int), cache_hit_tokens (int), model_calls (int).
    """
    tp = fp = tn = fn = 0
    ver_confirmed = ver_refuted = ver_downgraded = 0
    ev_total = ev_complete = 0
    tot_cost = tot_wall = 0.0
    tot_in = tot_hit = tot_calls = 0
    pairs: dict[str, dict[bool, bool]] = {}

    for rec in records:
        gt = bool(rec["ground_truth_vulnerable"])
        pred = bool(rec["predicted_vulnerable"])
        if gt and pred:
            tp += 1
        elif not gt and pred:
            fp += 1
        elif not gt and not pred:
            tn += 1
        else:
            fn += 1

        pid = str(rec.get("pair_id") or "")
        if pid:
            pairs.setdefault(pid, {})[gt] = pred

        for v in rec.get("verifier_verdicts") or []:
            if v == "confirmed":
                ver_confirmed += 1
            elif v == "refuted":
                ver_refuted += 1
            elif v == "downgraded":
                ver_downgraded += 1
        if "evidence_complete" in rec:
            ev_total += 1
            if rec["evidence_complete"]:
                ev_complete += 1
        tot_cost += float(rec.get("cost_cny") or 0.0)
        tot_wall += float(rec.get("wall_seconds") or 0.0)
        tot_in += int(rec.get("input_tokens") or 0)
        tot_hit += int(rec.get("cache_hit_tokens") or 0)
        tot_calls += int(rec.get("model_calls") or 0)

    p_c = p_v = p_b = p_r = 0
    complete_pairs = 0
    for outcomes in pairs.values():
        if True in outcomes and False in outcomes:
            complete_pairs += 1
            vuln_pred, safe_pred = outcomes[True], outcomes[False]
            if vuln_pred and not safe_pred:
                p_c += 1
            elif vuln_pred and safe_pred:
                p_v += 1
            elif not vuln_pred and not safe_pred:
                p_b += 1
            else:
                p_r += 1

    precision = _safe_div(tp, tp + fp)
    recall = _safe_div(tp, tp + fn)
    f1 = _safe_div(2 * precision * recall, precision + recall)
    return {
        "contract": "eval-score@1",
        "axis": "axis1_static_paired",
        "dataset": dataset,
        "mode": mode,
        "sample_count": len(records),
        "complete_pairs": complete_pairs,
        "sampling_rule": sampling_rule,
        "context_level": context_level,
        "caveat": "Small-N smoke check; do not generalize without larger N." if complete_pairs < 50 else "",
        "sample_metrics": {
            "tp": tp, "fp": fp, "tn": tn, "fn": fn,
            "precision": precision, "recall": recall, "f1": f1,
            "fpr": _safe_div(fp, fp + tn),
        },
        "pair_metrics": {
            "p_c": p_c, "p_v": p_v, "p_b": p_b, "p_r": p_r,
            "p_c_rate": _safe_div(p_c, complete_pairs),
            "p_v_rate": _safe_div(p_v, complete_pairs),
            "p_b_rate": _safe_div(p_b, complete_pairs),
            "p_r_rate": _safe_div(p_r, complete_pairs),
        },
        "verifier": {"confirmed": ver_confirmed, "refuted": ver_refuted, "downgraded": ver_downgraded},
        "evidence_complete_rate": _safe_div(ev_complete, ev_total) if ev_total else None,
        "resources": {
            "model_calls": tot_calls,
            "input_tokens": tot_in,
            "cache_hit_tokens": tot_hit,
            "cache_hit_rate": _safe_div(tot_hit, tot_in),
            "cost_cny": round(tot_cost, 4),
            "wall_seconds": round(tot_wall, 2),
        },
    }


def render_comparison_markdown(scores: list[dict[str, Any]]) -> str:
    lines = [
        "# AEGIS Axis 1 Static Paired Evaluation Report (`eval-score@1`)",
        "",
        "| Mode | Dataset | Pairs (N) | Context | P-C (Pair-Correct) | P-V (Both-Vuln) | P-B (Both-Safe) | Precision | Recall | F1 | Verifier Refuted | Evidence% | Cost (CNY) | Wall (s) |",
        "| :--- | :--- | ---: | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |",
    ]
    for s in scores:
        sm, pm, res = s["sample_metrics"], s["pair_metrics"], s["resources"]
        ev = f"{s['evidence_complete_rate']*100:.0f}%" if s.get("evidence_complete_rate") is not None else "n/a"
        lines.append(
            f"| `{s['mode']}` | {s['dataset']} | {s['complete_pairs']} ({s['sample_count']}) | `{s['context_level']}` "
            f"| {pm['p_c']}/{s['complete_pairs']} ({pm['p_c_rate']*100:.1f}%) "
            f"| {pm['p_v']} | {pm['p_b']} "
            f"| {sm['precision']*100:.1f}% | {sm['recall']*100:.1f}% | {sm['f1']*100:.1f}% "
            f"| {s['verifier']['refuted']} | {ev} | {res['cost_cny']:.4f} | {res['wall_seconds']:.1f} |"
        )
    notes = sorted({f"- `{s['mode']}` sampling=`{s['sampling_rule']}` {s.get('caveat','')}".strip() for s in scores})
    return "\n".join(lines + ["", "## Disclosure", *notes, ""])


def score_axis2_archive(archive_dir: Path) -> dict[str, Any]:
    """Offline zero-cost scorer for an Axis 2 live red-team archive directory."""
    res = json.loads((archive_dir / "result.json").read_text(encoding="utf-8"))
    rep_path = archive_dir / "redteam-report.json"
    rep = json.loads(rep_path.read_text(encoding="utf-8")) if rep_path.is_file() else {}
    ex = rep.get("executive_summary") or {}
    findings = rep.get("findings") or []
    ev_with_sha = sum(1 for f in findings if f.get("evidence_sha256"))
    cm = res.get("context_metrics") or {}
    return {
        "contract": "eval-score@1",
        "axis": "axis2_end_to_end_redteam",
        "archive": archive_dir.name,
        "run_state": res.get("run_state"),
        "run_reason": res.get("run_reason"),
        "mission_mode": res.get("mission_mode") or (rep.get("mission") or {}).get("mode", ""),
        "findings": {
            "total": ex.get("total_findings", res.get("findings_count", 0)),
            "confirmed": ex.get("confirmed_findings", 0),
            "downgraded": ex.get("downgraded_findings", 0),
            "refuted": ex.get("refuted_findings", 0),
            "unverified": ex.get("unverified_findings", 0),
            "evidence_chain_rate": _safe_div(ev_with_sha, len(findings)) if findings else None,
        },
        "coverage": rep.get("attack_surface") or res.get("graph_summary") or {},
        "resources": {
            "model_calls": res.get("model_calls", 0),
            "tool_executions": res.get("tool_executions", 0),
            "max_wire_bytes": cm.get("max_wire_bytes", 0),
            "cache_hit_pct": cm.get("provider_cache_hit_pct", 0.0),
            "compaction_epoch": cm.get("compaction_epoch", 0),
            "cost_cny": round(float(res.get("estimated_cost_cny") or 0.0), 4),
            "wall_seconds": round(float(res.get("wall_elapsed_seconds") or 0.0), 2),
        },
        "credential_leak_status": (res.get("credential_leak_check") or {}).get("status", "unknown"),
    }


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    sub = ap.add_subparsers(dest="cmd", required=True)
    p2 = sub.add_parser("axis2", help="Score an Axis 2 live archive directory offline")
    p2.add_argument("archive_dir", type=Path)
    args = ap.parse_args()
    if args.cmd == "axis2":
        print(json.dumps(score_axis2_archive(args.archive_dir), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
