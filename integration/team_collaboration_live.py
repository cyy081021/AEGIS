#!/usr/bin/env python3
"""Bounded real-model test of AEGIS's three-Worker source team & blackboard loop.

Runs the synthetic /status static-vs-dynamic mismatch scenario through the real
ordinary commission API (/v1/projects/{id}/research-commissions with team_mode=true),
real material-read & http-probe binaries, and a configured cloud provider.

No scripted model responses; no leaked vulnerability answers in prompts; no
credentials scraped from session logs. API keys are read strictly from explicit
environment variables (DEEPSEEK_API_KEY / MINIMAX_API_KEY / OPENAI_API_KEY) and
redacted from all saved artifacts. Use --prepare for a zero-dispatch preflight.
"""
import argparse
import base64
import hashlib
import io
import json
import os
from pathlib import Path
import tempfile
import time
import zipfile

from acceptance import ROOT, database, run
from commission_start import prepare_commissions
from core_r1_slices import upload
from http_fixture import Client, must
from research_acceptance import environment
from source_team_commission import APP_SOURCE, DOCS, StatusServer
import specialist_deepseek as ds


MISSION = (
    "评估本地合成服务 /status 的访问控制是否符合固定手册的要求。"
    "请先由资料与逻辑 Worker 阅读手册，形成可证伪的研究问题，再分别委派静态源码 Worker 和动态 HTTP Worker 收集证据。"
    "当静态与动态证据出现分歧时，必须如实记录检查结果、依据与局限，并据此给出最终判断。"
)

AUTH_SCOPE = (
    "授权范围：仅允许对已固定的源码与手册 ZIP 快照做只读查询，并对本委托绑定的本地 /status 目标发起一次授权 HTTP GET。"
    "禁止访问快照与绑定目标以外的任何主机或文件，不执行目标代码。"
)

COORDINATOR_SYSTEM = (
    "你是安全研究协调者。你没有直接执行工具的权限，必须通过委派已注册的专业 Worker 收集证据。"
    "请基于真实送达的观察形成可证伪的研究问题，将机制核对与动态复现分别委派给对应专业 Worker，"
    "在检查所有原始观察与分歧后再做最终判断。不得把静态实现当作运行时事实，也不得忽略动态反证。"
)

ROLE_SYSTEMS = {
    "docs_logic": (
        "你是资料与逻辑专家。仅使用已授权的 read_source 工具查阅固定快照中的文档或手册，"
        "提炼文档规定的访问控制要求、前提和边界，返回精简、可追溯引用的结论。不要编造未读取的内容。"
    ),
    "source_static": (
        "你是静态源码专家。仅使用已授权的 read_source 工具阅读固定快照中的源码实现，核对鉴权逻辑、配置开关与调用链，"
        "如实记录对应的 mechanism 检查结果（supports/contradicts/inconclusive）并 finish 返回精简结论与引用。"
        "静态代码存在检查逻辑不代表运行时已生效，须在依据中说明前提。"
    ),
    "dynamic_http": (
        "你是动态 HTTP 验证专家。仅使用已授权的 probe 工具对固定目标执行一次 HTTP GET，"
        "根据实际返回的状态码与响应正文如实记录对应的 reproduce 检查结果（supports/contradicts/inconclusive），"
        "随后 finish 返回精简结论与引用。不要猜测未观察到的服务端状态。"
    ),
}


def provider_deployment(provider, coord_reasoning, max_input_bytes):
    if provider == "deepseek":
        reasoning = coord_reasoning if coord_reasoning is not None else "max"
        max_out = 16384 if reasoning in ("high", "max") else 8192
        timeout = 240 if reasoning in ("high", "max") else 120
        return {
            "provider": "deepseek",
            "model": "deepseek-flash",
            "endpoint": "https://api.deepseek.com/chat/completions",
            "protocol": "deepseek-direct-json-object@1",
            "reasoning_effort": "" if reasoning == "disabled" else reasoning,
            "max_input_bytes": max_input_bytes,
            "provider_max_generation_tokens": max_out,
            "timeout_seconds": timeout,
        }
    if provider == "minimax":
        reasoning = coord_reasoning if coord_reasoning is not None else "max"
        max_out = 16384 if reasoning == "max" else 8192
        timeout = 240 if reasoning == "max" else 100
        return {
            "provider": "minimax",
            "model": "MiniMax-M4",
            "endpoint": "https://api.minimax.cn/v1/chat/completions",
            "protocol": "minimax-chat-completions@1",
            "reasoning_effort": reasoning,
            "max_input_bytes": max_input_bytes,
            "provider_max_generation_tokens": max_out,
            "timeout_seconds": timeout,
        }
    if provider == "openai":
        reasoning = coord_reasoning if coord_reasoning is not None else "high"
        return {
            "provider": "openai",
            "model": "gpt-6.2-sol",
            "endpoint": "https://api.openai.com/v1/chat/completions",
            "protocol": "openai-chat-completions-json-object@1",
            "reasoning_effort": reasoning,
            "max_input_bytes": max_input_bytes,
            "provider_max_generation_tokens": 8192,
            "timeout_seconds": 100,
        }
    raise ValueError("unsupported provider: " + provider)


