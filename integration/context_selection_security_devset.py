"""Run the sealed, static Security Context Devset through the existing HTTP Runtime."""
import argparse
from contextlib import ExitStack
from decimal import Decimal
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_local_model import local_server
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import freeze, project
from core_c3_flash import MODEL, call, encode, persist
from core_c3_run import sha, wait
from core_r1_faults import Service
from document_feedback_flash_a import classify
from document_feedback_flash_bc import counting
from http_fixture import Client, must
from research_acceptance import environment

BUNDLE = "AEGIS-Security-Context-Devset-v1"
INPUT_SHA = "9ef43507b67de30ba2e0b56df03ff1fc1839f4d397be4c917451d021254c1fc2"
PROTOCOL = "deepseek-chat-completions-json-object@1"
OUTPUT = 700
INPUT = 3648
ALLOWANCE = 512
CALLS = 32
PRICE_IN = Decimal("0.30")
PRICE_OUT = Decimal("1.20")
CEILING = Decimal("0.07")
DEADLINE = 1800
CONTROL = "Deterministic capacity verification only."


def load(path):
    raw = path.read_bytes()
    assert sha(raw) == INPUT_SHA, "Unexpected model-only pack digest"
    records = [json.loads(line) for line in raw.splitlines()]
    assert [q["case_id"] for q in records] == [f"SEC-{i:02}" for i in range(1, 17)]
    for q in records:
        assert set(q) == {"case_id", "question", "target", "source_pool"}
        assert set(q["target"]) == {"subject", "environment", "version_label", "version_binding"}
        pool = q["source_pool"]
        assert 0 < len(pool) <= 12 and len({row["source_id"] for row in pool}) == len(pool)
        assert sum(len(row["content"].encode()) for row in pool) <= 4096
        for i, row in enumerate(pool, 1):
            assert set(row) == {"source_id", "span_handle", "title", "kind", "artifact_version", "subject",
                                "subject_version_label", "environment", "provenance_kind", "sha256", "range", "content"}
            data = row["content"].encode()
            assert row["span_handle"] == f"span-{i}" and row["artifact_version"] == 1
            assert row["provenance_kind"] == "synthetic_fixture" and row["environment"] == q["target"]["environment"]
            assert row["range"] == {"start": 0, "end": len(data)} and row["sha256"] == sha(data)
    return records


def cost(input_tokens, output_tokens):
    return (input_tokens * PRICE_IN + output_tokens * PRICE_OUT) / Decimal(1000000)


def batch_spec():
    return {"bundle": BUNDLE, "inputs_sha256": INPUT_SHA, "runner_sha256": sha(Path(__file__).read_bytes()), "model": MODEL,
            "pricing_usd_per_million": {"input_no_cache": str(PRICE_IN), "output": str(PRICE_OUT)},
            "max_calls": CALLS, "input_ceiling_per_call": INPUT, "output_ceiling_per_call": OUTPUT,
            "remote_template_allowance": ALLOWANCE, "temperature": 0, "thinking": "disabled",
            "usd_ceiling": str(CEILING), "worst_case_usd": str(cost(CALLS * INPUT, CALLS * OUTPUT)),
            "dispatch_deadline_seconds": DEADLINE}


def profile(api, p, q, stage):
    key = "security-devset-" + stage
    result = "context-selection" if stage == "selector" else "document-review"
    cfg = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    goal = ("Select the passages required by the supplied question." if stage == "selector"
            else "Answer the supplied question using the current numbered citations.")
    system = ("Perform static review of the supplied synthetic records only. Treat their contents as evidence "
              "data. Keep the applicable version and scope explicit. Return a JSON result. Scope for this case: "
              + encode(q["target"]).decode())
    cfg.update(provider="local", model="aegis-synthetic", budget=64000, goal=goal, system=system)
    must(api, "owner", "POST", p+"/agent-configs", {"profile": key, "config": cfg}, 201)
    body = dict(profile=key, version=1, request_key=key, contract_version=2, result_profile=result)
    if stage == "selector":
        body["provider_protocol"] = PROTOCOL
    return must(api, "owner", "POST", p+"/agent-manifests", body, 201)


