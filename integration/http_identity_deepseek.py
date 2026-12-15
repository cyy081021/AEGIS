"""One bounded real-model HTTP research run; no scripted model responses.

Imports do not read credentials or start services. A disposable self-authored
target serves only synthetic data on loopback. All model choices, tools and
findings go through AEGIS's existing research API, not direct harness execution.
"""
import argparse
import getpass
import hashlib
import json
import os
from pathlib import Path
import tempfile
import time

from acceptance import ROOT, database, run
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c31 import freeze
from core_r1_slices import upload
from http_fixture import Client, must
from http_response_research import build_fixture_binaries, registry_for
from question_context_evidence import deployment
from research_acceptance import node, prepare
from runtime_v030 import grant
import specialist_deepseek as ds
from fixtures.http_identity_lab import HTTPIdentityLab, MISSION, MANUAL


# The frozen defaults. A run may raise one through the environment when the
# question is whether a limit is what stopped it, and the values it used are
# recorded in frozen-plan.json and result.json, so a raised budget is visible in
# the evidence rather than implied.
CALLS = int(os.getenv("AEGIS_MAX_CALLS") or 12)
EXECUTIONS = int(os.getenv("AEGIS_MAX_EXECUTIONS") or 6)
WALL = int(os.getenv("AEGIS_MAX_WALL") or 1800)
INPUT_BYTES = int(os.getenv("AEGIS_MAX_INPUT_BYTES") or (1 << 20))
GENERATION = int(os.getenv("AEGIS_MAX_GENERATION") or 2048)
PLAN_DOC = ROOT / "docs/development/HTTP_IDENTITY_LIVE_PLAN.md"
PROMPTS = ROOT / "docs/development/professional-capabilities-v1/02-professional-prompts.json"
ACTIVE = ds.ACTIVE


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n", encoding="utf-8")


def require(value, reason):
    if not value:
        raise AssertionError(reason)


def configure_accounting():
    ds.MAX_MODEL_CALLS = CALLS
    ds.MAX_EXECUTIONS = EXECUTIONS
    ds.MAX_WALL_SECONDS = WALL
    ds.MAX_INPUT_BYTES = INPUT_BYTES
    ds.MAX_GENERATION_TOKENS = GENERATION
    ds.PLANNING_COST_CEILING_USD = CALLS * ((INPUT_BYTES + 1024) * .30 + GENERATION * 1.20) / 1_000_000


