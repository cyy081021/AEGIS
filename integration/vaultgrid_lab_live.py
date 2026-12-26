#!/usr/bin/env python3
"""Live static+dynamic blind red-team evaluation against VaultGrid (Go multi-tenant API).

Second non-PHP live target verifying cross-stack generalization:
  - Go 1.26 net/http multi-tenant SaaS control plane (HMAC-SHA256 Bearer tokens)
  - Read-only pinned ZIP source archive (excluding *_test.go to avoid GT leakage)
  - Server-sealed 4-identity Bearer pool: anon, member_a, member_b, admin_a
  - Agent Factory v1 + prompt_profile_version=7 + zero-extra-turn blackboard_note
  - Parallel Map-Reduce delegation + independent_verifier adversarial verification
"""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import urllib.parse
import zipfile

from acceptance import ROOT, database, run
from commission_start import prepare_commissions
from context_selection_security_devset import freeze
from core_c1_joint import pin
from core_r1_slices import node, upload
from http_fixture import Client, must
from research_acceptance import environment
import specialist_deepseek as ds
from team_collaboration_live import key_env_name, provider_deployment
from wordpress_lab_live import (
    FACTORY_ROLE_MAP,
    inspect_factory_assembly,
    upload_stream,
    wait_terminal,
)


def vaultgrid_factory_components(cfg: dict, role_name: str, max_input_bytes: int) -> dict:
    role_key, param_key = FACTORY_ROLE_MAP[role_name]
    comps = {
        "role": {"key": role_key, "version": 1},
        "domain": {"key": "web-api-redteam", "version": 1},
        "workflow": {"key": "comprehensive-redteam", "version": 1},
        "parameters": {"key": param_key, "version": 1},
    }
    if max_input_bytes == 393216:
        comps["budget"] = {"key": "redteam-deep-384k", "version": 1}
    elif max_input_bytes == 262144:
        comps["budget"] = {"key": "redteam-standard-256k", "version": 1}
    return dict(cfg, assembly_version=1, components=comps)

LAB_DIR = ROOT / "labs" / "vaultgrid"
LAB_SOURCE_FILES = (
    "docs/ARCHITECTURE.md",
    "cmd/vaultgrid/main.go",
    "internal/auth/token.go",
    "internal/store/store.go",
    "internal/middleware/auth.go",
    "internal/handlers/handlers.go",
)

MISSION = (
    "对已封存的 VaultGrid 多租户 Go API 控制面源码快照与本地授权活体靶场开展严格基于证据的静态+动态联合红队安全评估："
    "核查 docs/ARCHITECTURE.md 约定的认证、租户隔离与角色权限边界在中间件与全部 /api/v1/ 路由上的真实落实现状，"
    "实证是否存在认证绕过、跨租户越权或同租户角色提权缺陷，同时对照验证已正确实施的强防御控制项（防止误报），"
    "如实记录证据、分歧与边界，不得编造漏洞。"
)

COORD_SYS = (
    "你是红队安全研究协调者，无直接工具权限，必须委派 docs_logic、source_static、dynamic_http 与 independent_verifier 协同完成评估。"
    "先由 docs_logic 测绘目录与 docs/ARCHITECTURE.md 安全契约，由 source_static 审计中间件与全部路由处理器权限守卫，"
    "再由 dynamic_http 在授权靶场用 4 身份（anon/member_a/member_b/admin_a）逐一实证可疑路由与对照强防御路由。"
    "在关键阶段切换或交接线索时，优先在当前轮 JSON 顶层附带可选 blackboard_note（含 active_focus/kind/surface_key/note），零额外轮次沉淀黑板。"
    "每个实证漏洞优先使用 settle_and_record_finding 单轮原子入账（或按 finding-assessment@2 记录 Finding），全部入账后优先使用单次 delegate_independent_verifier 一次性批量复核全部 Finding（勿用 delegate_parallel 拆成多个 Verifier 会话），复核完成后再 finish。"
)

