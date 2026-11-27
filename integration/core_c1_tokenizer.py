"""Compare exact Go admission counts with a pinned native template/tokenizer and chat usage."""
import argparse
import hashlib
import json
import os
import math
import platform
from pathlib import Path
import struct
import subprocess
import tempfile
import time
import urllib.request

from acceptance import ROOT
from agent_local_model import local_server

CHAT = "/v1/chat/completions"
BUILD = "b12681-d141011c2"
ALIAS = "aegis-synthetic"
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def sha(data):
    return hashlib.sha256(data).hexdigest()


def file_hash(path):
    with Path(path).open("rb") as src:
        return hashlib.file_digest(src, "sha256").hexdigest()


def native(endpoint, route, body=None):
    assert endpoint.endswith(CHAT)
    request = urllib.request.Request(endpoint[:-len(CHAT)] + route,
                                     None if body is None else json.dumps(body, ensure_ascii=False).encode(),
                                     headers={"Content-Type": "application/json"})
    with OPENER.open(request, timeout=60) as resp:
        return json.load(resp)


def write_contract(destination, chat_endpoint, server_path, model_path, reserve=768, margin=64, context_window=4096):
    """Create a deployment fixture only after verifying the historical binary and GGUF."""
    historic = json.loads((ROOT / "docs/benchmarks/v0.4.0/local-model.json").read_bytes())
    assert file_hash(server_path) == historic["server_sha256"]
    assert file_hash(model_path) == historic["model_sha256"]
    props = native(chat_endpoint, "/props")
    assert props["model_alias"] == ALIAS and props["build_info"] == BUILD
    assert Path(props["model_path"]).resolve() == Path(model_path).resolve()
    assert props["default_generation_settings"]["n_ctx"] == context_window
    contract = dict(version="llama.cpp-text-chat@1", model=ALIAS, model_path=str(Path(model_path).resolve()),
                    model_sha256=historic["model_sha256"], template_sha256=sha(props["chat_template"].encode()),
                    build_info=BUILD, context_window=context_window, output_reserve=reserve, safety_margin=margin)
    destination = Path(destination)
    destination.write_text(json.dumps(contract, indent=2) + "\n", encoding="utf-8")
    return destination


def tokenized(endpoint, messages):
    prompt = native(endpoint, "/apply-template", {"messages": messages})["prompt"]
    tokens = native(endpoint, "/tokenize", {"content": prompt, "parse_special": True, "add_special": True})["tokens"]
    return prompt, tokens


def cases(endpoint, available):
    def user(text):
        return [{"role": "user", "content": text}]

    inputs = {
        "plain": user("Read this line."),
        "unicode": user("已登记的自制材料。Mixed notes e\u0301 👩‍🔬 and 🗂。"),
        "escaped-json": user('The literal JSON is {"value":"a\\\\b","saved":true}.\nTab\tand quote ".'),
        "role-special-literal": user("Quoted marker <|im_start|> and <|im_end|> from a manual."),
        "history": [{"role": role, "content": content} for role, content in (
            ("system", "Draft a note."), ("user", "Record a count of two."), ("assistant", "Two."),
            ("user", "Summarize the count."))],
    }
    # Each additional ' x' is one token for the pinned tokenizer. Verify both boundaries.
    seed = user("Page")
    _, base_ids = tokenized(endpoint, seed)
    length = available - len(base_ids)
    assert length > 0
    inputs["exact-fit"] = user("Page" + " x" * length)
    inputs["one-over"] = user("Page" + " x" * (length + 1))
    return inputs


