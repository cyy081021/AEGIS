"""Run sealed ordinary-document B/C arms through AEGIS and the metered Flash relay."""
import argparse
from collections import Counter
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import math
import os
from pathlib import Path
import subprocess
from statistics import median
import sys
import tempfile
import threading
import urllib.request

from core_c3_flash import MODEL, call, encode, persist
from core_c3_packets import read, write
from document_feedback_flash_a import INPUT_LIMIT, OUTPUT_LIMIT, TEMPLATE_ALLOWANCE, classify, load_tokenizer, sha
from document_feedback_holdout import ROOT, SEALED, current_sources, score_one, verify

ARMS = {"B0": "single", "B1": "feedback", "B2": "feedback-hints"}
MAX_CALLS = {"B0": 8, "B1": 24, "B2": 24, "C-raw": 6, "C-packed": 6}
PAIRS = ("paired-amber", "paired-jade")
CHAT = "/v1/chat/completions"
LOCAL_ALIAS = "aegis-synthetic"
ARCHIVE = ROOT / "docs/verification/document-feedback"
LOOPBACK = urllib.request.build_opener(urllib.request.ProxyHandler({}))
FAIL_STOP_STATES = ("provider_error", "transport_unknown", "unexpected_model", "invalid_envelope")


def count_loop(tokenizer_dir):
    encoder, tokenizer = load_tokenizer(tokenizer_dir)
    for line in sys.stdin:
        messages = json.loads(line)
        rendered = encoder.encode_messages(messages, thinking_mode="chat")
        ids = tokenizer.encode(rendered, add_special_tokens=False).ids
        print(json.dumps(dict(tokens=len(ids), template_sha256=sha(rendered.encode()))), flush=True)


@contextmanager
def counting(python, path):
    launch = [python, "-X", "utf8", "-u", str(Path("integration") / Path(__file__).name),
              "count", "--tokenizer-dir", str(path)]
    with subprocess.Popen(launch, cwd=ROOT, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True,
                          encoding="utf8") as proc:
        def count(messages):
            proc.stdin.write(encode(messages).decode() + "\n")
            proc.stdin.flush()
            return json.loads(proc.stdout.readline())
        try:
            yield count
        finally:
            proc.stdin.close()
            proc.wait(timeout=10)


def wire_request(request, item, system, mode):
    assert request["model"] == LOCAL_ALIAS and request["max_tokens"] == OUTPUT_LIMIT
    assert request["stream"] is False and request["temperature"] == 0
    assert request["response_format"]["json_schema"]["name"] == "document_feedback"
    messages = request["messages"]
    assert messages[0] == system and messages[-1]["role"] == "user"
    task = json.loads(messages[-1]["content"])
    assert task["goal"] == item["goal"] and task["mode"] == mode
    assert [(c["handle"], c["title"], c["kind"], c["version"]) for c in task["candidates"]] == [
        (f"h{i}", title, "material", 1) for i, (title, _) in enumerate(item["documents"], 1)]
    docs = {tuple(doc) for doc in item["documents"]}
    found = []
    for message in reversed(messages[1:-1]):
        if message["role"] != "user":
            break
        try:
            src = json.loads(message["content"])
        except ValueError:
            break
        if not isinstance(src, dict) or src.get("source_scope") != "current":
            break
        assert (src["title"], src["content"]) in docs
        found.append(src["citation_index"])
    assert found == list(range(len(found), 0, -1))
    return dict(model=MODEL, messages=messages, max_tokens=OUTPUT_LIMIT, temperature=0, stream=False,
                thinking={"type": "disabled"}, response_format={"type": "json_object"})


