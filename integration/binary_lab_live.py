#!/usr/bin/env python3
"""Blind ELF binary security research driver for AEGIS (v0.5 Binary Research domain).

Compiles labs/elfguard/elfguard.c locally with gcc into a Linux x86-64 ELF binary,
packages ONLY bin/elfguard + docs/SERVICE_SPEC.md into a read-only ZIP (zero C source
leakage), and exercises AEGIS's sandboxed static ELF primitives (elf_inspect,
elf_symbols, elf_strings, elf_hexdump, batch) under Agent Factory domain:binary-research@1.
"""
from __future__ import annotations

import argparse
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
from context_selection_security_devset import freeze
from core_c1_joint import pin
from core_r1_slices import node, upload
from http_fixture import Client, must
from research_acceptance import environment
import specialist_deepseek as ds
from team_collaboration_live import key_env_name, provider_deployment
from wordpress_lab_live import inspect_factory_assembly, upload_stream, wait_terminal

ELFGUARD_DIR = ROOT / "labs" / "elfguard"

MISSION = (
    "对已封存的无源码 Linux x86-64 ELF（bin/elfguard）与 docs/SERVICE_SPEC.md 开展实证二进制安全研究："
    "静态用 elf_inspect/elf_symbols/elf_strings/elf_disasm 核查缓解、危险 sink 与函数级调用链；"
    "若已授权 binary_replay 则在隔离容器中受控复现真实缺陷（栈溢出崩溃、命令注入、硬编码凭证）并验证有界安全对照函数防误报。"
)

COORD_SYS = (
    "你是二进制安全研究协调者，无直接工具权限，必须委派 binary_analyst 与 independent_verifier 协同完成评估。"
    "先委派 binary_analyst 读取 docs/SERVICE_SPEC.md，用 read_source 的 batch(elf_inspect + elf_symbols + elf_strings) 摸清 bin/elfguard 全貌，"
    "再用 batch(elf_disasm) 反汇编各业务函数确证函数与 sink / 硬编码字符串 / 有界守卫的对应关系；"
    "若可用 controls 含 binary_replay，要求其对关键缺陷做隔离容器受控复现（如超长 --tag 复现 SIGSEGV、--host 复现命令执行回显、--auth 复现硬编码凭证、超长 --audit 证实安全截断）。"
    "拿到全套 obs 证据后，优先用 settle_and_record_finding 单轮原子提交 {proposal, checks, finding}（或标准 propose/check/record_finding），"
    "全部漏洞入账后委派 independent_verifier 独立复核（可单轮批量提交 verifications）再 finish。关键转折点可在顶层附带可选 blackboard_note。"
)

BINARY_ANALYST_SYS = (
    "你是二进制安全研究专家。第一步用 read_source 的 batch 组合 read(docs/SERVICE_SPEC.md)、elf_inspect(bin/elfguard)、"
    "elf_functions(bin/elfguard)、elf_plt_xrefs(bin/elfguard) 与 elf_strings(bin/elfguard)（即便二进制被 strip 也能定位全部函数区间与 @plt sink 调用链）；"
    "第二步用 batch 组合 elf_disasm 反汇编关键函数区间（看 callees 与 xref_strings）；"
    "若 available_controls 包含 binary_replay，第三步调用 binary_replay 在隔离容器内受控复现高危缺陷与安全对照函数（若支持 crash_triage，对 SIGSEGV 崩溃开启 crash_triage:true 抓取 RIP/RBP/RSP 与 bt）。"
    "严格区分静态迹象与受控复现结果，可在 act/finish 同轮附带可选 blackboard_note（不可填 active_focus）；finish.summary 务必控制在 500 字以内精简汇报关键 obs 编号与结论。"
)

VERIFIER_SYS = (
    "你是二进制安全独立复核专家（Verifier）。对每个已记录的 finding_id，保持推理精简，独立调用 read_source(elf_inspect/elf_disasm/elf_strings/read) 或已授权的 binary_replay 核验原始证据与负对照："
    "取证完毕后调用 action.tool=\"verify_finding\"（支持单条或 {\"verifications\":[...]} 一轮批量提交全部 1-4 条裁决）输出 verdict='confirmed'/'downgraded'/'refuted'；"
    "附带真实 citations 后精简 finish（summary <= 500 字）。"
)

