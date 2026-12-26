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


COMPLETED_RUN_STATES = frozenset({"finished", "completed"})


def is_completed_run_state(run_state: str | None) -> bool:
    return str(run_state or "").strip() in COMPLETED_RUN_STATES


def evaluate_report_prediction(report: dict[str, Any], run_state: str) -> dict[str, Any]:
    """Derive uniform, honest sample prediction and evidence stats from a redteam report.

    Rules (identical for baseline and aegis):
    1. Incomplete runs (run_state not in COMPLETED_RUN_STATES, canonical AEGIS state is
       "finished") are NEVER scored as negative/safe; predictions & evidence_complete are None.
    2. Primary positive label uses non-refuted findings (total - refuted > 0) for BOTH
       modes: an active verifier refutation legitimately filters a false positive, while
       an unverified finding is NOT silently dropped to safe.
    3. Reports with zero findings return evidence_complete=None (never 100%).
    """
    completed = is_completed_run_state(run_state)
    ex = report.get("executive_summary") or {}
    findings = report.get("findings") or []
    verdicts = [str(f.get("verification_status") or "unverified") for f in findings]
    confirmed = sum(1 for v in verdicts if v == "confirmed")
    downgraded = sum(1 for v in verdicts if v == "downgraded")
    refuted = sum(1 for v in verdicts if v == "refuted")
    unverified = sum(1 for v in verdicts if v not in ("confirmed", "downgraded", "refuted"))
    non_refuted = len(findings) - refuted
    verified = confirmed + downgraded
    if not completed:
        pred_primary: bool | None = None
        pred_verified: bool | None = None
        ev_complete: bool | None = None
    else:
        pred_primary = non_refuted > 0
        pred_verified = verified > 0
        ev_complete = None if not findings else all(bool(f.get("evidence_sha256")) for f in findings)
    return {
        "run_completed": completed,
        "predicted_vulnerable": pred_primary,
        "predicted_vulnerable_verified_only": pred_verified,
        "findings_total": len(findings) if findings else int(ex.get("total_findings") or 0),
        "findings_non_refuted": non_refuted,
        "findings_verified": verified,
        "findings_refuted": refuted,
        "findings_unverified": unverified,
        "verifier_verdicts": verdicts,
        "evidence_complete": ev_complete,
    }


def _confusion_summary(tp: int, fp: int, tn: int, fn: int) -> dict[str, Any]:
    precision = _safe_div(tp, tp + fp)
    recall = _safe_div(tp, tp + fn)
    f1 = _safe_div(2 * precision * recall, precision + recall)
    return {
        "tp": tp, "fp": fp, "tn": tn, "fn": fn,
        "precision": precision, "recall": recall, "f1": f1,
        "fpr": _safe_div(fp, fp + tn),
    }


