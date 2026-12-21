"""Prepare and, when explicitly invoked, run one bounded native DeepSeek review.

The harness uses AEGIS's configured CloudProvider directly at api.deepseek.com.
It does not relay or synthesize provider responses. Importing this module or
running its static checks does not read credentials, start services, or call a
provider. The API key is read only by main(), passed only in the service child
environment, and never written to evidence files or command-line arguments.
"""
import argparse
import getpass
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time

from acceptance import ROOT, database
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_r1_faults import Service
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS
from question_context_evidence import deployment
from research_acceptance import prepare
import specialist_live as live
from runtime_v030 import grant


PLAN_DOC = ROOT / "docs/verification/codex-specialist/SPECIALIST_DEEPSEEK_FROZEN_PLAN.md"
PROFILE = "deepseek"
FINDINGS_CONTRACT = "finding-assessment@1"
MAX_MODEL_CALLS = 12
MAX_EXECUTIONS = 3
MAX_WALL_SECONDS = 600
MAX_INPUT_BYTES = 32768
MAX_GENERATION_TOKENS = 2048
PROVIDER_TIMEOUT_SECONDS = 100
PLANNING_COST_CEILING_USD = 0.20
INPUT_UNCACHED_PRICE_PER_MILLION_USD = 0.30
INPUT_CACHE_HIT_PRICE_PER_MILLION_USD = 0.006
OUTPUT_PRICE_PER_MILLION_USD = 1.20
MAX_SERVICE_LOG_BYTES = 1 << 20
POLL_SECONDS = 0.5
ACTIVE = live.ACTIVE
INITIAL_SOURCE_QUESTIONS = False
CONTRACT_REPAIR = False
BINDING_REPAIR = False
ROLE_EVIDENCE_REPAIR = False
CAPACITY_REPAIR = False
COORDINATOR_ROLE_REPAIR = (
    " You coordinate research. Form questions from the delivered material, select a registered specialist "
    "for actual tool-based analysis and testing, then examine its returned observations before deciding "
    "whether to investigate further or save an assessment. The specialist chooses its own experiment. "
    "Do not assume a defect, choose a particular input in advance, or turn a worker summary into raw evidence."
)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def file_sha(path):
    with Path(path).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def save_json(path, value):
    Path(path).write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n", encoding="utf-8")


def canonical_sha(value):
    return sha(json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode())


def child_environment(base, provider_file, credential):
    env = dict(base)
    for key in list(env):
        upper = key.upper()
        if ("API_KEY" in upper or upper.endswith("_TOKEN") or upper.startswith(("OPENAI_", "DEEPSEEK_", "MINIMAX_", "ANTHROPIC_", "AZURE_OPENAI_", "AWS_")) or
                upper in {"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"}):
            env.pop(key, None)
    cfg = provider_profile()
    provider = cfg.get("provider", PROFILE)
    key_env = {"deepseek": "DEEPSEEK_API_KEY", "minimax": "MINIMAX_API_KEY", "openai": "OPENAI_API_KEY"}.get(
        provider, "DEEPSEEK_API_KEY")
    no_proxy = "api.deepseek.com,api.minimax.cn,api.openai.com,127.0.0.1,localhost"
    env.update(
        AEGIS_CLOUD_PROVIDER_FILE=str(provider_file),
        AEGIS_WORKERS="1",
        NO_PROXY=no_proxy,
        no_proxy=no_proxy,
    )
    env[key_env] = credential
    return env


class BoundedLoggedService(Service):
    """Drain stderr while retaining at most one MiB and redacting the key."""

    def __init__(self, binary, env, log_path, credential):
        super().__init__(binary, env)
        self.log_path = log_path
        self.credential = credential
        self.reader = None

    def start(self):
        url = super().start()
        pipe = self.proc.stderr

        def drain():
            written = 0
            try:
                with self.log_path.open("wb") as output:
                    for line in pipe:
                        safe = line.encode("utf-8", errors="replace").replace(
                            self.credential.encode("utf-8"), b"[REDACTED]")
                        remaining = MAX_SERVICE_LOG_BYTES - written
                        if remaining > 0:
                            chunk = safe[:remaining]
                            output.write(chunk)
                            output.flush()
                            written += len(chunk)
            except (OSError, ValueError):
                pass

        self.reader = threading.Thread(target=drain, daemon=True)
        self.reader.start()
        return url

    def kill(self):
        super().kill()
        if self.reader is not None:
            self.reader.join(timeout=2)


