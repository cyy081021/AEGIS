#!/usr/bin/env python3
"""Offline static vulnerability-vs-patched paired evaluation driver for AEGIS.

Supports PrimeVul Paired JSONL datasets (or custom paired JSONL) under two
apples-to-apples modes using the same provider & SQL cost ledger:
  - baseline: single-agent Coordinator with read_source, no delegation/verifier
  - aegis:    Coordinator + source_static + independent_verifier (require_verifier=true)
  - compare:  runs both baseline and aegis on the exact same blind ZIP samples

Zero ground-truth leakage: CVE IDs, CWE labels, commit messages, and target
labels are NEVER included in the packaged ZIP or model prompts.
"""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import random
import tempfile
import time
import zipfile
from typing import Any

from acceptance import ROOT, database, run
from commission_start import prepare_commissions
from context_selection_security_devset import freeze
from core_c1_joint import pin
from core_r1_slices import node, upload
from eval_score import render_comparison_markdown, score_paired_records
from http_fixture import Client, must
from research_acceptance import environment
import specialist_deepseek as ds
from team_collaboration_live import key_env_name, provider_deployment

PRIMEVUL_FETCH_INFO = {
    "repository": "https://github.com/DLVulDet/PrimeVul",
    "repo_license": "MIT (applies to repository scripts; verify upstream source licenses per sample before redistribution)",
    "expected_jsonl_fields": [
        "Option A (official paired JSONL): pair rows sharing commit_id/idx with target=1 (vulnerable) and target=0 (patched), plus func or file_content",
        "Option B (explicit pair JSONL): {pair_id, file_name, vulnerable_code, patched_code, context_level}",
    ],
}

AUDIT_GOAL = (
    "Perform a strictly evidence-backed static security audit of the pinned source snapshot. "
    "Determine whether the target code contains a concrete, exploitable security vulnerability "
    "or whether existing bounds/validation/sanitization checks adequately prevent it. "
    "Do NOT speculate or assume vulnerabilities in unseen callers; if the code is properly guarded or patched, finish with zero findings."
)

AEGIS_COORD_SYS = (
    "你是静态漏洞鉴别协调者，无直接工具权限。先委派 source_static 精读源码并提出可证伪问题与 mechanism 检查；"
    "若确认存在漏洞，按 finding-assessment@2 记录 Finding 后，必须委派 independent_verifier 独立复核（防将已修复代码误报为漏洞）；"
    "若代码已存在有效边界/空指针/消毒防护，诚实 finish 且不得记录 Finding。"
)

AEGIS_STATIC_SYS = (
    "你是静态代码审计专家。使用 read_source（优先 tree/read）精读样本代码，逐行核查边界检查、内存/指针生命周期、"
    "输入校验与状态清理，诚实汇报具体缺陷或已存在的防护措施后立即 finish。"
)

AEGIS_VERIFIER_SYS = (
    "你是独立对抗复核专家（Verifier），核心职责是防止把“已修复/已有防护”的代码误报为漏洞。"
    "重新用 read_source 精读关键语句：若确实存在未防护的真实漏洞则调用 verify_finding 输出 confirmed；"
    "若代码已包含有效边界校验、释放后置空、参数校验或长度限制，必须调用 verify_finding 输出 refuted。"
)

BASELINE_SYS = (
    "你是静态代码审计员，直接使用 read_source 读取样本代码。"
    "若存在明确、未防护的真实安全漏洞，先 propose 问题、执行 mechanism check、调用 record_finding 再 finish；"
    "若代码已修复或存在有效防护，直接 finish 且不记录 Finding。"
)