class Relay:
    """Keep the exact Go request and exact Flash request/receipt as separate records."""
    def __init__(self, root, native, key, count, system, mock=False):
        self.root, self.native, self.key = root, native, key
        self.count, self.system, self.mock = count, system, mock
        self.scope = None
        self.calls = []
        self.counts = Counter()
        self.fault = None

    @contextmanager
    def bound(self, arm, item):
        assert self.scope is None
        self.scope = (arm, item)
        try:
            yield
        finally:
            self.scope = None

    def forward_chat(self, payload, ident):
        if self.fault:
            raise RuntimeError(self.fault)
        assert self.scope is not None and ident.isdecimal()
        arm, task = self.scope
        case = task["id"]
        mode = ARMS.get(arm, "feedback")
        cloud = wire_request(json.loads(payload), task, self.system, mode)
        metered = self.count(cloud["messages"])
        tokens = metered["tokens"]
        assert type(tokens) is int and 0 < tokens <= INPUT_LIMIT - TEMPLATE_ALLOWANCE
        assert self.counts[arm] < MAX_CALLS[arm]
        seen = sum(r["arm"] == arm and r["case"] == case for r in self.calls)
        limit = 1 if arm == "B0" else 2 if arm.startswith("C-") else 3
        assert seen < limit
        assert not any(r["arm"] == arm and r["case"] == case and r["invocation"] == ident for r in self.calls)
        name = self.root / "calls" / arm / case / str(seen + 1)
        name.parent.mkdir(parents=True, exist_ok=True)
        row = dict(mode="flash" if not self.mock else "deterministic-offline", arm=arm, case=case,
                   invocation=ident, request_utf8=payload.decode(), request_sha256=sha(payload),
                   cloud_request=cloud, cloud_request_sha256=sha(encode(cloud)),
                   input_tokens_local=tokens, reserved_input_tokens=tokens+TEMPLATE_ALLOWANCE,
                   template_sha256=metered["template_sha256"])
        with name.with_suffix(".intent.json").open("x", encoding="utf8") as output:
            json.dump(row, output, ensure_ascii=False)
            output.flush()
            os.fsync(output.fileno())
        self.counts[arm] += 1
        self.calls.append(row)
        reply = mock_reply(cloud, task, tokens) if self.mock else call(self.key, "/chat/completions", cloud)
        state, _ = classify(reply)
        row.update(cloud_receipt=reply, cloud_state=state)
        if state in FAIL_STOP_STATES:
            persist(name.with_suffix(".receipt.json"), row)
            raise RuntimeError(f"Flash {state}; observed receipt archived")
        response = reply["response"]
        usage = response.get("usage")
        if (not isinstance(usage, dict) or type(usage.get("prompt_tokens")) is not int
                or type(usage.get("completion_tokens")) is not int
                or not 0 < usage["prompt_tokens"] <= row["reserved_input_tokens"]
                or not 0 <= usage["completion_tokens"] <= OUTPUT_LIMIT):
            persist(name.with_suffix(".receipt.json"), row)
            raise RuntimeError("Flash usage is missing or outside the approved budget")
        # The local contract's count is native llama.cpp/Qwen. Provider usage is
        # intentionally carried only in the actual Flash receipt, never relabelled.
        adapted = dict(response, model=LOCAL_ALIAS)
        adapted.pop("usage", None)
        body = encode(adapted)
        row.update(status=200, response_utf8=body.decode(), provider_usage=usage)
        persist(name.with_suffix(".receipt.json"), row)
        return 200, body

    @contextmanager
    def serve(self):
        relay = self
        class Handler(BaseHTTPRequestHandler):
            def transfer(self):
                try:
                    size = int(self.headers.get("Content-Length", "0"))
                    if not 0 <= size <= 1 << 20:
                        return self.send_error(413)
                    payload = self.rfile.read(size) if self.command == "POST" else None
                    if self.path == CHAT and payload is not None:
                        status, body = relay.forward_chat(payload, self.headers.get("X-AEGIS-Invocation-ID", ""))
                    elif self.path in ("/props", "/apply-template", "/tokenize"):
                        req = urllib.request.Request(relay.native[:-len(CHAT)]+self.path, data=payload,
                                                     headers={"Content-Type": "application/json"})
                        with LOOPBACK.open(req, timeout=15) as response:
                            status, body = response.status, response.read()
                    else:
                        return self.send_error(404)
                except Exception as exc:
                    relay.fault = str(exc) if isinstance(exc, RuntimeError) else type(exc).__name__
                    status, body = 502, b'{"error":"relay stopped"}'
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                try:
                    self.wfile.write(body)
                except (BrokenPipeError, ConnectionResetError):
                    pass
            do_GET = do_POST = transfer

            def log_message(self, *_):
                pass

        with HTTPServer(("127.0.0.1", 0), Handler) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                yield f"http://127.0.0.1:{server.server_port}{CHAT}"
            finally:
                server.shutdown()
                thread.join()


