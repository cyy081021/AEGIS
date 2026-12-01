"""Deterministic service test of specialist handoff, real local tools and feedback.

Responses are scripted engineering fixtures. This test does not measure model
discovery or professional judgment. No external provider is contacted.
"""
import argparse
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time
import threading

from acceptance import ROOT, database
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c31 import freeze
from core_r1_faults import Service
from core_r1_slices import upload
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture
from question_context_evidence import deployment, observation_sources, require, sha, state_from_wire, step_response, read_artifact
from research_acceptance import node, prepare
from runtime_v030 import grant

MISSION = "Assess the observable behavior of these two ordinary JSON exports and report the scope of supported conclusions."
ACTIVE = {"pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow", "awaiting_execution", "cancelling"}
TRACE = []


class LoggedService(Service):
    def __init__(self, binary, env, log):
        super().__init__(binary, env)
        self.log = log
        self.reader = None

    def start(self):
        result = super().start()
        pipe = self.proc.stderr
        def record():
            try:
                with self.log.open("a") as stream:
                    for line in pipe:
                        stream.write(line)
                        stream.flush()
            except (ValueError, OSError):
                pass
        self.reader = threading.Thread(target=record, daemon=True)
        self.reader.start()
        return result

    def kill(self):
        super().kill()
        if self.reader:
            self.reader.join(timeout=2)


def reply(_payload, wire, _mode):
    state = state_from_wire(wire)
    worker = state.get("assignment")
    questions = state.get("questions") or []
    observations = state.get("observations") or []
    base = {"schema_version": 1, "thought": "Deterministic handoff verification."}
    if worker:
        allowed = [v["control"] for v in state.get("available_controls", [])]
        require(allowed == ["second_sample"], "specialist received controls outside its declared subset")
        require(not state.get("available_specialists"), "specialist was offered nested delegation")
        if "second_sample" not in (state.get("completed_controls") or []):
            step = dict(base, kind="act", action={"tool": "second_sample", "arguments": {}})
        elif questions[0]["state"] == "open":
            step = dict(base, kind="check", check={"question_key": questions[0]["key"], "check": "exclude",
                        "evidence": observations[-1]["id"], "outcome": "contradicts",
                        "basis": "The second actual export contains count 9, so the universal claim of count 7 is false."})
        else:
            sources = observation_sources(wire)
            cited = [s["citation_index"] for s in sources if '"count":9' in str(s.get("content"))]
            require(cited, "specialist did not actually receive second output bytes")
            step = dict(base, kind="finish", summary="The count-7 claim applies to the first sample only. The second output has count 9.", citations=cited[:1])
    elif not observations:
        step = dict(base, kind="act", action={"tool": "first_sample", "arguments": {}})
    elif not questions:
        step = dict(base, kind="propose", proposal={"statement": "All authorized samples export count 7.",
                    "raised_by": observations[0]["id"], "checks": ["exclude"]})
    elif not state.get("delegations"):
        step = dict(base, kind="act", action={"tool": "delegate_output_reader", "arguments": {"question_key": questions[0]["key"]}})
    else:
        returned = state["delegations"][-1]
        require(returned["state"] == "returned" and returned["result_invocation_id"] > 0,
                "parent did not receive the completed specialist result identity")
        require(questions[0]["state"] == "refuted", "parent did not receive the counterevidence judgment")
        require(any('"count":9' in str(s.get("content")) for s in observation_sources(wire)),
                "parent did not receive the actual second output")
        step = dict(base, kind="finish", summary="The proposed universal claim is refuted. Count 7 was observed only for the first input; the second yielded 9.")
    TRACE.append({"worker": bool(worker), "kind": step["kind"], "action": step.get("action"),
                  "request_sha256": sha(json.dumps(wire, sort_keys=True).encode())})
    return step_response(wire["model"], step)