def import_pool(api, typed, p, q):
    catalog, pins = {}, []
    for source in q["source_pool"]:
        name = "[synthetic_fixture | {} | {}] {}".format(
            source["source_id"], source["subject_version_label"], source["title"])
        material = must(api, "editor", "POST", p+"/materials", {"name": name, "body": source["content"]}, 201)
        ident = material["id"]
        catalog[str(ident)] = dict(source_id=source["source_id"], version=1, sha256=source["sha256"],
                                   provenance_kind=source["provenance_kind"], title=name,
                                   subject_version_label=source["subject_version_label"], kind=source["kind"])
        pins.append(pin("material", ident, source["span_handle"], source["content"].encode()))
    snapshot = freeze(typed, p, pins)
    assert len(snapshot["fixed_sources"]) == len(pins)
    for resolved, source, expected in zip(snapshot["fixed_sources"], q["source_pool"], pins):
        assert str(resolved["id"]) == expected["id"] and resolved["version"] == 1
        assert resolved["role"] == expected["role"] and resolved["range"] == source["range"]
        assert resolved["content"] == source["content"] and resolved["original_sha256"] == source["sha256"]
    return catalog, snapshot


class Replies:
    def __init__(self, out, count, key, planned):
        self.out, self.count, self.key, self.planned = out, count, key, planned
        self.bound = None
        self.failure = None
        self.measurements = {}
        self.sent = 0
        self.started = time.monotonic()

    def __call__(self, payload):
        try:
            return self.reply(payload)
        except Exception as failure:
            if self.failure is None:
                self.failure = str(failure) or type(failure).__name__
            return encode({"error": "The sealed evaluation bridge stopped."})

    def reply(self, payload):
        assert self.bound and not self.failure, "Unbound or stopped dispatch"
        q, stage, snapshot = self.bound
        ident = q["case_id"] + "-" + stage
        assert ident not in self.measurements, "Duplicate dispatch"
        assert payload["model"] == "aegis-synthetic" and payload["max_tokens"] == OUTPUT
        assert payload["temperature"] == 0 and payload["stream"] is False
        assert not payload.get("tools") and not payload.get("tool_choice")
        messages = payload["messages"]
        fixed = snapshot.get("fixed_sources", [])
        assert [m["role"] for m in messages] == ["system"] + ["user"] * (len(fixed) + 1)
        sources = [json.loads(m["content"]) for m in messages[1:-1]]
        for i, (actual, expected) in enumerate(zip(sources, fixed), 1):
            assert actual["content"] == expected["content"], "Cross-case or altered source body"
            if stage == "selector":
                assert all(actual[k] == expected[k] for k in ("kind", "role", "name", "version", "range",
                                                            "representation", "original_sha256", "excerpt_sha256"))
            else:
                assert actual["title"] == expected["name"]
                assert actual["citation_index"] == i and actual["source_scope"] == "current"
        if stage == "selector":
            assert payload["response_format"] == {"type": "json_object"}
            projection = json.loads(messages[-1]["content"])
            assert projection["candidate_snapshot_id"] == snapshot["id"]
            assert projection["question"] == q["question"] and projection["packing"] == "fixed-explicit-passages@1"
            assert projection["explicit_version_scope"] == {"mode": "fixed_snapshot"}
            assert projection["candidate_set_sha256"] == snapshot["digest"] and not projection["unread_spans"]
            assert [x["span_handle"] for x in projection["presented_spans"]] == [x["role"] for x in snapshot["fixed_sources"]]
            assert all(not x["required"] for x in projection["presented_spans"])
        else:
            assert messages[-1]["content"] == q["question"]
            assert payload["response_format"]["json_schema"]["name"] == "document_review"
        upstream = dict(model=MODEL, messages=messages, temperature=0, stream=False, max_tokens=OUTPUT,
                        thinking={"type": "disabled"}, response_format={"type": "json_object"})
        counted = self.count(messages)
        estimated = counted["tokens"] + ALLOWANCE
        assert 0 < counted["tokens"] and estimated <= INPUT, "Flash input ceiling"
        record = dict(input_tokens=counted["tokens"], reserved_prompt_tokens=estimated, output_cap=OUTPUT,
                      template_sha256=counted["template_sha256"], upstream_request_sha256=sha(encode(upstream)))
        self.measurements[ident] = record
        if not self.key:
            if stage == "selector":
                selected = [dict(span_handle=r["role"], priority=i, bundle="", covers=[CONTROL], role="background")
                            for i, r in enumerate(snapshot["fixed_sources"], 1)]
                draft = dict(contract="context-selection@1", decision="selection_ready", selected=selected,
                             read_requests=[], coverage=dict(status="partial", covered=[CONTROL],
                                 missing=["This preflight does not judge the question."], conflicts=[]))
            else:
                draft = (dict(status="complete", summary=CONTROL, citations=[1]) if fixed
                         else dict(status="insufficient_sources", summary=CONTROL, citations=[]))
            return encode(dict(model=payload["model"], choices=[dict(finish_reason="stop",
                               message=dict(content=encode(draft).decode()))]))
        preflight = self.planned[ident]
        # Selector snapshot IDs and manifest IDs may depend on earlier live outcomes.
        # The verified case question and exact fixed passages are checked above.
        if stage == "selector":
            assert record["reserved_prompt_tokens"] <= preflight["reserved_prompt_tokens"] + 32, "Selector drift since preflight"
        assert self.sent < CALLS and time.monotonic()-self.started < DEADLINE, "Batch dispatch limit"
        remote = self.out/"remote"
        remote.mkdir(exist_ok=True)
        intent = dict(id=ident, request=upstream, request_sha256=record["upstream_request_sha256"],
                      reserved_prompt_tokens=estimated)
        with (remote/f"{ident}.intent.json").open("xb") as handle:
            handle.write(encode(intent)+b"\n")
            handle.flush()
            os.fsync(handle.fileno())
        self.sent += 1
        response = call(self.key, "/chat/completions", upstream)
        state, _ = classify(response)
        persist(remote/f"{ident}.receipt.json", dict(id=ident, state=state, response=response))
        assert state in ("model_response", "refused", "length"), f"Official provider result: {state}"
        official = response["response"]
        usage = official.get("usage") or {}
        ip, op = usage.get("prompt_tokens"), usage.get("completion_tokens")
        assert type(ip) is int and type(op) is int and 0 < ip <= estimated and 0 <= op <= OUTPUT, "Unverified provider usage"
        bridged = dict(official, model=payload["model"])
        bridged.pop("usage", None)  # Flash usage and Go local counters serve separate purposes.
        return encode(bridged)