def mock_reply(cloud, task, tokens):
    """Offline integration control. Never enters a live outcome or score directory."""
    projection = json.loads(cloud["messages"][-1]["content"])
    available = projection["available_actions"]
    already = {c["handle"] for c in projection["candidates"] if c["read"]}
    next_handle = {"paired-amber": "h4", "paired-jade": "h3"}.get(task["id"])
    if "read" in available and next_handle and "h2" not in already:
        action = dict(action="read", handles=["h2"])
    elif "read" in available and next_handle and next_handle not in already:
        action = dict(action="read", handles=[next_handle])
    else:
        action = dict(action="finish", result=dict(status="insufficient_sources",
                      summary="The supplied sources do not establish an answer.", citations=[]))
    body = dict(model=MODEL, choices=[dict(finish_reason="stop", message=dict(content=encode(action).decode()))],
                usage=dict(prompt_tokens=tokens+22, completion_tokens=20))
    return dict(http=200, response=body, response_utf8=encode(body).decode(), elapsed_ms=0)


def run_turn(api, p, turn, relay, offset):
    from document_feedback import record
    step = record(api, p, turn, relay.calls, offset)
    if relay.fault:
        raise RuntimeError(relay.fault)
    wire = step["wire"]
    if wire:
        assert wire["cloud_request"]["messages"] == step["ledger"]["effective_messages"]
        assert wire["invocation"] == str(turn["invocation_id"])
    return step


def read_steps(api, p, cid, relay, records, first, packed=False):
    from document_feedback import advance, result, stepdata
    from http_fixture import must

    route = f"{p}/conversations/{cid}"
    summaries = []
    for index in (1, 2):
        previous = result(records[-1])
        if previous.get("action") not in ("search", "read"):
            break
        v = None
        if packed:
            summary = must(api, "editor", "POST", route+"/history-summaries",
                           dict(request_key=f"summary-{index}", through_seq=index*2), 201)
            assert len(summary["parents"]) == index
            summaries.append(summary)
            v = summary["version"]
        offset = len(relay.calls)
        turn = advance(api, p, cid, f"step-{index}", v)
        step = run_turn(api, p, turn, relay, offset)
        data = stepdata(step)
        assert data["tool_result"]["call_id"] == f"t{index}"
        assert data["tool_result"]["request"]["action"] == previous["action"]
        records.append(step)
    final = must(api, "editor", "GET", route)
    assert final["id"] == first["id"]
    return dict(records=records, conversation=final, history_summaries=summaries)


