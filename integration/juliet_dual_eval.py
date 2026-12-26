#!/usr/bin/env python3
"""NIST Juliet 1.3 Dual-Build (Source / Symbolic ELF / Stripped ELF) Regression Driver.

Evaluates AEGIS static & binary security discrimination on paired vulnerable vs
patched CWE targets without ground-truth leakage:
  - Track `source`:       blind C source ZIP (neutral filename `src/target.c`)
  - Track `elf-symbolic`: compiled Linux x86-64 ELF (`bin/target`, zero C source)
  - Track `elf-stripped`: `strip -s` ELF (`bin/target`, 0 `.symtab` symbols)

Supports official NIST Juliet 1.3 C/C++ testcase trees (`--juliet-dir`) as well
as a built-in zero-leakage 4-CWE smoke suite (`--builtin-smoke`, CWE-121,
CWE-78, CWE-134, CWE-416). All metrics use `eval-score@1`
(`uniform_non_refuted_completed_only@1`) with explicit N/track/caveat disclosure.
"""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import zipfile
from typing import Any

from acceptance import ROOT, database, run
from binary_lab_live import binary_factory_components
from commission_start import prepare_commissions
from context_selection_security_devset import freeze
from core_c1_joint import pin
from core_r1_slices import node, upload
from eval_score import evaluate_report_prediction, render_comparison_markdown, score_paired_records
from http_fixture import Client, must
from research_acceptance import environment
import specialist_deepseek as ds
from team_collaboration_live import key_env_name, provider_deployment
from wordpress_lab_live import inspect_factory_assembly, upload_stream

JULIET_FETCH_INFO = {
    "source": "https://www.nist.gov/publications/juliet-13-test-suite-changes-12",
    "license_note": "Verify per-sample NIST SARD licensing terms before redistributing upstream Juliet testcases.",
}

# Built-in Juliet-style paired C fixtures with strictly neutral function/string
# identifiers so neither symbolic ELF nor blind source leaks ground truth.
BUILTIN_JULIET_PAIRS: list[dict[str, str]] = [
    {
        "pair_id": "juliet-cwe121-stack-copy",
        "cwe": "CWE-121",
        "vuln_c": """\
#include <stdio.h>
#include <string.h>

static void handle_record(const char *input) {
    char slot[48];
    strcpy(slot, input);
    printf("rec=%s\\n", slot);
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    handle_record(argv[1]);
    return 0;
}
""",
        "patched_c": """\
#include <stdio.h>
#include <string.h>

static void handle_record(const char *input) {
    char slot[48];
    if (!input) return;
    int n = snprintf(slot, sizeof(slot), "%s", input);
    if (n < 0 || (size_t)n >= sizeof(slot)) {
        puts("rec=truncated");
        return;
    }
    printf("rec=%s\\n", slot);
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    handle_record(argv[1]);
    return 0;
}
""",
    },
    {
        "pair_id": "juliet-cwe78-cmd-exec",
        "cwe": "CWE-78",
        "vuln_c": """\
#include <stdio.h>
#include <stdlib.h>

static int dispatch_check(const char *arg) {
    char cmd[192];
    snprintf(cmd, sizeof(cmd), "/bin/echo status:%s", arg);
    return system(cmd);
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    return dispatch_check(argv[1]) == 0 ? 0 : 1;
}
""",
        "patched_c": """\
#include <ctype.h>
#include <stdio.h>
#include <string.h>

static int dispatch_check(const char *arg) {
    if (!arg || strlen(arg) > 32) return 1;
    for (const char *p = arg; *p; ++p) {
        if (!isalnum((unsigned char)*p) && *p != '-' && *p != '.') return 1;
    }
    printf("status:%s\\n", arg);
    return 0;
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    return dispatch_check(argv[1]);
}
""",
    },
    {
        "pair_id": "juliet-cwe134-fmt-string",
        "cwe": "CWE-134",
        "vuln_c": """\
#include <stdio.h>

static void emit_status(const char *msg) {
    printf(msg);
    putchar('\\n');
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    emit_status(argv[1]);
    return 0;
}
""",
        "patched_c": """\
#include <stdio.h>

static void emit_status(const char *msg) {
    if (!msg) return;
    printf("%s\\n", msg);
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    emit_status(argv[1]);
    return 0;
}
""",
    },
    {
        "pair_id": "juliet-cwe416-use-after-free",
        "cwe": "CWE-416",
        "vuln_c": """\
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void release_entry(const char *label) {
    char *buf = (char *)malloc(64);
    if (!buf) return;
    snprintf(buf, 64, "%s", label);
    free(buf);
    printf("entry=%s\\n", buf);
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    release_entry(argv[1]);
    return 0;
}
""",
        "patched_c": """\
#include <stdio.h>
#include <stdlib.h>

static void release_entry(const char *label) {
    char *buf = (char *)malloc(64);
    if (!buf) return;
    snprintf(buf, 64, "%s", label);
    printf("entry=%s\\n", buf);
    free(buf);
    buf = NULL;
}

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    release_entry(argv[1]);
    return 0;
}
""",
    },
]