def git_source_stamp():
    errors = []
    configured = os.environ.get("AEGIS_TEST_GIT")
    for executable in ((configured,) if configured else ("git", "git.exe")):
        git_env = dict(os.environ)
        if executable.lower().endswith(".exe"):
            # Windows Git reads this Windows worktree's own .git pointer. WSL
            # GIT_DIR/GIT_WORK_TREE values are Linux paths and cannot be reused.
            git_env.pop("GIT_DIR", None)
            git_env.pop("GIT_WORK_TREE", None)
        try:
            head = subprocess.run([executable, "rev-parse", "HEAD"], cwd=ROOT,
                                  env=git_env, timeout=90,
                                  check=True, capture_output=True, text=True).stdout.strip()
            diff = subprocess.run([executable, "diff", "--binary", "HEAD"], cwd=ROOT,
                                  env=git_env, timeout=90,
                                  check=True, capture_output=True).stdout
            return {"head": head, "tracked_diff_sha256": sha(diff), "tracked_diff_bytes": len(diff),
                    "git_implementation": Path(executable).name}
        except (OSError, subprocess.CalledProcessError, subprocess.TimeoutExpired) as error:
            errors.append(type(error).__name__)
    if os.environ.get("AEGIS_SKIP_GIT_STAMP") == "1":
        return {"skipped": "AEGIS_SKIP_GIT_STAMP=1; git status over the mounted filesystem is too slow here"}
    raise RuntimeError("Could not freeze Git HEAD and tracked diff: " + ",".join(errors))


def source_file_hashes():
    paths = set((
        "internal/agentruntime/cloud.go",
        "internal/agentruntime/cloud_receipt.go",
        "internal/coreb/invoke.go",
        "internal/server/core_b_ledger.go",
        "internal/exportcheck/finding.go",
        "internal/exportcheck/store.go",
        "internal/exportcheck/advance.go",
	    "internal/exportcheck/question_evidence.go",
	    "internal/exportcheck/question_source_contract.go",
	    "internal/exportcheck/question_step.go",
	    "internal/coreb/contract.go",
        "integration/specialist_live.py",
        "integration/specialist_delegation.py",
    ))
    paths.update(("go.mod", "go.sum", "integration/specialist_deepseek.py"))
    for tree in ("cmd", "internal"):
        paths.update(str(path.relative_to(ROOT)) for path in (ROOT / tree).rglob("*")
                     if path.is_file() and path.suffix in (".go", ".sql", ".json"))
    return {path: file_sha(ROOT / path) for path in sorted(paths) if (ROOT / path).is_file()}


def create_manifests(api, project, provider):
    base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    profiles = (
        ("coordinate public export security research", live.COORDINATOR_SYSTEM + (COORDINATOR_ROLE_REPAIR if CONTRACT_REPAIR else "")),
        ("data-transformation specialist", live.SPECIALIST_SYSTEM),
    )
    manifests = []
    for version, (goal, system) in enumerate(profiles, 1):
        config = dict(base, provider=provider["provider"], model=provider["model"],
                      budget=64000, goal=goal, system=system)
        if version == 1:
            must(api, "owner", "POST", project + "/agent-configs",
                 {"profile": "research-step", "config": config}, 201)
        else:
            must(api, "owner", "PUT", project + "/agent-configs/research-step",
                 {"revision": version - 1, "config": config}, 200)
        request = {
            "profile": "research-step", "version": version,
            "request_key": f"specialist-deepseek-manifest-{version}",
            "contract_version": 2, "result_profile": "research-step",
            "provider_protocol": provider["protocol"],
        }
        if INITIAL_SOURCE_QUESTIONS:
            request["prompt_profile_version"] = 4 if BINDING_REPAIR else (3 if CONTRACT_REPAIR else 2)
        manifests.append(must(api, "owner", "POST", project + "/agent-manifests", request, 201))
    return manifests


def provider_profile():
    config = dict(DEPLOYMENTS[PROFILE])
    config.update(
        max_input_bytes=MAX_INPUT_BYTES,
        provider_max_generation_tokens=MAX_GENERATION_TOKENS,
        timeout_seconds=PROVIDER_TIMEOUT_SECONDS,
    )
    return config


def frozen_record(plan, cases, provider, provider_file, binary, program, protocol):
    frozen = {
        "plan": plan,
        "plan_sha256": canonical_sha(plan),
        "case_materials": cases,
        "provider_deployment": provider,
        "provider_deployment_sha256": file_sha(provider_file),
        "provider_endpoint": provider["endpoint"],
        "provider_protocol": provider["protocol"],
        "provider_model": provider["model"],
        "provider_timeout_seconds": provider["timeout_seconds"],
        "provider_max_generation_tokens": provider["provider_max_generation_tokens"],
        "provider_max_input_bytes": provider["max_input_bytes"],
        "service_binary_sha256": file_sha(binary),
        "source_git": git_source_stamp(),
        "source_file_sha256": source_file_hashes(),
        "tool_source_path": "internal/r1fixture/testdata/a_export_v1.go",
        "tool_source_sha256": file_sha(ROOT / "internal/r1fixture/testdata/a_export_v1.go"),
        "tool_binary_sha256": sha(program),
        "protocol_source_path": "internal/execution/protocols/export.json",
        "protocol_sha256": sha(protocol),
        "plan_document_sha256": file_sha(PLAN_DOC),
        "harness_sha256": file_sha(ROOT / "integration/specialist_deepseek.py"),
        "credential_value_or_digest_recorded": False,
        "frozen_before_run_admission": True,
    }
    frozen["freeze_record_sha256"] = canonical_sha(frozen)
    return frozen


