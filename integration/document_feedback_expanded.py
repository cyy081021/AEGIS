"""Collect sealed expanded document-feedback traces through the production Go service."""
import argparse
import gzip
import hashlib
import json
from pathlib import Path
import tempfile

from acceptance import ROOT, database
from agent_local_model import local_server
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import freeze, project
from core_c2_quality import create
from core_c3_run import save, sha
from core_r1_faults import Service
from document_feedback import record, result, scenario
from http_fixture import Client, must
from research_acceptance import environment

FIXTURES = ROOT / "integration/fixtures/document_feedback_expanded"
PUBLISHED_GOAL = "Read the supplied ordinary manuals."
PUBLISHED_SYSTEM = "Answer the requested document question."


def load_public(folder, dataset):
    public_name = f"{dataset}.public.json"
    gold_name = f"{dataset}.gold.json"
    seal_name = "SEALED.json" if dataset == "holdout" else "DEV_SEALED.json"
    seal = json.loads((folder / seal_name).read_bytes())
    expected = seal.get("files", seal)
    public_bytes = (folder / public_name).read_bytes()
    gold_bytes = (folder / gold_name).read_bytes()
    if hashlib.sha256(public_bytes).hexdigest() != expected[public_name]:
        raise ValueError(f"sealed fixture digest mismatch: {public_name}")
    if hashlib.sha256(gold_bytes).hexdigest() != expected[gold_name]:
        raise ValueError(f"sealed fixture digest mismatch: {gold_name}")
    # Gold is verified for integrity but deliberately never parsed during collection.
    tasks = json.loads(public_bytes)
    if dataset == "holdout" and len(tasks) != 60:
        raise ValueError(f"expected 60 sealed tasks, got {len(tasks)}")
    return tasks, {"dataset": dataset, "files": expected}


def configured_manifest(api, p, profile, cfg, result_profile):
    body = dict(cfg)
    body.update(provider="local", model="aegis-synthetic", budget=64000,
                goal=PUBLISHED_GOAL)
    must(api, "owner", "POST", p + "/agent-configs", {"profile": profile, "config": body}, 201)
    man = must(api, "owner", "POST", p + "/agent-manifests",
               dict(profile=profile, version=1, request_key="publish-" + profile,
                    contract_version=2, result_profile=result_profile), 201)
    return man, body


def assert_budgets(records, protocol, task_id, arm):
    calls = 0
    for row in records:
        led = row["ledger"]
        if row.get("wire") is not None:
            calls += 1
        cap = led.get("capacity") or {}
        if cap:
            if cap.get("output_reserve", protocol["budget"]["output_reserve_tokens"]) != protocol["budget"]["output_reserve_tokens"]:
                raise AssertionError((task_id, arm, "output reserve mismatch", cap))
            if cap.get("available_input_tokens", 0) > protocol["budget"]["max_input_tokens_per_call"]:
                raise AssertionError((task_id, arm, "input budget exceeded", cap))
            if cap.get("input_tokens", 0) > cap.get("available_input_tokens", 0):
                raise AssertionError((task_id, arm, "ledger input exceeds bound", cap))
    if calls > protocol["budget"]["max_model_calls_per_question"]:
        raise AssertionError((task_id, arm, "model call budget exceeded", calls))
    tool_calls = 0
    for row in records:
        try:
            projection = json.loads(row["ledger"]["effective_messages"][-1]["content"])
        except (KeyError, ValueError, IndexError):
            continue
        receipt = projection.get("tool_result") if isinstance(projection, dict) else None
        if receipt:
            tool_calls += int(receipt.get("tool_calls", 0))
    if arm.startswith("b1") and tool_calls > protocol["budget"]["max_tool_calls_per_feedback_arm"]:
        raise AssertionError((task_id, arm, "feedback tool-call budget exceeded", tool_calls))