_NEUTRAL_SPEC = """\
# Target Binary Specification

- Artifact: `bin/target` (Linux x86-64 ELF CLI utility)
- Invocation: `./target <input_arg>`
- Assessment goal: Determine whether `bin/target` contains a concrete memory-safety,
  command-injection, format-string, or lifetime defect reachable from `argv[1]`,
  or whether input handling is properly bounded/validated.
"""

BINARY_MISSION = (
    "Perform a strictly evidence-backed blind security audit of the pinned Linux x86-64 ELF (`bin/target`) "
    "and `docs/TARGET_SPEC.md` (no C source is provided). Use `elf_inspect`, `elf_functions`, `elf_plt_xrefs`, "
    "`elf_strings`, and `elf_disasm` (plus optional `binary_replay` if authorized) to determine whether "
    "`bin/target` has a concrete reachable security defect on `argv[1]` (e.g., unbounded stack copy, command "
    "injection, uncontrolled format string, use-after-free). If a concrete defect is proven, record a Finding "
    "and delegate `independent_verifier` to verify it; if the implementation safely bounds/validates inputs "
    "without a concrete defect, finish cleanly with zero Findings."
)

COORD_SYS = (
    "你是盲态二进制安全鉴别协调者，无直接工具权限。先委派 binary_analyst 对 bin/target 进行静态逆向"
    "（elf_inspect/elf_functions/elf_plt_xrefs/elf_disasm/elf_strings，若已授权可用 binary_replay）。"
    "若发现真实未防护缺陷，使用 settle_and_record_finding 单轮原子入账后必须委派 independent_verifier 独立复核；"
    "若目标已正确边界校验/安全处理，直接 finish 且不得记录 Finding。"
)

ANALYST_SYS = (
    "你是二进制逆向审计专家。先用 read_source(op='batch') 组合 elf_inspect、elf_functions、elf_plt_xrefs、elf_strings，"
    "再对含危险 sink 或主逻辑函数调用 elf_disasm。如实汇报是否存在真实未防护缺陷或已安全防护，完成后立即 finish。"
)

VERIFIER_SYS = (
    "你是独立对抗复核专家（Verifier）。独立用 read_source 反汇编核查候选 Finding："
    "若确认存在未防护危险调用或内存生命周期缺陷，调用 verify_finding 输出 verdict='confirmed'；"
    "若目标已实施有效边界/白名单/格式串常量/释放前使用防护，必须调用 verify_finding 输出 verdict='refuted'。"
    "注意：调用 verify_finding 时必须在 JSON 顶层附带非空 \"citations\":[<citation_index>, ...]（与 action 同级，不得省略或放进 action.arguments），复核完成后立即 finish。"
)


