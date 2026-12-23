#!/usr/bin/env python3
"""Bounded real-model static + dynamic security research against the isolated
WordPress 7.1.5 Docker lab (127.0.0.1:18080) and pinned source-snapshot.zip.

Uses AEGIS's real declarative /research-checks API, material-query@1 (tree/list/
search/read), 4-identity authz-matrix, authenticated POST http-probe, 3-Worker
delegation (docs_logic / source_static / dynamic_http), shared blackboard, and
finding-assessment@2.

API keys are read strictly from environment variables and redacted from all
saved artifacts; WordPress lab session cookies are scrubbed from saved summaries.
Use --prepare for a zero-dispatch preflight.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

from acceptance import ROOT, database, run
from commission_start import prepare_commissions
from context_selection_security_devset import freeze
from core_c1_joint import pin
from core_r1_slices import node, upload
from http_fixture import Client, must
from research_acceptance import environment
import specialist_deepseek as ds
from team_collaboration_live import key_env_name, provider_deployment


EXPECTED_WP715_SHA256 = "ec65ce08fb647c1531e6a8c54a6952b328401f6f6ae77f94882609564df08c31"

MISSION = (
    "对 WordPress 7.1.5 源码快照与本机隔离靶场(127.0.0.1:18080)的 REST API 与 admin-ajax.php "
    "访问控制及 Nonce 边界开展动静结合研究：先由 docs_logic 测绘结构并核对版本，再提出可证伪问题，"
    "分别委派 source_static 核对源码守卫与 dynamic_http 执行 4 身份对照及 POST 探针，"
    "如实记录证据、分歧与边界，不得编造漏洞。"
)

COORDINATOR_SYSTEM = (
    "你是红队安全研究协调者，没有直接调用工具的权限，必须委派 docs_logic、source_static、dynamic_http 三个专业 Worker 收集证据。"
    "遵循红队攻击面分诊原则：先由 docs_logic 测绘核心目录与已安装扩展（包括 wp-content/plugins/），"
    "由 source_static 审计可疑弱守卫路由或 AJAX 处理器（例如仅检查 is_user_logged_in()、缺少能力或 Nonce 校验的接口）；"
    "一旦静态发现高风险弱守卫面，优先围绕其提出聚焦且可证伪的问题，并委派 dynamic_http 在活体靶场执行 4 身份对照实证（reproduce），"
    "不要把全部预算耗在已证实强防护的裸核接口上。在切换阶段重点或向其他 Worker 交接关键线索时，优先在任意轮次 JSON 顶层直接附带可选字段 blackboard_note"
    "（{\"active_focus\":\"当前阶段目标\",\"kind\":\"decision|clue|handoff|warning\",\"surface_key\":\"可选攻击面标识\",\"note\":\"简短协同备忘\"}），"
    "零额外轮次沉淀共享黑板（仅在关键转折点附带 1-3 次，切勿刷屏）。问题被实证（含证伪安全假设）后，按 finding-assessment@2 规范调用 record_finding 记录带完整证据引用的 Finding，再 finish；禁止编造未读取的代码或未观察到的漏洞。"
)

ROLE_SYSTEMS = {
    "docs_logic": (
        "你是资料与逻辑专家。优先使用 read_source 的 batch（单次打包 2-6 个只读查询）或 tree 快速测绘根目录、核心目录及 wp-content/plugins/ 结构，"
        "再读取版本/文档文件（如 wp-includes/version.php、readme.html），提炼版本、已安装组件与既定安全/角色权限前提，"
        "精简返回并附准确引用。不要在无意义的 list 分页上浪费预算。"
    ),
    "source_static": (
        "你是静态源码审计专家。优先使用 read_source 的 batch（合并多个只读查询）、symbols（提取 route/auth_guard/class/function 及精确行号）"
        "和 regex_search（RE2 正则）覆盖核心与 wp-content/plugins/，再用 read 精读关键权限回调与 AJAX/REST 处理函数体，"
        "若发现跨流关键线索（如弱守卫、全局 rest_pre_dispatch 过滤器或路径大小写匹配差异），可在 act 或 finish 同一轮 JSON 顶层顺带附带可选 blackboard_note"
        "（仅填 kind/surface_key/note，不可填 active_focus，不占额外轮次）写入共享黑板供动态团队接力；如实记录 mechanism 检查结果后立即 finish。"
    ),
    "dynamic_http": (
        "你是动态红队 HTTP 实验专家。你在授权靶场 127.0.0.1:18080 内拥有两个参数化实验控制项（调用时 action.tool 必须严格填控制项名 wp_http 或 wp_matrix，不要填底层工具名 authz-matrix/http-probe）："
        "wp_http（单身份或匿名自由路径/方法/Query/Headers/Body 探测）和 wp_matrix（2-4 身份同请求权限对照，身份池为 anon/subscriber/editor/admin）。"
        "服务端已为已认证身份自动注入合法的隔离 Cookie 与 X-WP-Nonce 请求头（若需测试无效 Nonce，可在 headers 中显式覆盖 X-WP-Nonce），你无需也无法伪造 Cookie；"
        "请优先对静态审计指出的可疑 REST 路由与 admin-ajax.php 动作执行 4 身份实证并顺带核验正常守卫对照，必要时在 act 或 finish 同一轮 JSON 顶层顺带附带可选 blackboard_note（仅填 kind/surface_key/note，不可填 active_focus，不占额外轮次）沉淀实测边界，基于真实响应精简汇报后立即 finish。"
    ),
}

PARALLEL_COORD_ADDON = (
    "【并发委派模式已启用】你拥有 delegate_parallel 控制项，可在单轮并行派发 2-4 个互不重叠的分片任务"
    "（arguments: {\"tasks\":[{\"specialist\":\"docs_logic|source_static|dynamic_http\",\"slice_key\":\"唯一分片标识\",\"explore\":\"聚焦目标\",\"question_key\":\"可选\"}]}）。"
    "例如：首轮可同时委派 docs_logic（目录/版本测绘）与 source_static（wp-content/plugins/ 弱守卫符号扫描）；"
    "当同时存在多个独立可疑端点（如 admin-ajax 动作与 REST 路由）或需同步进行静态补证与动态复现时，优先用 delegate_parallel 并行推进以压缩总耗时，注意同一批内 slice_key 必须互不相同。"
)

PARALLEL_LEAD_ADDONS = {
    "source_static": (
        "【两层 Map-Reduce 已启用】如分派给你的审计范围包含 2-3 个独立模块/文件/路由，你可使用 delegate_parallel"
        " 并行派发给子专家 static_micro（arguments: {\"tasks\":[{\"specialist\":\"static_micro\",\"slice_key\":\"唯一路径或路由\",\"explore\":\"具体核查点\"}]}），"
        "等所有子分片返回后再综合汇总 finish；若只有单个文件则直接用 read_source 更快。"
    ),
    "dynamic_http": (
        "【两层 Map-Reduce 已启用】如需要同时对 2-3 个独立端点执行活体 4 身份对照或阴性对照，你可使用 delegate_parallel"
        " 并行派发给子专家 dynamic_micro（arguments: {\"tasks\":[{\"specialist\":\"dynamic_micro\",\"slice_key\":\"唯一端点标识\",\"explore\":\"具体探测目标与身份对照\"}]}），"
        "等所有子分片返回后再汇总记录 check 并 finish。"
    ),
}

MICRO_ROLE_SYSTEMS = {
    "static_micro": (
        "你是窄焦点静态微专家（Depth 2，不可再委派）。只针对分派给你的单个 slice_key，用 1-2 次 read_source（优先 batch/read/symbols）"
        "精准取证后立即 finish 并附准确引用。"
    ),
    "dynamic_micro": (
        "你是窄焦点动态微专家（Depth 2，不可再委派）。只针对分派给你的单个 slice_key，用 1-2 次 wp_matrix / wp_http"
        "完成 4 身份对照或 Nonce 边界探测，必要时记录 reproduce/exclude check 后立即 finish。"
    ),
}

VERIFIER_COORD_ADDON = (
    "【独立对抗复核已启用】当你调用 record_finding 记录了任意候选漏洞（包括疑似弱守卫/误报边界）后，在最终 finish 之前，"
    "必须先委派独立复核员 independent_verifier 对每个已记录的 finding_id 执行独立对抗复核（确认真实可利用或证伪误报）；"
    "independent_verifier 允许直接针对已结案（answered/refuted）的问题键发起复核委派，无需重新开题。"
    "若某个可疑路由存在表面弱守卫（例如 permission_callback=__return_true）但可能受全局过滤器（如 rest_pre_dispatch）保护，"
    "请先核实或记录待复核候选并交由 independent_verifier 通过活体 4 身份探测给出 confirmed/refuted 裁决。"
)

FACTORY_ROLE_MAP = {
    "coordinator": ("redteam-coordinator", "tier-coord-max"),
    "docs_logic": ("docs-logic-lead", "tier-lead-high"),
    "source_static": ("source-static-lead", "tier-lead-high"),
    "dynamic_http": ("dynamic-http-lead", "tier-lead-high"),
    "static_micro": ("static-micro", "tier-micro-medium"),
    "dynamic_micro": ("dynamic-micro", "tier-micro-medium"),
    "independent_verifier": ("independent-verifier", "tier-lead-high"),
}

FACTORY_WORKFLOW_MAP = {
    "vuln_research": "vuln-research",
    "specialized_audit": "specialized-audit",
    "comprehensive_redteam": "comprehensive-redteam",
}


def apply_factory_components(cfg: dict, role_name: str, mission_mode: str, max_input_bytes: int, use_factory: bool) -> dict:
    """Attach governed Agent Factory v1 components when Factory assembly is enabled."""
    if not use_factory:
        return cfg
    role_key, param_key = FACTORY_ROLE_MAP[role_name]
    wf_key = FACTORY_WORKFLOW_MAP.get(mission_mode or "comprehensive_redteam", "comprehensive-redteam")
    components = {
        "role": {"key": role_key, "version": 1},
        "domain": {"key": "wordpress-php-audit", "version": 1},
        "workflow": {"key": wf_key, "version": 1},
        "parameters": {"key": param_key, "version": 1},
    }
    if max_input_bytes == 393216:
        components["budget"] = {"key": "redteam-deep-384k", "version": 1}
    elif max_input_bytes == 262144:
        components["budget"] = {"key": "redteam-standard-256k", "version": 1}
    return dict(cfg, assembly_version=1, components=components)


def inspect_factory_assembly(api, project: str, manifest: dict) -> dict:
    """Query GET /agent-manifests/{id}/assembly to record verified Factory closure."""
    view = must(api, "owner", "GET", f"{project}/agent-manifests/{int(manifest['id'])}/assembly")
    asm = (view.get("manifest") or {}).get("effective", {}).get("assembly") or {}
    comps = [f"{c.get('kind')}:{c.get('key')}@{c.get('version')}" for c in (asm.get("components") or [])]
    return {
        "manifest_id": int(manifest["id"]),
        "profile": manifest.get("profile"),
        "reconstruction": view.get("reconstruction"),
        "configuration": view.get("configuration"),
        "assembly_version": asm.get("version"),
        "assembly_sha256": asm.get("sha256"),
        "components": comps,
    }

VERIFIER_ROLE_SYSTEM = (
    "你是独立对抗复核专家（Verifier），职责是严格复核 Coordinator 已记录的 Finding，独立防误报、防漏证。"
    "不要盲信既有结论！对每个待复核的 finding_id，你必须结合源码守卫（read_source，特别检查全局 hook/filter 如 rest_pre_dispatch）"
    "与活体 4 身份对照（wp_matrix / wp_http）独立验证：若确实在低权限/匿名下可复现越权或未授权数据读取/修改，则调用 verify_finding 输出 verdict='confirmed'；"
    "若实际被全局守卫或权限拦截（如 anon=401、subscriber/editor=403、仅 admin=200），必须诚实调用 verify_finding 输出 verdict='refuted'；"
    "若影响级别偏高则输出 verdict='downgraded'。每次调用 verify_finding 必须附带真实已交付证据的 citations，复核完成后立即 finish。"
)


def upload_stream(api, project, material_id, name, filename, raw_bytes):
    qs = urllib.parse.urlencode({"material_id": str(material_id), "name": name, "filename": filename})
    url = f"{api.base}{project}/artifact-streams?{qs}"
    req = urllib.request.Request(
        url,
        data=raw_bytes,
        method="POST",
        headers={
            "Authorization": "Bearer " + api.tokens["editor"],
            "Content-Type": "application/octet-stream",
        },
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open(req, timeout=120) as resp:
            body = json.loads(resp.read().decode("utf-8"))
            if resp.status != 201:
                raise RuntimeError(f"artifact-streams returned {resp.status}: {body}")
            return body
    except urllib.error.HTTPError as exc:
        raise RuntimeError(f"artifact-streams failed HTTP {exc.code}: {exc.read().decode('utf-8', errors='replace')}")


def wait_terminal(api, project, run_id, wall_seconds, output):
    deadline = time.monotonic() + wall_seconds
    while True:
        row = must(api, "editor", "GET", f"{project}/research-checks/{run_id}")
        ds.save_json(output / "latest-run.json", row)
        if row.get("state") not in ds.ACTIVE:
            return row
        if time.monotonic() >= deadline:
            return dict(row, state="harness_poll_timeout_active")
        time.sleep(ds.POLL_SECONDS)


def run_wp_live(args):
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)

    zip_path = args.zip.resolve()
    if not zip_path.is_file():
        raise SystemExit(f"missing source archive: {zip_path}")
    zip_bytes = zip_path.read_bytes()
    archive_sha = hashlib.sha256(zip_bytes).hexdigest()
    lab = json.loads(args.lab_identities.resolve().read_text(encoding="utf-8"))
    allowed_shas = {EXPECTED_WP715_SHA256}
    if lab.get("fixture_zip_sha256"):
        allowed_shas.add(lab["fixture_zip_sha256"])
    if not args.allow_any_sha and archive_sha not in allowed_shas:
        raise SystemExit(f"WordPress 7.1.5 archive SHA-256 mismatch: {archive_sha} (allowed: {sorted(allowed_shas)})")
    site_url = lab["site_url"].rstrip("/")
    parsed_site = urllib.parse.urlparse(site_url)
    allow_hostport = f"{parsed_site.hostname}:{parsed_site.port or 80}"
    ids = lab["identities"]
    posts = lab["sample_posts"]

    deployment = provider_deployment(args.provider, args.coord_reasoning, args.max_input_bytes)
    worker_reasoning = args.worker_reasoning or deployment["reasoning_effort"]
    micro_reasoning = args.micro_reasoning or worker_reasoning

    env_key = key_env_name(args.provider)
    credential = "unused-preflight-key" if args.prepare else (os.environ.get(env_key) or "").strip()
    if not args.prepare and not credential:
        raise SystemExit(f"missing required environment variable {env_key} for live run")

    ds.PROFILE = args.provider
    ds.MAX_MODEL_CALLS = args.calls
    ds.MAX_EXECUTIONS = args.executions
    ds.MAX_WALL_SECONDS = args.wall
    ds.MAX_INPUT_BYTES = args.max_input_bytes
    ds.MAX_GENERATION_TOKENS = deployment["provider_max_generation_tokens"]
    ds.PROVIDER_TIMEOUT_SECONDS = deployment["timeout_seconds"]
    ds.provider_profile = lambda: dict(deployment)

    secrets_to_scrub = []
    if not args.prepare:
        secrets_to_scrub.append(credential)

    result = {
        "status": "PREPARED_WITHOUT_DISPATCH" if args.prepare else "NOT_ASSESSED",
        "batch": "wordpress-7.1.5-static-dynamic-live@1",
        "provider": args.provider,
        "model": deployment["model"],
        "protocol": deployment["protocol"],
        "deployment_reasoning": deployment["reasoning_effort"] or "disabled",
        "worker_reasoning_override": worker_reasoning or "(inherit)",
        "parallel_mode": bool(args.parallel),
        "mission_mode": args.mission_mode or ("comprehensive_redteam" if args.with_verifier else ""),
        "with_verifier": bool(args.with_verifier),
        "micro_reasoning_override": (micro_reasoning or "(inherit)") if args.parallel else None,
        "wp_version": lab.get("wp_version"),
        "archive_sha256": archive_sha,
        "target_site": site_url,
        "max_model_calls": args.calls,
        "max_tool_executions": args.executions,
        "wall_seconds": args.wall,
        "automatic_retry": False,
    }

    app = None
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-wp-live-pg-", dir="/tmp") as pg_dir, \
             tempfile.TemporaryDirectory(prefix="aegis-wp-live-app-", dir="/tmp") as app_dir:
            tmp = Path(app_dir)
            binary = tmp / "aegis"
            reader = tmp / "material-read"
            probe = tmp / "http-probe"
            matrix = tmp / "authz-matrix"
            build_env = {k: os.environ[k] for k in
                         ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if k in os.environ}
            build_env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT, env=build_env)
            run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"],
                cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))
            run(["go", "build", "-trimpath", "-o", probe, "./internal/r1fixture/testdata/http_probe.go"],
                cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))
            run(["go", "build", "-trimpath", "-o", matrix, "./internal/r1fixture/testdata/authz_matrix.go"],
                cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))

            registration = tmp / "tools.json"
            registration.write_text(json.dumps({
                "material-read": {
                    "path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                    "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
                "http-probe": {
                    "path": str(probe), "sha256": hashlib.sha256(probe.read_bytes()).hexdigest(),
                    "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
                "authz-matrix": {
                    "path": str(matrix), "sha256": hashlib.sha256(matrix.read_bytes()).hexdigest(),
                    "protocol": "http-response-body-v2", "adapter": "probe@1", "mode": "capture",
                    "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
                },
            }), encoding="utf-8")
            cloud = tmp / "cloud.json"
            ds.save_json(cloud, {"version": 1, "providers": [deployment]})

            with database(Path(pg_dir)) as (dsn, sql, _restart):
                binary, base_env, tokens = environment(tmp, dsn, binary)
                blobs = tmp / "blobs"
                blobs.mkdir(mode=0o700)
                base_env.update(
                    AEGIS_EXPORT_CHECK="1",
                    AEGIS_R1_FIXTURES=str(registration),
                    AEGIS_BLOB_DIR=str(blobs),
                    AEGIS_WORKERS="4" if args.parallel else "1",
                )
                service_env = ds.child_environment(base_env, cloud, credential)
                app = ds.BoundedLoggedService(binary, service_env, out / "service.log", "" if args.prepare else credential)
                base_url = app.start()
                api = Client(base_url, tokens)
                typed = Client(base_url.replace("/v1/projects", "/v2/projects"), tokens)

                project, _default_manifest = prepare_commissions(api, reader, deployment, prompt_version=7)
                for tool_name in ("http-probe", "authz-matrix"):
                    must(api, "owner", "PUT", project + "/research-tool-grants",
                         {"tool": tool_name, "actor": "editor", "enabled": True}, 204)

                factory_catalog_count = 0
                if not args.no_factory:
                    seeded = must(api, "owner", "POST", project + "/agent-configs/components/seed-redteam", {}, 200)
                    factory_catalog_count = len(seeded.get("components") or [])
                effective_mission = args.mission_mode or ("comprehensive_redteam" if args.with_verifier else "comprehensive_redteam")
                use_factory = not args.no_factory
                role_assemblies = {}

                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
                coord_system = COORDINATOR_SYSTEM + (("\n" + PARALLEL_COORD_ADDON) if args.parallel else "")
                if args.with_verifier:
                    coord_system += "\n" + VERIFIER_COORD_ADDON
                coord_cfg = apply_factory_components(dict(
                    base_cfg,
                    provider=deployment["provider"], model=deployment["model"],
                    budget=args.max_input_bytes, goal=MISSION, system=coord_system,
                    reasoning_effort=deployment["reasoning_effort"],
                ), "coordinator", effective_mission, args.max_input_bytes, use_factory)
                must(api, "owner", "POST", project + "/agent-configs",
                     {"profile": "wp-team-coordinator", "config": coord_cfg}, 201)
                coord_manifest = must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "wp-team-coordinator", "version": 1,
                    "request_key": "wp-team-coord-manifest", "contract_version": 2,
                    "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                    "prompt_profile_version": 7,
                }, 201)
                role_assemblies["coordinator"] = inspect_factory_assembly(api, project, coord_manifest)

                workers = {}
                for role, prompt in ROLE_SYSTEMS.items():
                    profile = "wp-team-" + role
                    sys_prompt = prompt + (("\n" + PARALLEL_LEAD_ADDONS[role]) if (args.parallel and role in PARALLEL_LEAD_ADDONS) else "")
                    w_cfg = apply_factory_components(dict(
                        base_cfg,
                        provider=deployment["provider"], model=deployment["model"],
                        budget=args.max_input_bytes, goal=MISSION, system=sys_prompt,
                        reasoning_effort=worker_reasoning,
                    ), role, effective_mission, args.max_input_bytes, use_factory)
                    must(api, "owner", "POST", project + "/agent-configs",
                         {"profile": profile, "config": w_cfg}, 201)
                    workers[role] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": profile, "version": 1,
                        "request_key": f"wp-team-{role}-manifest", "contract_version": 2,
                        "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                        "prompt_profile_version": 7,
                    }, 201)
                    role_assemblies[role] = inspect_factory_assembly(api, project, workers[role])
                if args.parallel:
                    for role, prompt in MICRO_ROLE_SYSTEMS.items():
                        profile = "wp-team-" + role
                        m_cfg = apply_factory_components(dict(
                            base_cfg,
                            provider=deployment["provider"], model=deployment["model"],
                            budget=args.max_input_bytes, goal=MISSION, system=prompt,
                            reasoning_effort=micro_reasoning,
                        ), role, effective_mission, args.max_input_bytes, use_factory)
                        must(api, "owner", "POST", project + "/agent-configs",
                             {"profile": profile, "config": m_cfg}, 201)
                        workers[role] = must(api, "owner", "POST", project + "/agent-manifests", {
                            "profile": profile, "version": 1,
                            "request_key": f"wp-team-{role}-manifest", "contract_version": 2,
                            "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                            "prompt_profile_version": 7,
                        }, 201)
                        role_assemblies[role] = inspect_factory_assembly(api, project, workers[role])
                if args.with_verifier:
                    v_cfg = apply_factory_components(dict(
                        base_cfg,
                        provider=deployment["provider"], model=deployment["model"],
                        budget=args.max_input_bytes, goal=MISSION, system=VERIFIER_ROLE_SYSTEM,
                        reasoning_effort=worker_reasoning,
                    ), "independent_verifier", effective_mission, args.max_input_bytes, use_factory)
                    must(api, "owner", "POST", project + "/agent-configs",
                         {"profile": "wp-team-independent_verifier", "config": v_cfg}, 201)
                    workers["independent_verifier"] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": "wp-team-independent_verifier", "version": 1,
                        "request_key": "wp-team-independent_verifier-manifest", "contract_version": 2,
                        "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                        "prompt_profile_version": 7,
                    }, 201)
                    role_assemblies["independent_verifier"] = inspect_factory_assembly(api, project, workers["independent_verifier"])

                definition = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "wp-715-research-workflow",
                    "request_key": "wp-715-research-workflow-key",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)

                # Objective + goal + pinned source archive.
                brief = (
                    f"{MISSION}\n\n"
                    f"Fixed WordPress 7.1.5 snapshot SHA-256: {archive_sha}.\n"
                    f"Isolated local target: {site_url} (loopback only, WP_HTTP_BLOCK_EXTERNAL=true).\n"
                    f"Fixture posts: public_id={posts['public_id']}, private_id={posts['private_id']} (lab_admin), "
                    f"draft_id={posts['draft_id']} (lab_editor).\n"
                    f"Four dynamic identities in authz-matrix controls: anon (unauthenticated), "
                    f"subscriber (lab_subscriber), editor (lab_editor), admin (lab_admin)."
                )
                objective = must(api, "editor", "POST", project + "/materials",
                                 {"name": "WP 7.1.5 Research Brief", "body": brief}, 201)
                goal_art = upload(api, project, int(objective["id"]), "goal-source", "wp-goal.txt", MISSION.encode())
                goal = node(api, project, int(goal_art["id"]), "goal", "wp-715-goal", MISSION)
                snapshot = freeze(typed, project, [pin("material", int(objective["id"]), "objective", brief.encode())])

                src_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "WordPress 7.1.5 Source Snapshot", "body": "Pinned WordPress 7.1.5 ZIP."}, 201)["id"]
                src_art = upload_stream(api, project, int(src_mat), "wp-715-source-zip", "source-snapshot.zip", zip_bytes)
                assert src_art["sha256"] == archive_sha, (src_art["sha256"], archive_sha)
                src_binding_archive = {
                    "kind": "artifact", "role": "source_archive",
                    "id": str(src_art["id"]), "version": int(src_art["version"]), "sha256": archive_sha,
                }
                src_binding_target = dict(src_binding_archive, role="target")

                fixtures_mat = must(api, "editor", "POST", project + "/materials",
                                    {"name": "Tool Fixtures", "body": "Pinned probe/reader binaries & targets."}, 201)["id"]
                reader_prog = upload(api, project, int(fixtures_mat), "program", "material-read", reader.read_bytes())
                reader_proto = upload(api, project, int(fixtures_mat), "protocol", "material-read-proto",
                                      (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
                probe_prog = upload(api, project, int(fixtures_mat), "program", "http-probe", probe.read_bytes())
                matrix_prog = upload(api, project, int(fixtures_mat), "program", "authz-matrix", matrix.read_bytes())
                http_proto = upload(api, project, int(fixtures_mat), "protocol", "http-response-body-v2",
                                    (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())

                pool_art = upload(api, project, int(fixtures_mat), "identity_pool", "wp-identities.json", json.dumps({
                    "identities": {
                        name: dict(ids[name]["headers"]) for name in ("anon", "subscriber", "editor", "admin")
                    },
                }, separators=(",", ":")).encode())
                placeholder_target = upload(api, project, int(fixtures_mat), "target", "wp-experiment-placeholder.json", b"{}")
                exp_contract = {
                    "contract": "http-experiment@1",
                    "base_url": site_url,
                    "allow": [allow_hostport],
                    "allowed_methods": ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"],
                    "identity_pool": pool_art,
                    "identity_names": ["anon", "subscriber", "editor", "admin"],
                    "timeout_ms": 5000,
                }

                plan = {
                    "request_key": "wp-715-static-dynamic-live-1",
                    "purpose": MISSION,
                    "goal_id": int(goal["id"]),
                    "goal_version": 1,
                    "manifest_id": int(coord_manifest["id"]),
                    "manifest_version": int(coord_manifest["version"]),
                    "definition_id": int(definition["id"]),
                    "definition_version": int(definition["version"]),
                    "initial_snapshot_id": int(snapshot["id"]),
                    "result_profile": "research-step",
                    "findings_contract": "finding-assessment@2",
                    "context_evidence": "experiment-evidence@1",
                    "context_presentation": "research-view-compact@1",
                    "control_inputs_contract": "fixed-control-inputs@1",
                    "delegation_contract": "specialist-delegation@1",
                    "question_sources_contract": "fixed-source-questions@1",
                    "research_state_version": 3,
                    "correction_contract": "research-step-correction@1",
                    "coordinator_controls": [],
                    "budget": {"max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall},
                    "max_model_calls": args.calls,
                    "max_executions": args.executions,
                    "wall_seconds": args.wall,
                    "tools": [
                        {
                            "control": "read_source",
                            "tool": "material-read",
                            "version": "r1@1",
                            "inputs": [reader_prog, reader_proto, src_binding_target],
                            "material_query": {
                                "contract": "material-query@1",
                                "archive": src_binding_archive,
                            },
                        },
                        {
                            "control": "wp_http",
                            "tool": "http-probe",
                            "version": "probe@1",
                            "inputs": [probe_prog, http_proto, placeholder_target],
                            "http_experiment": exp_contract,
                        },
                        {
                            "control": "wp_matrix",
                            "tool": "authz-matrix",
                            "version": "probe@1",
                            "inputs": [matrix_prog, http_proto, placeholder_target],
                            "http_experiment": exp_contract,
                        },
                    ],
                    "specialists": [
                        {
                            "name": "docs_logic",
                            "description": "Maps WordPress 7.1.5 structure with tree and verifies version/policy documentation from the pinned source archive.",
                            "manifest_id": int(workers["docs_logic"]["id"]),
                            "manifest_version": int(workers["docs_logic"]["version"]),
                            "controls": ["read_source"],
                            "max_model_calls": 6,
                            "max_executions": 5,
                        },
                        {
                            "name": "source_static",
                            "description": "Audits WordPress 7.1.5 PHP routes, permission callbacks, capability checks, and nonce guards via read_source (symbols/regex_search/read) and records mechanism checks.",
                            "manifest_id": int(workers["source_static"]["id"]),
                            "manifest_version": int(workers["source_static"]["version"]),
                            "controls": ["read_source"],
                            "max_model_calls": 10,
                            "max_executions": 8,
                        },
                        {
                            "name": "dynamic_http",
                            "description": "Runs authorized in-scope parameterized HTTP experiments (wp_http and 2-4 identity wp_matrix with sealed identity pool) against the live WordPress 7.1.5 lab and records reproduce checks.",
                            "manifest_id": int(workers["dynamic_http"]["id"]),
                            "manifest_version": int(workers["dynamic_http"]["version"]),
                            "controls": ["wp_http", "wp_matrix"],
                            "max_model_calls": 12 if args.parallel else 8,
                            "max_executions": 8 if args.parallel else 6,
                        },
                    ],
                }
                if args.parallel:
                    plan["parallel_delegation_contract"] = "parallel-delegation@1"
                    plan["max_concurrent_delegations"] = 4
                    plan["specialists"][1]["max_model_calls"] = 14
                    plan["specialists"][1]["max_executions"] = 10
                    plan["specialists"][1]["allow_sub_delegation"] = True
                    plan["specialists"][1]["sub_specialists"] = ["static_micro"]
                    plan["specialists"][1]["max_concurrent"] = 3
                    plan["specialists"][2]["allow_sub_delegation"] = True
                    plan["specialists"][2]["sub_specialists"] = ["dynamic_micro"]
                    plan["specialists"][2]["max_concurrent"] = 3
                    plan["specialists"].extend([
                        {
                            "name": "static_micro",
                            "description": "Narrow Depth-2 static micro-worker for single-slice read_source evidence gathering.",
                            "manifest_id": int(workers["static_micro"]["id"]),
                            "manifest_version": int(workers["static_micro"]["version"]),
                            "controls": ["read_source"],
                            "max_model_calls": 4,
                            "max_executions": 3,
                        },
                        {
                            "name": "dynamic_micro",
                            "description": "Narrow Depth-2 dynamic HTTP micro-worker for single-endpoint wp_matrix/wp_http verification.",
                            "manifest_id": int(workers["dynamic_micro"]["id"]),
                            "manifest_version": int(workers["dynamic_micro"]["version"]),
                            "controls": ["wp_http", "wp_matrix"],
                            "max_model_calls": 4,
                            "max_executions": 3,
                        },
                    ])
                if args.with_verifier:
                    plan["mission"] = {
                        "mode": args.mission_mode or "comprehensive_redteam",
                        "require_verifier": True,
                    }
                    plan["specialists"].append({
                        "name": "independent_verifier",
                        "description": "Independent adversarial verifier that audits recorded findings via read_source/wp_matrix/wp_http and issues verify_finding verdicts.",
                        "manifest_id": int(workers["independent_verifier"]["id"]),
                        "manifest_version": int(workers["independent_verifier"]["version"]),
                        "controls": ["read_source", "wp_http", "wp_matrix"],
                        "max_model_calls": 10,
                        "max_executions": 8,
                    })
                elif args.mission_mode:
                    plan["mission"] = {
                        "mode": args.mission_mode,
                        "require_verifier": False,
                    }

                ds.save_json(out / "frozen-plan.json", {
                    "plan_summary": {
                        "mission": plan.get("mission"),
                        "controls": [t["control"] for t in plan["tools"]],
                        "specialists": [{k: s[k] for k in ("name", "controls", "max_model_calls", "max_executions")} for s in plan["specialists"]],
                        "budget": plan["budget"],
                    },
                    "factory_assembly": {
                        "enabled": use_factory,
                        "catalog_seeded_components": factory_catalog_count,
                        "role_assemblies": role_assemblies,
                    },
                    "deployment": deployment,
                    "worker_reasoning_override": worker_reasoning,
                    "archive_sha256": archive_sha,
                    "wp_version": lab.get("wp_version"),
                    "sample_posts": posts,
                    "source_git": ds.git_source_stamp(),
                    "credential_value_or_digest_recorded": False,
                })

                if args.prepare:
                    result.update(
                        project=project,
                        run_count=0,
                        archive_artifact_id=src_art["id"],
                        controls=[t["control"] for t in plan["tools"]],
                        coord_manifest_id=int(coord_manifest["id"]),
                        worker_manifest_ids={role: int(item["id"]) for role, item in workers.items()},
                        factory_catalog_count=factory_catalog_count,
                        factory_assemblies=role_assemblies,
                    )
                else:
                    t_start = time.monotonic()
                    started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                    run_id = started["id"]
                    final = wait_terminal(api, project, run_id, args.wall, out)
                    wall_elapsed = round(time.monotonic() - t_start, 2)
                    ds.save_json(out / "run.json", final)
                    board = must(api, "editor", "GET", f"{project}/research-checks/{run_id}/blackboard")
                    ds.save_json(out / "blackboard.json", board)
                    redteam_report = must(api, "editor", "GET", f"{project}/research-checks/{run_id}/redteam-report")
                    ds.save_json(out / "redteam-report.json", redteam_report)
                    if redteam_report.get("report_markdown"):
                        (out / "redteam-report.md").write_text(redteam_report["report_markdown"], encoding="utf-8")
                    evidence = ds.collect_final(api, project, final, out)
                    raw_cp = sql(f"SELECT checkpoint::text FROM export_check_runs WHERE id={int(run_id)}")
                    checkpoint = json.loads(raw_cp)
                    ds.save_json(out / "checkpoint.json", checkpoint)

                    sql_rows = ds.sql_provider_dispatches(sql, int(project.rsplit("/", 1)[1]))
                    ds.save_json(out / "provider-ledger-sql.json", sql_rows)
                    accounting = ds.provider_accounting(sql_rows)
                    context_metrics = summarize_context_metrics(sql_rows, checkpoint)

                    result.update(
                        project=project,
                        run_id=run_id,
                        run_state=final.get("state"),
                        run_reason=final.get("reason"),
                        wall_elapsed_seconds=wall_elapsed,
                        model_calls=accounting["actual_sends"],
                        tool_executions=len(final.get("actions") or []),
                        delegations=[{"specialist": d.get("specialist"), "state": d.get("state"),
                                      "depth": d.get("depth"), "batch_id": d.get("batch_id"),
                                      "slice_key": d.get("slice_key"), "error_reason": d.get("error_reason")}
                                     for d in (final.get("delegations") or [])],
                        graph_summary=board.get("graph_summary"),
                        factory_catalog_count=factory_catalog_count,
                        factory_assemblies=role_assemblies,
                        blackboard_active_focus=board.get("active_focus") or checkpoint.get("blackboard_focus") or "",
                        blackboard_notes_count=len(board.get("shared_notes") or checkpoint.get("blackboard_notes") or []),
                        blackboard_notes=board.get("shared_notes") or checkpoint.get("blackboard_notes") or [],
                        context_metrics=context_metrics,
                        questions=[{"key": q.get("key"), "state": q.get("state"),
                                    "statement": q.get("statement"),
                                    "checks": [{"check": c.get("check"), "outcome": c.get("outcome"), "worker": c.get("worker")}
                                               for c in (q.get("checks") or [])]}
                                   for q in (board.get("questions") or [])],
                        disagreement_count=len(board.get("disagreements") or []),
                        findings_count=len(final.get("model_findings") or []),
                        verifications=[{"finding_id": v.get("finding_id"), "verdict": v.get("verdict"),
                                        "verifier_specialist": v.get("verifier_specialist"), "basis": v.get("basis")}
                                       for v in (final.get("finding_verifications") or [])],
                        redteam_report_summary=redteam_report.get("executive_summary"),
                        checkpoint_correction=checkpoint.get("correction"),
                        all_request_wires_valid=accounting["all_request_wires_valid"],
                        usage_complete=accounting["usage_complete_for_all_possible_sends"],
                        estimated_cost_cny=accounting["estimated_cost_cny_peak_from_reported_usage"],
                        accounting=accounting,
                        evidence_summary={k: v for k, v in evidence.items() if k != "records"},
                    )
    finally:
        ds.stop(app)

    leaked = []
    for secret in secrets_to_scrub:
        leaked.extend(ds.scrub_credential_from_output(out, secret))
    result["credential_leak_check"] = {"status": "clean" if not leaked else "leaked", "paths": leaked}
    ds.save_json(out / "result.json", result)
    print(json.dumps({k: v for k, v in result.items() if k != "accounting"}, ensure_ascii=False, indent=2))


def summarize_context_metrics(sql_rows: list[dict], checkpoint: dict) -> dict:
    """Compute unified cache, wire-size, and Coordinator prefix-stability metrics."""
    tot_in = 0
    tot_hit = 0
    tot_uncached = 0
    unknown_cache = 0
    max_wire = 0
    prev_coord_raw: bytes | None = None
    prev_pcts: list[float] = []
    curr_pcts: list[float] = []
    diverged_indices: list[int] = []
    for row in sql_rows or []:
        req_txt = row.get("request_body_utf8") or ""
        req_b = req_txt.encode("utf-8")
        if len(req_b) > max_wire:
            max_wire = len(req_b)
        usage = (row.get("receipt") or {}).get("usage") or {}
        inp = int(usage.get("input_tokens") or 0)
        hit = usage.get("cache_hit_input_tokens")
        unc = usage.get("uncached_input_tokens")
        tot_in += inp
        if hit is not None:
            tot_hit += int(hit)
            tot_uncached += int(unc) if unc is not None else max(0, inp - int(hit))
        else:
            unknown_cache += 1
        try:
            body = json.loads(req_txt) if req_txt else {}
            msgs = body.get("messages") or []
        except Exception:
            msgs = []
        if msgs and not any("assignment" in (m.get("content") or "") and '"state":"active"' in (m.get("content") or "") for m in msgs[-1:]):
            cur_raw = json.dumps(msgs, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
            if prev_coord_raw is not None:
                lim = min(len(prev_coord_raw), len(cur_raw))
                common = 0
                while common < lim and prev_coord_raw[common] == cur_raw[common]:
                    common += 1
                if len(prev_coord_raw) > 0:
                    prev_pcts.append(round(common * 100.0 / len(prev_coord_raw), 2))
                if len(cur_raw) > 0:
                    curr_pcts.append(round(common * 100.0 / len(cur_raw), 2))
            prev_coord_raw = cur_raw
    return {
        "dispatches": len(sql_rows or []),
        "max_wire_bytes": max_wire,
        "total_input_tokens": tot_in,
        "total_cache_hit_tokens": tot_hit,
        "total_uncached_tokens": tot_uncached,
        "unknown_cache_turns": unknown_cache,
        "provider_cache_hit_pct": round(tot_hit * 100.0 / tot_in, 2) if tot_in > 0 else 0.0,
        "compaction_epoch": int(checkpoint.get("compaction_epoch") or 0),
        "coord_comparable_transitions": len(prev_pcts),
        "coord_avg_prefix_of_prev_pct": round(sum(prev_pcts) / len(prev_pcts), 2) if prev_pcts else 0.0,
        "coord_avg_prefix_of_curr_pct": round(sum(curr_pcts) / len(curr_pcts), 2) if curr_pcts else 0.0,
    }


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--provider", choices=("deepseek", "minimax", "openai"), default="deepseek")
    ap.add_argument("--coord-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="max")
    ap.add_argument("--worker-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="max")
    ap.add_argument("--micro-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="medium")
    ap.add_argument("--parallel", action="store_true", help="Enable Phase 3 parallel-delegation@1 and two-tier Map-Reduce (AEGIS_WORKERS=4)")
    ap.add_argument("--mission-mode", choices=("", "vuln_research", "specialized_audit", "comprehensive_redteam"), default="",
                    help="Phase 4 mission mode profile")
    ap.add_argument("--with-verifier", action="store_true", help="Enable Phase 4 independent adversarial verifier role (require_verifier=true)")
    ap.add_argument("--zip", type=Path, required=True, help="Pinned WordPress 7.1.5 source-snapshot.zip (or combined fixture ZIP)")
    ap.add_argument("--allow-any-sha", action="store_true", help="Allow archive SHA-256 other than base/fixture lab SHA")
    ap.add_argument("--lab-identities", type=Path, default=ROOT / "ops/wordpress-lab/.lab-identities.json")
    ap.add_argument("--calls", type=int, default=24)
    ap.add_argument("--executions", type=int, default=16)
    ap.add_argument("--wall", type=int, default=900)
    ap.add_argument("--max-input-bytes", type=int, default=393216)
    ap.add_argument("--out", type=Path, required=True)
    ap.add_argument("--no-factory", action="store_true", help="Disable Agent Factory v1 red-team component catalog seeding and assembly")
    ap.add_argument("--prepare", action="store_true", help="Zero-dispatch preflight")
    run_wp_live(ap.parse_args())


if __name__ == "__main__":
    main()