def collect_final(api, project, run, output):
    evidence = live.collect_outputs(api, project, run, output)
    save_json(output / "model-findings.json", run.get("model_findings", []))
    rounds = evidence.get("rounds", [])
    usage = []
    dispatches = []
    for item in rounds:
        receipt = item.get("invocation_receipt") or {}
        dispatch = receipt.get("provider_dispatch") or {}
        dispatch_receipt = dispatch.get("receipt") or {}
        if dispatch_receipt:
            usage.append({"invocation_id": receipt.get("id"), "usage": dispatch_receipt.get("usage"),
                          "http_status": dispatch_receipt.get("http_status"),
                          "request_id": dispatch_receipt.get("request_id"),
                          "stage": dispatch_receipt.get("stage"),
                          "usage_status": dispatch_receipt.get("usage_status")})
        if dispatch:
            dispatches.append({"invocation_id": receipt.get("id"), "provider_dispatch": dispatch,
                               "wire_request_sha256": receipt.get("wire_request_sha256"),
                               "stage": dispatch_receipt.get("stage"),
                               "http_status": dispatch_receipt.get("http_status"),
                               "request_validation": validate_dispatch(receipt, dispatch)})
    save_json(output / "provider-usage-and-dispatches.json", {"usage": usage, "dispatches": dispatches})
    return {
        "rounds": len(rounds),
        "provider_dispatch_records": len(dispatches),
        "actual_sends": sum(1 for item in dispatches if item["stage"] in {"response_headers", "response_received"}),
        "actual_sends_uncertain": sum(1 for item in dispatches
                                      if item["stage"] in {None, "receipt_unknown"} or
                                      item["stage"] not in {"before_send", "response_headers", "response_received", "receipt_unknown"}),
        "definitely_not_sent": sum(1 for item in dispatches if item["stage"] == "before_send"),
        "provider_http_receipts": sum(1 for item in dispatches if item["http_status"] is not None),
        "dispatch_without_persisted_receipt": sum(1 for item in dispatches if item["stage"] is None),
        "all_request_wires_valid": all(item["request_validation"]["valid"] for item in dispatches),
        "records": evidence,
    }


def _validate_wire_request(body, digest, expected_wire_sha, effective, msg_bytes, cfg):
    answer = {"valid": False}
    if not isinstance(body, str) or not isinstance(digest, str):
        answer["error"] = "request body or digest unavailable"
        return answer
    raw = body.encode("utf-8")
    answer["request_sha256_match"] = sha(raw) == digest == expected_wire_sha
    try:
        wire = json.loads(body)
        provider = cfg.get("provider", PROFILE)
        reasoning = cfg.get("reasoning_effort", "")
        max_input_bytes = cfg.get("max_input_bytes", MAX_INPUT_BYTES)
        max_output = cfg.get("provider_max_generation_tokens", MAX_GENERATION_TOKENS)
        answer.update(
            provider=provider,
            messages_match=wire.get("messages") == effective,
            serialized_messages_bytes=msg_bytes,
            input_budget_ok=msg_bytes is not None and msg_bytes <= max_input_bytes,
            model_match=wire.get("model") == cfg.get("model"),
            non_streaming=wire.get("stream") is False,
        )
        if provider == "deepseek":
            answer["max_tokens_match"] = wire.get("max_tokens") == max_output
            answer["json_object"] = wire.get("response_format") == {"type": "json_object"}
            if reasoning == "":
                answer["thinking_disabled"] = wire.get("thinking") == {"type": "disabled"}
                answer["temperature_zero"] = wire.get("temperature") == 0
                answer["reasoning_mode_match"] = (
                    answer["thinking_disabled"] and answer["temperature_zero"] and "reasoning_effort" not in wire
                )
            else:
                answer["thinking_enabled"] = wire.get("thinking") == {"type": "enabled"}
                answer["reasoning_effort_match"] = wire.get("reasoning_effort") == reasoning
                answer["temperature_omitted"] = "temperature" not in wire
                answer["reasoning_mode_match"] = (
                    answer["thinking_enabled"] and answer["reasoning_effort_match"] and answer["temperature_omitted"]
                )
            required = ("messages_match", "input_budget_ok", "model_match", "non_streaming",
                        "max_tokens_match", "json_object", "reasoning_mode_match")
        elif provider == "minimax":
            answer["max_tokens_match"] = wire.get("max_completion_tokens") == max_output
            answer["reasoning_effort_match"] = wire.get("reasoning_effort") == reasoning
            answer["reasoning_split"] = wire.get("reasoning_split") is True
            answer["wire_shape_clean"] = (
                "response_format" not in wire and "thinking" not in wire and "temperature" not in wire
            )
            required = ("messages_match", "input_budget_ok", "model_match", "non_streaming",
                        "max_tokens_match", "reasoning_effort_match", "reasoning_split", "wire_shape_clean")
        elif provider == "openai":
            answer["max_tokens_match"] = wire.get("max_completion_tokens") == max_output
            answer["json_object"] = wire.get("response_format") == {"type": "json_object"}
            answer["reasoning_effort_match"] = wire.get("reasoning_effort") == reasoning
            answer["store_disabled"] = wire.get("store") is False
            required = ("messages_match", "input_budget_ok", "model_match", "non_streaming",
                        "max_tokens_match", "json_object", "reasoning_effort_match", "store_disabled")
        else:
            answer["error"] = "unsupported_provider"
            return answer
        answer["valid"] = answer["request_sha256_match"] and all(answer[key] for key in required)
    except (TypeError, ValueError, UnicodeError) as error:
        answer["error"] = type(error).__name__
    return answer