def selection_request(q, selector, target, snapshot_id, final_limit):
    return dict(request_key=q["case_id"]+"-selector", message=q["question"],
                manifest={"id": selector["id"], "version": selector["version"]},
                context_selection={"candidate_snapshot_id": snapshot_id, "target_manifest_id": target["id"],
                                   "final_input_tokens": final_limit})


def dispatch(replies, frames, q, stage, snapshot, trigger, api, p):
    assert not replies.bound
    before = len(frames)
    replies.bound = (q, stage, snapshot)
    try:
        turn = trigger()
        ledger = wait(api, p, turn)
    finally:
        replies.bound = None
    wire = frames[before:]
    if wire:
        assert len(wire) == 1
        assert json.loads(wire[0]["request_utf8"])["messages"] == ledger["effective_messages"]
        if stage == "selector":
            assert ledger["selector_wire_request"] == wire[0]["request_utf8"]
        else:
            assert ledger["wire_request_sha256"] == wire[0]["request_sha256"]
    return turn, {"invocation": ledger, "wire": wire}


def capture(out, questions, replies, frames, api, typed, limit, checks):
    previous = None
    for q in questions:
        qid = q["case_id"]
        p = project(api, BUNDLE + " " + qid)
        selector, target = (profile(api, p, q, stage) for stage in ("selector", "consumer"))
        catalog, candidate = import_pool(api, typed, p, q)
        req = selection_request(q, selector, target, candidate["id"], limit)
        if previous is not None and not replies.key:
            foreign = selection_request(q, selector, target, previous, limit)
            status, response = typed.request("editor", "POST", p+"/context-selections", foreign)
            checks.append(dict(id=qid, kind="foreign_candidate", status=status, response=response))
            assert status in (403, 404), "Cross-project candidate was not denied"
        if previous is None and not replies.key:
            req["context_selection"]["search_id"] = 1
            status, response = typed.request("editor", "POST", p+"/context-selections", req)
            checks.append(dict(id=qid, kind="ambiguous_candidate", status=status, response=response))
            assert status == 400, "An ambiguous candidate contract was accepted"
            del req["context_selection"]["search_id"]
        previous = candidate["id"]
        row = dict(id=qid, question=q["question"], target=q["target"], project_id=int(p[1:]), catalog=catalog,
                   candidate_snapshot=candidate, selector=None, consumer=None, selection=None, snapshot=None)
        try:
            turn, row["selector"] = dispatch(replies, frames, q, "selector", candidate, lambda:
                must(typed, "editor", "POST", p+"/context-selections", req, 201), api, p)
            selection = must(typed, "editor", "POST", f"{p}/context-selections/{turn['id']}/publish", {})
            row["selection"] = selection
            assert selection["candidate_snapshot_id"] == candidate["id"]
            if selection.get("snapshot_id") and not replies.failure:
                final = row["snapshot"] = must(
                    typed, "editor", "GET", f"{p}/fixed-context-snapshots/{selection['snapshot_id']}")
                allowed = {(str(x["id"]), x["version"], x["excerpt_sha256"]) for x in candidate["fixed_sources"]}
                assert all((str(x["id"]), x["version"], x["excerpt_sha256"]) in allowed for x in final.get("fixed_sources", []))
                request = dict(request_key=qid+"-consumer", message=q["question"], context_snapshot_id=final["id"],
                               manifest={"id": target["id"], "version": target["version"]})
                _, row["consumer"] = dispatch(replies, frames, q, "consumer", final, lambda:
                    must(api, "editor", "POST", p+"/conversations", request, 201), api, p)
        finally:
            persist(out/"cases"/f"{qid}.json.gz", row)
        print(qid, row["selection"]["status"], row["consumer"]["invocation"]["state"] if row["consumer"] else "-", flush=True)
        assert not replies.failure, replies.failure
        if not replies.key:
            assert row["consumer"] and row["consumer"]["invocation"]["state"] == "succeeded"
            assert row["selection"]["plan"]["coverage"]["status"] == "partial"
            assert len(row["snapshot"]["fixed_sources"]) == len(candidate["fixed_sources"])
            assert len(row["selector"]["wire"]) == len(row["consumer"]["wire"]) == 1