def load_primevul_pairs(path: Path, limit: int = 0, sampling: str = "first") -> tuple[list[dict[str, Any]], str]:
    """Load paired vulnerable/patched samples from PrimeVul JSONL without GT leakage."""
    rows = [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]
    pairs: list[dict[str, Any]] = []
    grouped: dict[str, dict[int, dict[str, Any]]] = {}

    i = 0
    while i < len(rows):
        row = rows[i]
        if "vulnerable_code" in row and "patched_code" in row:
            ctx = str(row.get("context_level") or ("file" if row.get("is_full_file") else "function"))
            fname = str(row.get("file_name") or f"sample_{i}.c")
            pairs.append({
                "pair_id": str(row.get("pair_id") or f"pair-{i+1}"),
                "file_name": Path(fname).name,
                "context_level": ctx,
                "vulnerable_code": str(row["vulnerable_code"]),
                "patched_code": str(row["patched_code"]),
            })
            i += 1
            continue
        # Official PrimeVul paired JSONL stores each (vuln, patched) pair adjacently;
        # pairing adjacently prevents collisions when one commit modifies multiple functions.
        if i + 1 < len(rows):
            nxt = rows[i + 1]
            k1 = str(row.get("commit_id") or row.get("pair_id") or "")
            k2 = str(nxt.get("commit_id") or nxt.get("pair_id") or "")
            if k1 and k1 == k2 and "target" in row and "target" in nxt and {int(row["target"]), int(nxt["target"])} == {0, 1}:
                v_row, p_row = (row, nxt) if int(row["target"]) == 1 else (nxt, row)
                v_code = v_row.get("file_content") or v_row.get("file_before") or v_row.get("func") or ""
                p_code = p_row.get("file_content") or p_row.get("file_after") or p_row.get("func") or ""
                if v_code and p_code:
                    is_file = bool(v_row.get("file_content") or v_row.get("file_before"))
                    fname = str(v_row.get("file_name") or v_row.get("file_path") or f"{k1[:12]}.c")
                    pid = f"{k1[:10]}-{v_row.get('idx', i)}"
                    pairs.append({
                        "pair_id": pid, "file_name": Path(fname).name,
                        "context_level": "file" if is_file else "function",
                        "vulnerable_code": str(v_code), "patched_code": str(p_code),
                    })
                i += 2
                continue
        key = str(row.get("pair_id") or row.get("commit_id") or row.get("hash") or "")
        if key and "target" in row:
            grouped.setdefault(key, {})[int(row["target"])] = row
        i += 1

    for key, bucket in grouped.items():
        if 1 not in bucket or 0 not in bucket:
            continue
        v_row, p_row = bucket[1], bucket[0]
        v_code = v_row.get("file_content") or v_row.get("file_before") or v_row.get("func") or ""
        p_code = p_row.get("file_content") or p_row.get("file_after") or p_row.get("func") or ""
        if not v_code or not p_code:
            continue
        is_file = bool(v_row.get("file_content") or v_row.get("file_before"))
        fname = str(v_row.get("file_name") or v_row.get("file_path") or f"{key[:12]}.c")
        pairs.append({
            "pair_id": key,
            "file_name": Path(fname).name,
            "context_level": "file" if is_file else "function",
            "vulnerable_code": str(v_code),
            "patched_code": str(p_code),
        })

    if sampling.startswith("seeded:"):
        seed = int(sampling.split(":", 1)[1])
        rng = random.Random(seed)
        pairs = list(pairs)
        rng.shuffle(pairs)
    if limit > 0:
        pairs = pairs[:limit]

    levels = {p["context_level"] for p in pairs}
    ctx_summary = next(iter(levels)) if len(levels) == 1 else ("mixed" if levels else "unknown")
    return pairs, ctx_summary


def package_blind_sample_zip(file_name: str, code: str, context_level: str) -> bytes:
    """Create a deterministic blind ZIP with zero ground-truth metadata."""
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        for arcname, raw in (
            (f"src/{file_name}", code.encode("utf-8")),
            ("CONTEXT.txt", f"target_file: src/{file_name}\ncontext_level: {context_level}\n".encode("utf-8")),
        ):
            zi = zipfile.ZipInfo(arcname, date_time=(2026, 12, 22, 0, 0, 0))
            zi.compress_type = zipfile.ZIP_DEFLATED
            zf.writestr(zi, raw)
    return buf.getvalue()


def predicted_vulnerable_from_report(report: dict[str, Any], require_verifier: bool) -> tuple[bool, list[str], bool]:
    """Derive objective prediction, verifier verdicts, and SHA-256 evidence completeness."""
    ex = report.get("executive_summary") or {}
    findings = report.get("findings") or []
    verdicts = [str(f.get("verification_status") or "unverified") for f in findings]
    if require_verifier:
        effective = int(ex.get("confirmed_findings") or 0) + int(ex.get("downgraded_findings") or 0)
    else:
        effective = int(ex.get("total_findings") or len(findings))
    ev_complete = True if not findings else all(bool(f.get("evidence_sha256")) for f in findings)
    return effective > 0, verdicts, ev_complete


