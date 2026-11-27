"""Repeat the frozen Security Context Devset with GPT-6.2 Sol at high reasoning."""
import argparse
from contextlib import ExitStack
import gzip
import json
import os
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory
import time

import context_selection_security_devset as base
from context_selection_openai_transport import ENDPOINT, worker_result
from core_c3_flash import encode, persist

MODEL = "gpt-6.2-sol"
PROVIDER = "openai-chat-completions@1"
REASONING = "high"
PROVIDER_INPUT_LIMIT = 12000
PROVIDER_OUTPUT_LIMIT = 8192


def batch_spec():
    prior = base.batch_spec()
    return dict(bundle=prior["bundle"], inputs_sha256=prior["inputs_sha256"],
                reference_runner_sha256=prior["runner_sha256"],
                runner_sha256=base.sha(Path(__file__).read_bytes()),
                transport_sha256=base.sha(Path(__file__).with_name("context_selection_openai_transport.py").read_bytes()),
                provider=PROVIDER, endpoint=ENDPOINT, model=MODEL, reasoning_effort=REASONING,
                max_calls=base.CALLS, input_ceiling_per_call=PROVIDER_INPUT_LIMIT,
                output_ceiling_per_call=PROVIDER_OUTPUT_LIMIT, application_output_ceiling_per_call=base.OUTPUT,
                pricing_usd_per_million=dict(input_no_cache="2.00", output="10.00"),
                dispatch_deadline_seconds=base.DEADLINE)


def classify(result):
    if result.get("outcome") == "input_rejected":
        return "input_rejected"
    if result.get("outcome") == "transport_unknown":
        return "transport_unknown"
    if result["http"] != 200:
        return "transport_unknown" if result["http"] is None else "provider_error"
    response = result["response"]
    if not isinstance(response, dict) or not str(response.get("id", "")).startswith("chatcmpl-"):
        return "invalid_envelope"
    model = response.get("model", "")
    if model != MODEL and not model.startswith(MODEL+"-"):
        return "unexpected_model"
    choices = response.get("choices")
    if not isinstance(choices, list) or len(choices) != 1 or not isinstance(choices[0], dict):
        return "invalid_envelope"
    choice = choices[0]
    msg = choice.get("message")
    if not isinstance(msg, dict) or msg.get("tool_calls") or msg.get("function_call"):
        return "invalid_envelope"
    if msg.get("refusal") or choice.get("finish_reason") == "content_filter":
        return "refused"
    if choice.get("finish_reason") == "length":
        return "length"
    if choice.get("finish_reason") == "stop" and isinstance(msg.get("content"), str):
        return "model_response"
    return "invalid_envelope"


class OpenAIReplies(base.Replies):
    def __init__(self, out, count, key, plan, python):
        super().__init__(out, count, key, plan)
        self.python = python
        self.local_checks = base.Replies(out, count, "", None)

    def reply(self, payload):
        assert self.bound and not self.failure
        case, stage, _ = self.bound
        ident = case["case_id"]+"-"+stage
        assert ident not in self.measurements
        # Reuse the frozen byte-exact source validation and local capacity
        # checks. Its deterministic return is discarded and never published.
        self.local_checks.bound = self.bound
        try:
            self.local_checks.reply(payload)
        finally:
            self.local_checks.bound = None
        reference = self.local_checks.measurements[ident]
        if stage == "selector":
            assert reference["reserved_prompt_tokens"] <= self.planned[ident]["reserved_prompt_tokens"]+32
        assert self.sent < base.CALLS and time.monotonic()-self.started < base.DEADLINE, "Batch dispatch limit"
        upstream = dict(model=MODEL, messages=payload["messages"], stream=False, reasoning_effort=REASONING,
                        max_completion_tokens=PROVIDER_OUTPUT_LIMIT, response_format={"type": "json_object"})
        digest = base.sha(encode(upstream))
        self.measurements[ident] = dict(reference_check=reference, upstream_request_sha256=digest,
                                        reserved_prompt_tokens=PROVIDER_INPUT_LIMIT, output_cap=PROVIDER_OUTPUT_LIMIT)
        remote = self.out/"remote"
        remote.mkdir(exist_ok=True)
        intent = dict(id=ident, request=upstream, request_sha256=digest, reserved_prompt_tokens=PROVIDER_INPUT_LIMIT)
        with (remote/f"{ident}.intent.json").open("xb") as record:
            record.write(encode(intent)+b"\n")
            record.flush()
            os.fsync(record.fileno())
        self.sent += 1
        command = [self.python, "-X", "utf8", str(Path("integration") / "context_selection_openai_transport.py")]
        # Scrub inherited API keys. The official request can only be sent by
        # this helper to the fixed HTTPS host, with no redirects or tools.
        env = {k:v for k,v in os.environ.items() if "API_KEY" not in k.upper()}
        try:
            exchange = subprocess.run(command, input=self.key.encode()+b"\n"+encode(upstream)+b"\n",
                                      stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=93, env=env)
            result = worker_result(exchange.stdout, exchange.returncode)
        except OSError:
            result = dict(outcome="input_rejected", http=None,
                          response={"error":{"type":"host_worker_not_started"}})
        except subprocess.TimeoutExpired as exc:
            result = worker_result(exc.stdout, -1)
        state = classify(result)
        persist(remote/f"{ident}.receipt.json", dict(id=ident, state=state, response=result))
        if state == "transport_unknown":
            # The provider may already have received this request. Keep its
            # receipt unknown, and let the local runtime record unknown rather
            # than accepting an HTTP 200 JSON body as invalid model output.
            return (502, encode({"error": {"type": "openai_transport_unknown"}}),
                    {"X-AEGIS-Provider-Outcome": "transport_unknown"})
        if state == "input_rejected":
            return (400, encode({"error": {"type": "openai_worker_not_started"}}),
                    {"X-AEGIS-Provider-Outcome": "input_rejected"})
        if state not in ("model_response", "refused", "length"):
            problem = result["response"].get("error", {})
            code = problem.get("code") or problem.get("type")
            if isinstance(code, str) and self.key in code:
                code = "[redacted]"
            raise RuntimeError(f"OpenAI {state} HTTP {result['http']} ({code})")
        official = result["response"]
        usage = official.get("usage") or {}
        ip, op = usage.get("prompt_tokens"), usage.get("completion_tokens")
        assert type(ip) is int and type(op) is int and 0 < ip <= PROVIDER_INPUT_LIMIT and 0 <= op <= PROVIDER_OUTPUT_LIMIT
        bridged = dict(official, model=payload["model"])
        bridged.pop("usage", None)
        return encode(bridged)