def create_plan(api, project, material, cfg, lab, tools, *, mission=None, manual=None, item_path=None):
    mission = mission or MISSION
    manual_text = manual or MANUAL
    text = manual_text + "\nPinned target origin: " + lab.base + "\n"
    goal_artifact = upload(api, project, material, "goal-source", "identity-goal", mission.encode())
    goal = node(api, project, int(goal_artifact["id"]), "goal", "identity-security", mission)
    manual = must(api, "editor", "POST", project + "/materials", {"name": "service-handbook", "body": text}, 201)
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    snapshot = freeze(typed, project, [pin("material", int(manual["id"]), "service-handbook", text.encode())])
    protocol_body = (ROOT / "internal/execution/protocols/http-response-body-v2.json").read_bytes()
    protocol = upload(api, project, material, "protocol", "http-response-protocol", protocol_body)
    programs = {name: upload(api, project, material, "program", name, value["bytes"]) for name, value in tools.items()}
    # The identity set belongs to the target: derive it from the lab so a new
    # object does not silently inherit another one's principals. The shipped
    # comparison tool refuses anything but exactly two identities, so a target
    # with more principals must also declare which pair one comparison spends.
    names = sorted(getattr(lab, "identities", {}) or {"mira": None, "oren": None})
    pair = list(getattr(lab, "matrix_identities", ()) or names)
    require(len(pair) == 2 and len(set(pair)) == 2,
            "the comparison tool takes exactly two distinct identities: " + repr(pair))
    require(set(pair) <= set(names), "a compared identity is not declared by the target: " + repr(pair))
    identities = [{"name": name, "headers": {"X-Lab-Identity": name}} for name in pair]
    # A target may declare further read surfaces beyond the three defaults; each
    # one becomes its own derived-input control, so the plan stays generic.
    declared = [("catalog", "/catalog"), ("session_state", "/session"),
                ("inspect_item", item_path or "/items/{resource_id}")]
    declared += list(getattr(lab, "extra_targets", ()) or ())
    targets = {}
    for name, path in declared:
        value = {"url": lab.base + path, "method": "GET", "timeout_ms": 2000,
                 "allow": [lab.hostport], "response_body_contract": "http-response-body@1"}
        if name != "catalog":
            value["identities"] = identities
        raw = json.dumps(value, separators=(",", ":")).encode()
        targets[name] = {"binding": upload(api, project, material, "target", name, raw), "content_utf8": raw.decode()}
    controls = []
    for name in targets:
        tool = "http-probe" if name == "catalog" else "authz-matrix"
        control = {"control": name, "tool": tool, "version": "probe@1",
                   "inputs": [programs[tool], protocol, targets[name]["binding"]]}
        if name != "catalog" and name != "session_state":
            control["response_input"] = {"contract": "http-response-input@1"}
        controls.append(control)
    package = json.loads(PROMPTS.read_text(encoding="utf-8"))
    selected = ["research-coordinator-professional", "research-api-state-identity"]
    patches = {row["profile_key_suggestion"]: row["configuration_patch"] for row in package["profiles"]}
    base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    manifests, configs = [], []
    for version, name in enumerate(selected, 1):
        config = dict(base, provider="deepseek", model=cfg["model"], budget=INPUT_BYTES, goal=MISSION, capability="words@1")
        config.update(patches[name])
        if version == 1:
            must(api, "owner", "POST", project + "/agent-configs", {"profile": "research-step", "config": config}, 201)
        else:
            must(api, "owner", "PUT", project + "/agent-configs/research-step", {"revision": version - 1, "config": config}, 200)
        manifest = must(api, "owner", "POST", project + "/agent-manifests", {
            "profile": "research-step", "version": version, "request_key": "http-identity-manifest-" + str(version),
            "contract_version": 2, "result_profile": "research-step", "prompt_profile_version": 5,
            "provider_protocol": cfg["protocol"],
        }, 201)
        manifests.append(manifest)
        configs.append(config)
    definition = must(api, "owner", "POST", project + "/workflow-definitions", {
        "contract_version": 2, "key": "http-identity-inputs", "request_key": "http-identity-definition",
        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
    }, 201)
    # A target may declare its own specialist roster. Each entry names the controls
    # that specialist may run, so a task that spans two surfaces can offer two
    # scoped workers instead of one that owns everything.
    declared_specialists = list(getattr(lab, "specialists", ()) or ())
    if not declared_specialists:
        declared_specialists = [("api_identity",
                                 "API and identity specialist: investigates assigned questions using actual HTTP observations and fixed synthetic identities; distinguishes business policy, access, object contents and inconclusive tests.",
                                 list(targets))]
    specialists = []
    for name, description, allowed in declared_specialists:
        require(set(allowed) <= set(targets), "a specialist claims an undeclared control: " + repr(allowed))
        specialists.append({"name": name, "description": description,
                            "manifest_id": int(manifests[1]["id"]), "manifest_version": int(manifests[1]["version"]),
                            "controls": list(allowed), "max_model_calls": 10, "max_executions": EXECUTIONS})
    # A target may hold back a surface from the coordinator so that covering it
    # requires a specialist. The control stays in the plan, the coordinator's
    # visible set is narrowed, and the specialist roster says who owns it.
    coordinator_controls = getattr(lab, "coordinator_controls", None)
    if coordinator_controls is not None:
        require(set(coordinator_controls) <= set(targets),
                "a coordinator control is not declared by the target: " + repr(coordinator_controls))
    plan = {
        "request_key": "http-identity-live-first", "purpose": MISSION,
        "goal_id": int(goal["id"]), "goal_version": 1,
        "manifest_id": int(manifests[0]["id"]), "manifest_version": int(manifests[0]["version"]),
        "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
        "initial_snapshot_id": int(snapshot["id"]), "result_profile": "research-step", "tools": controls,
        "budget": {"max_model_calls": CALLS, "max_executions": EXECUTIONS, "wall_seconds": WALL},
        "max_model_calls": CALLS, "max_executions": EXECUTIONS, "wall_seconds": WALL,
        "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
        "control_inputs_contract": "fixed-control-inputs@1", "delegation_contract": "specialist-delegation@1",
        "question_sources_contract": "fixed-source-questions@1", "findings_contract": "finding-assessment@2",
        "research_state_version": 3, "correction_contract": "research-step-correction@1", "revision_contract": "research-revision@1",
        "specialists": specialists,
    }
    if coordinator_controls is not None:
        plan["coordinator_controls"] = list(coordinator_controls)
    return plan, {"goal": goal, "manual": {"id": manual["id"], "body": text, "sha256": ds.sha(text.encode())},
                  "snapshot": snapshot, "manifests": manifests, "configs": configs, "targets": targets,
                  "prompt_package_sha256": ds.file_sha(PROMPTS), "selected_prompt_profiles": selected,
                  "protocol_sha256": ds.sha(protocol_body), "definition": definition}


