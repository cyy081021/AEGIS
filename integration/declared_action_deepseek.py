"""One real declared-action run against a cloud provider.

The run declares its own tool set, so the model must choose a control from the
contract it is given rather than from a fixed profile. This is the first time a
real model is asked to make that choice inside AEGIS.

The credential is read from DEEPSEEK_API_KEY and never written to the workspace.
"""
import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, service
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c31 import freeze
from core_r1_slices import upload
from counter_research_b04 import SAMPLES, TOOLS, install
from export_check_faults_b03 import ACTIVE
from http_fixture import Client, must
from research_acceptance import node, prepare
from runtime_v030 import grant

PROFILE = "redteam-action"
PROTOCOL = "deepseek-direct-json-object@1"
TASK = ("Assess the pinned synthetic counter program. Use the registered controls to obtain real "
        "observations, then stop with a bounded statement of what the observations support.")


def cloud_config(tmp):
    path = tmp / "cloud.json"
    path.write_text(json.dumps({"version": 1, "providers": [{
        "provider": "deepseek",
        "model": "deepseek-flash",
        "endpoint": "https://api.deepseek.com/chat/completions",
        "protocol": PROTOCOL,
        "max_input_bytes": 32768,
        "provider_max_generation_tokens": 1024,
        "timeout_seconds": 60,
    }]}), encoding="utf-8")
    return path



def exercise(tmp, dsn, sql, args):
    key = os.environ.get("DEEPSEEK_API_KEY", "")
    if not key:
        raise SystemExit("DEEPSEEK_API_KEY is not set")
    binary, env, tokens, program = install(tmp, dsn, False)
    env = dict(env)
    env["AEGIS_CLOUD_PROVIDER_FILE"] = str(cloud_config(tmp))
    env["DEEPSEEK_API_KEY"] = key

    with service(binary, env) as url:
        api = Client(url, tokens)
        project, material, _ = prepare(api)
        grant_scheduler(api, project)
        grant(api, project)
        for capability in ("model.invoke@1", "words@1"):
            permission(api, project, capability, True)
        for tool in TOOLS:
            must(api, "owner", "PUT", project + "/research-tool-grants",
                 {"tool": tool, "actor": "editor", "enabled": True}, 204)

        config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
        config.update(provider="deepseek", model="deepseek-flash", budget=32000, system=TASK, goal=TASK)
        must(api, "owner", "POST", project + "/agent-configs", dict(profile=PROFILE, config=config), 201)
        manifest = must(api, "owner", "POST", project + "/agent-manifests", {
            "profile": PROFILE, "version": 1, "request_key": PROFILE,
            "contract_version": 2, "result_profile": PROFILE, "provider_protocol": PROTOCOL,
        }, 201)

        definition = must(api, "owner", "POST", project + "/workflow-definitions", {
            "contract_version": 2, "key": "redteam-study", "request_key": "redteam-definition",
            "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
        }, 201)

        program_b = upload(api, project, material, "program", "pinned-counter", program)
        protocol_b = upload(api, project, material, "protocol", "counter-protocol",
                            (ROOT / "internal/execution/protocols/counter.json").read_bytes())
        reference = upload(api, project, material, "fixture-input", "reference", SAMPLES["reference"])
        boundary = upload(api, project, material, "fixture-input", "boundary", SAMPLES["boundary"])

        tools = [
            {"control": "count_reference", "tool": TOOLS[0], "inputs": [program_b, protocol_b, reference]},
            {"control": "count_boundary", "tool": TOOLS[0], "inputs": [program_b, protocol_b, boundary]},
            {"control": "inspect_structure", "tool": TOOLS[1], "inputs": [program_b, protocol_b]},
        ]

        goal = node(api, project, int(protocol_b["id"]), "goal", "redteam-goal", TASK)
        conclusion = node(api, project, int(program_b["id"]), "conclusion", "redteam-draft",
                          "The pinned counter has a behaviour worth confirming.")
        must(api, "editor", "POST", project + "/findings",
             dict(goal_id=goal["id"], goal_version=1,
                  conclusion_id=conclusion["id"], conclusion_version=1), 201)
        objective = must(api, "editor", "POST", project + "/materials",
                         {"name": "Declared action objective", "body": TASK}, 201)
        typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
        snap = freeze(typed, project, [pin("material", objective["id"], "objective", TASK.encode())])

        plan = {
            "request_key": "redteam-l1", "purpose": TASK[:240], "goal_id": int(goal["id"]),
            "goal_version": 1, "manifest_id": int(manifest["id"]), "manifest_version": int(manifest["version"]),
            "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
            "initial_snapshot_id": int(snap["id"]), "tools": tools, "result_profile": PROFILE,
            "max_model_calls": args.max_calls, "max_executions": 2, "wall_seconds": 180,
        }
        route = project + "/research-checks"
        created = must(api, "editor", "POST", route, plan, 202)
        path = f"{route}/{created['id']}"
        deadline = time.monotonic() + 240
        while True:
            check = must(api, "editor", "GET", path)
            if check["state"] not in ACTIVE:
                break
            if time.monotonic() > deadline:
                raise SystemExit("run did not reach a terminal state")
            time.sleep(1.0)

        report = {
            "state": check["state"], "reason": check.get("reason"),
            "invocations": sql("SELECT string_agg(state||':'||coalesce(left(encode(raw_result,'escape'),600),''),' || ') FROM coreb_invocations"),
            "assistant": sql("SELECT coalesce(left(content,1500),'') FROM coreb_messages WHERE role='assistant' ORDER BY seq DESC LIMIT 1"),
            "rejected": sql("SELECT coalesce(left(encode(raw_result,'escape'),3000),'') FROM coreb_invocations WHERE state='invalid_output' ORDER BY id DESC LIMIT 1"),
            "contract_version": check["contract_version"],
            "actions": [{k: a.get(k) for k in ("ordinal", "control", "state", "rationale")} for a in check["actions"]],
            "judgments": [{k: i.get(k) for k in ("judgment", "hypothesis", "rationale")} for i in check["invocations"]],
            "executions": int(sql("SELECT count(*) FROM executions")),
            "cloud_dispatches": int(sql("SELECT count(*) FROM coreb_provider_dispatches")),
            "plan_tools": [t["control"] for t in tools],
        }
        args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        if report["state"] in ("blocked", "unknown"):
            raise RuntimeError("run did not advance: " + str(report["reason"]))
        print("run state:", report["state"], "reason:", report["reason"],
              "executions:", report["executions"], "dispatches:", report["cloud_dispatches"])




if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=lambda path: Path(path).resolve(), required=True)
    parser.add_argument("--max-calls", type=int, default=2)
    args = parser.parse_args()
    if args.out.exists():
        raise SystemExit("Choose a new output file")
    with TemporaryDirectory(prefix="decl-ds-pg-", dir="/tmp") as pg:
        with TemporaryDirectory(prefix="decl-ds-app-", dir="/tmp") as app:
            with database(Path(pg)) as (dsn, sql, _):
                exercise(Path(app), dsn, sql, args)