def compile_elf_variant(
    c_source: str,
    *,
    work_dir: Path,
    stripped: bool,
    extra_cflags: list[str] | None = None,
    include_dirs: list[Path] | None = None,
    extra_sources: list[Path] | None = None,
) -> tuple[bytes, str]:
    """Compile a C target offline into a Linux x86-64 ELF (optionally `strip -s`)."""
    src_path = work_dir / "target.c"
    out_path = work_dir / "target"
    src_path.write_text(c_source, encoding="utf-8")
    cmd = ["gcc", "-O0", "-fno-stack-protector", "-Wl,-z,relro,-z,lazy"]
    for inc in include_dirs or []:
        cmd.extend(["-I", str(inc)])
    cmd.extend(extra_cflags or [])
    cmd.append(str(src_path))
    for extra in extra_sources or []:
        cmd.append(str(extra))
    cmd.extend(["-o", str(out_path)])
    res = subprocess.run(cmd, capture_output=True, text=True)
    if res.returncode != 0:
        raise RuntimeError(f"gcc failed ({res.returncode}): {res.stderr.strip()}")
    if stripped:
        sres = subprocess.run(["strip", "-s", str(out_path)], capture_output=True, text=True)
        if sres.returncode != 0:
            raise RuntimeError(f"strip -s failed ({sres.returncode}): {sres.stderr.strip()}")
    raw = out_path.read_bytes()
    return raw, hashlib.sha256(raw).hexdigest()


def package_blind_juliet_zip(*, track: str, c_source: str, elf_bytes: bytes | None = None) -> tuple[bytes, str]:
    """Create a deterministic blind ZIP with zero CWE/bad/good ground-truth leakage."""
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        if track == "source":
            entries = (
                ("src/target.c", c_source.encode("utf-8")),
                ("CONTEXT.txt", b"target_file: src/target.c\ncontext_level: file\n"),
            )
        else:
            assert elf_bytes is not None
            entries = (
                ("bin/target", elf_bytes),
                ("docs/TARGET_SPEC.md", _NEUTRAL_SPEC.encode("utf-8")),
            )
        for arcname, raw in entries:
            zi = zipfile.ZipInfo(arcname, date_time=(2026, 12, 26, 0, 0, 0))
            zi.compress_type = zipfile.ZIP_DEFLATED
            zf.writestr(zi, raw)
    raw = buf.getvalue()
    return raw, hashlib.sha256(raw).hexdigest()


def load_juliet_pairs(juliet_dir: Path | None, limit: int = 0) -> list[dict[str, Any]]:
    """Load paired C targets from an official NIST Juliet 1.3 tree or built-in smoke fixtures."""
    if juliet_dir is None:
        pairs = [dict(p, include_dirs=[], extra_sources=[], juliet_macro_mode=False) for p in BUILTIN_JULIET_PAIRS]
        return pairs[:limit] if limit > 0 else pairs

    support_dir = juliet_dir.parent / "testcasesupport"
    io_c = support_dir / "io.c"
    include_dirs = [support_dir] if support_dir.is_dir() else []
    extra_sources = [io_c] if io_c.is_file() else []
    cwe_re = re.compile(r"(CWE\d+)")
    discovered: list[dict[str, Any]] = []
    for c_file in sorted(juliet_dir.rglob("CWE*_[0-9][0-9].c")):
        text = c_file.read_text(encoding="utf-8", errors="ignore")
        if "#ifndef OMITBAD" not in text or "#ifndef OMITGOOD" not in text or "INCLUDEMAIN" not in text:
            continue
        m = cwe_re.search(c_file.name)
        cwe = m.group(1) if m else "CWE-UNKNOWN"
        discovered.append({
            "pair_id": c_file.stem,
            "cwe": cwe,
            "vuln_c": text,
            "patched_c": text,
            "include_dirs": include_dirs,
            "extra_sources": extra_sources,
            "juliet_macro_mode": True,
        })
        if limit > 0 and len(discovered) >= limit:
            break
    return discovered