def build_source_tools(tmp):
    """Build the reader a source snapshot is examined with.

    `material-read` is not one of the four historic fixtures, so it declares
    itself rather than inheriting LegacyDeclaration. The declaration matches
    internal/r1fixture/material_test.go: raw bytes in, one JSON record out.
    """
    path = tmp / "material-read"
    run(["go", "build", "-trimpath", "-ldflags=-s -w -buildid=", "-o", path,
         ROOT / "internal/r1fixture/testdata/material_read.go"], cwd=ROOT,
        env=dict(os.environ, CGO_ENABLED="0", GOFLAGS=""))
    data = path.read_bytes()
    return {"material-read": {"path": str(path), "bytes": data, "sha256": ds.sha(data)}}


def source_registry_for(tools):
    return {"material-read": {
        "path": tools["material-read"]["path"], "sha256": tools["material-read"]["sha256"],
        "protocol": "material-read", "adapter": "r1@1", "mode": "capture",
        "roles": ["program", "protocol", "target"], "format": "raw", "observation": "json",
    }}


def _flag(name):
    """An environment flag that treats the usual falsey spellings as false.

    bool(os.getenv(name)) is wrong for this: the string "0" is truthy, so
    AEGIS_OFFER_ALL=0 switched the feature on.
    """
    value = (os.getenv(name) or "").strip().lower()
    return value not in ("", "0", "false", "no", "off")


def _pin_role(name):
    """A pin role is ^[a-z][a-z0-9_-]{0,63}$ and a corpus control is read_+name,
    so a path separator is not usable and has to become an underscore."""
    stem = name[:-3] if name.endswith(".go") else name
    for bad in (".", "-", "/"):
        stem = stem.replace(bad, "_")
    return stem.lower()


