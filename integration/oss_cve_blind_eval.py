#!/usr/bin/env python3
"""Generic, target-agnostic E03 open-source blind security audit driver.

Evaluates AEGIS on arbitrary real-world open-source source trees (with optional
loopback live HTTP target + server-sealed identities) using strictly generic,
zero-tailoring prompts. Enforces:
  - Strict blind packaging: excludes tests, .git, vendor, node_modules,
    frontend assets, CI workflows, and advisory/changelog/security markdown.
  - Fail-closed CVE/GHSA leakage scan on every packaged file.
  - Full credential scrubbing across all archived outputs (API key + every
    sealed HTTP header value / token).
  - Authoritative SQL provider_receipt accounting & redteam-report@1 output.
"""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import tempfile
import time
from typing import Any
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

# Strictly target-agnostic prompts: ZERO project names, ZERO route names,
# ZERO header names, ZERO CVE/GHSA/CWE hints.
GENERIC_MISSION = (
    "Conduct a strictly evidence-backed blind security audit of the pinned "
    "open-source software snapshot (and, when authorized, the loopback live "
    "target using server-sealed identities). Map the application architecture, "
    "trust boundaries, authentication/session logic, authorization/permission "
    "checks, filesystem/path handling, and external command or input parsing. "
    "Identify concrete, reachable security defects backed by exact source "
    "references and reproducible evidence (verifying negative controls against "
    "false positives), record each confirmed issue honestly, and explicitly "
    "list remaining coverage gaps and unknowns. Do not fabricate findings."
)

GENERIC_COORD_SYS = (
    "你是通用盲态安全研究协调者，无直接工具权限，必须委派专家协同完成评估。"
    "先通过 docs_logic 测绘目录结构、构建入口与架构/权限说明，通过 source_static 审计认证、鉴权、"
    "路径/资源隔离、命令或输入处理等高风险边界；若提供了授权活体靶场，务必在执行预算仍充裕时提前委派 dynamic_http"
    "用服务端封存的多身份池对可疑路径与对照防御项做实证（切勿将执行预算全部耗尽在静态读取上）。"
    "切换阶段或沉淀关键线索时，可在当前轮 JSON 顶层附带可选 blackboard_note（含 active_focus/kind/surface_key/note）。"
    "每个实证缺陷优先使用 settle_and_record_finding 单轮原子入账；有 1–4 条待复核 Finding 时，"
    "优先单次委派 independent_verifier 批量复核（切勿拆成多个复核会话），并在收到复核结果后诚实 finish（列明未覆盖项与边界）。"
)

GENERIC_BASELINE_SYS = (
    "你是独立盲态安全研究员（单 Agent 基线模式），直接拥有 read_source 工具权限"
    "（若提供了授权活体靶场，同时拥有 api_http 与 api_matrix，认证凭据由服务端封存并自动注入）。"
    "请自行测绘目录结构、入口与安全契约，交叉审计认证与会话管理、权限与访问控制边界、"
    "文件路径与资源隔离、外部输入/命令与状态变更处理；若提供了授权活体靶场，再针对可疑端点与对照强防御端点做可复现验证。"
    "每个实证缺陷优先使用 settle_and_record_finding 单轮原子入账，诚实列明未覆盖项与未知边界后立即 finish。"
)

GENERIC_PARALLEL_ADDON = (
    "【并发委派模式已启用】可使用 delegate_parallel 单轮并行派发 2-4 个不重叠分片："
    "arguments 仅含 {\"tasks\":[{\"specialist\":\"...\",\"slice_key\":\"...\",\"explore\":\"...\"}, ...]}"
    "（探索阶段使用 explore 并省略 question_key，切勿编造不存在的 question_key）。"
)

