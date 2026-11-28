"""Fixed self-authored counter comparison through the formal service."""

import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import time

from acceptance import ROOT, database, run, service
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c1_joint import recording_relay
from agent_local_model import local_server
from core_c1_tokenizer import write_contract
from core_c31 import freeze
from core_c3_flash import encode, persist
from core_r1_slices import assert_output_provenance, upload
from export_check_b03 import loopback_model, prior, sha
from export_check_faults_b03 import ACTIVE
from http_fixture import Client, must
from migration_v4 import blob_backup, raw
from research_acceptance import environment, node, prepare
from runtime_v030 import grant

TOOLS = ("b-counter", "b-elf-structure")
PROFILE = "counter-comparison"
SAMPLES = {"reference": b"red\nblue\nblue\n", "boundary": b"blue\nblue\n"}
TASK = (
    "Find one counterexample to exact frequency counting by this pinned color counter on the given fixed samples. "
    "Two identical color lines must count twice. Only the two pinned test operands and the pinned build are in scope. "
    "Record format or architecture only when established by structural evidence. "
    "With an actual frequency counterexample, finishing is defensible. Without one, "
    "keep the judgment limited to evidence obtained and state which test or structure still matters."
)


def install(tmp, dsn, variant, stderr=None):
    executable = tmp / "fixed-counter"
    source = ROOT / "internal/r1fixture/testdata/b_counter.go"
    build = ["go", "build"]
    if variant or stderr is not None:
        content = source.read_text()
        if variant:
            before = "counts[s.Text()]++"
            assert content.count(before) == 1
            content = content.replace(before, 'if s.Text() == "blue" { counts["blue"] = 1 } else { counts["red"]++ }')
        if stderr is not None:
            hook = "_ = json.NewEncoder(os.Stdout).Encode(counts)"
            assert content.count(hook) == 1
            content = content.replace(hook, hook + "\n\tfmt.Fprint(os.Stderr, " + json.dumps(stderr) + ")")
        alternate = tmp / "fixed-counter-variant.go"
        alternate.write_text(content)
        overlay = tmp / "overlay.json"
        persist(overlay, {"Replace": {str(source):str(alternate)}})
        build.extend(["-overlay", overlay])
    run([*build, "-trimpath", "-ldflags=-s -w -buildid=", "-o", executable, source],
        env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    program = executable.read_bytes()
    registry = tmp / "r1.json"
    persist(registry, {tool: {"path": str(executable), "sha256": sha(program)} for tool in TOOLS})
    binary, env, tokens = environment(tmp, dsn)
    blobs = tmp / "blobs"
    blobs.mkdir(mode=0o700)
    env = {key: value for key, value in env.items() if "API_KEY" not in key.upper()}
    env.pop("AEGIS_CLOUD_PROVIDER_FILE", None)
    env.update(AEGIS_EXPORT_CHECK="1", AEGIS_R1_FIXTURES=str(registry), AEGIS_BLOB_DIR=str(blobs), AEGIS_WORKERS="1")
    return binary, env, tokens, program


def prepare_check(api, program, deployment=None):
    project, material, _ = prepare(api)
    grant_scheduler(api, project)
    grant(api, project)
    for capability in ("model.invoke@1", "words@1"):
        permission(api, project, capability, True)
    for tool in TOOLS:
        must(api, "owner", "PUT", project + "/research-tool-grants", {
            "tool": tool, "actor": "editor", "enabled": True,
        }, 204)
    config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    config.update(provider="local", model="aegis-synthetic", budget=64000, system=TASK, goal=TASK)
    manifest_request = {
        "profile": PROFILE, "version": 1, "request_key": PROFILE, "contract_version": 2, "result_profile": PROFILE,
    }
    if deployment is not None:
        config.update(provider=deployment["provider"], model=deployment["model"])
        manifest_request.update(provider_protocol=deployment["protocol"], prompt_profile_version=3)
    must(api, "owner", "POST", project + "/agent-configs", dict(profile=PROFILE, config=config), 201)
    manifest = must(api, "owner", "POST", project + "/agent-manifests", manifest_request, 201)
    definition = must(api, "owner", "POST", project + "/workflow-definitions", dict(
        contract_version=2, key="counter-study", request_key="counter-definition",
        steps=[{"key":"pin", "kind":"source.bind@2", "needs":[], "outputs":["fixed_sources"]}]), 201)
    plan = {
        "request_key":"b04-counter-study", "purpose":TASK.split(".")[0], "tool":TOOLS[0],
        "program":upload(api, project, material, "program", "pinned-counter", program),
        "protocol":upload(api, project, material, "protocol", "counter-protocol",
                          (ROOT/"internal/execution/protocols/counter.json").read_bytes()),
        "counter_inputs":{label:upload(api,project,material,"fixture-input",label,body)
                          for label,body in SAMPLES.items()},
        "manifest_id":int(manifest["id"]), "manifest_version":int(manifest["version"]),
        "definition_id":int(definition["id"]), "definition_version":int(definition["version"]),
        "max_model_calls":4, "max_executions":2, "wall_seconds":120,
    }
    goal = node(api, project, int(plan["protocol"]["id"]), "goal", "counter-goal", TASK)
    finding_draft = node(api, project, int(plan["program"]["id"]), "conclusion", "counter-draft",
                         "Possible deviation in the fixed counting contract.")
    finding = must(api, "editor", "POST", project + "/findings", dict(
        goal_id=goal["id"], goal_version=1, conclusion_id=finding_draft["id"], conclusion_version=1), 201)
    objective = must(api, "editor", "POST", project + "/materials", {"name":"Fixed counter objective","body":TASK}, 201)
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    snap = freeze(typed, project, [pin("material", objective["id"], "objective", TASK.encode())])
    plan.update(goal_id=int(goal["id"]), goal_version=1, initial_snapshot_id=int(snap["id"]))
    return project, plan, finding["id"]


def fixture_reply(payload):
    """Content-dependent software harness response, recorded separately from inference."""
    messages = payload["messages"]
    state = json.loads(messages[-1]["content"].split("State and constraints: ")[-1])
    by_role = {}
    for message in messages:
        try:
            value = json.loads(message["content"])
        except ValueError:
            continue
        if isinstance(value, dict) and "citation_index" in value:
            by_role[value["role"]] = value
    done = state["completed_controls"] or []
    action, judgment, notes, citations = "compare_reference", "pending", [], [1]
    rationale = "The fixed reference includes a repeated color and can test the frequency property."
    if "compare_reference" in done:
        evidence = by_role["compare_reference-stdout"]
        citations = [evidence["citation_index"]]
        count = json.loads(evidence["content"])["blue"]
        notes = [{"text":f"The reference stdout reports blue={count}.", "source_indices":citations}]
        if count != 2:
            action, judgment = "finish", "observed_nonconformance"
            rationale = "The fixed reference output differs from its actual repeated-blue input and supplies a counterexample."
        elif "inspect_structure" in done:
            action, judgment = "finish", "observed_conformance"
            rationale = "This reference passes and the format has been observed. This is limited to the inspected build and sample."
        else:
            action, judgment = "inspect_structure", "observed_conformance"
            rationale = "The reference passes. The fixed format observation can add independent information about the build."
    result = dict(schema_version=1, judgment=judgment, hypothesis="The fixed counter preserves frequency.",
                  observations=notes, conditions=["Pinned sample and build only."], unresolved=[],
                  recommendation=dict(action=action, rationale=rationale, source_indices=citations))
    return encode({"model":payload["model"], "choices":[{"finish_reason":"stop",
                   "message":{"content":encode(result).decode()}}]})


def validate_trace(api, project, check, frames):
    evidence = []
    ledgers = [must(api, "editor", "GET", f"{project}/invocations/{v['id']}") for v in check["invocations"]]
    assert len(ledgers) == len(frames)
    for ledger, frame in zip(ledgers, frames, strict=True):
        assert ledger["wire_request_sha256"] == frame["request_sha256"] == sha(frame["request_utf8"].encode())
    for action in check["actions"]:
        if action["state"] != "observed":
            continue
        record = must(api, "editor", "GET", f"{project}/research-executions/{action['execution_id']}")
        assert record["tool"] == action["capability"] and record["state"] == "succeeded"
        assert_output_provenance(record, action["capability"])
        by_role = {}
        for member in record["output_members"]:
            path = f"{project}/artifacts/{member['artifact_id']}/versions/{member['artifact_version']}/content"
            body = raw(api,"editor","GET",path)
            assert sha(body) == member["sha256"]
            by_role[member["role"]] = body.decode()
        obs = action["observation"]
        assert obs["sha256"] == sha(by_role["stdout"].encode())
        assert {x["role"]: x["sha256"] for x in action["output_members"]} == {
            x["role"]: x["sha256"] for x in record["output_members"]
        }
        follow = next(i for i, v in enumerate(ledgers) if v["id"] > action["invocation_id"])
        wire = json.loads(frames[follow]["request_utf8"])["messages"]
        decoded = []
        for msg in wire:
            try:
                decoded.append(json.loads(msg["content"]))
            except ValueError:
                continue
        assert any(isinstance(r, dict) and r.get("content") == by_role["stdout"] and
                   r.get("excerpt_sha256") == obs["sha256"] for r in decoded)
        if action["control"].startswith("compare_"):
            key = action["control"][len("compare_"):]
            operand = SAMPLES[key].decode()
            assert any(isinstance(r, dict) and r.get("content") == operand and r.get("role") == action["control"]+"-input"
                       for r in decoded)
        evidence.append({"action": action, "execution": record, "output_utf8": by_role, "followup_invocation": ledgers[follow]["id"]})
    return ledgers, evidence


def verify_pair(tmp, dsn, sql, binary, env, tokens, path, check, frames):
    bundle = tmp / "backup"
    manifest = blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), bundle)
    assert manifest["objects"]
    sql("CREATE DATABASE b04_counter_pair")
    target_dsn = dsn.replace("dbname=postgres", "dbname=b04_counter_pair")
    target_blobs = tmp / "restored"
    blob_backup.restore(target_dsn, bundle, target_blobs)
    count = len(frames)
    with service(binary, dict(env, AEGIS_DSN=target_dsn, AEGIS_BLOB_DIR=str(target_blobs))) as url:
        api = Client(url, tokens)
        assert must(api, "editor", "GET", path) == check
        project = path.split("/research-checks/")[0]
        ledgers, evidence = validate_trace(api, project, check, frames)
    assert len(frames) == count
    assert blob_backup.once(target_dsn, "SELECT count(*) FROM executions") == str(len(evidence))
    return {"blob_count":len(manifest["objects"]), "invocations":len(ledgers),
            "executions":len(evidence), "new_model_requests":0, "new_execution_records":0}

