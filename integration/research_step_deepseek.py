"""One real combined-profile run: read, ask, read again, revise.

The plan authorises a corpus (two log excerpts) but schedules nothing. The model
must decide which material to consult, what to ask, and when to stop. If it only
repeats a prepared order, this run proves nothing.
"""
import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, service, run
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c31 import freeze
from core_r1_slices import upload
from export_check_faults_b03 import ACTIVE
from http_fixture import Client, must
from research_acceptance import node, prepare
from runtime_v030 import grant

PROFILE = "research-step"
TOOL = "material-read"
PROTOCOL = "deepseek-direct-json-object@1"
MISSION = (
    "Two excerpts from the same incident are authorised: a VPN access log and an identity "
    "provider audit excerpt. Decide what, if anything, deserves checking and consult whichever "
    "material you need. If you notice something that could be true or false but these excerpts "
    "do not settle it, record it as a research question together with the checks that would "
    "settle it, then report what those checks currently show. Stop when the evidence settles the "
    "question or nothing more can be learned from the authorised material."
)
VPN = b"2026-11-30T09:41:02Z vpn admin session established user=ops-admin\nauth=password\n"
IDP = (
    b"2026-11-30T09:40:58Z idp user=ops-backup mfa=completed factor=totp session=8d1\n"
    b"2026-11-30T09:41:30Z idp user=ops-backup session=8d1 ended\n"
)


def build_reader(tmp):
    source = ROOT / "internal/r1fixture/testdata/material_read.go"
    out = tmp / "material-read"
    run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", str(out), str(source)],
        env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    return out, out.read_bytes()


def registry_file(tmp, binary, digest):
    path = tmp / "r1.json"
    path.write_text(json.dumps({TOOL: {
        "path": str(binary),
        "sha256": digest,
        "protocol": "material-read",
        "adapter": "r1@1",
        "mode": "capture",
        "roles": ["program", "protocol", "target"],
        "format": "raw",
        "observation": "json",
    }}), encoding="utf-8")
    return path


def cloud_file(tmp):
    path = tmp / "cloud.json"
    path.write_text(json.dumps({"version": 1, "providers": [{
        "provider": "deepseek", "model": "deepseek-flash",
        "endpoint": "https://api.deepseek.com/chat/completions",
        "protocol": PROTOCOL, "max_input_bytes": 32768,
        "provider_max_generation_tokens": 1024, "timeout_seconds": 60,
    }]}), encoding="utf-8")
    return path