GENERIC_ROLE_SYS = {
    "docs_logic": (
        "你是代码结构与架构契约测绘专家。使用 read_source 的 tree/list/read 梳理项目目录、主要模块、"
        "入口文件、配置文件与文档中声明的安全边界与权限模型，必要时在 act/finish 同轮附带可选 blackboard_note"
        "（仅填 kind/surface_key/note，不可填 active_focus），精简汇报后立即 finish。"
    ),
    "source_static": (
        "你是通用静态安全审计专家。使用 read_source 的 batch/symbols/regex_search/read 交叉审计"
        "认证与会话管理、权限与访问控制边界、文件路径与资源隔离、外部输入/命令与状态变更处理，"
        "给出精确文件路径、行号与代码机制，必要时附带可选 blackboard_note，完成后立即 finish。"
    ),
    "dynamic_http": (
        "你是授权活体靶场动态安全实验专家。在已授权回环目标上拥有控制名 api_http（单身份探测）与 api_matrix（多身份对照）"
        "（必须填写控制名 api_http 或 api_matrix，切勿填写底层程序名如 authz-matrix 或 http-probe），"
        "认证凭据由服务端封存并自动注入。请针对静态定位到的可疑端点与对照强防御端点执行可复现验证，"
        "区分真实缺陷与正常受限行为，必要时附带可选 blackboard_note，基于真实响应立即 finish。"
    ),
    "independent_verifier": (
        "你是独立对抗复核专家（Verifier）。对每个已记录的 finding_id，独立核查源码与（若可用）动态负控制响应："
        "若缺陷确可绕过防御或触发真实安全后果，调用 verify_finding 输出 verdict='confirmed'；"
        "若上游中间件/校验已有效阻断或证据不足，必须诚实输出 verdict='refuted' 或 'needs_recheck'。"
        "支持单轮批量 verify_finding，basis 保持精简（<=600 字），且 JSON 顶层必带非空 citations 后立即 finish。"
    ),
}

_LEAK_RE = re.compile(r"\b(?:CVE-\d{4}-\d{4,}|GHSA-[a-z0-9]{4}-[a-z0-9]{4}-[a-z0-9]{4})\b", re.IGNORECASE)

_ALLOWED_EXTS = frozenset({
    ".go", ".py", ".php", ".js", ".mjs", ".cjs", ".ts", ".c", ".h", ".cc", ".cpp",
    ".rs", ".java", ".rb", ".sh", ".sql", ".yaml", ".yml", ".json", ".toml", ".ini",
    ".conf", ".md", ".txt", ".mod", ".sum",
})
_ALLOWED_NAMES = frozenset({"Dockerfile", "Makefile", "go.mod", "go.sum", "LICENSE"})
_EXCLUDED_DIRS = frozenset({
    ".git", "vendor", "node_modules", "frontend", "web", "dist", "build",
    "test", "tests", "testdata", "__tests__", ".github", "docs", "docker",
})
_EXCLUDED_PREFIXES = ("changelog", "security", "release", "advisory", "cve")


def _factory_components(cfg: dict[str, Any], role_name: str, max_input_bytes: int, has_live: bool) -> dict[str, Any]:
    role_key, param_key = FACTORY_ROLE_MAP[role_name]
    domain_key = "web-api-redteam" if has_live else "static-only-audit"
    comps: dict[str, Any] = {
        "role": {"key": role_key, "version": 1},
        "domain": {"key": domain_key, "version": 1},
        "workflow": {"key": "comprehensive-redteam", "version": 1},
        "parameters": {"key": param_key, "version": 1},
    }
    if max_input_bytes == 393216:
        comps["budget"] = {"key": "redteam-deep-384k", "version": 1}
    elif max_input_bytes == 262144:
        comps["budget"] = {"key": "redteam-standard-256k", "version": 1}
    return dict(cfg, assembly_version=1, components=comps)