@contextmanager
def followup_probe(server, model, context_window):
    """Use one fixture decision to seed an execution, then genuine inference."""
    with local_server(server, model, context_window=context_window) as native:
        def first_reply(payload):
            result = fixture_reply(payload)
            gate["mode"] = "native"
            return result
        with recording_relay(native, first_reply) as (endpoint, frames, gate, timings):
            gate["mode"] = "fixture"
            yield endpoint, frames, timings


def exercise(tmp, dsn, sql, args):
    callback, stderr = fixture_reply, None
    if args.a06:
        from context_lifecycle_a06 import STDERR, deterministic_reply
        callback, stderr = deterministic_reply, STDERR
    binary, env, tokens, program = install(tmp, dsn, args.variant, stderr)
    fixture_only = not args.native and not args.native_followup
    relay = (followup_probe(args.server, args.model, args.context_window) if args.native_followup else
             loopback_model(args.server, args.model, callback, args.native, args.context_window))
    with relay as (endpoint, frames, timings):
        contract = write_contract(tmp/"capacity.json", endpoint, args.server, args.model,
                                  reserve=prior.LOCAL_OUTPUT, context_window=args.context_window)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic", AEGIS_MODEL_CAPACITY_FILE=str(contract))
        with service(binary, env) as url:
            api = Client(url, tokens)
            project, plan, finding = prepare_check(api, program)
            if args.experiment_evidence:
                plan["context_evidence"] = "experiment-evidence@1"
            if args.compact_context:
                plan.update(context_evidence="experiment-evidence@1", context_presentation="research-view-compact@1")
            if args.a06:
                plan.update(context_evidence="experiment-evidence@1", context_stderr=True)
            if args.native_followup:
                plan["max_model_calls"] = 2
            route = project+"/research-checks"
            must(api,"viewer","POST",route,plan,403)
            if fixture_only:
                def set_structure(enabled):
                    must(api, "owner", "PUT", project + "/research-tool-grants",
                         {"tool": TOOLS[1], "actor": "editor", "enabled": enabled}, 204)
                set_structure(False)
                must(api, "editor", "POST", route, plan, 403)
                set_structure(True)
            created = must(api,"editor","POST",route,plan,202)
            path = f"{route}/{created['id']}"
            deadline = time.monotonic()+130
            while True:
                check = must(api,"editor","GET",path)
                if check["state"] not in ACTIVE:
                    break
                assert time.monotonic() < deadline
                time.sleep(.1)
            assert check["contract_version"] == 2
            finding_result = must(api,"viewer","GET",f"{project}/findings/{finding}")
            assert finding_result["status"] == "candidate"
            # Preserve first-run raw evidence even when a trace assertion or model judgment fails.
            mode = ("fixture first action; actual Qwen follow-up" if args.native_followup else
                    ("actual Qwen local inference" if args.native else "content-driven deterministic Provider fixture"))
            report = {"mode":mode,
                      "variant":args.variant,"frozen_operands_utf8":{k:v.decode() for k,v in SAMPLES.items()},
                      "first_terminal":check,"provider_frames":frames,"provider_timings":timings,
                      "finding":finding_result, "cloud_calls":0, "execution_count":int(sql("SELECT count(*) FROM executions"))}
            persist(args.out, report)
            ledgers, evidence = validate_trace(api, project, check, frames)
            report.update(invocation_ledgers=ledgers, actual_execution_evidence=evidence)
            if args.native_followup:
                assert [frame["mode"] for frame in frames] == ["fixture", "native"] and len(evidence) == 1
            if fixture_only:
                controls = [a["control"] for a in check["actions"]]
                assert check["state"] == "finished" and controls == (
                    ["compare_reference"] if args.variant else ["compare_reference", "inspect_structure"])
                assert check["invocations"][-1]["judgment"] == (
                    "observed_nonconformance" if args.variant else "observed_conformance")
                assert must(api, "editor", "POST", route, plan, 202)["id"] == created["id"]
                if not args.variant:
                    report["independent_pair"] = verify_pair(tmp, dsn, sql, binary, env, tokens, path, check, frames)
                if args.a06:
                    from context_lifecycle_a06 import verify_stderr, verify_handoff
                    report["stderr_delivery"] = verify_stderr(ledgers, evidence, frames)
                    count = len(frames)
                    report["handoff"] = verify_handoff(api, project, plan, check, evidence, Path(env["AEGIS_BLOB_DIR"]))
                    report["handoff_provider_frames"] = frames[count:]
                    assert [frame["status"] for frame in frames[count:]] == [200, 200, 502, 200]
                    del frames[count:]
            persist(args.out, report)
            print(check["state"], check.get("reason"), len(ledgers), len(evidence))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("server","model","out"):
        parser.add_argument("--"+name, type=lambda path:Path(path).resolve(),required=True)
    parser.add_argument("--variant",action="store_true")
    model_mode = parser.add_mutually_exclusive_group()
    model_mode.add_argument("--native",action="store_true")
    model_mode.add_argument("--native-followup",action="store_true")
    parser.add_argument("--context-window", type=int, default=prior.LOCAL_WINDOW)
    parser.add_argument("--experiment-evidence", action="store_true")
    parser.add_argument("--compact-context", action="store_true")
    parser.add_argument("--a06", action="store_true", help="Verify stderr delivery and authorized history handoff using deterministic replies.")
    args = parser.parse_args()
    assert not (args.a06 and (args.native or args.native_followup))
    assert not args.out.exists()
    with TemporaryDirectory(prefix="b04-counter-pg-",dir="/tmp") as pg, TemporaryDirectory(
            prefix="b04-counter-app-",dir="/tmp") as app:
        with database(Path(pg)) as (dsn, sql, _):
            exercise(Path(app), dsn, sql, args)