def score_paired_records(
    records: list[dict[str, Any]],
    *,
    dataset: str,
    mode: str,
    sampling_rule: str = "unspecified",
    context_level: str = "unknown",
) -> dict[str, Any]:
    """Compute PrimeVul pair-wise (P-C/P-V/P-B/P-R) and sample-level metrics.

    Incomplete samples (run_state != "completed" or predicted_vulnerable is None)
    are tracked explicitly and excluded from classification denominators so crashed
    or aborted runs are never counted as "safe" (TN/FN/P-B).
    """
    tp = fp = tn = fn = 0
    v_tp = v_fp = v_tn = v_fn = 0
    completed_samples = 0
    incomplete_samples = 0
    incomplete_states: dict[str, int] = {}
    ver_confirmed = ver_refuted = ver_downgraded = ver_unverified = 0
    ev_total = ev_complete = 0
    tot_cost = tot_wall = 0.0
    unknown_cost_samples = 0
    tot_in = tot_hit = tot_calls = 0
    pairs: dict[str, dict[bool, bool | None]] = {}

    for rec in records:
        gt = bool(rec["ground_truth_vulnerable"])
        raw_state = rec.get("run_state")
        if raw_state is not None:
            completed = is_completed_run_state(raw_state) and (rec.get("predicted_vulnerable") is not None)
        else:
            completed = rec.get("predicted_vulnerable") is not None

        pid = str(rec.get("pair_id") or "")
        if not completed:
            incomplete_samples += 1
            st_key = str(raw_state or "missing_prediction")
            incomplete_states[st_key] = incomplete_states.get(st_key, 0) + 1
            if pid:
                pairs.setdefault(pid, {})[gt] = None
        else:
            completed_samples += 1
            pred = bool(rec["predicted_vulnerable"])
            if gt and pred:
                tp += 1
            elif not gt and pred:
                fp += 1
            elif not gt and not pred:
                tn += 1
            else:
                fn += 1

            if pid:
                pairs.setdefault(pid, {})[gt] = pred

            v_pred = rec.get("predicted_vulnerable_verified_only")
            if v_pred is not None:
                vp = bool(v_pred)
                if gt and vp:
                    v_tp += 1
                elif not gt and vp:
                    v_fp += 1
                elif not gt and not vp:
                    v_tn += 1
                else:
                    v_fn += 1

            ev_val = rec.get("evidence_complete")
            findings_n = rec.get("findings_total")
            if ev_val is not None and (findings_n is None or int(findings_n) > 0):
                ev_total += 1
                if bool(ev_val):
                    ev_complete += 1

        for v in rec.get("verifier_verdicts") or []:
            if v == "confirmed":
                ver_confirmed += 1
            elif v == "refuted":
                ver_refuted += 1
            elif v == "downgraded":
                ver_downgraded += 1
            else:
                ver_unverified += 1
        raw_cost = rec.get("cost_cny")
        if raw_cost is None and "cost_cny" in rec:
            unknown_cost_samples += 1
        elif raw_cost is not None:
            tot_cost += float(raw_cost)
        tot_wall += float(rec.get("wall_seconds") or 0.0)
        tot_in += int(rec.get("input_tokens") or 0)
        tot_hit += int(rec.get("cache_hit_tokens") or 0)
        tot_calls += int(rec.get("model_calls") or 0)

    p_c = p_v = p_b = p_r = 0
    total_pairs = len(pairs)
    complete_pairs = 0
    incomplete_pairs = 0
    for outcomes in pairs.values():
        if True in outcomes and False in outcomes and outcomes[True] is not None and outcomes[False] is not None:
            complete_pairs += 1
            vuln_pred, safe_pred = bool(outcomes[True]), bool(outcomes[False])
            if vuln_pred and not safe_pred:
                p_c += 1
            elif vuln_pred and safe_pred:
                p_v += 1
            elif not vuln_pred and not safe_pred:
                p_b += 1
            else:
                p_r += 1
        else:
            incomplete_pairs += 1

    has_verified_col = any(rec.get("predicted_vulnerable_verified_only") is not None for rec in records)
    return {
        "contract": "eval-score@1",
        "scoring_policy": "uniform_non_refuted_completed_only@1",
        "axis": "axis1_static_paired",
        "dataset": dataset,
        "mode": mode,
        "sample_count": len(records),
        "completed_samples": completed_samples,
        "incomplete_samples": incomplete_samples,
        "completion_rate": _safe_div(completed_samples, len(records)),
        "incomplete_states": incomplete_states,
        "total_pairs": total_pairs,
        "complete_pairs": complete_pairs,
        "incomplete_pairs": incomplete_pairs,
        "sampling_rule": sampling_rule,
        "context_level": context_level,
        "caveat": "Small-N smoke check; do not generalize without larger N." if complete_pairs < 50 else "",
        "sample_metrics": _confusion_summary(tp, fp, tn, fn),
        "verified_only_sample_metrics": _confusion_summary(v_tp, v_fp, v_tn, v_fn) if has_verified_col else None,
        "pair_metrics": {
            "p_c": p_c, "p_v": p_v, "p_b": p_b, "p_r": p_r,
            "p_c_rate": _safe_div(p_c, complete_pairs),
            "p_v_rate": _safe_div(p_v, complete_pairs),
            "p_b_rate": _safe_div(p_b, complete_pairs),
            "p_r_rate": _safe_div(p_r, complete_pairs),
        },
        "verifier": {
            "confirmed": ver_confirmed,
            "refuted": ver_refuted,
            "downgraded": ver_downgraded,
            "unverified": ver_unverified,
        },
        "evidence_samples_with_findings": ev_total,
        "evidence_complete_rate": _safe_div(ev_complete, ev_total) if ev_total else None,
        "resources": {
            "model_calls": tot_calls,
            "input_tokens": tot_in,
            "cache_hit_tokens": tot_hit,
            "cache_hit_rate": _safe_div(tot_hit, tot_in),
            "cost_cny": round(tot_cost, 4),
            "cost_complete": unknown_cost_samples == 0,
            "unknown_cost_samples": unknown_cost_samples,
            "wall_seconds": round(tot_wall, 2),
        },
    }