def exercise(tmp, dsn, sql, args):
    key = os.environ.get("DEEPSEEK_API_KEY", "")
    if not key:
        raise SystemExit("DEEPSEEK_API_KEY is not set")
    binary, program = build_reader(tmp)
    digest = __import__("hashlib").sha256(program).hexdigest()

    from counter_research_b04 import environment
    server_bin, env, tokens = environment(tmp, dsn)
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700, exist_ok=True)
    env = {k: v for k, v in env.items() if "API_KEY" not in k.upper()}
    env.update(
        AEGIS_EXPORT_CHECK="1",
        AEGIS_R1_FIXTURES=str(registry_file(tmp, binary, digest)),
        AEGIS_BLOB_DIR=str(blobs),
        AEGIS_WORKERS="1",
        AEGIS_CLOUD_PROVIDER_FILE=str(cloud_file(tmp)),
        DEEPSEEK_API_KEY=key,
    )

    with service(server_bin, env) as url:
        api = Client(url, tokens)
        project, material, _ = prepare(api)
        grant_scheduler(api, project)
        grant(api, project)
        for capability in ("model.invoke@1", "words@1"):
            permission(api, project, capability, True)
        must(api, "owner", "PUT", project + "/research-tool-grants",
             {"tool": TOOL, "actor": "editor", "enabled": True}, 204)

        config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
        config.update(provider="deepseek", model="deepseek-flash", budget=64000, system=MISSION, goal=MISSION)
        must(api, "owner", "POST", project + "/agent-configs", dict(profile=PROFILE, config=config), 201)
        manifest = must(api, "owner", "POST", project + "/agent-manifests", {
            "profile": PROFILE, "version": 1, "request_key": PROFILE,
            "contract_version": 2, "result_profile": PROFILE, "provider_protocol": PROTOCOL,
        }, 201)
        definition = must(api, "owner", "POST", project + "/workflow-definitions", {
            "contract_version": 2, "key": "research-step", "request_key": "research-definition",
            "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
        }, 201)

        program_b = upload(api, project, material, "program", "material-reader", program)
        protocol_b = upload(api, project, material, "protocol", "material-read-protocol",
                            (ROOT / "internal/execution/protocols/material-read.json").read_bytes())
        vpn_b = upload(api, project, material, "target", "vpn-log", VPN)
        idp_b = upload(api, project, material, "target", "idp-audit", IDP)

        plan = {
            "request_key": "research-step-1", "purpose": MISSION[:240],
            "goal_id": int(must(api, "editor", "POST", project + "/materials",
                                {"name": "mission", "body": MISSION}, 201)["id"]),
            "goal_version": 1,
            "manifest_id": int(manifest["id"]), "manifest_version": int(manifest["version"]),
            "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
            "initial_snapshot_id": 0,
            "tools": [{"control": "read_material", "tool": TOOL, "inputs": [program_b, protocol_b]}],
            "corpus": [{"name": "vpn_log", "artifact": vpn_b}, {"name": "idp_audit", "artifact": idp_b}],
            "result_profile": PROFILE,
            "budget": {"max_model_calls": 3, "max_executions": 4, "wall_seconds": 300},
            "max_model_calls": 3, "max_executions": 4, "wall_seconds": 300,
        }
        goal = node(api, project, int(program_b["id"]), "goal", "research-goal", MISSION)
        conclusion = node(api, project, int(vpn_b["id"]), "conclusion", "research-draft",
                          "The two excerpts are consistent.")
        must(api, "editor", "POST", project + "/findings",
             dict(goal_id=goal["id"], goal_version=1,
                  conclusion_id=conclusion["id"], conclusion_version=1), 201)
        objective = must(api, "editor", "POST", project + "/materials",
                         {"name": "objective", "body": MISSION}, 201)
        typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
        snap = freeze(typed, project, [pin("material", objective["id"], "objective", MISSION.encode())])
        plan["goal_id"] = int(goal["id"])
        plan["initial_snapshot_id"] = int(snap["id"])

        route = project + "/research-checks"
        created = must(api, "editor", "POST", route, plan, 202)
        path = f"{route}/{created['id']}"
        deadline = time.monotonic() + 420
        while True:
            check = must(api, "editor", "GET", path)
            if check["state"] not in ACTIVE:
                break
            if time.monotonic() > deadline:
                raise SystemExit("run did not reach a terminal state")
            time.sleep(1.5)

        brief = {}
        try:
            brief = must(api, "editor", "GET", f"{path}/review-brief") or {}
        except Exception as exc:  # the draft is the point; a failure here is data
            brief = {"error": str(exc)[:300]}
        draft = brief.get("draft") or {}
        report = {
            "state": check["state"], "reason": check.get("reason"),
            "brief_state": (brief.get("run") or {}).get("state"),
            "brief_questions": len(draft.get("questions", []) or []),
            "brief_judgment": draft.get("judgment"),
            "brief_error": brief.get("error"),
            "actions": [{k: a.get(k) for k in ("ordinal", "control", "state", "rationale")} for a in check["actions"]],
            "questions": sql(
                "SELECT coalesce(string_agg(key||'|'||state||'|'||statement, ' ;; ' ORDER BY key),'') FROM r1_questions"),
            "events": int(sql("SELECT count(*) FROM r1_question_events")),
            "rejected": sql("SELECT coalesce(left(encode(raw_result,'escape'),2500),'') FROM coreb_invocations ORDER BY id DESC LIMIT 1"),
            "executions": int(sql("SELECT count(*) FROM executions")),
            "dispatches": int(sql("SELECT count(*) FROM coreb_provider_dispatches")),
            "brief_states": sql("SELECT coalesce(string_agg(key||':'||state, ','),'') FROM r1_questions"),
            "invocation_status": sql("SELECT coalesce(string_agg(state||'/'||coalesce(capacity_status,''),',' ORDER BY id),'') FROM coreb_invocations"),
        }
        args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print("state:", report["state"], "reason:", report["reason"])
        print("actions:", [a["control"] for a in report["actions"]])
        print("questions:", report["questions"][:400])
        print("executions:", report["executions"], "dispatches:", report["dispatches"])
        if report["state"] == "blocked":
            raise RuntimeError("run blocked: " + str(report["reason"]))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=lambda p: Path(p).resolve(), required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="rs-pg-", dir="/tmp") as pg:
        with TemporaryDirectory(prefix="rs-app-", dir="/tmp") as app:
            with database(Path(pg)) as (dsn, sql, _):
                exercise(Path(app), dsn, sql, args)