def prepare_case(api, typed, program, cfg, specialist_capability="words@1"):
    project, material, _ = prepare(api)
    grant_scheduler(api, project)
    grant(api, project)
    permission(api, project, "model.invoke@1", True)
    permission(api, project, "words@1", True)
    if specialist_capability != "words@1":
        permission(api, project, specialist_capability, True)
    must(api, "owner", "PUT", project + "/research-tool-grants", {"tool": "a-export-v1", "actor": "editor", "enabled": True}, 204)
    config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    manifests = []
    for version, role in enumerate(("coordinate evidence review", "examine the assigned export question"), 1):
        config.update(provider="openai", model=cfg["model"], budget=64000, goal=MISSION, system=role)
        if version == 1:
            must(api, "owner", "POST", project + "/agent-configs", {"profile": "research-step", "config": config}, 201)
        else:
            config["capability"] = specialist_capability
            must(api, "owner", "PUT", project + "/agent-configs/research-step", {"revision": version-1, "config": config}, 200)
        manifests.append(must(api, "owner", "POST", project + "/agent-manifests", {
            "profile": "research-step", "version": version, "request_key": "manifest-"+str(version),
            "contract_version": 2, "result_profile": "research-step", "provider_protocol": cfg["protocol"]}, 201))
    definition = must(api, "owner", "POST", project + "/workflow-definitions", {
        "contract_version": 2, "key": "specialist-inputs", "request_key": "specialist-inputs",
        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}]}, 201)
    program_b = upload(api, project, material, "program", "fixed-exporter", program)
    protocol_b = upload(api, project, material, "protocol", "export-protocol", (ROOT / "internal/execution/protocols/export.json").read_bytes())
    inputs = [upload(api, project, material, "test-input", "sample-"+str(n),
                     json.dumps({"records": [{"public_id": "ordinary", "count": n}]}).encode()) for n in (7, 9)]
    goal = node(api, project, int(program_b["id"]), "goal", "specialist-feedback", MISSION)
    objective = must(api, "editor", "POST", project + "/materials", {"name": "objective", "body": MISSION}, 201)
    snapshot = freeze(typed, project, [pin("material", objective["id"], "objective", MISSION.encode())])
    plan = {"request_key": "specialist-feedback", "purpose": MISSION, "goal_id": int(goal["id"]), "goal_version": 1,
            "manifest_id": int(manifests[0]["id"]), "manifest_version": int(manifests[0]["version"]),
            "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
            "initial_snapshot_id": int(snapshot["id"]), "result_profile": "research-step",
            "tools": [{"control": c, "tool": "a-export-v1", "inputs": [program_b, protocol_b, value]}
                      for c, value in zip(("first_sample", "second_sample"), inputs)],
            "budget": {"max_model_calls": 9}, "max_model_calls": 9, "max_executions": 2, "wall_seconds": 240,
            "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
            "delegation_contract": "specialist-delegation@1", "specialists": [{"name": "output_reader",
                "description": "Evaluate fixed export observations for the assigned question.",
                "manifest_id": int(manifests[1]["id"]), "manifest_version": int(manifests[1]["version"]),
                "controls": ["second_sample"], "max_model_calls": 3, "max_executions": 1}]}
    return project, plan