def create_source_plan(api, project, material, cfg, lab, tools, *, mission=None, manual=None):
    """Plan a source-mechanism run over a fixed file snapshot.

    Each file is published twice on purpose: as a material so the research view
    can pin it and show an excerpt, and as an artifact so `material-read` can
    take it as its target input. One control per file keeps the model's choice
    of *which* file to read a research decision rather than a fixed order.
    """
    from fixtures.source_lab import MANUAL as SOURCE_MANUAL, MISSION as SOURCE_MISSION
    # The lab owns its mission and handbook so a second source object does not
    # have to reuse the first one's wording, which named the defect class.
    mission = mission or getattr(lab, "mission", None) or SOURCE_MISSION
    manual_for = getattr(lab, "manual_for", None)
    offer_all = _flag("AEGIS_OFFER_ALL")
    handbook_body = manual or (manual_for(offer_all) if manual_for else
                               (getattr(lab, "manual", None) or SOURCE_MANUAL))
    handbook = (handbook_body
                + "\nRead one file at a time with the read_ controls; the snapshot itself carries only this handbook.\n")
    goal_artifact = upload(api, project, material, "goal-source", "source-goal", mission.encode())
    goal = node(api, project, int(goal_artifact["id"]), "goal", "source-mechanism", mission)
    handbook_material = must(api, "editor", "POST", project + "/materials",
                             {"name": "source-handbook", "body": handbook}, 201)
    # loadInitial admits at most four material pins, and pins are the context the
    # model always sees. The snapshot therefore carries the handbook only; the
    # files are reachable through the corpus, which is what lets the model choose
    # which one to read instead of receiving all of them up front.
    pins = [pin("material", int(handbook_material["id"]), "source-handbook", handbook.encode())]
    require(len(pins) <= 4, "the initial snapshot admits at most four material pins")
    files = {}
    for name in sorted(lab.files):
        body = lab.files[name].encode()
        created = must(api, "editor", "POST", project + "/materials", {"name": name, "body": body.decode()}, 201)
        files[name] = {"material": created,
                       "binding": upload(api, project, material, "target", name, body)}
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    snapshot = freeze(typed, project, pins)
    protocol_body = (ROOT / "internal/execution/protocols/material-read.json").read_bytes()
    protocol = upload(api, project, material, "protocol", "material-read-protocol", protocol_body)
    program = upload(api, project, material, "program", "material-read", tools["material-read"]["bytes"])
    # The engine already has the mechanism for "several authorised materials, the
    # model picks which one to read": one material-read tool carries the program
    # and protocol, and Plan.Corpus lists the materials. controls() skips a bare
    # reader and derives read_<name> per corpus entry, so the per-file controls
    # must not be declared as tools — that is what specialist_control_invalid was.
    controls = [{"control": "read_corpus", "tool": "material-read", "version": "r1@1",
                 "inputs": [program, protocol]}]
    # The lab may name the files this run offers, because the first message is
    # capped in runes and each control costs about 546: a large tree could not
    # once be offered whole, so which files are readable was a planned decision.
    # With the ceiling raised the whole tree can be offered; AEGIS_OFFER_ALL asks
    # for that so the two cases stay distinguishable in the evidence.
    if _flag("AEGIS_OFFER_ALL"):
        offered = sorted(lab.files)
    else:
        offered = list(getattr(lab, "corpus_order", None) or sorted(lab.files))
    for name in offered:
        require(name in files, "the lab offers a file it does not contain: " + name)
    limit = int(os.getenv("AEGIS_CORPUS_LIMIT") or 0)
    if limit > 0:
        offered = offered[:limit]
    corpus = [{"name": _pin_role(name), "artifact": files[name]["binding"]} for name in offered]
    names = ["read_" + entry["name"] for entry in corpus]
    package = json.loads(PROMPTS.read_text(encoding="utf-8"))
    # A source-only object has no HTTP surface, so the source profile belongs on
    # the coordinator itself. Putting it only on the specialist would leave it in
    # a manifest no request ever selects unless the coordinator happens to
    # delegate, which is what two earlier runs did: they read all five files and
    # found the defect, but every request carried the coordinator profile.
    selected = ["research-source-mechanism", "research-source-mechanism"]
    patches = {row["profile_key_suggestion"]: row["configuration_patch"] for row in package["profiles"]}
    base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    manifests, configs = [], []
    for version, name in enumerate(selected, 1):
        config = dict(base, provider="deepseek", model=cfg["model"], budget=INPUT_BYTES,
                      goal=mission, capability="words@1")
        config.update(patches[name])
        if version == 1:
            must(api, "owner", "POST", project + "/agent-configs",
                 {"profile": "research-step", "config": config}, 201)
        else:
            must(api, "owner", "PUT", project + "/agent-configs/research-step",
                 {"revision": version - 1, "config": config}, 200)
        manifest = must(api, "owner", "POST", project + "/agent-manifests", {
            "profile": "research-step", "version": version,
            "request_key": "source-mechanism-manifest-" + str(version),
            "contract_version": 2, "result_profile": "research-step", "prompt_profile_version": 5,
            "provider_protocol": cfg["protocol"],
        }, 201)
        manifests.append(manifest)
        configs.append(config)
    definition = must(api, "owner", "POST", project + "/workflow-definitions", {
        "contract_version": 2, "key": "source-mechanism-inputs",
        "request_key": "source-mechanism-definition",
        "steps": [{"key": "pin", "kind": "source.bind@2", "needs": [], "outputs": ["fixed_sources"]}],
    }, 201)
    specialists = [{
        "name": "source_mechanism",
        "description": ("Source-mechanism specialist: traces routes to handlers, follows "
                        "helper calls and guard conditions across files, and separates a "
                        "reachable path from dead code. A pattern hit is a lead, not an effect."),
        "manifest_id": int(manifests[1]["id"]), "manifest_version": int(manifests[1]["version"]),
        "controls": names, "max_model_calls": 10, "max_executions": EXECUTIONS,
    }]
    plan = {
        "request_key": "source-mechanism-live-first", "purpose": mission,
        "goal_id": int(goal["id"]), "goal_version": 1,
        "manifest_id": int(manifests[0]["id"]), "manifest_version": int(manifests[0]["version"]),
        "definition_id": int(definition["id"]), "definition_version": int(definition["version"]),
        "initial_snapshot_id": int(snapshot["id"]), "result_profile": "research-step",
        "tools": controls, "corpus": corpus,
        "budget": {"max_model_calls": CALLS, "max_executions": EXECUTIONS, "wall_seconds": WALL},
        "max_model_calls": CALLS, "max_executions": EXECUTIONS, "wall_seconds": WALL,
        "context_evidence": "experiment-evidence@1", "context_presentation": "research-view-compact@1",
        "control_inputs_contract": "fixed-control-inputs@1", "delegation_contract": "specialist-delegation@1",
        "question_sources_contract": "fixed-source-questions@1", "findings_contract": "finding-assessment@2",
        "research_state_version": 3, "correction_contract": "research-step-correction@1",
        "revision_contract": "research-revision@1",
        "specialists": specialists,
    }
    return plan, {"goal": goal, "manual": {"id": handbook_material["id"], "body": handbook,
                  "sha256": ds.sha(handbook.encode())}, "snapshot": snapshot, "manifests": manifests,
                  "configs": configs, "files": {k: v["material"] for k, v in files.items()},
                  "prompt_package_sha256": ds.file_sha(PROMPTS), "selected_prompt_profiles": selected,
                  "protocol_sha256": ds.sha(protocol_body), "definition": definition}