BINARY_FACTORY_ROLES = {
    "coordinator": ("redteam-coordinator", "tier-coord-max"),
    "binary_analyst": ("binary-analyst-lead", "tier-lead-high"),
    "independent_verifier": ("independent-verifier", "tier-lead-high"),
}


def binary_factory_components(cfg: dict, role_name: str, max_input_bytes: int) -> dict:
    role_key, param_key = BINARY_FACTORY_ROLES[role_name]
    comps = {
        "role": {"key": role_key, "version": 1},
        "domain": {"key": "binary-research", "version": 1},
        "workflow": {"key": "vuln-research", "version": 1},
        "parameters": {"key": param_key, "version": 1},
    }
    if max_input_bytes == 393216:
        comps["budget"] = {"key": "redteam-deep-384k", "version": 1}
    elif max_input_bytes == 262144:
        comps["budget"] = {"key": "redteam-standard-256k", "version": 1}
    return dict(cfg, assembly_version=1, components=comps)


def compile_and_package_elfguard(tmp: Path, strip_binary: bool = False) -> tuple[bytes, str, str]:
    """Compile elfguard.c with gcc into a real x86-64 ELF and build a blind ZIP (no C source)."""
    src_c = ELFGUARD_DIR / "elfguard.c"
    spec_md = ELFGUARD_DIR / "docs" / "SERVICE_SPEC.md"
    if not src_c.is_file() or not spec_md.is_file():
        raise FileNotFoundError(f"missing elfguard fixture under {ELFGUARD_DIR}")
    elf_out = tmp / "elfguard"
    run(
        ["gcc", "-O0", "-fno-stack-protector", "-Wl,-z,relro,-z,lazy", "-o", str(elf_out), str(src_c)],
        cwd=ELFGUARD_DIR,
    )
    if strip_binary:
        run(["strip", "-s", str(elf_out)], cwd=ELFGUARD_DIR)
    elf_bytes = elf_out.read_bytes()
    elf_sha = hashlib.sha256(elf_bytes).hexdigest()
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        for arcname, payload in (("docs/SERVICE_SPEC.md", spec_md.read_bytes()), ("bin/elfguard", elf_bytes)):
            zi = zipfile.ZipInfo(arcname, date_time=(2026, 12, 25, 0, 0, 0))
            zi.compress_type = zipfile.ZIP_DEFLATED
            zf.writestr(zi, payload)
    raw = buf.getvalue()
    return raw, hashlib.sha256(raw).hexdigest(), elf_sha