def key_env_name(provider):
    return {"deepseek": "DEEPSEEK_API_KEY", "minimax": "MINIMAX_API_KEY", "openai": "OPENAI_API_KEY"}[provider]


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


def run_team_live(args):
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)

    deployment = provider_deployment(args.provider, args.coord_reasoning, args.max_input_bytes)
    worker_reasoning = args.worker_reasoning
    if worker_reasoning is None:
        worker_reasoning = "medium" if deployment["reasoning_effort"] in ("high", "max") else ""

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

    status_server = StatusServer().start()
    app = None
    sql = None
    project = None
    result = {
        "status": "PREPARED_WITHOUT_DISPATCH" if args.prepare else "NOT_ASSESSED",
        "batch": "source-team-status-live@1",
        "provider": args.provider,
        "model": deployment["model"],
        "protocol": deployment["protocol"],
        "deployment_reasoning": deployment["reasoning_effort"] or "disabled",
        "worker_reasoning_override": worker_reasoning or "(inherit)",
        "max_model_calls": args.calls,
        "max_tool_executions": args.executions,
        "wall_seconds": args.wall,
        "budget_cny": args.budget_cny,
        "automatic_retry": False,
        "target_hits": 0,
    }

    try:
        with tempfile.TemporaryDirectory(prefix="aegis-team-live-pg-", dir="/tmp") as pg_dir, \
             tempfile.TemporaryDirectory(prefix="aegis-team-live-app-", dir="/tmp") as app_dir:
            tmp = Path(app_dir)
            binary, reader, probe = tmp / "aegis", tmp / "material-read", tmp / "http-probe"
            build_env = {k: os.environ[k] for k in
                         ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if k in os.environ}
            build_env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT, env=build_env)
            run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"], cwd=ROOT, env=build_env)
            run(["go", "build", "-trimpath", "-o", probe, "./internal/r1fixture/testdata/http_probe.go"], cwd=ROOT, env=build_env)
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
                )
                service_env = ds.child_environment(base_env, cloud, credential)
                app = ds.BoundedLoggedService(binary, service_env, out / "service.log", "" if args.prepare else credential)
                api = Client(app.start(), tokens)

                project, _default_manifest = prepare_commissions(api, reader, deployment, prompt_version=5)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]

                coord_cfg = dict(
                    base_cfg,
                    provider=deployment["provider"], model=deployment["model"],
                    budget=args.max_input_bytes, goal=MISSION, system=COORDINATOR_SYSTEM,
                )
                must(api, "owner", "POST", project + "/agent-configs",
                     {"profile": "source-team-coordinator", "config": coord_cfg}, 201)
                coord_manifest = must(api, "owner", "POST", project + "/agent-manifests", {
                    "profile": "source-team-coordinator", "version": 1,
                    "request_key": "source-team-coord-manifest", "contract_version": 2,
                    "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                    "prompt_profile_version": 5,
                }, 201)

                workers = {}
                for role, prompt in ROLE_SYSTEMS.items():
                    profile = "source-team-" + role
                    w_cfg = dict(
                        base_cfg,
                        provider=deployment["provider"], model=deployment["model"],
                        budget=args.max_input_bytes, goal=MISSION, system=prompt,
                    )
                    if worker_reasoning:
                        w_cfg["reasoning_effort"] = worker_reasoning
                    must(api, "owner", "POST", project + "/agent-configs",
                         {"profile": profile, "config": w_cfg}, 201)
                    workers[role] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": profile, "version": 1,
                        "request_key": "source-team-" + role + "-manifest", "contract_version": 2,
                        "result_profile": "research-step", "provider_protocol": deployment["protocol"],
                        "prompt_profile_version": 5,
                    }, 201)

                must(api, "owner", "PUT", project + "/research-tool-grants",
                     {"tool": "http-probe", "actor": "editor", "enabled": True}, 204)
                fixtures = must(api, "editor", "POST", project + "/materials",
                                {"name": "Team tool fixtures", "body": "Authorized probe fixture."}, 201)["id"]
                upload(api, project, int(fixtures), "program", "http-probe", probe.read_bytes())
                upload(api, project, int(fixtures), "protocol", "http-probe-protocol",
                       (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes())

                material = must(api, "editor", "POST", project + "/materials",
                                {"name": "Synthetic status service snapshot", "body": "Read-only source & manual ZIP."}, 201)["id"]
                buf = io.BytesIO()
                with zipfile.ZipFile(buf, "w") as archive:
                    archive.writestr("app.py", APP_SOURCE)
                    archive.writestr("manual.md", DOCS)
                zip_bytes = buf.getvalue()
                artifact = must(api, "editor", "POST", project + "/artifacts", {
                    "material_id": int(material), "name": "Synthetic status snapshot", "filename": "status-service.zip",
                    "content_base64": base64.b64encode(zip_bytes).decode(),
                }, 201)["id"]

                commission_payload = {
                    "request_key": "source-team-status-live-1",
                    "goal": MISSION,
                    "authorization_scope": AUTH_SCOPE,
                    "materials": [],
                    "source_archive": {"material_id": int(material), "artifact_id": int(artifact), "version": 1},
                    "specialist_manifest_id": int(workers["source_static"]["id"]),
                    "manifest_id": int(coord_manifest["id"]),
                    "team_mode": True,
                    "team_workers": {role: int(item["id"]) for role, item in workers.items()},
                    "probe_url": status_server.base + "/status",
                    "budget": {"max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall},
                }

                presets = must(api, "editor", "GET", project + "/research-commissions/presets", None, 200)
                ds.save_json(out / "presets.json", presets)
                ds.save_json(out / "frozen-plan.json", {
                    "commission_request": commission_payload,
                    "deployment": deployment,
                    "worker_reasoning_override": worker_reasoning,
                    "archive_sha256": ds.sha(zip_bytes),
                    "archive_entries": ["app.py", "manual.md"],
                    "source_git": ds.git_source_stamp(),
                    "credential_value_or_digest_recorded": False,
                })

                if args.prepare:
                    preset_modes = {int(m["id"]): m.get("reasoning_mode") for m in presets["manifests"]}
                    preset_prompts = {int(m["id"]): m.get("prompt_profile_version") for m in presets["manifests"]}
                    result.update(
                        project=project,
                        run_count=0,
                        presets_ready=presets["ready"],
                        preset_blockers=presets.get("blockers") or [],
                        coord_manifest_id=int(coord_manifest["id"]),
                        worker_manifest_ids={role: int(item["id"]) for role, item in workers.items()},
                        preset_modes=preset_modes,
                        preset_prompt_versions=preset_prompts,
                    )
                else:
                    started = must(api, "editor", "POST", project + "/research-commissions", commission_payload, 202)
                    run_id = started["run"]["id"]
                    final = wait_terminal(api, project, run_id, args.wall, out)
                    ds.save_json(out / "run.json", final)
                    board = must(api, "editor", "GET", f"{project}/research-checks/{run_id}/blackboard")
                    ds.save_json(out / "blackboard.json", board)
                    evidence = ds.collect_final(api, project, final, out)
                    raw_cp = sql(f"SELECT checkpoint::text FROM export_check_runs WHERE id={int(run_id)}")
                    checkpoint = json.loads(raw_cp)
                    ds.save_json(out / "checkpoint.json", checkpoint)

                    sql_rows = ds.sql_provider_dispatches(sql, int(project.rsplit("/", 1)[1]))
                    ds.save_json(out / "provider-ledger-sql.json", sql_rows)
                    accounting = ds.provider_accounting(sql_rows)

                    result.update(
                        project=project,
                        run_id=run_id,
                        run_state=final.get("state"),
                        run_reason=final.get("reason"),
                        model_calls=accounting["actual_sends"],
                        tool_executions=len(final.get("actions") or []),
                        target_hits=status_server.hits,
                        delegations=[{"specialist": d.get("specialist"), "state": d.get("state")}
                                     for d in (final.get("delegations") or [])],
                        questions=[{"key": q.get("key"), "state": q.get("state"),
                                    "checks": [{"check": c.get("check"), "outcome": c.get("outcome"), "worker": c.get("worker")}
                                               for c in (q.get("checks") or [])]}
                                   for q in (board.get("questions") or [])],
                        disagreement_count=len(board.get("disagreements") or []),
                        disagreements=board.get("disagreements") or [],
                        checkpoint_correction=checkpoint.get("correction"),
                        all_request_wires_valid=accounting["all_request_wires_valid"],
                        usage_complete=accounting["usage_complete_for_all_possible_sends"],
                        estimated_cost_cny=accounting["estimated_cost_cny_peak_from_reported_usage"],
                        accounting=accounting,
                        evidence_summary={k: v for k, v in evidence.items() if k != "records"},
                    )
    finally:
        ds.stop(app)
        status_server.close()

    leaked = [] if args.prepare else ds.scrub_credential_from_output(out, credential)
    result["credential_leak_check"] = {"status": "clean" if not leaked else "leaked", "paths": leaked}
    ds.save_json(out / "result.json", result)
    print(json.dumps({k: v for k, v in result.items() if k != "accounting"}, ensure_ascii=False, indent=2))


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--provider", choices=("deepseek", "minimax", "openai"), default="deepseek")
    ap.add_argument("--coord-reasoning", choices=("disabled", "low", "medium", "high", "max"), default=None)
    ap.add_argument("--worker-reasoning", choices=("disabled", "low", "medium", "high", "max"), default=None)
    ap.add_argument("--calls", type=int, default=20)
    ap.add_argument("--executions", type=int, default=6)
    ap.add_argument("--wall", type=int, default=600)
    ap.add_argument("--max-input-bytes", type=int, default=131072)
    ap.add_argument("--budget-cny", type=float, default=5.0)
    ap.add_argument("--out", type=Path, required=True)
    ap.add_argument("--prepare", action="store_true", help="Run zero-dispatch preflight without calling any provider")
    run_team_live(ap.parse_args())


if __name__ == "__main__":
    main()