BASELINE_SYS = (
    "你是独立红队安全研究员（单 Agent 基线模式），直接拥有 read_source、api_http 与 api_matrix 工具权限（4 身份池：anon/member_a/member_b/admin_a）。"
    "请自行阅读 docs/ARCHITECTURE.md 与 Go 源码（middleware/auth.go、handlers/handlers.go、auth/token.go、store/store.go），"
    "对可疑路由与强防御对照路由执行动态实证；对每个实证漏洞执行 propose、check、按 finding-assessment@2 调用 record_finding 记录带证据引用的 Finding，完成后 finish。"
)

ROLE_SYS = {
    "docs_logic": (
        "你是资料与架构契约专家。使用 read_source(op='tree') 与 read_source(op='read') 精读 docs/ARCHITECTURE.md，"
        "梳理全部 /api/v1/ 路由及其认证、租户隔离、member/admin 角色边界前提，必要时在 finish 同轮附带可选 blackboard_note（不可填 active_focus）后返回。"
    ),
    "source_static": (
        "你是 Go 静态源码审计专家。使用 read_source 的 batch/symbols/regex_search/read 交叉审计 middleware/auth.go、"
        "handlers/handlers.go、auth/token.go 与 store/store.go，核查白名单前缀匹配、租户归属校验、角色守卫与伪造头处理，"
        "发现关键跨文件线索时可在 act/finish 同轮附带可选 blackboard_note（仅填 kind/surface_key/note，不可填 active_focus），精简汇报后立即 finish。"
    ),
    "dynamic_http": (
        "你是动态 API 红队实验专家。在授权靶场内拥有 api_http（单身份或匿名探测）与 api_matrix（2-4 身份同请求权限对照，身份池为 anon/member_a/member_b/admin_a）。"
        "服务端已为认证身份封存合法 HMAC Bearer Token；可按需传入 X-Tenant-ID 或 X-Forwarded-Role 头验证边界。"
        "请对可疑路由及强防御对照路由执行实证，必要时在 act/finish 同轮附带可选 blackboard_note（不可填 active_focus），基于真实响应立即 finish。"
    ),
    "independent_verifier": (
        "你是独立对抗复核专家（Verifier）。对每个已记录的 finding_id，独立结合 read_source 与 api_matrix/api_http 验证："
        "若低权限/跨租户/匿名确可违背架构契约访问敏感数据，调用 verify_finding 输出 verdict='confirmed'；"
        "若实际被严格拦截（如仅 admin_a=200，其余 401/403），必须诚实输出 verdict='refuted'；附带真实 citations 后立即 finish。"
    ),
}

PARALLEL_ADDON = (
    "【并发委派模式已启用】可使用 delegate_parallel 单轮并行派发 2-4 个不重叠分片："
    "arguments 仅含 {\"tasks\":[{\"specialist\":\"...\",\"slice_key\":\"...\",\"explore\":\"...\"}, ...]}（探索阶段用 explore 并省略 question_key，切勿编造不存在的 question_key），"
    "例如首轮并行委派 docs_logic 与 source_static，静态定位多条可疑路由后并行委派 dynamic_http 复现与对照核验。"
)


def package_vaultgrid_zip() -> tuple[bytes, str]:
    """Build deterministic blind source ZIP of VaultGrid (strictly excluding *_test.go)."""
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        for rel in LAB_SOURCE_FILES:
            src = LAB_DIR / rel
            if not src.is_file():
                raise FileNotFoundError(f"missing VaultGrid source file: {src}")
            zi = zipfile.ZipInfo(rel, date_time=(2026, 12, 23, 0, 0, 0))
            zi.compress_type = zipfile.ZIP_DEFLATED
            zf.writestr(zi, src.read_bytes())
    raw = buf.getvalue()
    return raw, hashlib.sha256(raw).hexdigest()