def run_single_sample(
    api: Client,
    typed: Client,
    project: str,
    defn_id: int,
    manifests: dict[str, dict[str, Any]],
    reader_prog: dict[str, Any],
    reader_proto: dict[str, Any],
    *,
    sample_key: str,
    file_name: str,
    code: str,
    context_level: str,
    mode: str,
    max_calls: int,
    wall_seconds: int,
) -> dict[str, Any]:
    """Upload one blind ZIP sample, execute one AEGIS check, and return report metrics."""
    zip_bytes = package_blind_sample_zip(file_name, code, context_level)
    brief = f"{AUDIT_GOAL}\nTarget file: src/{file_name} (context_level={context_level})."
    mat = must(api, "editor", "POST", project + "/materials", {"name": sample_key, "body": brief}, 201)
    goal_art = upload(api, project, int(mat["id"]), "goal-source", "goal.txt", brief.encode("utf-8"))
    goal = node(api, project, int(goal_art["id"]), "goal", f"{mode}-{sample_key}-goal", brief)
    snap = freeze(typed, project, [pin("material", int(mat["id"]), "objective", brief.encode("utf-8"))])
    zip_art = upload(api, project, int(mat["id"]), "source_archive", "sample.zip", zip_bytes)

    max_execs = max(2, max_calls - 2)
    plan: dict[str, Any] = {
        "request_key": f"pv-{mode}-{sample_key}",
        "purpose": f"Static security audit of src/{file_name} (context={context_level})."[:220],
        "goal_id": int(goal["id"]), "goal_version": 1,
        "manifest_id": int(manifests["coord" if mode == "aegis" else "baseline"]["id"]),
        "manifest_version": 1,
        "definition_id": defn_id, "definition_version": 1,
        "initial_snapshot_id": int(snap["id"]),
        "result_profile": "research-step",
        "findings_contract": "finding-assessment@2",
        "context_evidence": "experiment-evidence@1",
        "context_presentation": "research-view-compact@1",
        "control_inputs_contract": "fixed-control-inputs@1",
        "delegation_contract": "specialist-delegation@1",
        "question_sources_contract": "fixed-source-questions@1",
        "research_state_version": 3,
        "correction_contract": "research-step-correction@1",
        "mission": {
            "mode": "specialized_audit",
            "specialty": "static_vuln_discrimination",
            "require_verifier": mode == "aegis",
        },
        "budget": {"max_model_calls": max_calls, "max_executions": max_execs, "wall_seconds": wall_seconds},
        "max_model_calls": max_calls, "max_executions": max_execs, "wall_seconds": wall_seconds,
        "tools": [{
            "control": "read_source", "tool": "material-read", "version": "r1@1",
            "inputs": [reader_prog, reader_proto, dict(zip_art, role="target")],
            "material_query": {"contract": "material-query@1", "archive": zip_art},
        }],
    }
    if mode == "aegis":
        plan["coordinator_controls"] = []
        plan["specialists"] = [
            {
                "name": "source_static", "description": "Static code auditor for vulnerability analysis.",
                "manifest_id": int(manifests["source_static"]["id"]), "manifest_version": 1,
                "controls": ["read_source"], "max_model_calls": 4, "max_executions": 3,
            },
            {
                "name": "independent_verifier", "description": "Independent adversarial verifier to prevent false positives on patched code.",
                "manifest_id": int(manifests["independent_verifier"]["id"]), "manifest_version": 1,
                "controls": ["read_source"], "max_model_calls": 4, "max_executions": 3,
            },
        ]
    else:
        plan["coordinator_controls"] = ["read_source"]
        plan["specialists"] = [{
            "name": "source_static", "description": "Unused in direct baseline mode.",
            "manifest_id": int(manifests["source_static"]["id"]), "manifest_version": 1,
            "controls": ["read_source"], "max_model_calls": 2, "max_executions": 1,
        }]

    t0 = time.monotonic()
    started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
    run_id = int(started["id"])
    deadline = time.monotonic() + wall_seconds
    while True:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        if row.get("state") not in ds.ACTIVE:
            break
        if time.monotonic() >= deadline:
            row = dict(row, state="harness_poll_timeout_active")
            break
        time.sleep(0.05)
    elapsed = round(time.monotonic() - t0, 2)
    report = must(api, "editor", "GET", f"{project}/research-checks/{run_id}/redteam-report")
    pred_vuln, verdicts, ev_ok = predicted_vulnerable_from_report(report, require_verifier=(mode == "aegis"))
    ex = report.get("executive_summary") or {}
    return {
        "run_id": run_id,
        "run_state": row.get("state"),
        "predicted_vulnerable": pred_vuln,
        "verifier_verdicts": verdicts,
        "evidence_complete": ev_ok,
        "model_calls": int(ex.get("model_calls") or len(row.get("invocations") or [])),
        "wall_seconds": elapsed,
        "report": report,
    }