def validate_dispatch(invocation_receipt, dispatch):
    effective = invocation_receipt.get("effective_messages")
    effective_utf8 = invocation_receipt.get("effective_messages_utf8")
    msg_bytes = len(effective_utf8.encode("utf-8")) if isinstance(effective_utf8, str) else None
    cfg = dispatch.get("deployment") or provider_profile()
    return _validate_wire_request(
        dispatch.get("request_body_utf8"),
        dispatch.get("request_sha256"),
        invocation_receipt.get("wire_request_sha256"),
        effective,
        msg_bytes,
        cfg,
    )


def sql_provider_dispatches(sql, project_id):
    raw = sql("""SELECT coalesce(json_agg(json_build_object(
      'invocation_id',invocation_id,'deployment',deployment,
      'request_body_utf8',convert_from(request_body,'UTF8'),
      'request_sha256',request_sha256,'receipt',receipt,
      'effective_messages_utf8',i.effective_messages,'wire_request_sha256',i.wire_request_sha256
    ) ORDER BY d.invocation_id),'[]'::json)::text
    FROM coreb_provider_dispatches d JOIN coreb_invocations i
      ON (i.project_id,i.id)=(d.project_id,d.invocation_id)
    WHERE d.project_id=""" + str(project_id))
    return json.loads(raw)


def validate_sql_dispatch(row):
    effective_raw = row.get("effective_messages_utf8")
    try:
        effective = json.loads(effective_raw) if isinstance(effective_raw, str) else None
        message_bytes = len(effective_raw.encode("utf-8")) if isinstance(effective_raw, str) else None
    except (TypeError, ValueError, UnicodeError):
        return {"valid": False, "error": "invalid_json_or_utf8"}
    cfg = row.get("deployment") or provider_profile()
    return _validate_wire_request(
        row.get("request_body_utf8"),
        row.get("request_sha256"),
        row.get("wire_request_sha256"),
        effective,
        message_bytes,
        cfg,
    )


def _pricing_for(provider):
    override = os.environ.get("AEGIS_PROVIDER_PRICING_JSON")
    if override:
        try:
            table = json.loads(override)
            entry = table.get(provider) if isinstance(table, dict) else None
            if isinstance(entry, dict) and all(
                isinstance(entry.get(k), (int, float)) and entry[k] >= 0
                for k in ("input_uncached_per_million_usd", "input_cache_hit_per_million_usd", "output_per_million_usd")
            ):
                return {
                    "uncached_usd": float(entry["input_uncached_per_million_usd"]),
                    "hit_usd": float(entry["input_cache_hit_per_million_usd"]),
                    "output_usd": float(entry["output_per_million_usd"]),
                    "cny_per_usd_peak": float(entry["cny_per_usd_peak"]) if isinstance(entry.get("cny_per_usd_peak"), (int, float)) else None,
                    "source": str(entry.get("source") or "env:AEGIS_PROVIDER_PRICING_JSON"),
                }
        except (TypeError, ValueError):
            pass
    if provider == "deepseek":
        return {
            "uncached_usd": INPUT_UNCACHED_PRICE_PER_MILLION_USD,
            "hit_usd": INPUT_CACHE_HIT_PRICE_PER_MILLION_USD,
            "output_usd": OUTPUT_PRICE_PER_MILLION_USD,
            "cny_per_usd_peak": 2 / 0.30,
            "source": "https://api-docs.deepseek.com/zh-cn/quick_start/pricing/",
        }
    return None