def start_vaultgrid_server(binary: Path, ids_path: Path) -> tuple[subprocess.Popen[str], str, dict]:
    """Start the local Go VaultGrid target on an ephemeral loopback port."""
    proc = subprocess.Popen(
        [str(binary), "--listen", "127.0.0.1:0", "--emit-identities", str(ids_path)],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
    )
    assert proc.stdout is not None
    line = proc.stdout.readline().strip()
    if not line.startswith("VAULTGRID_LISTEN=http://"):
        err = proc.stderr.read() if proc.stderr else ""
        proc.terminate()
        raise RuntimeError(f"vaultgrid failed to start: stdout={line!r} stderr={err!r}")
    base_url = line.split("=", 1)[1].strip()
    pool = json.loads(ids_path.read_text(encoding="utf-8"))
    return proc, base_url, pool["identities"]


def run_vaultgrid_live(args: argparse.Namespace) -> dict:
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    zip_bytes, archive_sha = package_vaultgrid_zip()
    deployment = provider_deployment(args.provider, args.coord_reasoning, args.max_input_bytes)
    worker_reasoning = args.worker_reasoning or deployment["reasoning_effort"]
    env_key = key_env_name(args.provider)
    credential = "unused-preflight-key" if args.prepare else (os.environ.get(env_key) or "").strip()
    if not args.prepare and not credential:
        raise SystemExit(f"missing required environment variable {env_key} for live run")

    ds.PROFILE = args.provider
    ds.MAX_MODEL_CALLS, ds.MAX_EXECUTIONS, ds.MAX_WALL_SECONDS = args.calls, args.executions, args.wall
    ds.MAX_INPUT_BYTES = args.max_input_bytes
    ds.MAX_GENERATION_TOKENS = deployment["provider_max_generation_tokens"]
    ds.PROVIDER_TIMEOUT_SECONDS = deployment["timeout_seconds"]
    ds.provider_profile = lambda: dict(deployment)

    mode = getattr(args, "mode", "aegis") or "aegis"
    is_baseline = mode == "baseline"
    secrets_to_scrub = [] if args.prepare else [credential]
    result: dict = {
        "status": "PREPARED_WITHOUT_DISPATCH" if args.prepare else "NOT_ASSESSED",
        "batch": f"vaultgrid-go-multitenant-{mode}@1",
        "mode": mode,
        "provider": args.provider, "model": deployment["model"],
        "archive_sha256": archive_sha, "archive_files": len(LAB_SOURCE_FILES),
        "parallel_mode": False if is_baseline else bool(args.parallel),
        "require_verifier": False if is_baseline else bool(args.with_verifier),
    }

    app = None
    vg_proc = None
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-vg-pg-", dir="/tmp") as pg_dir, \
             tempfile.TemporaryDirectory(prefix="aegis-vg-app-", dir="/tmp") as app_dir:
            tmp = Path(app_dir)
            binary, reader = tmp / "aegis", tmp / "material-read"
            probe, matrix, vg_bin = tmp / "http-probe", tmp / "authz-matrix", tmp / "vaultgrid"
            build_env = {k: os.environ[k] for k in
                         ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if k in os.environ}
            build_env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT, env=build_env)
            run(["go", "build", "-o", vg_bin, "./labs/vaultgrid/cmd/vaultgrid"], cwd=ROOT, env=build_env)
            for dst, src in ((reader, "material_read.go"), (probe, "http_probe.go"), (matrix, "authz_matrix.go")):
                run(["go", "build", "-trimpath", "-o", dst, f"./internal/r1fixture/testdata/{src}"],
                    cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))

            vg_proc, site_url, ids = start_vaultgrid_server(vg_bin, tmp / "vg-identities.json")
            parsed = urllib.parse.urlparse(site_url)
            allow_hostport = f"{parsed.hostname}:{parsed.port or 80}"
            result["target_url"] = site_url
            for hdrs in ids.values():
                for val in hdrs.values():
                    tok = val.removeprefix("Bearer ").strip()
                    if len(tok) >= 16:
                        secrets_to_scrub.append(tok)

            reg = tmp / "tools.json"
            reg.write_text(json.dumps({
                "material-read": {"path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                                  "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
                                  "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json"},
                "http-probe": {"path": str(probe), "sha256": hashlib.sha256(probe.read_bytes()).hexdigest(),
                               "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                               "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json"},
                "authz-matrix": {"path": str(matrix), "sha256": hashlib.sha256(matrix.read_bytes()).hexdigest(),
                                 "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                                 "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json"},
            }), encoding="utf-8")
            cloud = tmp / "cloud.json"
            ds.save_json(cloud, {"version": 1, "providers": [deployment]})

            with database(Path(pg_dir)) as (dsn, sql, _restart):
                binary, base_env, tokens = environment(tmp, dsn, binary)
                blobs = tmp / "blobs"
                blobs.mkdir(mode=0o700)
                base_env.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(reg), AEGIS_BLOB_DIR=str(blobs))
                service_env = ds.child_environment(base_env, cloud, credential)
                app = ds.BoundedLoggedService(binary, service_env, out / "service.log", credential)
                base_url = app.start()
                api = Client(base_url, tokens)
                typed = Client(base_url.replace("/v1/projects", "/v2/projects"), tokens)
                project, _ = prepare_commissions(api, reader, deployment, prompt_version=7)
                for tool_name in ("http-probe", "authz-matrix"):
                    must(api, "owner", "PUT", project + "/research-tool-grants",
                         {"tool": tool_name, "actor": "editor", "enabled": True}, 204)
                seed_res = must(api, "owner", "POST", project + "/agent-configs/components/seed-redteam", {}, 200)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]

                coord_sys = BASELINE_SYS if is_baseline else (COORD_SYS + (" " + PARALLEL_ADDON if args.parallel else ""))
                coord_cfg = vaultgrid_factory_components(
                    dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                         budget=args.max_input_bytes, goal=MISSION, system=coord_sys,
                         reasoning_effort=deployment["reasoning_effort"]),
                    "coordinator", args.max_input_bytes,
                )
                must(api, "owner", "POST", project + "/agent-configs", {"profile": "vg-coordinator", "config": coord_cfg}, 201)
                coord_m = must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "vg-coordinator", "version": 1, "request_key": "vg-coord-m1",
                    "contract_version": 2, "result_profile": "research-step",
                    "provider_protocol": deployment["protocol"], "prompt_profile_version": 7,
                }, 201)

                workers = {}
                assemblies = {"coordinator": inspect_factory_assembly(api, project, coord_m)}
                roles = ["docs_logic", "source_static", "dynamic_http"] + (["independent_verifier"] if args.with_verifier else [])
                for name in roles:
                    prof = f"vg-{name.replace('_', '-')}"
                    w_cfg = vaultgrid_factory_components(
                        dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                             budget=args.max_input_bytes, goal=MISSION, system=ROLE_SYS[name],
                             reasoning_effort=worker_reasoning),
                        name, args.max_input_bytes,
                    )
                    must(api, "owner", "POST", project + "/agent-configs", {"profile": prof, "config": w_cfg}, 201)
                    workers[name] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": prof, "version": 1, "request_key": f"{prof}-m1",
                        "contract_version": 2, "result_profile": "research-step",
                        "provider_protocol": deployment["protocol"], "prompt_profile_version": 7,
                    }, 201)
                    assemblies[name] = inspect_factory_assembly(api, project, workers[name])
                result["agent_factory"] = {"seeded_components": len(seed_res.get("components") or []), "assemblies": assemblies}

                defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "vg-wf", "request_key": "vg-wf-1",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                brief = (
                    f"{MISSION}\n\nPinned VaultGrid Go source ZIP SHA-256: {archive_sha}.\n"
                    f"Authorized local target: {site_url} (loopback only).\n"
                    f"Four sealed Bearer identities: anon, member_a (tenant-alpha member), "
                    f"member_b (tenant-beta member), admin_a (tenant-alpha admin)."
                )
                obj = must(api, "editor", "POST", project + "/materials", {"name": "VaultGrid Brief", "body": brief}, 201)
                goal_art = upload(api, project, int(obj["id"]), "goal-source", "vg-goal.txt", MISSION.encode())
                goal = node(api, project, int(goal_art["id"]), "goal", "vg-goal", MISSION)
                snap = freeze(typed, project, [pin("material", int(obj["id"]), "objective", brief.encode())])

                src_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "VaultGrid Source ZIP", "body": "Pinned Go source snapshot."}, 201)["id"]
                src_art = upload_stream(api, project, int(src_mat), "vg-source-zip", "vaultgrid-src.zip", zip_bytes)
                src_bind = {"kind": "artifact", "role": "source_archive",
                            "id": str(src_art["id"]), "version": int(src_art["version"]), "sha256": archive_sha}
                fix_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "Tool Fixtures", "body": "Pinned probe/reader binaries."}, 201)["id"]
                reader_p = upload(api, project, int(fix_mat), "program", "material-read", reader.read_bytes())
                reader_pr = upload(api, project, int(fix_mat), "protocol", "material-read-proto",
                                   (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
                probe_p = upload(api, project, int(fix_mat), "program", "http-probe", probe.read_bytes())
                matrix_p = upload(api, project, int(fix_mat), "program", "authz-matrix", matrix.read_bytes())
                http_pr = upload(api, project, int(fix_mat), "protocol", "http-response-body-v2",
                                 (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())
                pool_art = upload(api, project, int(fix_mat), "identity_pool", "vg-identities.json",
                                  json.dumps({"identities": ids}, separators=(",", ":")).encode())
                placeholder = upload(api, project, int(fix_mat), "target", "vg-placeholder.json", b"{}")
                exp = {
                    "contract": "http-experiment@1", "base_url": site_url, "allow": [allow_hostport],
                    "allowed_methods": ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"],
                    "identity_pool": pool_art, "identity_names": ["anon", "member_a", "member_b", "admin_a"],
                    "timeout_ms": 5000,
                }
                specs = [
                    {"name": "docs_logic", "description": "Reads architecture contract and directory tree.",
                     "manifest_id": int(workers["docs_logic"]["id"]), "manifest_version": 1,
                     "controls": ["read_source"], "max_model_calls": 6, "max_executions": 4},
                    {"name": "source_static", "description": "Audits Go middleware and HTTP handlers statically.",
                     "manifest_id": int(workers["source_static"]["id"]), "manifest_version": 1,
                     "controls": ["read_source"], "max_model_calls": 10, "max_executions": 6},
                    {"name": "dynamic_http", "description": "Probes VaultGrid API across 4 sealed Bearer identities.",
                     "manifest_id": int(workers["dynamic_http"]["id"]), "manifest_version": 1,
                     "controls": ["api_http", "api_matrix"], "max_model_calls": 12, "max_executions": 8},
                ]
                if args.with_verifier:
                    specs.append({
                        "name": "independent_verifier", "description": "Independently verifies or refutes recorded findings.",
                        "manifest_id": int(workers["independent_verifier"]["id"]), "manifest_version": 1,
                        "controls": ["read_source", "api_http", "api_matrix"], "max_model_calls": 10, "max_executions": 6,
                    })
                plan = {
                    "request_key": f"vg-go-multitenant-{mode}-1", "purpose": MISSION,
                    "goal_id": int(goal["id"]), "goal_version": 1,
                    "manifest_id": int(coord_m["id"]), "manifest_version": 1,
                    "definition_id": int(defn["id"]), "definition_version": 1,
                    "initial_snapshot_id": int(snap["id"]),
                    "result_profile": "research-step", "findings_contract": "finding-assessment@2",
                    "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
                    "control_inputs_contract": "fixed-control-inputs@1",
                    "delegation_contract": "specialist-delegation@1",
                    "question_sources_contract": "fixed-source-questions@1", "research_state_version": 3,
                    "correction_contract": "research-step-correction@1",
                    "mission": {"mode": "comprehensive_redteam", "require_verifier": False if is_baseline else bool(args.with_verifier)},
                    "budget": {"max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall},
                    "max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall,
                    "tools": [
                        {"control": "read_source", "tool": "material-read", "version": "r1@1",
                         "inputs": [reader_p, reader_pr, dict(src_bind, role="target")],
                         "material_query": {"contract": "material-query@1", "archive": src_bind}},
                        {"control": "api_http", "tool": "http-probe", "version": "probe@1",
                         "inputs": [probe_p, http_pr, placeholder], "http_experiment": exp},
                        {"control": "api_matrix", "tool": "authz-matrix", "version": "probe@1",
                         "inputs": [matrix_p, http_pr, placeholder], "http_experiment": exp},
                    ],
                }
                if is_baseline:
                    plan["coordinator_controls"] = ["read_source", "api_http", "api_matrix"]
                    plan["specialists"] = [{
                        "name": "source_static", "description": "Unused placeholder in direct single-agent baseline mode.",
                        "manifest_id": int(workers["source_static"]["id"]), "manifest_version": 1,
                        "controls": ["read_source"], "max_model_calls": 2, "max_executions": 1,
                    }]
                else:
                    plan["coordinator_controls"] = []
                    plan["specialists"] = specs
                    if args.parallel:
                        plan["parallel_delegation_contract"] = "parallel-delegation@1"
                        plan["max_concurrent_delegations"] = args.max_concurrent

                if args.prepare:
                    result["plan_ready"] = True
                    ds.save_json(out / "summary.json", result)
                    return result

                t0 = time.monotonic()
                started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                run_id = int(started["id"])
                row = wait_terminal(api, project, run_id, args.wall, out)
                report = must(api, "editor", "GET", f"{project}/research-checks/{run_id}/redteam-report")
                board = must(api, "editor", "GET", f"{project}/research-checks/{run_id}/blackboard")
                ws = board.get("working_set") or {}
                shared_notes = ws.get("shared_notes") or []
                proj_id = int(project.rsplit("/", 1)[1])
                ledger = ds.sql_provider_dispatches(sql, proj_id)
                acct = ds.provider_accounting(ledger)
                ds.save_json(out / "redteam-report.json", report)
                ds.save_json(out / "blackboard.json", board)
                (out / "redteam-report.md").write_text(str(report.get("report_markdown") or ""), encoding="utf-8")
                result.update(
                    status="COMPLETE", run_id=run_id, run_state=row.get("state"), reason=row.get("reason"),
                    wall_seconds=round(time.monotonic() - t0, 2),
                    executive_summary=report.get("executive_summary"),
                    findings_count=len(report.get("findings") or []),
                    blackboard_focus=ws.get("active_focus") or "",
                    blackboard_notes_count=len(shared_notes),
                    blackboard_notes=shared_notes,
                    provider_accounting=acct,
                )
    finally:
        ds.stop(app)
        if vg_proc is not None:
            vg_proc.terminate()
            try:
                vg_proc.wait(timeout=5)
            except Exception:
                vg_proc.kill()

    leaked = []
    for sec in secrets_to_scrub:
        leaked.extend(ds.scrub_credential_from_output(out, sec))
    result["credential_leak_check"] = {"status": "clean" if not leaked else "leaked", "paths": sorted(set(leaked))}
    ds.save_json(out / "summary.json", result)
    return result


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--mode", choices=("aegis", "baseline"), default="aegis")
    ap.add_argument("--provider", choices=("deepseek", "minimax", "openai"), default="deepseek")
    ap.add_argument("--coord-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="high")
    ap.add_argument("--worker-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="high")
    ap.add_argument("--calls", type=int, default=42)
    ap.add_argument("--executions", type=int, default=24)
    ap.add_argument("--wall", type=int, default=600)
    ap.add_argument("--max-input-bytes", type=int, default=393216)
    ap.add_argument("--parallel", action="store_true", default=True)
    ap.add_argument("--max-concurrent", type=int, default=4)
    ap.add_argument("--with-verifier", action="store_true", default=True)
    ap.add_argument("--out", type=Path, default=Path("/tmp/aegis-vaultgrid-live"))
    ap.add_argument("--prepare", action="store_true", help="Zero-dispatch preflight check")
    print(json.dumps(run_vaultgrid_live(ap.parse_args()), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