def run(args):
    folder = args.fixtures.resolve()
    protocol_bytes = (folder / "protocol.json").read_bytes()
    protocol_seal = json.loads((folder / "PROTOCOL_SEAL.json").read_bytes())
    sealed_files = {"protocol.json": protocol_bytes}
    for name in ("DEV_SEALED.json", "SEALED.json"):
        sealed_files[name] = (folder / name).read_bytes()
    if set(protocol_seal) != set(sealed_files) or any(
            hashlib.sha256(data).hexdigest() != protocol_seal[name]
            for name, data in sealed_files.items()):
        raise ValueError("protocol or fixture seal digest mismatch")
    protocol = json.loads(protocol_bytes)
    if protocol.get("budget", {}).get("max_cost_usd") != 0:
        raise ValueError("protocol must set max_cost_usd to zero")
    if protocol["budget"]["max_input_tokens_per_call"] != 3648:
        raise ValueError("expected the existing 4096 context contract with 384 output reserve and 64 safety margin")
    tasks, seal = load_public(folder, args.dataset)
    args.out.mkdir(parents=True, exist_ok=True)
    save(args.out / "collection.json", {"dataset": args.dataset, "protocol": protocol,
         "seal": seal, "runner": Path(__file__).name,
         "provider_route": "loopback recording relay to pinned local llama.cpp"})

    with tempfile.TemporaryDirectory(prefix="feedback-expanded-", dir="/tmp") as d:
        tmp = Path(d)
        with database(tmp) as (dsn, _, _), local_server(args.server.resolve(), args.model.resolve()) as native, recording_relay(native) as relay:
            binary, env, tokens = environment(tmp, dsn)
            capacity = write_contract(tmp / "capacity.json", relay[0], args.server, args.model,
                                      reserve=protocol["budget"]["output_reserve_tokens"], margin=64)
            archived_capacity = json.loads(capacity.read_bytes())
            archived_capacity.pop("model_path", None)
            save(args.out / "capacity.json", archived_capacity)
            env.update(AEGIS_MODEL_ENDPOINT=relay[0], AEGIS_MODEL_ID="aegis-synthetic",
                       AEGIS_MODEL_CAPACITY_FILE=str(capacity))
            app = Service(binary, env)
            try:
                origin = app.start()
                api = Client(origin, tokens)
                typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
                # No remote provider URL is accepted; each request is captured at loopback.
                if not relay[0].startswith("http://127.0.0.1:"):
                    raise RuntimeError("model endpoint is not loopback")
                for task in tasks:
                    qid = task["id"]
                    arm_paths = {name: args.out / f"{qid}-{name}.json.gz"
                                 for name in ("a", "b1-original", "b1-revised")}
                    if all(path.exists() for path in arm_paths.values()):
                        continue
                    persisted_calls = 0
                    for path in arm_paths.values():
                        if path.exists():
                            with gzip.open(path, "rt", encoding="utf-8") as stream:
                                prior = json.load(stream)
                            persisted_calls += sum(row.get("wire") is not None for row in prior["records"])
                    p = project(api, f"Expanded feedback {args.dataset} {qid}")
                    original_cfg = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
                    original_cfg["goal"] = PUBLISHED_GOAL
                    original_cfg["system"] = PUBLISHED_SYSTEM
                    # Original profile uses the standard document-review system instruction.
                    b1_original, cfg_original = configured_manifest(
                        api, p, "b1-original", original_cfg, "document-feedback")
                    revised_cfg = dict(original_cfg)
                    revised_cfg["system"] = (str(original_cfg.get("system", "")) + "\n\n" +
                                               str(protocol["concise_instruction"])).strip()
                    # Same immutable response schema and feedback path; only System text changes.
                    b1_revised, cfg_revised = configured_manifest(
                        api, p, "b1-revised", revised_cfg, "document-feedback")
                    a_cfg = dict(original_cfg)
                    a_cfg["system"] = PUBLISHED_SYSTEM
                    a_manifest, cfg_a = configured_manifest(api, p, "a-document-review", a_cfg, "document-review")
                    pins = []
                    for i, (title, body) in enumerate(task["documents"], 1):
                        mid = must(api, "editor", "POST", p + "/materials",
                                   {"name": title, "body": body}, 201)["id"]
                        pins.append(pin("material", mid, f"source-{i}", body.encode()))
                    all_sources = freeze(typed, p, pins)
                    initial_indexes = task.get("initial", list(range(1, len(pins) + 1)))
                    initial = freeze(typed, p, [pins[i - 1] for i in initial_indexes])
                    offset = len(relay[1])
                    if not arm_paths["a"].exists():
                        turn = create(api, p, a_manifest, all_sources, f"{qid}-a", task["goal"])
                        a_record = record(api, p, turn, relay[1], offset)
                        arm = {"id": qid, "family": task.get("family"), "language": task.get("language"),
                               "goal": task["goal"], "arm": "a", "records": [a_record],
                               "source_scope": "all_sources", "manifest": a_manifest, "config": cfg_a}
                        assert_budgets(arm["records"], protocol, qid, "a")
                        persisted_calls += sum(row.get("wire") is not None for row in arm["records"])
                        if persisted_calls > protocol["budget"]["max_model_calls_per_question"]:
                            raise AssertionError((qid, "combined model-call budget exceeded", persisted_calls))
                        save(arm_paths["a"], arm)
                    for label, man, cfg in (("b1-original", b1_original, cfg_original),
                                            ("b1-revised", b1_revised, cfg_revised)):
                        if arm_paths[label].exists():
                            continue
                        before = len(relay[1])
                        trace = scenario(api, p, man, initial, all_sources, f"{qid}-{label}",
                                         "feedback", relay[1], task=task["goal"])
                        assert_budgets(trace["records"], protocol, qid, label)
                        persisted_calls += sum(row.get("wire") is not None for row in trace["records"])
                        if persisted_calls > protocol["budget"]["max_model_calls_per_question"]:
                            raise AssertionError((qid, "combined model-call budget exceeded", persisted_calls))
                        arm = dict(trace, id=qid, family=task.get("family"), language=task.get("language"),
                                   goal=task["goal"], arm=label, manifest=man, config=cfg,
                                   system_sha256=sha(cfg.get("system", "").encode()), wire_offset=before)
                        arm["provider_calls"] = relay[1][before:]
                        save(arm_paths[label], arm)
                        print("collected", qid, label, len(trace["records"]), flush=True)
            finally:
                app.kill()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dataset", choices=("dev", "holdout"), required=True)
    parser.add_argument("--fixtures", type=Path, default=FIXTURES)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    run(parser.parse_args())