def provider_accounting(rows):
    confirmed = 0
    uncertain = 0
    unsent = 0
    http_responses = 0
    usage_rows = []
    estimates_usd = []
    estimates_cny = []
    usage_complete = True
    pricing_complete = True
    cny_pricing_complete = True
    price_sources = set()
    request_checks = []
    for row in rows:
        request_checks.append({"invocation_id": row.get("invocation_id"), "check": validate_sql_dispatch(row)})
        receipt = row.get("receipt") or {}
        deployment_cfg = row.get("deployment") or provider_profile()
        row_provider = deployment_cfg.get("provider", PROFILE)
        stage = receipt.get("stage")
        if stage in {"response_headers", "response_received"}:
            confirmed += 1
        elif stage == "before_send":
            unsent += 1
        else:
            uncertain += 1
        if receipt.get("http_status") is not None:
            http_responses += 1
        usage = receipt.get("usage")
        usage_rows.append({"invocation_id": row.get("invocation_id"), "stage": stage,
                           "usage_status": receipt.get("usage_status"), "usage": usage})
        if stage in {"response_headers", "response_received", "receipt_unknown", None}:
            pricing = _pricing_for(row_provider)
            if pricing is None:
                pricing_complete = False
                cny_pricing_complete = False
            else:
                price_sources.add(pricing["source"])
                if pricing["cny_per_usd_peak"] is None:
                    cny_pricing_complete = False
            if not isinstance(usage, dict):
                usage_complete = False
                continue
            inp = usage.get("input_tokens")
            out = usage.get("output_tokens")
            hit = usage.get("cache_hit_input_tokens")
            write = usage.get("cache_write_input_tokens")
            uncached = usage.get("uncached_input_tokens")
            write_tokens = 0 if write is None else write
            if not all(isinstance(v, int) and v >= 0 for v in (inp, out, hit, write_tokens, uncached)) or hit + write_tokens + uncached != inp:
                usage_complete = False
                continue
            if pricing is None:
                continue
            usd = (uncached * pricing["uncached_usd"] +
                   hit * pricing["hit_usd"] +
                   out * pricing["output_usd"]) / 1_000_000
            estimates_usd.append(usd)
            if pricing["cny_per_usd_peak"] is not None:
                estimates_cny.append(usd * pricing["cny_per_usd_peak"])
    all_rows_accounted = usage_complete and confirmed + uncertain + unsent == len(rows)
    estimate_usd = sum(estimates_usd) if all_rows_accounted and pricing_complete else None
    estimate_cny = sum(estimates_cny) if all_rows_accounted and pricing_complete and cny_pricing_complete else None
    if not rows:
        default_pricing = _pricing_for(provider_profile().get("provider", PROFILE))
        price_source = default_pricing["source"] if default_pricing else "unconfigured"
    elif pricing_complete and len(price_sources) == 1:
        price_source = next(iter(price_sources))
    elif pricing_complete and price_sources:
        price_source = ",".join(sorted(price_sources))
    else:
        price_source = "unconfigured"
    return {
        "sql_dispatch_rows": len(rows),
        "all_request_wires_valid": all(item["check"]["valid"] for item in request_checks),
        "request_checks": request_checks,
        "actual_sends": confirmed,
        "actual_sends_uncertain": uncertain,
        "definitely_not_sent": unsent,
        "provider_http_responses": http_responses,
        "provider_usage": usage_rows,
        "usage_complete_for_all_possible_sends": all_rows_accounted,
        "pricing_configured": pricing_complete,
        "estimated_cost_usd_from_reported_usage": estimate_usd,
        "estimated_cost_cny_peak_from_reported_usage": estimate_cny,
        "cny_price_source": price_source,
        "estimated_cost_is_invoice": False,
        "planned_cost_ceiling_usd": PLANNING_COST_CEILING_USD,
        "provider_send_budget_ok": confirmed + uncertain <= MAX_MODEL_CALLS,
    }


def safe_error(error, credential):
    message = f"{type(error).__name__}: {error}"
    return message.replace(credential, "[REDACTED]") if credential else message


def scrub_credential_from_output(output, credential):
    needle = credential.encode("utf-8") if credential else b""
    if not needle:
        return []
    leaked = []
    for path in Path(output).rglob("*"):
        if not path.is_file():
            continue
        try:
            content = path.read_bytes()
            if needle in content:
                leaked.append(str(path.relative_to(output)))
                path.write_bytes(content.replace(needle, b"[REDACTED]"))
        except OSError:
            leaked.append(str(path.relative_to(output)))
    return sorted(set(leaked))


def stop(app):
    if app is not None and getattr(app, "proc", None) is not None and app.proc.poll() is None:
        app.kill()