def exercise(args, tmp, dsn, sql, relay, endpoint, tasks, seal):
    from acceptance import service
    from core_c1_joint import pin
    from core_c1_tokenizer import write_contract
    from core_c31 import freeze, manifest, project
    from document_feedback import begin, result
    from http_fixture import Client, must
    from migration_core_c1 import restored_env
    from migration_v4 import blob_backup
    from research_acceptance import environment

    binary, env, tokens = environment(tmp, dsn)
    config = write_contract(tmp/"capacity.json", endpoint, args.server, args.model, reserve=OUTPUT_LIMIT)
    blobs = tmp/"blobs"
    blobs.mkdir(mode=0o700)
    env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID=LOCAL_ALIAS,
               AEGIS_MODEL_CAPACITY_FILE=str(config), AEGIS_BLOB_DIR=str(blobs))
    counter_meta = {k: v for k, v in read(config).items() if k != "model_path"}
    write(args.out/"session.json", dict(seal=seal, limits=MAX_CALLS, paid=not args.offline,
          local_go_counter=counter_meta, upstream_model=MODEL, input_local_reserve=TEMPLATE_ALLOWANCE,
          bound_input=INPUT_LIMIT, bound_output=OUTPUT_LIMIT))
    checkpoints = {}
    with service(binary, env) as origin:
        api = Client(origin, tokens)
        typed = Client(origin.replace("/v1/projects", "/v2/projects"), tokens)
        for item in tasks:
            case = item["id"]
            p = project(api, f"Ordinary holdout {case}")
            m = manifest(api, p, "ordinary-feedback", "document-feedback")
            pins = []
            for i, (title, text) in enumerate(item["documents"], 1):
                mid = must(api, "editor", "POST", p+"/materials", dict(name=title, body=text), 201)["id"]
                pins.append(pin("material", mid, f"source-{i}", text.encode()))
            full = freeze(typed, p, pins)
            initial = freeze(typed, p, [pins[i-1] for i in item["initial"]])
            for arm, mode in ARMS.items():
                with relay.bound(arm, item):
                    offset = len(relay.calls)
                    first = begin(api, p, m, initial, full, arm.lower(), mode, task=item["goal"])
                    step = run_turn(api, p, first, relay, offset)
                    route = f"{p}/conversations/{first['id']}"
                    if arm == "B1" and case in PAIRS:
                        action = result(step)
                        if (action.get("action") == "read" and "h2" in action.get("handles", [])
                                and set(action["handles"]) <= {"h1", "h2"}):
                            frozen = must(api, "editor", "GET", route)
                            copy = tmp/("checkpoint-"+case)
                            backup = blob_backup.backup(dsn, blobs, copy)
                            checkpoints[case] = (p, first, step, frozen, copy)
                            write(args.out/"checkpoints"/f"{case}.json",
                                  dict(state="ready", checkpoint=frozen, first=step, objects=len(backup["objects"])))
                        else:
                            write(args.out/"checkpoints"/f"{case}.json",
                                  dict(state="unavailable", reason="B1 did not request just the latest review",
                                       first=step))
                    row = read_steps(api, p, first["id"], relay, [step], first)
                    persist(args.out/"cases"/arm/f"{case}.json.gz", row)
                    print(arm, case, row["conversation"].get("status", ""), len(row["records"]), flush=True)
    public = {item["id"]: item for item in tasks}
    for case, (p, first, step, frozen, copy) in checkpoints.items():
        for arm in ("C-raw", "C-packed"):
            suffix = arm.lower().replace("-", "_") + "_" + case.replace("-", "_")
            restored = restored_env(tmp, suffix, env, copy, sql)
            with service(binary, restored) as origin, relay.bound(arm, public[case]):
                api = Client(origin, tokens)
                assert must(api, "editor", "GET", f"{p}/conversations/{first['id']}") == frozen
                row = read_steps(api, p, first["id"], relay, [step], first, packed=arm == "C-packed")
                persist(args.out/"cases"/arm/f"{case}.json.gz", row)
                print(arm, case, len(row["records"])-1, flush=True)
    write(args.out/"counts.json", dict(arms=dict(relay.counts), total=len(relay.calls)))