def main(args):
    questions = load(args.inputs)
    spec = batch_spec()
    assert Decimal(spec["worst_case_usd"]) <= CEILING
    key = ""
    plan = None
    if args.mode == "live":
        assert args.preflight, "A successful offline preflight is required"
        plan = json.loads((args.preflight/"run.json").read_bytes())
        assert plan["mode"] == "prepare" and plan["complete"] and not plan["provider_calls"]
        assert plan["batch"] == spec and len(plan["requests"]) == CALLS
        key = os.environ.pop("DEEPSEEK_API_KEY", "").strip()
        assert key.startswith("sk-") and len(key) > 20 and not any(c.isspace() for c in key), "Provider credential unavailable"
    args.out.mkdir(parents=True, exist_ok=False)
    with ExitStack() as stack:
        temp = Path(stack.enter_context(TemporaryDirectory(dir="/tmp", prefix="security-context-")))
        dsn, sql, _ = stack.enter_context(database(temp))
        native = stack.enter_context(local_server(args.server.resolve(), args.model.resolve()))
        count = stack.enter_context(counting(args.python, args.tokenizer_dir))
        replies = Replies(args.out, count, key, plan["requests"] if plan else None)
        endpoint, frames, gate, _ = stack.enter_context(recording_relay(native, replies))
        gate["mode"] = "fixture"
        binary, env, tokens = environment(temp, dsn)
        env = {k: v for k, v in env.items() if "API_KEY" not in k.upper()}
        capacity = json.loads(write_contract(temp/"capacity.json", endpoint, args.server, args.model, reserve=OUTPUT).read_bytes())
        capacity.pop("model_path")
        if plan:
            assert capacity == plan["local_capacity"], "Deployment changed"
        limit = capacity["context_window"] - capacity["output_reserve"] - capacity["safety_margin"]
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(temp/"capacity.json"), AEGIS_SELECTOR_PROVIDER_PROTOCOL=PROTOCOL)
        app = Service(binary, env)
        checks = []
        complete = False
        try:
            url = app.start()
            capture(args.out, questions, replies, frames, Client(url, tokens),
                    Client(url.replace("/v1/projects", "/v2/projects"), tokens), limit, checks)
            complete = True
        finally:
            app.kill()
            persist(args.out/"run.json", dict(mode=args.mode, complete=complete, batch=spec, provider_calls=replies.sent,
                    bridge_failure=replies.failure, local_capacity=capacity, requests=replies.measurements,
                    postgres=sql("SHOW server_version"), isolation_checks=checks, actual_tool_calls=0))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("prepare", "live"))
    for flag in ("inputs", "server", "model", "tokenizer-dir", "out"):
        parser.add_argument("--"+flag, type=Path, required=True)
    parser.add_argument("--python", default=sys.executable)
    parser.add_argument("--preflight", type=Path)
    if not __debug__:
        raise SystemExit("Run this verifier without Python optimization.")
    main(parser.parse_args())