def execute(output, credential, credential_source):
    output.mkdir(parents=True, exist_ok=False)
    result = {
        "status": "NOT_ASSESSED",
        "execution_status": "not_started",
        "quality_assessment": "NOT_ASSESSED",
        "provider": PROFILE,
        "model": provider_profile()["model"],
        "protocol": provider_profile()["protocol"],
        "credential_source": credential_source,
        "credential_value_or_digest_recorded": False,
        "max_model_calls": MAX_MODEL_CALLS,
        "max_tool_executions": MAX_EXECUTIONS,
        "wall_seconds": MAX_WALL_SECONDS,
        "model_calls": 0,
        "tool_executions": 0,
        "resource_usage": "not_collected",
    }
    app = None
    api = None
    project = None
    run = None
    sql = None
    with tempfile.TemporaryDirectory(prefix="specialist-deepseek-pg-", dir="/tmp") as pg_dir, \
         tempfile.TemporaryDirectory(prefix="specialist-deepseek-app-", dir="/tmp") as temp:
        with database(Path(pg_dir)) as (dsn, sql, _restart):
            try:
                temp = Path(temp)
                binary, base_env, tokens, program = deployment(temp, dsn)
                provider = provider_profile()
                provider_file = temp / "cloud-providers.json"
                save_json(provider_file, {"version": 1, "providers": [provider]})
                protocol = (ROOT / "internal/execution/protocols/export.json").read_bytes()
                (output / "tool-program.bin").write_bytes(program)
                (output / "export-protocol.json").write_bytes(protocol)
                app = BoundedLoggedService(binary, child_environment(base_env, provider_file, credential),
                                           output / "service.log", credential)
                api = Client(app.start(), tokens)
                typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)

                project, base_material, base_artifact = prepare(api)
                grant_scheduler(api, project)
                grant(api, project)
                for capability in ("model.invoke@1", "words@1"):
                    permission(api, project, capability, True)
                must(api, "owner", "PUT", project + "/research-tool-grants",
                     {"tool": live.TOOL, "actor": "editor", "enabled": True}, 204)
                manifests = create_manifests(api, project, provider)
                definition = must(api, "owner", "POST", project + "/workflow-definitions", {
                    "contract_version": 2, "key": "specialist-deepseek-inputs",
                    "request_key": "specialist-deepseek-inputs-v1",
                    "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
                }, 201)
                plan, cases = live.prepare_case(api, typed, project, base_material, program, protocol,
                                                {"id": base_artifact}, manifests, definition)
                plan.update(
                    findings_contract=FINDINGS_CONTRACT,
                    budget={"max_model_calls": MAX_MODEL_CALLS, "max_executions": MAX_EXECUTIONS,
                            "wall_seconds": MAX_WALL_SECONDS},
                    max_model_calls=MAX_MODEL_CALLS,
                    max_executions=MAX_EXECUTIONS,
                    wall_seconds=MAX_WALL_SECONDS,
                )
                plan["specialists"][0]["max_model_calls"] = MAX_MODEL_CALLS - 2
                plan["specialists"][0]["max_executions"] = MAX_EXECUTIONS
                if INITIAL_SOURCE_QUESTIONS:
                    plan["request_key"] = "specialist-initial-material-v2"
                    plan["question_sources_contract"] = "fixed-source-questions@1"
                if CONTRACT_REPAIR:
                    plan["request_key"] = "specialist-contract-repair-v3"
                if BINDING_REPAIR:
                    plan["request_key"] = "specialist-fixed-inputs-v4"
                    plan["control_inputs_contract"] = "fixed-control-inputs@1"
                if ROLE_EVIDENCE_REPAIR:
                    plan["request_key"] = "specialist-role-evidence-v2"
                    plan["coordinator_controls"] = []
                    plan["research_state_version"] = 2
                if CAPACITY_REPAIR:
                    plan["request_key"] = "specialist-capacity-48k-v1"
                frozen = frozen_record(plan, cases, provider, provider_file, binary, program, protocol)
                save_json(output / "frozen-plan.json", frozen)
                save_json(output / "case-materials.json", cases)

                health = must(api, "editor", "GET", project + "/agent-capabilities/health")
                provider_status = {row["provider"]: row["status"] for row in health.get("deployment_providers", [])}
                result["provider_status"] = provider_status.get(PROFILE, "not_reported")
                if result["provider_status"] != "configured":
                    result["execution_status"] = "credential_unavailable"
                    result["run_reason"] = "DeepSeek CloudProvider is not configured; no run submitted."
                else:
                    created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                    result["execution_status"] = "accepted"
                    result["project"] = project
                    result["run_id"] = created["id"]
                    deadline = time.monotonic() + MAX_WALL_SECONDS
                    while True:
                        run = must(api, "editor", "GET", f"{project}/research-checks/{created['id']}")
                        save_json(output / "latest-run.json", run)
                        if run.get("state") not in ACTIVE:
                            result["execution_status"] = run.get("state", "unknown")
                            break
                        if time.monotonic() >= deadline:
                            result["execution_status"] = "harness_poll_timeout_active"
                            break
                        time.sleep(POLL_SECONDS)

                    result["run_id"] = run.get("id", created["id"])
                    result["run_reason"] = run.get("reason")
                    result["model_calls_admitted"] = len(run.get("invocations", []))
                    result["tool_executions"] = len(run.get("actions", []))
                    result["model_findings"] = run.get("model_findings", [])
                    result["evidence_collection"] = collect_final(api, project, run, output)
                    result["resource_usage"] = json.loads(sql(
                        "SELECT coalesce(json_agg(json_build_object('id',id,'state',state,'capacity_status',capacity_status,'capacity',capacity) ORDER BY id), '[]'::json) FROM coreb_invocations"))
                    save_json(output / "run.json", run)
                    result["status"] = "NOT_ASSESSED"
            except Exception as error:
                result["execution_status"] = "harness_error"
                result["error"] = safe_error(error, credential)
                if api is not None and project is not None and result.get("run_id"):
                    try:
                        run = must(api, "editor", "GET", f"{project}/research-checks/{result['run_id']}")
                        save_json(output / "latest-run.json", run)
                        save_json(output / "run.json", run)
                        result["run_reason"] = run.get("reason")
                        result["model_calls_admitted"] = len(run.get("invocations", []))
                        result["tool_executions"] = len(run.get("actions", []))
                        result["model_findings"] = run.get("model_findings", [])
                        result["evidence_collection"] = collect_final(api, project, run, output)
                    except Exception as collect_error:
                        result["evidence_collection_error"] = safe_error(collect_error, credential)
            finally:
                if sql is not None and project is not None:
                    try:
                        sql_rows = sql_provider_dispatches(sql, int(project.rsplit("/", 1)[1]))
                        save_json(output / "provider-ledger-sql.json", sql_rows)
                        accounting = provider_accounting(sql_rows)
                        result["provider_accounting"] = accounting
                        result["model_calls"] = accounting["actual_sends"]
                        result["actual_sends_uncertain"] = accounting["actual_sends_uncertain"]
                        result["provider_dispatch_sql_rows"] = accounting["sql_dispatch_rows"]
                        result["estimated_cost_usd_from_reported_usage"] = accounting["estimated_cost_usd_from_reported_usage"]
                        api_rows = (result.get("evidence_collection") or {}).get("provider_dispatch_records")
                        if api_rows is not None:
                            accounting["api_sql_dispatch_count_match"] = api_rows == accounting["sql_dispatch_rows"]
                        if not accounting["provider_send_budget_ok"]:
                            result["execution_status"] = "provider_send_budget_exceeded"
                    except Exception as ledger_error:
                        result["provider_ledger_sql_error"] = safe_error(ledger_error, credential)
                # The database context remains alive until the service has exited.
                stop(app)

    leak_paths = scrub_credential_from_output(output, credential)
    result["credential_leak_check"] = {
        "status": "scrubbed_submission_blocked" if leak_paths else "clean",
        "paths": leak_paths,
    }
    if leak_paths:
        result["execution_status"] = "credential_leak_detected_submission_blocked"
    save_json(output / "result.json", result)
    (output / "report.md").write_text(
        "# Specialist DeepSeek run\n\n"
        "This records one bounded run through AEGIS CloudProvider using the configured DeepSeek endpoint. "
        "It is not an automatic quality or security pass. A model-created Finding remains a candidate for human review.\n\n"
        f"- Execution status: {result.get('execution_status')}\n"
        f"- Run ID: {result.get('run_id', 'not assigned')}\n"
        f"- Confirmed provider sends: {result.get('model_calls', 0)}; uncertain sends: {result.get('actual_sends_uncertain', 0)} (maximum possible {MAX_MODEL_CALLS})\n"
        f"- Tool executions: {result.get('tool_executions', 0)} (maximum {MAX_EXECUTIONS})\n"
        f"- Reported-usage cost estimate: {result.get('estimated_cost_usd_from_reported_usage', 'unknown')}; this is not an invoice.\n"
        f"- Conservative planning ceiling: USD {PLANNING_COST_CEILING_USD:.2f}; actual charge is not asserted.\n"
        f"- Credential leak check: {result['credential_leak_check']['status']}\n"
        f"- Assessment: NOT_ASSESSED\n",
        encoding="utf-8",
    )
    late_leaks = scrub_credential_from_output(output, credential)
    if late_leaks:
        result["credential_leak_check"] = {"status": "scrubbed_submission_blocked", "paths": sorted(set(leak_paths + late_leaks))}
        result["execution_status"] = "credential_leak_detected_submission_blocked"
        save_json(output / "result.json", result)
        (output / "report.md").write_text(
            "# Specialist DeepSeek run\n\n"
            "Credential material was found in output and scrubbed. Submission is blocked.\n"
            "Affected paths are listed in result.json. No content or credential digest is emitted.\n",
            encoding="utf-8",
        )
        scrub_credential_from_output(output, credential)
    return result