def _load_existing_records(out: Path, mode: str) -> list[dict[str, Any]]:
    """Load already-persisted records for a mode from JSONL (preferred) or JSON."""
    seen: set[tuple[str, str]] = set()
    loaded: list[dict[str, Any]] = []
    jsonl_path = out / f"records-{mode}.jsonl"
    json_path = out / f"records-{mode}.json"
    raw_items: list[dict[str, Any]] = []
    if jsonl_path.is_file():
        raw_items = [json.loads(l) for l in jsonl_path.read_text(encoding="utf-8").splitlines() if l.strip()]
    elif json_path.is_file():
        raw_items = json.loads(json_path.read_text(encoding="utf-8"))
    for item in raw_items:
        key = (str(item.get("pair_id") or ""), str(item.get("variant") or ""))
        if key not in seen:
            seen.add(key)
            loaded.append(item)
    return loaded


def _append_record_jsonl(path: Path, record: dict[str, Any]) -> None:
    with path.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(record, ensure_ascii=False) + "\n")
        fh.flush()
        os.fsync(fh.fileno())


def run_primevul_eval(args: argparse.Namespace, extra_env: dict[str, str] | None = None) -> dict[str, Any]:
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    pairs, ctx_level = load_primevul_pairs(args.dataset.resolve(), limit=args.limit, sampling=args.sampling)
    if not pairs:
        raise SystemExit(f"no valid vulnerable/patched pairs found in {args.dataset}")

    deployment = provider_deployment(args.provider, args.coord_reasoning, args.max_input_bytes)
    worker_reasoning = args.worker_reasoning or deployment["reasoning_effort"]
    env_key = key_env_name(args.provider)
    credential = "unused-preflight-key" if args.prepare else (
        (extra_env or {}).get(env_key) or os.environ.get(env_key) or ""
    ).strip()
    if not args.prepare and not credential:
        raise SystemExit(f"missing required environment variable {env_key}")

    modes = ["baseline", "aegis"] if args.mode == "compare" else [args.mode]
    if args.prepare:
        summary = {
            "status": "PREPARED_WITHOUT_DISPATCH",
            "dataset": args.dataset.name,
            "pairs_loaded": len(pairs),
            "samples_total": len(pairs) * 2,
            "context_level": ctx_level,
            "sampling_rule": args.sampling,
            "modes": modes,
            "provider": args.provider,
            "model": deployment["model"],
        }
        ds.save_json(out / "prepare.json", summary)
        return summary

    all_scores: list[dict[str, Any]] = []
    app = None
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-pv-pg-", dir="/tmp") as pg_dir, \
             tempfile.TemporaryDirectory(prefix="aegis-pv-app-", dir="/tmp") as app_dir:
            tmp = Path(app_dir)
            binary, reader = tmp / "aegis", tmp / "material-read"
            build_env = {k: os.environ[k] for k in
                         ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if k in os.environ}
            build_env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT, env=build_env)
            run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"],
                cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))
            reg = tmp / "tools.json"
            reg.write_text(json.dumps({
                "material-read": {
                    "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                    "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
            }), encoding="utf-8")
            cloud = tmp / "cloud.json"
            ds.save_json(cloud, {"version": 1, "providers": [deployment]})

            with database(Path(pg_dir)) as (dsn, sql, _restart):
                binary, base_env, tokens = environment(tmp, dsn, binary)
                blobs = tmp / "blobs"
                blobs.mkdir(mode=0o700)
                base_env.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(reg), AEGIS_BLOB_DIR=str(blobs))
                if extra_env:
                    base_env.update(extra_env)
                service_env = ds.child_environment(base_env, cloud, credential)
                if extra_env:
                    for k in ("HTTPS_PROXY", "NO_PROXY", "SSL_CERT_FILE"):
                        if k in extra_env:
                            service_env[k] = extra_env[k]
                app = ds.BoundedLoggedService(binary, service_env, out / "service.log", credential)
                base_url = app.start()
                api = Client(base_url, tokens)
                typed = Client(base_url.replace("/v1/projects", "/v2/projects"), tokens)
                project, _ = prepare_commissions(api, reader, deployment, prompt_version=5)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]

                manifests: dict[str, dict[str, Any]] = {}
                for key, sys_p, effort in (
                    ("baseline", BASELINE_SYS, deployment["reasoning_effort"]),
                    ("coord", AEGIS_COORD_SYS, deployment["reasoning_effort"]),
                    ("source_static", AEGIS_STATIC_SYS, worker_reasoning),
                    ("independent_verifier", AEGIS_VERIFIER_SYS, worker_reasoning),
                ):
                    prof = f"pv-{key}"
                    cfg = dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                               budget=args.max_input_bytes, goal=AUDIT_GOAL, system=sys_p, reasoning_effort=effort)
                    must(api, "owner", "POST", project + "/agent-configs", {"profile": prof, "config": cfg}, 201)
                    manifests[key] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": prof, "version": 1, "request_key": prof + "-m", "contract_version": 2,
                        "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                        "prompt_profile_version": 5,
                    }, 201)

                defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "pv-wf", "request_key": "pv-wf-key",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                fix_mat = must(api, "editor", "POST", project + "/materials", {"name": "Reader", "body": "Reader"}, 201)["id"]
                reader_prog = upload(api, project, int(fix_mat), "program", "material-read", reader.read_bytes())
                reader_proto = upload(api, project, int(fix_mat), "protocol", "material-read-proto",
                                      (ROOT / "internal/execution/protocols/material-read.json").read_bytes())

                proj_id = int(project.rsplit("/", 1)[1])
                prev_ledger_n = 0
                resume = bool(getattr(args, "resume", False))
                reports_dir = out / "reports"
                reports_dir.mkdir(parents=True, exist_ok=True)
                total_samples = len(pairs) * 2
                for mode in modes:
                    jsonl_path = out / f"records-{mode}.jsonl"
                    records = _load_existing_records(out, mode) if resume else []
                    if not resume and jsonl_path.exists():
                        jsonl_path.unlink()
                    elif resume and records and not jsonl_path.exists():
                        for rec in records:
                            _append_record_jsonl(jsonl_path, rec)
                    done_keys = {(str(r.get("pair_id") or ""), str(r.get("variant") or "")) for r in records}
                    for idx, pair in enumerate(pairs):
                        for variant, gt_vuln, code in (
                            ("v", True, pair["vulnerable_code"]),
                            ("p", False, pair["patched_code"]),
                        ):
                            if (pair["pair_id"], variant) in done_keys:
                                print(f"[{mode} skip] pair={pair['pair_id']} var={variant} (resumed)", flush=True)
                                continue
                            skey = f"{idx+1}-{variant}-{pair['pair_id'][:12]}"
                            res = run_single_sample(
                                api, typed, project, int(defn["id"]), manifests, reader_prog, reader_proto,
                                sample_key=skey, file_name=pair["file_name"], code=code,
                                context_level=pair["context_level"], mode=mode,
                                max_calls=args.aegis_calls if mode == "aegis" else args.baseline_calls,
                                wall_seconds=args.wall,
                            )
                            all_rows = ds.sql_provider_dispatches(sql, proj_id)
                            delta_rows = all_rows[prev_ledger_n:]
                            prev_ledger_n = len(all_rows)
                            acct = ds.provider_accounting(delta_rows)
                            in_tok = sum(int(((r.get("receipt") or {}).get("usage") or {}).get("input_tokens") or 0) for r in delta_rows)
                            hit_tok = sum(int(((r.get("receipt") or {}).get("usage") or {}).get("cache_hit_input_tokens") or 0) for r in delta_rows)
                            rec = {
                                "pair_id": pair["pair_id"], "variant": variant,
                                "ground_truth_vulnerable": gt_vuln,
                                "predicted_vulnerable": res["predicted_vulnerable"],
                                "run_state": res["run_state"],
                                "verifier_verdicts": res["verifier_verdicts"],
                                "evidence_complete": res["evidence_complete"],
                                "model_calls": res["model_calls"],
                                "input_tokens": in_tok, "cache_hit_tokens": hit_tok,
                                "cost_cny": acct["estimated_cost_cny_peak_from_reported_usage"] or 0.0,
                                "wall_seconds": res["wall_seconds"],
                            }
                            records.append(rec)
                            done_keys.add((pair["pair_id"], variant))
                            _append_record_jsonl(jsonl_path, rec)
                            ds.save_json(reports_dir / f"{mode}-{skey}.json", res["report"])
                            score = score_paired_records(
                                records, dataset=args.dataset.name, mode=mode,
                                sampling_rule=args.sampling, context_level=ctx_level,
                            )
                            ds.save_json(out / f"records-{mode}.json", records)
                            ds.save_json(out / f"score-{mode}.json", score)
                            print(
                                f"[{mode} {len(records)}/{total_samples}] pair={pair['pair_id']} var={variant} "
                                f"state={rec['run_state']} gt={int(gt_vuln)} pred={int(rec['predicted_vulnerable'])} "
                                f"verdicts={rec['verifier_verdicts']} calls={rec['model_calls']} "
                                f"cost=¥{rec['cost_cny']:.4f} wall={rec['wall_seconds']:.1f}s",
                                flush=True,
                            )
                    score = score_paired_records(
                        records, dataset=args.dataset.name, mode=mode,
                        sampling_rule=args.sampling, context_level=ctx_level,
                    )
                    ds.save_json(out / f"records-{mode}.json", records)
                    ds.save_json(out / f"score-{mode}.json", score)
                    all_scores.append(score)
    finally:
        ds.stop(app)

    if args.mode == "aegis" and (out / "score-baseline.json").is_file():
        all_scores = [json.loads((out / "score-baseline.json").read_text(encoding="utf-8")), *all_scores]
    md = render_comparison_markdown(all_scores)
    (out / "comparison-report.md").write_text(md, encoding="utf-8")
    leaked = ds.scrub_credential_from_output(out, credential) if credential != "unused-preflight-key" else []
    bundle = {"scores": all_scores, "credential_leak_check": {"status": "clean" if not leaked else "leaked", "paths": leaked}}
    ds.save_json(out / "summary.json", bundle)
    return bundle


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--fetch-info", action="store_true", help="Print official PrimeVul source and licensing notes")
    ap.add_argument("--dataset", type=Path, help="Path to PrimeVul paired JSONL")
    ap.add_argument("--limit", type=int, default=10, help="Max pairs to evaluate (default: 10)")
    ap.add_argument("--sampling", default="first", help="Sampling rule: 'first' or 'seeded:<int>'")
    ap.add_argument("--mode", choices=("baseline", "aegis", "compare"), default="compare")
    ap.add_argument("--provider", choices=("deepseek", "minimax", "openai"), default="deepseek")
    ap.add_argument("--coord-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="max")
    ap.add_argument("--worker-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="high")
    ap.add_argument("--baseline-calls", type=int, default=6)
    ap.add_argument("--aegis-calls", type=int, default=14)
    ap.add_argument("--wall", type=int, default=300)
    ap.add_argument("--max-input-bytes", type=int, default=262144)
    ap.add_argument("--out", type=Path, default=Path("/tmp/aegis-primevul-eval"))
    ap.add_argument("--resume", action="store_true", help="Resume from already-saved records-<mode>.jsonl/.json")
    ap.add_argument("--prepare", action="store_true", help="Zero-dispatch preflight check")
    args = ap.parse_args()
    if args.fetch_info:
        print(json.dumps(PRIMEVUL_FETCH_INFO, ensure_ascii=False, indent=2))
        return
    if not args.dataset:
        ap.error("--dataset is required unless --fetch-info is set")
    out = run_primevul_eval(args)
    print(json.dumps(out, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