def exercise(tmp, dsn, sql, out, scenario="normal"):
    binary, env, tokens, program = deployment(tmp, dsn)
    cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=32768, provider_max_generation_tokens=1024)
    provider_file = tmp / "providers.json"
    provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}))
    env.update(AEGIS_CLOUD_PROVIDER_FILE=str(provider_file), OPENAI_API_KEY=FIXTURE_KEY, DEEPSEEK_API_KEY="")
    out.mkdir(parents=True, exist_ok=False)
    app = LoggedService(binary, env, out / "service.log")
    def request_mode(content):
        state = json.loads(content[content.rfind("State and constraints: ")+len("State and constraints: "):])
        if state.get("assignment") and "second_sample" in (state.get("completed_controls") or []):
            if scenario in ("unknown", "cancel"):
                return scenario
        return "specialist-fixture"
    with cloud_fixture(tmp, respond=reply, request_mode=request_mode) as (proxy, cert, frames, release):
        env.update(HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        try:
            api = Client(app.start(), tokens)
            typed = Client(api.base.replace("/v1/projects", "/v2/projects"), tokens)
            project, plan = prepare_case(api, typed, program, cfg)
            created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
            path = project + "/research-checks/" + str(created["id"])
            deadline = time.monotonic()+260
            cancelled = False
            while True:
                result = must(api, "editor", "GET", path)
                if scenario == "cancel" and not cancelled and any(f["mode"]=="cancel" for f in frames):
                    must(api,"editor","POST",path+"/cancel",{"revision":result["revision"]},204)
                    cancelled = True
                    release.set()
                if result["state"] not in ACTIVE: break
                if time.monotonic()>deadline: raise TimeoutError("specialist handoff did not terminate")
                time.sleep(.1)
            (out / "run.json").write_text(json.dumps(result, indent=2))
            for n, call in enumerate(result["invocations"], 1):
                receipt=must(api,"editor","GET",project+"/invocations/"+str(call["id"]))
                (out/f"invocation-{n}.json").write_text(json.dumps(receipt,indent=2))
            (out / "capacity-states.json").write_text(sql("SELECT coalesce(json_agg(json_build_object('id',id,'state',state,'capacity_status',capacity_status,'capacity',capacity)), '[]'::json) FROM coreb_invocations"))
            if scenario != "normal":
                require(result["state"] == ("unknown" if scenario=="unknown" else "cancelled"), "fault was not terminal")
                before=len(frames)
                executions=int(sql("SELECT count(*) FROM executions"))
                require(before==5 and executions==2, "fault fixture missed the post-execution worker boundary")
                app.kill()
                api=Client(app.start(),tokens)
                restored=must(api,"editor","GET",path)
                time.sleep(.7)
                require(restored==result and len(frames)==before and int(sql("SELECT count(*) FROM executions"))==executions,
                        "fault recovery changed state or replayed an operation")
                summary={"status":"PASS","scenario":scenario,"terminal_state":result["state"],
                         "real_model_calls":0,"external_provider_calls":0,"fixture_requests":before,
                         "executions":executions,"restart_additional_sends":0,"restart_additional_executions":0}
                (out/"result.json").write_text(json.dumps(summary,indent=2))
                return summary
            require(result["state"] == "finished", f"run ended {result['state']}: {result.get('reason')}")
            require(len(frames)==7 and len(result["invocations"])==7, "expected seven deterministic decisions")
            require(len(result["actions"])==2, "expected exactly two actual tool executions")
            assignment=result["delegations"][0]
            require(assignment["state"]=="returned" and assignment["conversation_id"]!=assignment["parent_conversation_id"], "worker must have a separate conversation")
            require([v.get("delegation",0) for v in result["invocations"]]==[0,0,0,1,1,1,0], "invocation lineage is incorrect")
            require(result["actions"][1]["delegation"]==1, "second tool was not attributed to worker")
            for ordinal, action in enumerate(result["actions"], 1):
                receipt=must(api,"viewer","GET",project+"/research-executions/"+str(action["execution_id"]))
                member=next(m for m in receipt["output_members"] if m["role"]=="stdout")
                raw=read_artifact(api,project,member)
                require(json.loads(raw)[0]["count"]==(7 if ordinal==1 else 9), "actual tool output mismatch")
                (out/f"execution-{ordinal}.json").write_text(json.dumps(receipt,indent=2))
                (out/f"stdout-{ordinal}.txt").write_bytes(raw)
            brief=must(api,"editor","GET",path+"/review-brief")
            require(brief["draft"]["questions"][0]["state"]=="refuted", "report lost counterevidence")
            (out/"review-brief.json").write_text(json.dumps(brief,indent=2))
            for n, call in enumerate(result["invocations"], 1):
                receipt=must(api,"editor","GET",project+"/invocations/"+str(call["id"]))
                (out/f"invocation-{n}.json").write_text(json.dumps(receipt,indent=2))
            before=len(frames)
            app.kill()
            api=Client(app.start(),tokens)
            restored=must(api,"editor","GET",path)
            time.sleep(.6)
            require(restored==result and len(frames)==before, "finished restore changed state or dispatched again")
            denied=api.request("viewer","GET",path)[0]
            require(denied in (403,404), "private research state leaked")
            summary={"status":"PASS","provider":"deterministic local fixture","real_model_calls":0,
                     "external_provider_calls":0,"fixture_requests":len(frames),"executions":2,
                     "independent_conversations":2,"question_state":"refuted","restart_additional_sends":0,
                     "viewer_status":denied,"trace":TRACE,
                     "limitations":["Scripted decision sequence validates plumbing, not autonomous discovery or model judgment."]}
            (out/"result.json").write_text(json.dumps(summary,indent=2))
            return summary
        finally:
            app.kill()
            (out/"decision-trace.json").write_text(json.dumps(TRACE,indent=2))
            (out/"provider-frames.json").write_text(json.dumps(frames,indent=2))


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out",type=Path,required=True)
    parser.add_argument("--scenario", choices=("normal","unknown","cancel"), default="normal")
    args=parser.parse_args()
    with TemporaryDirectory(prefix="codex-delegation-pg-",dir="/tmp") as pg, TemporaryDirectory(prefix="codex-delegation-app-",dir="/tmp") as tmp:
        with database(Path(pg)) as (dsn,sql,_restart):
            result=exercise(Path(tmp),dsn,sql,args.out.resolve(),args.scenario)
    print(json.dumps(result,indent=2))


if __name__=="__main__":
    main()