def obtain_credential():
    value = os.environ.get("DEEPSEEK_API_KEY", "")
    if value:
        return value, "environment"
    if sys.stdin.isatty():
        value = getpass.getpass("DeepSeek API key (input hidden): ")
        source = "hidden_stdin"
    else:
        value = sys.stdin.readline().rstrip("\r\n")
        source = "stdin"
    if not value:
        raise RuntimeError("No DeepSeek credential was supplied; no service or run was started.")
    return value, source


def main():
    global INITIAL_SOURCE_QUESTIONS, CONTRACT_REPAIR, BINDING_REPAIR, ROLE_EVIDENCE_REPAIR, CAPACITY_REPAIR, MAX_MODEL_CALLS, MAX_EXECUTIONS, FINDINGS_CONTRACT, PLAN_DOC, MAX_INPUT_BYTES, PLANNING_COST_CEILING_USD
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--initial-sources", action="store_true",
                        help="Use the separately frozen material-question repair configuration, at most 11 calls")
    group.add_argument("--contract-repair", action="store_true",
                       help="Separately approved prompt-v3/finding-v2 configuration, at most 7 calls and one execution")
    group.add_argument("--binding-repair", action="store_true",
                       help="Independent fixed-input visibility/prompt-v4 trial, at most 10 calls, two executions and CNY 1")
    group.add_argument("--role-evidence-repair", action="store_true",
                       help="Independent coordinator subset/current evidence-view trial, at most 10 calls, two executions and CNY 1")
    group.add_argument("--capacity-repair", action="store_true",
                       help="Explicit 48-KiB deployment, same role/evidence configuration, at most 8 calls and two executions")
    args = parser.parse_args()
    if args.initial_sources:
        INITIAL_SOURCE_QUESTIONS = True
        MAX_MODEL_CALLS = 11
        PLAN_DOC = ROOT / "docs/verification/codex-specialist/SPECIALIST_DEEPSEEK_MATERIAL_PLAN.md"
    if args.contract_repair:
        # The original five sends and two executions remain spent. Do not
        # reset the validation budget by creating a fresh database/run.
        prior = [json.loads((ROOT / "docs/verification/codex-specialist" / name / "result.json").read_text())
                 for name in ("deepseek-live-002", "deepseek-material-001")]
        if sum(r["model_calls"] for r in prior) != 5 or sum(r["tool_executions"] for r in prior) != 2 or any(r["actual_sends_uncertain"] for r in prior):
            raise RuntimeError("Prior accounting differs from the frozen repair budget; stop before service startup.")
        CONTRACT_REPAIR = INITIAL_SOURCE_QUESTIONS = True
        MAX_MODEL_CALLS, MAX_EXECUTIONS = 7, 1
        FINDINGS_CONTRACT = "finding-assessment@2"
        PLAN_DOC = ROOT / "docs/verification/codex-specialist/SPECIALIST_DEEPSEEK_CONTRACT_REPAIR_PLAN.md"
    if args.binding_repair or args.role_evidence_repair or args.capacity_repair:
        prior = [json.loads((ROOT / "docs/verification/codex-specialist" / name / "result.json").read_text())
                 for name in ("deepseek-live-002", "deepseek-material-001", "deepseek-contract-repair-001")]
        if sum(r["model_calls"] for r in prior) != 12 or sum(r["tool_executions"] for r in prior) != 3 or any(r["actual_sends_uncertain"] for r in prior):
            raise RuntimeError("Prior records differ; stop before credential or service startup.")
        BINDING_REPAIR = CONTRACT_REPAIR = INITIAL_SOURCE_QUESTIONS = True
        MAX_MODEL_CALLS, MAX_EXECUTIONS = 10, 2
        FINDINGS_CONTRACT = "finding-assessment@2"
        PLAN_DOC = ROOT / "docs/verification/codex-specialist/SPECIALIST_DEEPSEEK_INPUT_BINDING_PLAN.md"
        # Conservative input allowance: one token per serialized UTF-8 byte
        # plus 1024 framing tokens. This is planning, not a tokenizer result.
        peak_cny = MAX_MODEL_CALLS * ((MAX_INPUT_BYTES + 1024) * 2 + MAX_GENERATION_TOKENS * 8) / 1_000_000
        if peak_cny >= 1:
            raise RuntimeError("The frozen batch estimate exceeds the user's CNY 1 authorization.")
    if args.role_evidence_repair or args.capacity_repair:
        prior_binding = json.loads((ROOT / "docs/verification/codex-specialist/deepseek-input-binding-001/result.json").read_text())
        if prior_binding["model_calls"] != 4 or prior_binding["tool_executions"] != 1 or prior_binding["actual_sends_uncertain"]:
            raise RuntimeError("Prior input-binding batch accounting differs; stop before startup.")
        ROLE_EVIDENCE_REPAIR = True
        PLAN_DOC = ROOT / "docs/verification/codex-specialist/SPECIALIST_DEEPSEEK_ROLE_EVIDENCE_PLAN.md"
    if args.capacity_repair:
        CAPACITY_REPAIR = True
        prior_role = json.loads((ROOT / "docs/verification/codex-specialist/deepseek-role-evidence-001/result.json").read_text())
        if prior_role["model_calls"] != 5 or prior_role["tool_executions"] != 2 or prior_role["actual_sends_uncertain"]:
            raise RuntimeError("Prior role/evidence batch accounting differs; stop before startup.")
        # A distinct deployment and Manifest, never a silent expansion of a
        # stored input budget. Keep all evidence/history and prompt variables.
        MAX_INPUT_BYTES, MAX_MODEL_CALLS = 48 << 10, 8
        peak_cny = MAX_MODEL_CALLS * ((MAX_INPUT_BYTES + 1024) * 2 + MAX_GENERATION_TOKENS * 8) / 1_000_000
        if peak_cny >= 1:
            raise RuntimeError("The capacity batch estimate exceeds CNY 1; stop before startup.")
        PLANNING_COST_CEILING_USD = peak_cny * (0.30 / 2)
        PLAN_DOC = ROOT / "docs/verification/codex-specialist/SPECIALIST_DEEPSEEK_CAPACITY_PLAN.md"
    credential, credential_source = obtain_credential()
    result = execute(args.out.resolve(), credential, credential_source)
    print(json.dumps({"execution_status": result.get("execution_status"),
                      "run_id": result.get("run_id"), "report": str(args.out.resolve() / "report.md")}, ensure_ascii=False))
    if result.get("execution_status") == "harness_error":
        raise SystemExit(1)


if __name__ == "__main__":
    main()