def prior_segment(directory, questions, batch):
    if directory is None:
        return None, []
    metadata = json.loads((directory/"run.json").read_bytes())
    assert metadata["mode"] == "live" and not metadata["complete"]
    assert metadata["actual_tool_calls"] == 0 and 0 < metadata["provider_calls"] < base.CALLS
    for field in ("provider", "model", "inputs_sha256", "reference_runner_sha256", "reasoning_effort",
                  "input_ceiling_per_call", "output_ceiling_per_call", "application_output_ceiling_per_call"):
        assert metadata["batch"][field] == batch[field]
    paths = sorted((directory/"cases").glob("*.json.gz"))
    assert paths and len(paths) < len(questions)
    for path, q in zip(paths, questions):
        assert path.name == q["case_id"]+".json.gz"
        record = json.loads(gzip.decompress(path.read_bytes()))
        assert record["id"] == q["case_id"] and record["question"] == q["question"]
    assert len(list((directory/"remote").glob("*.intent.json"))) == metadata["provider_calls"]
    return metadata, paths


def recreate_case_ids(api, typed, questions):
    # Recreate the immutable registrations in a fresh DB. Earlier dispatches and
    # their already sealed receipts remain untouched and are never sent again.
    for q in questions:
        p = base.project(api, base.BUNDLE+" "+q["case_id"])
        for stage in ("selector", "consumer"):
            base.profile(api, p, q, stage)
        base.import_pool(api, typed, p, q)


def main(args):
    questions = base.load(args.inputs)
    batch = batch_spec()
    plan = json.loads((args.preflight/"run.json").read_bytes())
    assert plan["mode"] == "prepare" and plan["complete"] and plan["provider_calls"] == 0
    assert plan["batch"] == base.batch_spec() and len(plan["requests"]) == base.CALLS
    prior, previous_cases = prior_segment(args.resume, questions, batch)
    key = os.environ.pop("OPENAI_API_KEY", "").strip()
    assert key.startswith("sk-proj-") and not any(c.isspace() for c in key), "OpenAI credential unavailable"
    args.out.mkdir(parents=True, exist_ok=False)
    if prior:
        for folder in ("remote", "cases"):
            shutil.copytree(args.resume/folder, args.out/folder)
        shutil.copyfile(args.resume/"run.json", args.out/"previous-segment.json")
    with ExitStack() as stack:
        temp = Path(stack.enter_context(TemporaryDirectory(dir="/tmp", prefix="security-sol-")))
        dsn, sql, _ = stack.enter_context(base.database(temp))
        native = stack.enter_context(base.local_server(args.server.resolve(), args.model.resolve()))
        count = stack.enter_context(base.counting(args.python, args.tokenizer_dir))
        replies = OpenAIReplies(args.out, count, key, plan["requests"], args.python)
        if prior:
            replies.sent = prior["provider_calls"]
            replies.measurements.update(prior["requests"])
        endpoint, frames, gate, _ = stack.enter_context(base.recording_relay(native, replies))
        gate["mode"] = "fixture"
        binary, env, tokens = base.environment(temp, dsn)
        env = {k:v for k,v in env.items() if "API_KEY" not in k.upper()}
        capacity = json.loads(base.write_contract(temp/"capacity.json", endpoint, args.server, args.model,
                                                   reserve=base.OUTPUT).read_bytes())
        capacity.pop("model_path")
        assert capacity == plan["local_capacity"], "Frozen local application capacity changed"
        limit = capacity["context_window"]-capacity["output_reserve"]-capacity["safety_margin"]
        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(temp/"capacity.json"), AEGIS_SELECTOR_PROVIDER_PROTOCOL=base.PROTOCOL)
        app = base.Service(binary, env)
        complete = False
        try:
            url = app.start()
            api = base.Client(url, tokens)
            typed = base.Client(url.replace("/v1/projects", "/v2/projects"), tokens)
            recreate_case_ids(api, typed, questions[:len(previous_cases)])
            base.capture(args.out, questions[len(previous_cases):], replies, frames, api, typed, limit, [])
            complete = True
        finally:
            app.kill()
            persist(args.out/"run.json", dict(mode="live", complete=complete, batch=batch, provider_calls=replies.sent,
                    bridge_failure=replies.failure, local_capacity=capacity, requests=replies.measurements,
                    retained_cases=len(previous_cases), postgres=sql("SHOW server_version"),
                    isolation_checks=[], actual_tool_calls=0))


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("Run this evaluator without Python optimization.")
    parser = argparse.ArgumentParser(description=__doc__)
    for flag in ("inputs", "server", "model", "tokenizer-dir", "preflight", "out"):
        parser.add_argument("--"+flag, type=Path, required=True)
    parser.add_argument("--python", required=True)
    parser.add_argument("--resume", type=Path)
    main(parser.parse_args())