def evaluate(root, destination):
    session = read(root/"session.json")
    assert verify() == session["seal"]
    public = {r["id"]: r for r in read(SEALED/"public.json")}
    gold = read(SEALED/"gold.json")
    metrics = {}
    for path in sorted((root/"cases").glob("*")):
        metrics[path.name] = []
        for f in sorted(path.glob("*.json.gz")):
            case = f.name.removesuffix(".json.gz")
            sample = read(f)
            rated = score_one(public[case], gold[case], sample)
            rated.update(actual_sources=current_sources(sample["records"][-1]), flash_calls=[])
            rated["tokens"] = dict(prompt_tokens=0, completion_tokens=0)
            for record in sample["records"]:
                wire = record["wire"]
                if wire is None or wire["arm"] != path.name:
                    continue
                for field in rated["tokens"]:
                    rated["tokens"][field] += wire["provider_usage"][field]
                rated["flash_calls"].append(dict(usage=wire["provider_usage"],
                    ms=wire["cloud_receipt"]["elapsed_ms"], ordinal=wire["invocation"],
                    request_sha256=wire["cloud_request_sha256"],
                    actual_sources=current_sources(record),
                    action=(record["ledger"].get("provider_outcome", {}).get("draft") or {}).get("action"),
                    receipt=json.loads(record["ledger"]["effective_messages"][-1]["content"]).get("tool_result")))
            metrics[path.name].append(rated)
    calls = [read(p) for p in sorted((root/"calls").glob("*/*/*.receipt.json"))]
    assert len(calls) == read(root/"counts.json")["total"]
    assert all(sha(encode(row["cloud_request"])) == row["cloud_request_sha256"] and
               sha(row["request_utf8"].encode()) == row["request_sha256"] for row in calls)
    intents = sorted((root/"calls").glob("*/*/*.intent.json"))
    assert len(intents) == len(calls)
    for path in intents:
        intent = read(path)
        receipt = read(path.with_name(path.name.replace(".intent.json",".receipt.json")))
        assert all(receipt[key] == value for key,value in intent.items())
        assert json.loads(receipt["cloud_receipt"]["response_utf8"]) == receipt["cloud_receipt"]["response"]
    counts = Counter(row["arm"] for row in calls)
    assert all(n <= MAX_CALLS[arm] for arm, n in counts.items())
    usage = {field: sum(row["provider_usage"].get(field, 0) for row in calls)
             for field in ("prompt_tokens", "completion_tokens", "prompt_cache_hit_tokens", "prompt_cache_miss_tokens")}
    price = (usage["prompt_tokens"]*.3+usage["completion_tokens"]*1.2)/1_000_000
    aggregates = {arm: summarize(rows) for arm,rows in metrics.items()}
    write(destination, dict(metrics=metrics, aggregates=aggregates, paired=compare_checkpoints(root),
                            calls=dict(counts), tokens=usage,
                            estimated_high_peak_no_cache_usd=price, paid=session["paid"]))


def summarize(rows):
    answerable = sum(not row["no_answer_expected"] for row in rows)
    complete = sum(row["lexical_complete"] for row in rows)
    fraction = complete / answerable
    z = 1.959963984540054
    denominator = 1 + z*z / answerable
    mid = (fraction + z*z / (2*answerable)) / denominator
    half = z * math.sqrt(fraction*(1-fraction)/answerable + z*z/(4*answerable**2)) / denominator
    calls = [call for row in rows for call in row["flash_calls"]]
    latency = sorted(call["ms"] for call in calls)
    projections = [call["receipt"] for call in calls if call["receipt"]]
    return dict(cases=len(rows), answerable=answerable, complete=complete,
                wilson_95_complete=[max(0,mid-half),min(1,mid+half)],
                valid_final=sum(bool(row["status"]) for row in rows),
                required_facts=sum(row["necessary"] for row in rows),
                catalog_available=sum(row["candidate_coverage"] for row in rows),
                sent_facts=sum(row["sent_coverage"] for row in rows),
                matched_facts=sum(row["matched_facts"] for row in rows),
                cited_facts=sum(row["supported_matches"] for row in rows),
                insufficient_on_yes=sum(row["declared_insufficient"] and not row["no_answer_expected"]
                                        for row in rows),
                insufficient_on_full=sum(row["declared_insufficient"] and 0<row["necessary"]==row["sent_coverage"]
                                         for row in rows),
                no_answer=sum(row["no_answer_expected"] for row in rows),
                correct_abstention=sum(row["declared_insufficient"] and row["no_answer_expected"] for row in rows),
                unsupported_completion=sum(row["status"] in ("complete","conflicting_sources")
                                           and (row["no_answer_expected"] or row["sent_coverage"]<row["necessary"])
                                           for row in rows),
                tools=sum(item["tool_calls"] for item in projections),
                no_new_information=sum(item["status"]=="no_new_information" for item in projections),
                model_calls=len(calls),
                input_tokens=sum(row["tokens"]["prompt_tokens"] for row in rows),
                output_tokens=sum(row["tokens"]["completion_tokens"] for row in rows),
                median_ms=median(latency) if latency else None,
                p95_ms=latency[math.ceil(len(latency)*.95)-1] if latency else None)