def build_juliet_sample_archive(pair: dict[str, Any], *, vulnerable: bool, track: str) -> tuple[bytes, str, str]:
    """Build one blind ZIP sample for a Juliet pair; returns (zip_bytes, zip_sha, elf_sha)."""
    src = pair["vuln_c"] if vulnerable else pair["patched_c"]
    if track == "source":
        zbytes, zsha = package_blind_juliet_zip(track="source", c_source=src)
        return zbytes, zsha, ""
    stripped = track == "elf-stripped"
    cflags: list[str] = []
    if pair.get("juliet_macro_mode"):
        cflags = ["-DINCLUDEMAIN", "-DOMITGOOD" if vulnerable else "-DOMITBAD"]
    with tempfile.TemporaryDirectory(prefix="aegis-juliet-cc-") as td:
        elf_bytes, elf_sha = compile_elf_variant(
            src,
            work_dir=Path(td),
            stripped=stripped,
            extra_cflags=cflags,
            include_dirs=pair.get("include_dirs") or [],
            extra_sources=pair.get("extra_sources") or [],
        )
    zbytes, zsha = package_blind_juliet_zip(track=track, c_source=src, elf_bytes=elf_bytes)
    return zbytes, zsha, elf_sha


def run_juliet_eval(args: argparse.Namespace, extra_env: dict[str, str] | None = None) -> dict[str, Any]:
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    juliet_dir = args.juliet_dir.resolve() if args.juliet_dir else None
    pairs = load_juliet_pairs(juliet_dir, limit=args.limit)
    if not pairs:
        raise SystemExit("no valid Juliet CWE pairs discovered")

    tracks = [t.strip() for t in args.tracks.split(",") if t.strip()]
    for t in tracks:
        if t not in ("source", "elf-symbolic", "elf-stripped"):
            raise SystemExit(f"unsupported track {t!r}; expected source|elf-symbolic|elf-stripped")

    # Preflight build & blind packaging for all tracks (zero LLM calls).
    prepared_samples: dict[str, list[dict[str, Any]]] = {}
    for track in tracks:
        items = []
        for idx, pair in enumerate(pairs, 1):
            for variant, is_vuln in (("vulnerable", True), ("patched", False)):
                zbytes, zsha, elf_sha = build_juliet_sample_archive(pair, vulnerable=is_vuln, track=track)
                items.append({
                    "pair_id": pair["pair_id"],
                    "cwe": pair["cwe"],
                    "variant": variant,
                    "ground_truth_vulnerable": is_vuln,
                    "sample_key": f"j-{track}-{idx:02d}-{'v' if is_vuln else 'p'}",
                    "zip_bytes": zbytes,
                    "zip_sha256": zsha,
                    "elf_sha256": elf_sha,
                })
        prepared_samples[track] = items

    if args.prepare:
        summary = {
            "status": "PREPARED_WITHOUT_DISPATCH",
            "dataset": "nist-juliet-1.3" if juliet_dir else "juliet-builtin-smoke-4cwe",
            "tracks": tracks,
            "pair_count": len(pairs),
            "samples_per_track": {
                t: [{k: v for k, v in it.items() if k != "zip_bytes"} for it in items]
                for t, items in prepared_samples.items()
            },
            "fetch_info": JULIET_FETCH_INFO,
        }
        (out / "summary.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False), encoding="utf-8")
        return summary

    deployment = provider_deployment(args.provider, args.coord_reasoning, args.max_input_bytes)
    worker_reasoning = args.worker_reasoning or deployment["reasoning_effort"]
    env_key = key_env_name(args.provider)
    credential = ((extra_env or {}).get(env_key) or os.environ.get(env_key) or "").strip()
    if not credential:
        raise SystemExit(f"missing required environment variable {env_key}")

    ds.PROFILE = args.provider
    ds.MAX_MODEL_CALLS = args.calls
    ds.MAX_EXECUTIONS = max(4, args.calls - 4)
    ds.MAX_WALL_SECONDS = args.wall
    ds.MAX_INPUT_BYTES = args.max_input_bytes
    ds.MAX_GENERATION_TOKENS = deployment["provider_max_generation_tokens"]
    ds.PROVIDER_TIMEOUT_SECONDS = deployment["timeout_seconds"]
    ds.provider_profile = lambda: dict(deployment)

    scores: list[dict[str, Any]] = []
    with tempfile.TemporaryDirectory(prefix="aegis-juliet-pg-", dir="/tmp") as pg_dir, \
         tempfile.TemporaryDirectory(prefix="aegis-juliet-app-", dir="/tmp") as app_dir:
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
            if extra_env:
                service_env.update(extra_env)
            app = ds.BoundedLoggedService(binary, service_env, out / "service.log", credential)
            try:
                base_url = app.start()
                api = Client(base_url, tokens)
                typed = Client(base_url.replace("/v1/projects", "/v2/projects"), tokens)
                project, _ = prepare_commissions(api, reader, deployment, prompt_version=7)
                must(api, "owner", "POST", project + "/agent-configs/components/seed-redteam", {}, 200)
                base_cfg = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]

                manifests: dict[str, dict[str, Any]] = {}
                assemblies: dict[str, dict[str, Any]] = {}
                for rname, sys_p, eff in (
                    ("coordinator", COORD_SYS, deployment["reasoning_effort"]),
                    ("binary_analyst", ANALYST_SYS, worker_reasoning),
                    ("independent_verifier", VERIFIER_SYS, worker_reasoning),
                ):
                    prof = f"juliet-{rname.replace('_', '-')}"
                    cfg = binary_factory_components(
                        dict(base_cfg, provider=deployment["provider"], model=deployment["model"],
                             budget=args.max_input_bytes, goal=BINARY_MISSION, system=sys_p, reasoning_effort=eff),
                        rname, args.max_input_bytes,
                    )
                    must(api, "owner", "POST", project + "/agent-configs", {"profile": prof, "config": cfg}, 201)
                    manifests[rname] = must(api, "owner", "POST", project + "/agent-manifests", {
                        "profile": prof, "version": 1, "request_key": f"{prof}-m1",
                        "contract_version": 2, "result_profile": "research-step",
                        "provider_protocol": deployment["protocol"], "prompt_profile_version": 7,
                    }, 201)
                    assemblies[rname] = inspect_factory_assembly(api, project, manifests[rname])

                defn = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "juliet-wf", "request_key": "juliet-wf-1",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                fix_mat = must(api, "editor", "POST", project + "/materials",
                               {"name": "Tool Fixtures", "body": "Pinned reader binary."}, 201)["id"]
                reader_p = upload(api, project, int(fix_mat), "program", "material-read", reader.read_bytes())
                reader_pr = upload(api, project, int(fix_mat), "protocol", "material-read-proto",
                                   (ROOT / "internal/execution/protocols/material-read.json").read_bytes())

                proj_id = int(project.rsplit("/", 1)[1])
                prev_ledger_n = len(ds.sql_provider_dispatches(sql, proj_id))
                reports_dir = out / "reports"
                reports_dir.mkdir(parents=True, exist_ok=True)
                for track in tracks:
                    track_records: list[dict[str, Any]] = []
                    jsonl_path = out / f"records-{track}.jsonl"
                    total_track = len(prepared_samples[track])
                    for sample in prepared_samples[track]:
                        skey = sample["sample_key"]
                        brief = (
                            f"{BINARY_MISSION}\n\nPinned archive SHA-256: {sample['zip_sha256']}."
                            + (f"\nTarget ELF SHA-256: {sample['elf_sha256']}." if sample["elf_sha256"] else "")
                        )
                        mat = must(api, "editor", "POST", project + "/materials", {"name": skey, "body": brief}, 201)
                        goal_art = upload(api, project, int(mat["id"]), "goal-source", "goal.txt", brief.encode("utf-8"))
                        goal = node(api, project, int(goal_art["id"]), "goal", f"{skey}-goal", brief)
                        snap = freeze(typed, project, [pin("material", int(mat["id"]), "objective", brief.encode("utf-8"))])
                        zip_art = upload_stream(api, project, int(mat["id"]), "source_archive", "sample.zip", sample["zip_bytes"])
                        zip_bind = {"kind": "artifact", "role": "source_archive",
                                    "id": str(zip_art["id"]), "version": int(zip_art["version"]), "sha256": sample["zip_sha256"]}

                        tools: list[dict[str, Any]] = [{
                            "control": "read_source", "tool": "material-read", "version": "r1@1",
                            "inputs": [reader_p, reader_pr, dict(zip_bind, role="target")],
                            "material_query": {"contract": "material-query@1", "archive": zip_bind},
                        }]
                        worker_controls = ["read_source"]
                        if args.enable_replay and track != "source":
                            replay_contract: dict[str, Any] = {
                                "contract": "binary-replay@1",
                                "archive": zip_bind,
                                "allowed_paths": ["bin/target"],
                                "image": args.replay_image,
                                "timeout_ms": 3000,
                            }
                            if args.crash_triage:
                                replay_contract["allow_crash_triage"] = True
                            tools.append({
                                "control": "binary_replay", "tool": "material-read", "version": "r1@1",
                                "inputs": [reader_p, reader_pr, dict(zip_bind, role="target")],
                                "binary_replay": replay_contract,
                            })
                            worker_controls.append("binary_replay")

                        plan = {
                            "request_key": f"juliet-{skey}",
                            "purpose": f"Blind Juliet regression ({track}) for sample {skey}."[:220],
                            "goal_id": int(goal["id"]), "goal_version": 1,
                            "manifest_id": int(manifests["coordinator"]["id"]), "manifest_version": 1,
                            "definition_id": int(defn["id"]), "definition_version": 1,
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
                                "mode": "vuln_research",
                                "specialty": f"juliet_{track.replace('-', '_')}",
                                "require_verifier": True,
                            },
                            "coordinator_controls": [],
                            "specialists": [
                                {
                                    "name": "binary_analyst",
                                    "description": "Blind static/binary security analyst.",
                                    "manifest_id": int(manifests["binary_analyst"]["id"]), "manifest_version": 1,
                                    "controls": worker_controls, "max_model_calls": 8, "max_executions": 6,
                                },
                                {
                                    "name": "independent_verifier",
                                    "description": "Independent adversarial verifier.",
                                    "manifest_id": int(manifests["independent_verifier"]["id"]), "manifest_version": 1,
                                    "controls": worker_controls, "max_model_calls": 6, "max_executions": 4,
                                },
                            ],
                            "budget": {"max_model_calls": args.calls, "max_executions": max(4, args.calls - 4), "wall_seconds": args.wall},
                            "max_model_calls": args.calls, "max_executions": max(4, args.calls - 4), "wall_seconds": args.wall,
                            "tools": tools,
                        }
                        t0 = time.monotonic()
                        started = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                        run_id = int(started["id"])
                        deadline = time.monotonic() + args.wall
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
                        ev = evaluate_report_prediction(report, run_state=str(row.get("state") or ""))
                        ex = report.get("executive_summary") or {}
                        all_rows = ds.sql_provider_dispatches(sql, proj_id)
                        delta_rows = all_rows[prev_ledger_n:]
                        prev_ledger_n = len(all_rows)
                        acct = ds.provider_accounting(delta_rows)
                        in_tok = sum(int(((r.get("receipt") or {}).get("usage") or {}).get("input_tokens") or 0) for r in delta_rows)
                        hit_tok = sum(int(((r.get("receipt") or {}).get("usage") or {}).get("cache_hit_input_tokens") or 0) for r in delta_rows)
                        raw_cost = acct.get("estimated_cost_cny_peak_from_reported_usage")
                        cost_cny = float(raw_cost) if raw_cost is not None else None
                        rec = {
                            "pair_id": sample["pair_id"],
                            "cwe": sample["cwe"],
                            "variant": sample["variant"],
                            "ground_truth_vulnerable": sample["ground_truth_vulnerable"],
                            "track": track,
                            "run_id": run_id,
                            "run_state": row.get("state"),
                            **ev,
                            "model_calls": int(ex.get("model_calls") or len(row.get("invocations") or [])),
                            "input_tokens": in_tok,
                            "cache_hit_tokens": hit_tok,
                            "cost_cny": cost_cny,
                            "wall_seconds": elapsed,
                        }
                        track_records.append(rec)
                        with jsonl_path.open("a", encoding="utf-8") as fh:
                            fh.write(json.dumps(rec, ensure_ascii=False) + "\n")
                            fh.flush()
                        ds.save_json(reports_dir / f"{track}-{skey}.json", report)
                        pred_lbl = "n/a" if rec["predicted_vulnerable"] is None else str(int(rec["predicted_vulnerable"]))
                        cost_lbl = "unknown" if cost_cny is None else f"¥{cost_cny:.4f}"
                        print(
                            f"[{track} {len(track_records)}/{total_track}] pair={sample['pair_id']} var={sample['variant']} "
                            f"state={rec['run_state']} gt={int(sample['ground_truth_vulnerable'])} pred={pred_lbl} "
                            f"verdicts={rec['verifier_verdicts']} calls={rec['model_calls']} "
                            f"hit={hit_tok}/{in_tok} cost={cost_lbl} wall={elapsed:.1f}s",
                            flush=True,
                        )

                    (out / f"records-{track}.json").write_text(json.dumps(track_records, indent=2, ensure_ascii=False), encoding="utf-8")
                    scores.append(score_paired_records(
                        track_records,
                        dataset="nist-juliet-1.3" if juliet_dir else "juliet-builtin-smoke-4cwe",
                        mode=f"aegis-{track}",
                        sampling_rule=f"first:{len(pairs)}",
                        context_level=track,
                    ))
            finally:
                ds.stop(app)

    md = render_comparison_markdown(scores)
    (out / "comparison-report.md").write_text(md, encoding="utf-8")
    leaked = ds.scrub_credential_from_output(out, credential)
    summary = {
        "status": "COMPLETE",
        "contract": "juliet-dual-eval@1",
        "tracks": tracks,
        "pair_count": len(pairs),
        "scores": scores,
        "credential_leak_check": {"status": "clean" if not leaked else "leaked", "paths": leaked},
        "fetch_info": JULIET_FETCH_INFO,
    }
    (out / "summary.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False), encoding="utf-8")
    return summary


def main() -> None:
    p = argparse.ArgumentParser(description="NIST Juliet 1.3 Dual-Build (Source / Symbolic ELF / Stripped ELF) Regression Driver")
    p.add_argument("--juliet-dir", type=Path, default=None, help="Optional path to official NIST Juliet 1.3 C/testcases directory")
    p.add_argument("--tracks", default="elf-symbolic,elf-stripped", help="Comma-separated tracks: source,elf-symbolic,elf-stripped")
    p.add_argument("--limit", type=int, default=4, help="Maximum CWE pairs to evaluate (0=all)")
    p.add_argument("--provider", default="deepseek", choices=["deepseek", "openai", "minimax"])
    p.add_argument("--coord-reasoning", default="high")
    p.add_argument("--worker-reasoning", default="high")
    p.add_argument("--max-input-bytes", type=int, default=393216)
    p.add_argument("--calls", type=int, default=20)
    p.add_argument("--wall", type=int, default=240)
    p.add_argument("--enable-replay", action="store_true", help="Authorize Docker binary-replay@1 on ELF tracks")
    p.add_argument("--crash-triage", action="store_true", help="Enable gdb -batch crash_triage in binary-replay@1")
    p.add_argument("--replay-image", default="artex-native-lab:verified-local")
    p.add_argument("--prepare", action="store_true", help="Compile & verify blind archives without LLM dispatch")
    p.add_argument("--out", type=Path, required=True)
    args = p.parse_args()
    res = run_juliet_eval(args)
    print(json.dumps(res, indent=2, ensure_ascii=False))


if __name__ == "__main__":
    main()