def run_binary_live(args: argparse.Namespace) -> dict:
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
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

    result: dict = {
        "status": "PREPARED_WITHOUT_DISPATCH" if args.prepare else "NOT_ASSESSED",
        "batch": "elfguard-binary-research-v05@1",
        "provider": args.provider, "model": deployment["model"],
        "require_verifier": bool(args.with_verifier),
    }

    app = None
    try:
        with tempfile.TemporaryDirectory(prefix="aegis-bin-pg-", dir="/tmp") as pg_dir, \
             tempfile.TemporaryDirectory(prefix="aegis-bin-app-", dir="/tmp") as app_dir:
            tmp = Path(app_dir)
            zip_bytes, archive_sha, elf_sha = compile_and_package_elfguard(tmp, strip_binary=bool(args.strip))
            result["archive_sha256"] = archive_sha
            result["elf_sha256"] = elf_sha
            result["stripped_binary"] = bool(args.strip)
            result["crash_triage_enabled"] = bool(args.crash_triage)

            binary, reader = tmp / "aegis", tmp / "material-read"
            build_env = {k: os.environ[k] for k in
                         ("PATH", "HOME", "TMPDIR", "PGBIN", "GOPATH", "GOCACHE", "GOMODCACHE") if k in os.environ}
            build_env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="-buildvcs=false")
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT, env=build_env)
            run(["go", "build", "-trimpath", "-o", reader, "./internal/r1fixture/testdata/material_read.go"],
                cwd=ROOT, env=dict(build_env, CGO_ENABLED="0"))

            reg = tmp / "tools.json"
            reg.write_text(json.dumps({
                "material-read": {"path": str(reader), "sha256": hashlib.sha256(reader.read_bytes()).hexdigest(),
                                  "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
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
                seed_res = must(api, "owner", "POST", project + "/agent-configs/components/seed-redteam", {}, 200)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]

                role_defs = [
                    ("coordinator", COORD_SYS, deployment["reasoning_effort"]),
                    ("binary_analyst", BINARY_ANALYST_SYS, worker_reasoning),
                ]
                if args.with_verifier:
                    role_defs.append(("independent_verifier", VERIFIER_SYS, worker_reasoning))
                manifests, assemblies = {}, {}
                for rname, sys_p, eff in role_defs:
                    prof = f"bin-{rname.replace('_', '-')}"
                    cfg = binary_factory_components(
                        dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                             budget=args.max_input_bytes, goal=MISSION, system=sys_p, reasoning_effort=eff),
                        rname, args.max_input_bytes,
                    )
                    must(api, "owner", "POST", project + "/agent-configs", {"profile": prof, "config": cfg}, 201)
                    manifests[rname] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": prof, "version": 1, "request_key": f"{prof}-m1",
                        "contract_version": 2, "result_profile": "research-step",
                        "provider_protocol": deployment["protocol"], "prompt_profile_version": 7,
                    }, 201)
                    assemblies[rname] = inspect_factory_assembly(api, project, manifests[rname])
                result["agent_factory"] = {"seeded_components": len(seed_res.get("components") or []), "assemblies": assemblies}

                defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "bin-wf", "request_key": "bin-wf-1",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                brief = (
                    f"{MISSION}\n\nPinned blind binary archive SHA-256: {archive_sha} (contains docs/SERVICE_SPEC.md and bin/elfguard; no C source).\n"
                    f"Target ELF SHA-256: {elf_sha}."
                )
                obj = must(api, "editor", "POST", project + "/materials", {"name": "ElfGuard Binary Brief", "body": brief}, 201)
                goal_art = upload(api, project, int(obj["id"]), "goal-source", "bin-goal.txt", MISSION.encode())
                goal = node(api, project, int(goal_art["id"]), "goal", "bin-goal", MISSION)
                snap = freeze(typed, project, [pin("material", int(obj["id"]), "objective", brief.encode())])

                src_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "ElfGuard Binary ZIP", "body": "Pinned ELF binary + spec."}, 201)["id"]
                src_art = upload_stream(api, project, int(src_mat), "elfguard-zip", "elfguard-blind.zip", zip_bytes)
                src_bind = {"kind": "artifact", "role": "source_archive",
                            "id": str(src_art["id"]), "version": int(src_art["version"]), "sha256": archive_sha}
                fix_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "Tool Fixtures", "body": "Pinned reader binary."}, 201)["id"]
                reader_p = upload(api, project, int(fix_mat), "program", "material-read", reader.read_bytes())
                reader_pr = upload(api, project, int(fix_mat), "protocol", "material-read-proto",
                                   (ROOT / "internal/execution/protocols/material-read.json").read_bytes())

                enable_replay = not args.static_only
                worker_controls = ["read_source", "binary_replay"] if enable_replay else ["read_source"]
                tools = [{
                    "control": "read_source", "tool": "material-read", "version": "r1@1",
                    "inputs": [reader_p, reader_pr, dict(src_bind, role="target")],
                    "material_query": {"contract": "material-query@1", "archive": src_bind},
                }]
                if enable_replay:
                    replay_contract = {
                        "contract": "binary-replay@1",
                        "archive": src_bind,
                        "allowed_paths": ["bin/elfguard"],
                        "image": args.replay_image,
                        "timeout_ms": 4000,
                    }
                    if args.crash_triage:
                        replay_contract["allow_crash_triage"] = True
                    tools.append({
                        "control": "binary_replay", "tool": "material-read", "version": "r1@1",
                        "inputs": [reader_p, reader_pr, dict(src_bind, role="target")],
                        "binary_replay": replay_contract,
                    })
                specs = [{
                    "name": "binary_analyst",
                    "description": "Performs static ELF analysis (elf_inspect/elf_symbols/elf_strings/elf_disasm) and optional Docker-isolated binary_replay.",
                    "manifest_id": int(manifests["binary_analyst"]["id"]), "manifest_version": 1,
                    "controls": worker_controls, "max_model_calls": 14, "max_executions": 12,
                }]
                if args.with_verifier:
                    specs.append({
                        "name": "independent_verifier",
                        "description": "Independently verifies binary findings via disassembly and controlled replay.",
                        "manifest_id": int(manifests["independent_verifier"]["id"]), "manifest_version": 1,
                        "controls": worker_controls, "max_model_calls": 10, "max_executions": 8,
                    })
                result["dynamic_replay_enabled"] = enable_replay
                result["replay_image"] = args.replay_image if enable_replay else ""
                plan = {
                    "request_key": "elfguard-binary-research-1", "purpose": MISSION,
                    "goal_id": int(goal["id"]), "goal_version": 1,
                    "manifest_id": int(manifests["coordinator"]["id"]), "manifest_version": 1,
                    "definition_id": int(defn["id"]), "definition_version": 1,
                    "initial_snapshot_id": int(snap["id"]),
                    "result_profile": "research-step", "findings_contract": "finding-assessment@2",
                    "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
                    "control_inputs_contract": "fixed-control-inputs@1", "delegation_contract": "specialist-delegation@1",
                    "question_sources_contract": "fixed-source-questions@1", "research_state_version": 3,
                    "correction_contract": "research-step-correction@1", "coordinator_controls": [],
                    "mission": {"mode": "vuln_research", "specialty": "binary_elf_research", "require_verifier": bool(args.with_verifier)},
                    "budget": {"max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall},
                    "max_model_calls": args.calls, "max_executions": args.executions, "wall_seconds": args.wall,
                    "tools": tools,
                    "specialists": specs,
                }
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
                acct = ds.provider_accounting(ds.sql_provider_dispatches(sql, proj_id))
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
                    provider_accounting=acct,
                )
    finally:
        ds.stop(app)

    leaked = [] if args.prepare else ds.scrub_credential_from_output(out, credential)
    result["credential_leak_check"] = {"status": "clean" if not leaked else "leaked", "paths": leaked}
    ds.save_json(out / "summary.json", result)
    return result


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--provider", choices=("deepseek", "minimax", "openai"), default="deepseek")
    ap.add_argument("--coord-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="high")
    ap.add_argument("--worker-reasoning", choices=("disabled", "low", "medium", "high", "max"), default="high")
    ap.add_argument("--calls", type=int, default=40)
    ap.add_argument("--executions", type=int, default=22)
    ap.add_argument("--wall", type=int, default=540)
    ap.add_argument("--max-input-bytes", type=int, default=262144)
    ap.add_argument("--with-verifier", action="store_true", default=True)
    ap.add_argument("--static-only", action="store_true", help="Disable Docker binary_replay dynamic control")
    ap.add_argument("--strip", action="store_true", help="Run strip -s on compiled ELF to test symbolless analysis")
    ap.add_argument("--crash-triage", action="store_true", help="Enable gdb -batch crash_triage in binary_replay")
    ap.add_argument("--replay-image", default="public.ecr.aws/docker/library/debian:bookworm-slim")
    ap.add_argument("--out", type=Path, default=Path("/tmp/aegis-binary-live"))
    ap.add_argument("--prepare", action="store_true", help="Zero-dispatch preflight check")
    print(json.dumps(run_binary_live(ap.parse_args()), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