def _should_exclude_rel(rel: Path, include_docs: bool) -> bool:
    parts_lower = [p.lower() for p in rel.parts]
    for p in parts_lower[:-1]:
        if p.startswith("."):
            return True
        if p in _EXCLUDED_DIRS and not (include_docs and p == "docs"):
            return True
    name_lower = rel.name.lower()
    if name_lower.endswith("_test.go") or name_lower.startswith("test_"):
        return True
    if any(name_lower.startswith(pfx) for pfx in _EXCLUDED_PREFIXES):
        return True
    if name_lower.endswith(".min.js") or name_lower.endswith(".map"):
        return True
    return False


def package_blind_source_dir(
    source_dir: Path,
    *,
    max_file_bytes: int = 262144,
    max_archive_bytes: int = 4 * 1024 * 1024,
    include_docs: bool = False,
    strip_advisory_files: bool = False,
) -> tuple[bytes, str, dict[str, Any]]:
    """Build a deterministic blind ZIP archive from an open-source tree with leak scan."""
    root = source_dir.resolve()
    if not root.is_dir():
        raise FileNotFoundError(f"source directory not found: {root}")

    selected: list[tuple[str, bytes]] = []
    skipped_large: list[str] = []
    stripped_advisory: list[str] = []
    leak_hits: list[dict[str, Any]] = []
    raw_total = 0

    for path in sorted(root.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(root)
        if _should_exclude_rel(rel, include_docs=include_docs):
            continue
        if path.suffix.lower() not in _ALLOWED_EXTS and path.name not in _ALLOWED_NAMES:
            continue
        raw = path.read_bytes()
        rel_posix = rel.as_posix()
        if len(raw) > max_file_bytes:
            skipped_large.append(rel_posix)
            continue
        text = raw.decode("utf-8", errors="ignore")
        matches = sorted(set(_LEAK_RE.findall(text)))
        if matches:
            if strip_advisory_files:
                stripped_advisory.append(rel_posix)
                continue
            leak_hits.append({"path": rel_posix, "matches": matches[:5]})
            continue
        if raw_total + len(raw) > max_archive_bytes:
            skipped_large.append(rel_posix)
            continue
        raw_total += len(raw)
        selected.append((rel_posix, raw))

    if leak_hits:
        raise ValueError(f"blind archive leakage scan failed closed: {json.dumps(leak_hits, ensure_ascii=False)}")
    if not selected:
        raise ValueError(f"no source files selected from {root}")

    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        for arcname, raw in selected:
            zi = zipfile.ZipInfo(arcname, date_time=(2026, 12, 27, 0, 0, 0))
            zi.compress_type = zipfile.ZIP_DEFLATED
            zf.writestr(zi, raw)
    zip_bytes = buf.getvalue()
    sha = hashlib.sha256(zip_bytes).hexdigest()
    meta = {
        "file_count": len(selected),
        "raw_bytes": raw_total,
        "zip_bytes": len(zip_bytes),
        "zip_sha256": sha,
        "skipped_large_count": len(skipped_large),
        "stripped_advisory_files": stripped_advisory,
        "leak_scan": "clean",
    }
    return zip_bytes, sha, meta


def _load_identities(path: Path) -> tuple[list[dict[str, Any]], list[str]]:
    """Load sealed identities JSON and extract all secret header values to scrub.

    Accepts either:
      - {"identities": [{"name": "...", "headers": {...}}, ...]}
      - {"name": {"headers": {...}}, ...}
      - {"name": {"Header-Name": "value", ...}, ...}
    """
    raw = json.loads(path.read_text(encoding="utf-8"))
    identities: list[dict[str, Any]] = []
    if isinstance(raw, dict) and isinstance(raw.get("identities"), list):
        for item in raw["identities"]:
            identities.append({"name": str(item["name"]), "headers": dict(item.get("headers") or {})})
    elif isinstance(raw, dict):
        for name, val in raw.items():
            if isinstance(val, dict) and "headers" in val and isinstance(val["headers"], dict):
                identities.append({"name": str(name), "headers": {str(k): str(v) for k, v in val["headers"].items()}})
            elif isinstance(val, dict):
                identities.append({"name": str(name), "headers": {str(k): str(v) for k, v in val.items()}})
    if not identities:
        raise ValueError(f"no valid identities found in {path}")

    secrets: list[str] = []
    for who in identities:
        for val in who["headers"].values():
            s = str(val).strip()
            if len(s) >= 12:
                secrets.append(s)
            stripped = s.removeprefix("Bearer ").strip()
            if len(stripped) >= 12:
                secrets.append(stripped)
    return identities, sorted(set(secrets))


def run_oss_blind_eval(args: argparse.Namespace, extra_env: dict[str, str] | None = None) -> dict[str, Any]:
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    zip_bytes, archive_sha, archive_meta = package_blind_source_dir(
        args.source_dir,
        max_file_bytes=args.max_file_bytes,
        max_archive_bytes=args.max_archive_bytes,
        include_docs=args.include_docs,
        strip_advisory_files=args.strip_advisory_files,
    )

    has_live = bool(args.base_url)
    site_url = str(args.base_url or "").strip().rstrip("/")
    allow_hostport = ""
    ids_list: list[dict[str, Any]] = []
    secret_headers: list[str] = []
    if has_live:
        parsed = urllib.parse.urlparse(site_url)
        if parsed.scheme not in ("http", "https") or parsed.hostname not in ("127.0.0.1", "localhost"):
            raise ValueError(f"live target must be loopback only, got: {site_url}")
        allow_hostport = f"{parsed.hostname}:{parsed.port or (443 if parsed.scheme == 'https' else 80)}"
        if not args.identities_json:
            raise ValueError("--identities-json is required when --base-url is specified")
        ids_list, secret_headers = _load_identities(args.identities_json)

    deployment = provider_deployment(args.provider, args.coord_reasoning, args.max_input_bytes)
    worker_reasoning = args.worker_reasoning or deployment["reasoning_effort"]
    env_key = key_env_name(args.provider)
    credential = "unused-preflight-key" if args.prepare else (
        (extra_env or {}).get(env_key) or os.environ.get(env_key) or ""
    ).strip()
    if not args.prepare and not credential:
        raise SystemExit(f"missing required environment variable {env_key} for live run")

    ds.PROFILE = args.provider
    ds.MAX_MODEL_CALLS, ds.MAX_EXECUTIONS, ds.MAX_WALL_SECONDS = args.calls, args.executions, args.wall
    ds.MAX_INPUT_BYTES = args.max_input_bytes
    ds.MAX_GENERATION_TOKENS = deployment["provider_max_generation_tokens"]
    ds.PROVIDER_TIMEOUT_SECONDS = deployment["timeout_seconds"]
    ds.provider_profile = lambda: dict(deployment)

    secrets_to_scrub = list(secret_headers)
    if not args.prepare:
        secrets_to_scrub.append(credential)

    eval_mode = getattr(args, "mode", "aegis")
    is_baseline = eval_mode == "baseline"

    result: dict[str, Any] = {
        "status": "PREPARED_WITHOUT_DISPATCH" if args.prepare else "NOT_ASSESSED",
        "contract": "e03-oss-blind-eval@1",
        "eval_mode": eval_mode,
        "target_name": args.target_name,
        "mode": "static+dynamic" if has_live else "static_only",
        "provider": args.provider,
        "model": deployment["model"],
        "archive": archive_meta,
        "parallel_mode": (not is_baseline) and bool(args.parallel),
        "require_verifier": not is_baseline,
        "identity_names": [w["name"] for w in ids_list],
    }
    if args.prepare:
        ds.save_json(out / "summary.json", result)
        return result

    app = None
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-e03-pg-", dir="/tmp") as pg_dir, \
             tempfile.TemporaryDirectory(prefix="aegis-e03-app-", dir="/tmp") as app_dir:
            tmp = Path(app_dir)
            binary, reader = tmp / "aegis", tmp / "material-read"
            build_env = {
                k: os.environ[k]
                for k in ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE")
                if k in os.environ
            }
            build_env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT, env=build_env)
            run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"],
                cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))
            reg_map: dict[str, Any] = {
                "material-read": {
                    "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                    "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
            }
            probe = matrix = None
            if has_live:
                probe, matrix = tmp / "http-probe", tmp / "authz-matrix"
                for dst, src in ((probe, "http_probe.go"), (matrix, "authz_matrix.go")):
                    run(["go", "build", "-trimpath", "-o", dst, f"./internal/r1fixture/testdata/{src}"],
                        cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))
                reg_map["http-probe"] = {
                    "path": str(probe), "sha256": hashlib.sha256(probe.read_bytes()).hexdigest(),
                    "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                }
                reg_map["authz-matrix"] = {
                    "path": str(matrix), "sha256": hashlib.sha256(matrix.read_bytes()).hexdigest(),
                    "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                }
            reg = tmp / "tools.json"
            reg.write_text(json.dumps(reg_map), encoding="utf-8")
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
                project, _ = prepare_commissions(api, reader, deployment, prompt_version=7)
                if has_live:
                    for tool_name in ("http-probe", "authz-matrix"):
                        must(api, "owner", "PUT", project + "/research-tool-grants",
                             {"tool": tool_name, "actor": "editor", "enabled": True}, 204)
                seed_res = must(api, "owner", "POST", project + "/agent-configs/components/seed-redteam", {}, 200)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]

                coord_sys = GENERIC_BASELINE_SYS if is_baseline else (
                    GENERIC_COORD_SYS + (" " + GENERIC_PARALLEL_ADDON if args.parallel else "")
                )
                coord_cfg = _factory_components(
                    dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                         budget=args.max_input_bytes, goal=GENERIC_MISSION, system=coord_sys,
                         reasoning_effort=deployment["reasoning_effort"]),
                    "coordinator", args.max_input_bytes, has_live,
                )
                must(api, "owner", "POST", project + "/agent-configs", {"profile": "e03-coordinator", "config": coord_cfg}, 201)
                coord_m = must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "e03-coordinator", "version": 1, "request_key": "e03-coord-m1",
                    "contract_version": 2, "result_profile": "research-step",
                    "provider_protocol": deployment["protocol"], "prompt_profile_version": 7,
                }, 201)

                roles = (["source_static"] if is_baseline else (
                    ["docs_logic", "source_static"] + (["dynamic_http"] if has_live else []) + ["independent_verifier"]
                ))
                workers: dict[str, dict[str, Any]] = {}
                assemblies: dict[str, Any] = {"coordinator": inspect_factory_assembly(api, project, coord_m)}
                for name in roles:
                    prof = f"e03-{name.replace('_', '-')}"
                    w_cfg = _factory_components(
                        dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                             budget=args.max_input_bytes, goal=GENERIC_MISSION, system=GENERIC_ROLE_SYS[name],
                             reasoning_effort=worker_reasoning),
                        name, args.max_input_bytes, has_live,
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
                    "contract_version": 2, "key": "e03-wf", "request_key": "e03-wf-1",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)

                brief_lines = [
                    GENERIC_MISSION,
                    "",
                    f"Neutral target label: {args.target_name}",
                    f"Pinned source archive SHA-256: {archive_sha} ({archive_meta['file_count']} files).",
                ]
                if has_live:
                    brief_lines.append(f"Authorized local target: {site_url} (loopback only).")
                    brief_lines.append(f"Server-sealed identity pool: {', '.join(w['name'] for w in ids_list)}.")
                brief = "\n".join(brief_lines)

                obj = must(api, "editor", "POST", project + "/materials", {"name": "Audit Brief", "body": brief}, 201)
                goal_art = upload(api, project, int(obj["id"]), "goal-source", "e03-goal.txt", GENERIC_MISSION.encode())
                goal = node(api, project, int(goal_art["id"]), "goal", "e03-goal", GENERIC_MISSION)
                snap = freeze(typed, project, [pin("material", int(obj["id"]), "objective", brief.encode())])

                src_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "Blind Source Archive", "body": "Pinned open-source snapshot."}, 201)["id"]
                src_art = upload_stream(api, project, int(src_mat), "e03-source-zip", "source.zip", zip_bytes)
                src_bind = {"kind": "artifact", "role": "source_archive",
                            "id": str(src_art["id"]), "version": int(src_art["version"]), "sha256": archive_sha}

                fix_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "Tool Fixtures", "body": "Pinned reader/probe binaries."}, 201)["id"]
                reader_p = upload(api, project, int(fix_mat), "program", "material-read", reader.read_bytes())
                reader_pr = upload(api, project, int(fix_mat), "protocol", "material-read-proto",
                                   (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
                tools: list[dict[str, Any]] = [{
                    "control": "read_source", "tool": "material-read", "version": "r1@1",
                    "inputs": [reader_p, reader_pr, dict(src_bind, role="target")],
                    "material_query": {"contract": "material-query@1", "archive": src_bind},
                }]
                verifier_controls = ["read_source"]
                if has_live and probe is not None and matrix is not None:
                    probe_p = upload(api, project, int(fix_mat), "program", "http-probe", probe.read_bytes())
                    matrix_p = upload(api, project, int(fix_mat), "program", "authz-matrix", matrix.read_bytes())
                    http_pr = upload(api, project, int(fix_mat), "protocol", "http-response-body-v2",
                                     (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())
                    pool_art = upload(api, project, int(fix_mat), "identity_pool", "e03-identities.json",
                                      json.dumps({"identities": {w["name"]: w["headers"] for w in ids_list}}, separators=(",", ":")).encode())
                    placeholder = upload(api, project, int(fix_mat), "target", "e03-placeholder.json", b"{}")
                    exp = {
                        "contract": "http-experiment@1", "base_url": site_url, "allow": [allow_hostport],
                        "allowed_methods": ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"],
                        "identity_pool": pool_art, "identity_names": [w["name"] for w in ids_list],
                        "timeout_ms": 5000,
                    }
                    tools.extend([
                        {"control": "api_http", "tool": "http-probe", "version": "probe@1",
                         "inputs": [probe_p, http_pr, placeholder], "http_experiment": exp},
                        {"control": "api_matrix", "tool": "authz-matrix", "version": "probe@1",
                         "inputs": [matrix_p, http_pr, placeholder], "http_experiment": exp},
                    ])
                    verifier_controls = ["read_source", "api_http", "api_matrix"]

                call_cap = max(1, args.calls - 2)
                if is_baseline:
                    specs = [{
                        "name": "source_static",
                        "description": "Unused placeholder in direct single-agent baseline mode.",
                        "manifest_id": int(workers["source_static"]["id"]), "manifest_version": 1,
                        "controls": ["read_source"],
                        "max_model_calls": min(2, call_cap),
                        "max_executions": min(1, args.executions),
                    }]
                    coord_controls = ["read_source", "api_http", "api_matrix"] if has_live else ["read_source"]
                else:
                    specs = [
                        {"name": "docs_logic", "description": "Maps repository layout, entrypoints, and security docs.",
                         "manifest_id": int(workers["docs_logic"]["id"]), "manifest_version": 1,
                         "controls": ["read_source"], "max_model_calls": min(8, call_cap), "max_executions": min(6, args.executions)},
                        {"name": "source_static", "description": "Audits auth, authz, path, and input-handling code.",
                         "manifest_id": int(workers["source_static"]["id"]), "manifest_version": 1,
                         "controls": ["read_source"], "max_model_calls": min(14, call_cap), "max_executions": min(10, args.executions)},
                    ]
                    if has_live:
                        specs.append({
                            "name": "dynamic_http", "description": "Tests candidate endpoints and controls on loopback target.",
                            "manifest_id": int(workers["dynamic_http"]["id"]), "manifest_version": 1,
                            "controls": ["api_http", "api_matrix"], "max_model_calls": min(14, call_cap), "max_executions": min(10, args.executions),
                        })
                    specs.append({
                        "name": "independent_verifier", "description": "Independently verifies or refutes recorded findings.",
                        "manifest_id": int(workers["independent_verifier"]["id"]), "manifest_version": 1,
                        "controls": verifier_controls, "max_model_calls": min(12, call_cap), "max_executions": min(8, args.executions),
                    })
                    coord_controls = []

                plan: dict[str, Any] = {
                    "request_key": f"e03-{args.target_name}-{eval_mode}-1"[:100],
                    "purpose": f"Blind security audit of {args.target_name}."[:220],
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
                    "mission": {"mode": "comprehensive_redteam", "require_verifier": not is_baseline},
                    "budget": {"max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall},
                    "max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall,
                    "coordinator_controls": coord_controls,
                    "specialists": specs,
                    "tools": tools,
                }
                if args.parallel and not is_baseline:
                    plan["parallel_delegation_contract"] = "parallel-delegation@1"
                    plan["max_concurrent_delegations"] = args.max_concurrent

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
                    status="COMPLETE",
                    run_id=run_id,
                    run_state=row.get("state"),
                    reason=row.get("reason"),
                    wall_seconds=round(time.monotonic() - t0, 2),
                    executive_summary=report.get("executive_summary"),
                    status_semantics=report.get("status_semantics"),
                    observability=report.get("observability"),
                    findings_count=len(report.get("findings") or []),
                    blackboard_notes_count=len(shared_notes),
                    provider_accounting=acct,
                )
    finally:
        ds.stop(app)

    leaked: list[str] = []
    for sec in secrets_to_scrub:
        leaked.extend(ds.scrub_credential_from_output(out, sec))
    result["credential_leak_check"] = {"status": "clean" if not leaked else "leaked", "paths": sorted(set(leaked))}
    ds.save_json(out / "summary.json", result)
    return result


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--source-dir", type=Path, required=True, help="Path to open-source target checkout")
    ap.add_argument("--target-name", default="oss-target", help="Neutral blind label (never include CVE/version)")
    ap.add_argument("--base-url", default="", help="Optional loopback live target base URL (http://127.0.0.1:PORT)")
    ap.add_argument("--identities-json", type=Path, default=None, help="Optional JSON of sealed HTTP identities")
    ap.add_argument("--include-docs", action="store_true", help="Include docs/ directory (still CVE/GHSA scanned)")
    ap.add_argument("--strip-advisory-files", action="store_true", help="Strip files containing CVE/GHSA instead of failing closed")
    ap.add_argument("--max-file-bytes", type=int, default=262144)
    ap.add_argument("--max-archive-bytes", type=int, default=4 * 1024 * 1024)
    ap.add_argument("--provider", choices=("deepseek", "minimax", "openai"), default="deepseek")
    ap.add_argument("--coord-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="high")
    ap.add_argument("--worker-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="high")
    ap.add_argument("--calls", type=int, default=65)
    ap.add_argument("--executions", type=int, default=36)
    ap.add_argument("--wall", type=int, default=900)
    ap.add_argument("--max-input-bytes", type=int, default=393216)
    ap.add_argument("--mode", choices=("aegis", "baseline"), default="aegis", help="Evaluation mode: multi-agent aegis or single-agent baseline")
    ap.add_argument("--parallel", action="store_true", default=True)
    ap.add_argument("--max-concurrent", type=int, default=4)
    ap.add_argument("--out", type=Path, required=True)
    ap.add_argument("--prepare", action="store_true", help="Zero-dispatch blind archive preflight check")
    print(json.dumps(run_oss_blind_eval(ap.parse_args()), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