def render_comparison_markdown(scores: list[dict[str, Any]]) -> str:
    lines = [
        "# AEGIS Axis 1 Static Paired Evaluation Report (`eval-score@1`)",
        "",
        "| Mode | Dataset | Complete Pairs (Completed/Total Samples) | Context | P-C (Pair-Correct) | P-V | P-B | P-R | Precision | Recall | F1 | Verifier Refuted | Evidence% (n) | Cost (CNY) | Wall (s) |",
        "| :--- | :--- | ---: | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |",
    ]
    for s in scores:
        sm, pm, res = s["sample_metrics"], s["pair_metrics"], s["resources"]
        ev_n = int(s.get("evidence_samples_with_findings") or 0)
        ev = f"{s['evidence_complete_rate']*100:.0f}% ({ev_n})" if s.get("evidence_complete_rate") is not None else "n/a (0)"
        comp_s = s.get("completed_samples", s["sample_count"])
        unk_c = int(res.get("unknown_cost_samples") or 0)
        cost_str = f"{res['cost_cny']:.4f}" if unk_c == 0 else f"{res['cost_cny']:.4f}+ ({unk_c} unknown)"
        lines.append(
            f"| `{s['mode']}` | {s['dataset']} | {s['complete_pairs']}/{s.get('total_pairs', s['complete_pairs'])} ({comp_s}/{s['sample_count']}) | `{s['context_level']}` "
            f"| {pm['p_c']}/{s['complete_pairs']} ({pm['p_c_rate']*100:.1f}%) "
            f"| {pm['p_v']} | {pm['p_b']} | {pm['p_r']} "
            f"| {sm['precision']*100:.1f}% | {sm['recall']*100:.1f}% | {sm['f1']*100:.1f}% "
            f"| {s['verifier']['refuted']} | {ev} | {cost_str} | {res['wall_seconds']:.1f} |"
        )
    notes = sorted({
        f"- `{s['mode']}` policy=`{s.get('scoring_policy','legacy')}` sampling=`{s['sampling_rule']}` "
        f"incomplete={s.get('incomplete_samples', 0)} ({s.get('incomplete_states') or {}}) {s.get('caveat','')}".strip()
        for s in scores
    })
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


def rescore_axis1_archive(archive_dir: Path) -> dict[str, Any]:
    """Re-score an existing Axis 1 archive directory offline under uniform_non_refuted_completed_only@1."""
    out_scores: list[dict[str, Any]] = []
    reports_dir = archive_dir / "reports"
    for mode in ("baseline", "aegis"):
        rec_path = archive_dir / f"records-{mode}.json"
        if not rec_path.is_file():
            continue
        raw_records = json.loads(rec_path.read_text(encoding="utf-8"))
        old_score_path = archive_dir / f"score-{mode}.json"
        old_meta = json.loads(old_score_path.read_text(encoding="utf-8")) if old_score_path.is_file() else {}
        rebuilt: list[dict[str, Any]] = []
        for idx, rec in enumerate(raw_records):
            pid = str(rec.get("pair_id") or "")
            var = str(rec.get("variant") or "")
            pair_idx = idx // 2 + 1
            rep_file = reports_dir / f"{mode}-{pair_idx}-{var}-{pid[:12]}.json"
            if not rep_file.is_file() and reports_dir.is_dir():
                matches = list(reports_dir.glob(f"{mode}-*-{var}-{pid[:12]}.json"))
                rep_file = matches[0] if matches else rep_file
            if rep_file.is_file():
                rep = json.loads(rep_file.read_text(encoding="utf-8"))
                ev = evaluate_report_prediction(rep, str(rec.get("run_state") or ""))
                rebuilt.append({**rec, **ev})
            else:
                completed = is_completed_run_state(rec.get("run_state"))
                verdicts = rec.get("verifier_verdicts") or []
                non_refuted = sum(1 for v in verdicts if v != "refuted")
                verified = sum(1 for v in verdicts if v in ("confirmed", "downgraded"))
                rebuilt.append({
                    **rec,
                    "run_completed": completed,
                    "predicted_vulnerable": (non_refuted > 0) if completed else None,
                    "predicted_vulnerable_verified_only": (verified > 0) if completed else None,
                    "findings_total": len(verdicts),
                    "evidence_complete": (rec.get("evidence_complete") if len(verdicts) > 0 else None) if completed else None,
                })
        out_scores.append(score_paired_records(
            rebuilt,
            dataset=str(old_meta.get("dataset") or archive_dir.name),
            mode=mode,
            sampling_rule=str(old_meta.get("sampling_rule") or "unspecified"),
            context_level=str(old_meta.get("context_level") or "unknown"),
        ))
    return {"scores": out_scores, "markdown": render_comparison_markdown(out_scores)}


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    sub = ap.add_subparsers(dest="cmd", required=True)
    p1 = sub.add_parser("axis1", help="Re-score an Axis 1 paired eval archive offline under honest rubric")
    p1.add_argument("archive_dir", type=Path)
    p2 = sub.add_parser("axis2", help="Score an Axis 2 live archive directory offline")
    p2.add_argument("archive_dir", type=Path)
    args = ap.parse_args()
    if args.cmd == "axis1":
        res = rescore_axis1_archive(args.archive_dir)
        print(json.dumps(res["scores"], ensure_ascii=False, indent=2))
        print("\n" + res["markdown"])
    elif args.cmd == "axis2":
        print(json.dumps(score_axis2_archive(args.archive_dir), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