def inspect(endpoint, config_path, out, tmp):
    contract = json.loads(config_path.read_bytes())
    available = contract["context_window"] - contract["output_reserve"] - contract["safety_margin"]
    samples, go_cases = [], []
    for name, messages in cases(endpoint, available).items():
        rendered, ids = tokenized(endpoint, messages)
        if name in ("exact-fit", "one-over"):
            assert len(ids) == available + int(name == "one-over")
        ids_hash = sha(b"".join(struct.pack(">I", n) for n in ids))
        go_cases.append(dict(Name=name, Messages=messages, Count=len(ids), Rendered=sha(rendered.encode()),
                             IDs=ids_hash, Over=len(ids) > available))
        samples.append(dict(name=name, messages=messages, rendered_prompt=rendered, native_token_ids=ids))
    reports_path = tmp / "go-reports.json"
    plan_path = tmp / "go-cases.json"
    plan_path.write_text(json.dumps(dict(Endpoint=endpoint, Model=ALIAS, Config=str(config_path),
                                         ReportPath=str(reports_path), BenchPath=str(tmp / 'native-bench.json'), Cases=go_cases),
                                    ensure_ascii=False, separators=(",", ":")), encoding="utf-8")
    proc = subprocess.run(["go", "test", "-count=1", "-run", "^TestLocalNativeCounter$", "-v", "./internal/modelcapacity"],
                          env=dict(os.environ, AEGIS_C1_LIVE_CASES=str(plan_path)),
                          cwd=ROOT, capture_output=True, text=True, check=True)
    measured = json.loads(reports_path.read_bytes())
    for item in samples:
        report = measured[item["name"]]
        item["go"] = report
        if report["remaining_tokens"] < 0:
            item["chat_requests"] = 0
            continue
        body = dict(model=ALIAS, messages=item["messages"], max_tokens=contract["output_reserve"], temperature=0,
                    response_format={"type": "json_schema", "json_schema": {
                        "name": "tokenizer_probe", "strict": True, "schema": {"type": "object",
                        "properties": {"value": {"type": "integer", "enum": [1]}},
                        "required": ["value"], "additionalProperties": False}}})
        start = time.perf_counter()
        result = native(endpoint, CHAT, body)
        item.update(chat_requests=1, usage=result["usage"], finish_reason=result["choices"][0]["finish_reason"],
                    elapsed_s=time.perf_counter() - start)
        assert item["usage"]["prompt_tokens"] == report["input_tokens"]
    small_conf = tmp / "small-contract.json"
    small_conf.write_text(json.dumps(dict(contract, output_reserve=1)), encoding="utf-8")
    single_path = tmp / "single-plan.json"
    single_result = tmp / "single-go-report.json"
    single_path.write_text(json.dumps(dict(Endpoint=endpoint, Model=ALIAS, Config=str(small_conf),
                                           ReportPath=str(single_result), Cases=[go_cases[0]]),
                                      ensure_ascii=False, separators=(",", ":")), encoding="utf-8")
    subprocess.run(["go", "test", "-count=1", "-run", "^TestLocalNativeCounter$", "./internal/modelcapacity"], cwd=ROOT,
                   env=dict(os.environ, AEGIS_C1_LIVE_CASES=str(single_path)), check=True)
    tiny = json.loads(single_result.read_bytes())["plain"]
    result = native(endpoint, CHAT, dict(model=ALIAS, messages=samples[0]["messages"], temperature=0, max_tokens=1))
    assert tiny["output_reserve"] == 1 and result["usage"]["prompt_tokens"] == tiny["input_tokens"]
    assert result["usage"]["completion_tokens"] <= 1
    tiny_case = dict(go=tiny, usage=result["usage"], finish_reason=result["choices"][0]["finish_reason"])
    bench = json.loads((tmp / "native-bench.json").read_bytes())
    bench.update(go_version=subprocess.check_output(["go", "version"],text=True).strip(), os=platform.platform(),
                 scope="sequential local counter, four fixed history messages, complete warm calls; HTTP route time to response headers",
                 statistics="nearest-rank percentiles; throughput = calls / cumulative measured latency")
    for key in ("total_us", "props_us", "apply_template_us", "tokenize_us", "heap_allocated_bytes", "heap_live_bytes_at_return"):
        values = sorted(row[key] for row in bench["trials"])
        bench[key] = {f"p{p}": values[math.ceil(p * len(values) / 100) - 1] for p in (50,95,99)}
    bench["calls_per_second"] = len(bench["trials"]) * 1_000_000 / sum(row["total_us"] for row in bench["trials"])
    out.parent.mkdir(parents=True, exist_ok=True)
    clean_contract = {k: v for k, v in contract.items() if k != "model_path"}
    out.write_text(json.dumps(dict(contract=clean_contract, go_output=proc.stdout, samples=samples, tiny_output=tiny_case, benchmark=bench),
                              ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"PASS {len(samples)} native token traces; six normal chat receipts, one-token output reserve, exact fit and one-token overflow")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    for key in ("server", "model", "out"):
        parser.add_argument("--" + key, type=Path, required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(dir="/tmp") as folder, local_server(args.server.resolve(), args.model.resolve()) as chat:
        tmp = Path(folder)
        conf = write_contract(tmp / "deployment.json", chat, args.server, args.model)
        inspect(chat, conf, args.out, tmp)