def execute(out, credential, prepare_only=False, *, mission=None, manual=None,
            entrypoint_source=None, batch=None, lab_factory=None, item_path=None,
            plan_doc=None, target_source=None,
            tools_builder=None, registry_builder=None, plan_builder=None, budget_cny=5):
    require(not out.exists(), "Evidence directory already exists; select a new first-run identity")
    out.mkdir(parents=True)
    configure_accounting()
    result = {"status": "NOT_ASSESSED", "batch": batch or "http-identity-live@1", "quality": "NOT_ASSESSED",
              "max_model_calls": CALLS, "max_tool_executions": EXECUTIONS, "max_input_bytes": INPUT_BYTES,
              "max_generation_tokens": GENERATION, "budget_cny": budget_cny,
              "planned_peak_cost_cny": CALLS * ((INPUT_BYTES + 1024) * 2 + GENERATION * 8) / 1_000_000,
              "model_calls": 0, "tool_executions": 0, "automatic_retry": False}
    source = {"git": ds.git_source_stamp(), "files": ds.source_file_hashes(),
              "driver_sha256": ds.file_sha(Path(entrypoint_source or __file__)),
              "plan_doc_sha256": ds.file_sha(Path(plan_doc or PLAN_DOC)),
              "target_source_sha256": ds.file_sha(Path(target_source or (ROOT / "integration/fixtures/http_identity_lab.py")))}
    save(out / "source-identity.json", source)
    app = api = project = view = lab = None
    with tempfile.TemporaryDirectory(prefix="http-identity-pg-", dir="/tmp") as pg, \
         tempfile.TemporaryDirectory(prefix="http-identity-app-", dir="/tmp") as temp:
        with database(Path(pg)) as (dsn, sql, _restart):
            try:
                tmp = Path(temp)
                binary, env, tokens, _ = deployment(tmp, dsn)
                tools = (tools_builder or build_fixture_binaries)(tmp)
                registry = tmp / "http-tools.json"
                registry.write_text(json.dumps((registry_builder or registry_for)(tools)), encoding="utf-8")
                cfg = ds.provider_profile()
                provider_file = tmp / "provider.json"
                provider_file.write_text(json.dumps({"version": 1, "providers": [cfg]}), encoding="utf-8")
                env = ds.child_environment(env, provider_file, credential)
                env["AEGIS_R1_FIXTURES"] = str(registry)
                app = ds.BoundedLoggedService(binary, env, out / "service.log", credential)
                api = Client(app.start(), tokens)
                project, material, _ = prepare(api)
                grant_scheduler(api, project)
                grant(api, project)
                permission(api, project, "model.invoke@1", True)
                permission(api, project, "words@1", True)
                for tool in tools:
                    must(api, "owner", "PUT", project + "/research-tool-grants", {"tool": tool, "actor": "editor", "enabled": True}, 204)
                lab = (lab_factory or HTTPIdentityLab)().start()
                if plan_builder is None:
                    plan, inputs = create_plan(api, project, material, cfg, lab, tools,
                                               mission=mission, manual=manual, item_path=item_path)
                else:
                    plan, inputs = plan_builder(api, project, material, cfg, lab, tools,
                                                mission=mission, manual=manual)
                save(out / "frozen-plan.json", {"plan": plan, "inputs": inputs, "provider": cfg,
                    "service_sha256": ds.file_sha(binary), "tools": {key: {"sha256": value["sha256"], "bytes": len(value["bytes"])} for key, value in tools.items()},
                    "frozen_before_run_admission": True, "source": source, "bounds": result})
                save(out / "evaluator-truth.json", lab.evaluator_truth())
                require(not lab.receipts(), "Target was contacted before the research run")
                result["project"] = project
                if prepare_only:
                    result["status"] = "PREPARED_WITHOUT_DISPATCH"
                    result["run_count"] = int(sql("SELECT count(*) FROM export_check_runs"))
                    require(result["run_count"] == 0, "Preflight must not create a research run")
                else:
                    created = must(api, "editor", "POST", project + "/research-checks", plan, 202)
                    result["run_id"] = created["id"]
                    deadline = time.monotonic() + WALL + 30
                    while True:
                        view = must(api, "editor", "GET", f"{project}/research-checks/{created['id']}")
                        save(out / "latest-run.json", view)
                        if view.get("state") not in ACTIVE:
                            break
                        if time.monotonic() > deadline:
                            raise TimeoutError("Run deadline passed; no replay or replacement invocation is created")
                        time.sleep(.5)
                    result["run_state"] = view["state"]
                    result["run_reason"] = view.get("reason")
            except Exception as error:
                result["error"] = ds.safe_error(error, credential)
            finally:
                if project is not None:
                    if result.get("run_id") is not None:
                        try:
                            view = must(api, "editor", "GET", f"{project}/research-checks/{result['run_id']}")
                            save(out / "run.json", view)
                            result["run_state"] = view["state"]
                            result["run_reason"] = view.get("reason")
                            result["evidence"] = ds.collect_final(api, project, view, out)
                        except Exception as error:
                            result["collection_error"] = ds.safe_error(error, credential)
                    try:
                        rows = ds.sql_provider_dispatches(sql, int(project.lstrip("/")))
                        save(out / "provider-ledger-sql.json", rows)
                        result["accounting"] = ds.provider_accounting(rows)
                        result["model_calls"] = result["accounting"]["actual_sends"]
                        result["tool_executions"] = int(sql("SELECT count(*) FROM executions"))
                        save(out / "authorization-ledger.json", {
                            "execution_grants": json.loads(sql("SELECT coalesce(json_agg(t),'[]') FROM (SELECT * FROM r1_fixture_grants ORDER BY tool) t")),
                            "agent_grants": json.loads(sql("SELECT coalesce(json_agg(t),'[]') FROM (SELECT * FROM agent_capability_grants ORDER BY capability_key) t")),
                        })
                    except Exception as error:
                        result["ledger_error"] = ds.safe_error(error, credential)
                ds.stop(app)
                if lab is not None:
                    save(out / "target-exchanges.json", lab.receipts())
                    lab.close()
    leaks = ds.scrub_credential_from_output(out, credential)
    result["credential_leak_check"] = {"status": "clean" if not leaks else "submission_blocked", "paths": leaks}
    save(out / "result.json", result)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--execute", action="store_true", help="Actually start the frozen first real-model run")
    mode.add_argument("--prepare", action="store_true", help="Check configurations without creating a research run or invocation")
    parser.add_argument("--out", type=lambda value: Path(value).resolve(), required=True)
    args = parser.parse_args()
    if not args.execute and not args.prepare:
        print("Preparation only. Explicit --execute required; no model or tool was started.")
        return
    credential = "unused-preflight-key" if args.prepare else os.environ.get("DEEPSEEK_API_KEY") or getpass.getpass("DeepSeek API key (not recorded): ")
    require(bool(credential), "DeepSeek credential is missing; zero sends")
    result = execute(args.out, credential, prepare_only=args.prepare)
    print(json.dumps({key: result.get(key) for key in (
        "status", "run_state", "run_reason", "model_calls", "tool_executions", "error", "ledger_error"
    )}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