def compare_checkpoints(root):
    comparisons = {}
    for case in PAIRS:
        checkpoint = read(root/"checkpoints"/f"{case}.json")
        if checkpoint["state"] != "ready":
            comparisons[case] = {"state": checkpoint["state"], "reason": checkpoint["reason"]}
            continue
        after = [read(root/"cases"/arm/f"{case}.json.gz")["records"] for arm in ("C-raw","C-packed")]
        assert after[0][0] == after[1][0] == checkpoint["first"]
        steps = []
        for raw, packed in zip(after[0][1:], after[1][1:]):
            pair = (raw, packed)
            observed = [json.loads(r["ledger"]["effective_messages"][-1]["content"]).get("tool_result")
                        for r in pair]
            steps.append(dict(same_tool_result=observed[0]==observed[1],
                same_source_refs=raw["ledger"]["source_refs"]==packed["ledger"]["source_refs"],
                input_tokens=[r["wire"]["provider_usage"]["prompt_tokens"] if r["wire"] else None for r in pair]))
        comparisons[case] = dict(state="restored", shared_wire_sha256=after[0][0]["wire"]["cloud_request_sha256"],
                                 continuation_counts=[len(records)-1 for records in after], comparison=steps)
    return comparisons


def main(args):
    from acceptance import database
    from agent_local_model import local_server

    seal = verify()
    tasks = read(SEALED/"public.json")
    assert len(tasks) == 8 and len({r["id"] for r in tasks}) == 8
    pinned = read(ARCHIVE/"holdout"/"paired-jade-feedback.json.gz")["records"][0]
    request = json.loads(pinned["wire"]["request_utf8"])
    assert request["messages"] == pinned["ledger"]["effective_messages"]
    assert sha(pinned["wire"]["request_utf8"].encode()) == pinned["ledger"]["wire_request_sha256"]
    key = ""
    if not args.offline:
        key = sys.stdin.readline().strip() if args.key_stdin else os.environ.pop("DEEPSEEK_API_KEY", "").strip()
        if not key.startswith("sk-") or len(key) < 20 or any(c.isspace() for c in key):
            raise SystemExit("A valid credential must be supplied privately before a live run.")
    args.out.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="aegis-flash-bc-") as name:
        tmp = Path(name)
        with database(tmp) as (dsn, sql, _), local_server(args.server.resolve(), args.model.resolve()) as native:
            with counting(args.python, args.tokenizer_dir) as count:
                relay = Relay(args.out, native, key, count, request["messages"][0], mock=args.offline)
                with relay.serve() as endpoint:
                    exercise(args, tmp, dsn, sql, relay, endpoint, tasks, seal)
    evaluate(args.out, args.out/"metrics.json")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode", choices=("count", "run", "score"))
    for flag in ("server", "model", "out", "tokenizer-dir"):
        p.add_argument("--"+flag, type=Path)
    p.add_argument("--python", default=sys.executable)
    p.add_argument("--offline", action="store_true")
    p.add_argument("--key-stdin", action="store_true")
    args = p.parse_args()
    if not __debug__:
        p.error("The evidence runner requires assertions enabled.")
    if args.mode == "count" and args.tokenizer_dir:
        count_loop(args.tokenizer_dir)
    elif args.mode == "run" and all((args.out, args.tokenizer_dir, args.server, args.model)):
        main(args)
    elif args.mode == "score" and args.out:
        evaluate(args.out, args.out/"metrics.json")
    else:
        p.error("Missing inputs for the selected mode.")
