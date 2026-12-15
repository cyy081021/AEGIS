"""Verify the platform Token window and Token-triggered history excerpt on a new research-step conversation.

The fixture uses a deterministic local tokenizer (one token per Unicode scalar),
a loopback mock model and a disposable PostgreSQL cluster. No external model is called.
Run from the repository root on Linux/WSL as a normal user:

    python3 -B integration/context_research_window.py --binary /path/to/aegis --out /tmp/research-window
"""
import argparse
import hashlib
import json
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
from threading import Thread

from acceptance import database
from agent_v040 import permission
from core_a_fixtures import grant_scheduler
from core_c1_joint import pin
from core_c3_run import wait
from core_r1_faults import Service
from http_fixture import Client, must
from research_acceptance import environment, prepare
from runtime_v030 import grant

WINDOW = 131072
NATIVE = 180000
RESERVE = 512
MARGIN = 64
PROFILE_BYTES = 240000
MODEL = "research-window-fixture"
TEMPLATE = "Deterministic research token test template"
SOURCE = "Research fixture source: the recorded value is 7."
ANSWER = json.dumps({
    "schema_version": 1, "kind": "finish", "thought": "done",
    "summary": "supported: the fixture value is 7; unknown: none", "citations": [1],
}, ensure_ascii=False, separators=(",", ":"))


def sha(value):
    raw = value.encode() if isinstance(value, str) else value
    return hashlib.sha256(raw).hexdigest()


def render(messages):
    # One token per Unicode scalar in the rendered prompt, so the token count
    # and the UTF-8 length are independently known by this test fixture.
    return json.dumps(messages, ensure_ascii=False, separators=(",", ":"))


@contextmanager
def provider(tmp):
    model_file = tmp / "research-window.fixture"
    model_file.write_text("Local capacity fixture", encoding="utf-8")
    config = tmp / "model-capacity.json"
    config.write_text(json.dumps({
        "version": "llama.cpp-text-chat@1", "model": MODEL, "model_path": str(model_file),
        "model_sha256": sha(model_file.read_text()), "template_sha256": sha(TEMPLATE),
        "build_info": MODEL, "context_window": NATIVE, "output_reserve": RESERVE, "safety_margin": MARGIN,
    }), encoding="utf-8")
    dispatched, rendered = [], []

    class Receiver(BaseHTTPRequestHandler):
        def reply(self, value):
            raw = json.dumps(value).encode()
            self.send_response(200)
            self.send_header("Content-Length", str(len(raw)))
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(raw)

        def log_message(self, *_):
            pass

        def do_GET(self):
            if self.path != "/props":
                return self.send_error(404)
            self.reply({"model_alias": MODEL, "model_path": str(model_file),
                        "build_info": MODEL, "chat_template": TEMPLATE,
                        "default_generation_settings": {"n_ctx": NATIVE}})

        def do_POST(self):
            raw = self.rfile.read(int(self.headers["Content-Length"]))
            body = json.loads(raw)
            if self.path == "/apply-template":
                prompt = render(body["messages"])
                rendered.append({"tokens": len(prompt), "bytes": len(prompt.encode())})
                return self.reply({"prompt": prompt})
            if self.path == "/tokenize":
                return self.reply({"tokens": list(map(ord, body["content"]))})
            if self.path != "/v1/chat/completions":
                return self.send_error(404)
            dispatched.append({"messages": body["messages"], "sha256": sha(raw.decode())})
            self.reply({"model": MODEL, "usage": {"prompt_tokens": len(render(body["messages"]))},
                        "choices": [{"finish_reason": "stop", "message": {"content": ANSWER}}]})

    with ThreadingHTTPServer(("127.0.0.1", 0), Receiver) as server:
        worker = Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield dispatched, rendered, {
                "AEGIS_MODEL_CAPACITY_FILE": str(config), "AEGIS_MODEL_ID": MODEL,
                "AEGIS_MODEL_ENDPOINT": f"http://127.0.0.1:{server.server_port}/v1/chat/completions",
            }
        finally:
            server.shutdown()
            worker.join()


def manifest(api, p, name):
    base = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
    base.update(provider="local", model=MODEL, budget=PROFILE_BYTES,
                goal="Verify the platform Token window and Token-triggered history excerpt on a new research step.",
                system="Read the supplied fixture, cite current sources, and return one research-step JSON object.")
    must(api, "owner", "POST", p + "/agent-configs", {"profile": name, "config": base}, 201)
    return must(api, "owner", "POST", p + "/agent-manifests", {
        "profile": name, "version": 1, "request_key": name, "contract_version": 2,
        "result_profile": "research-step",
    }, 201)


def frozen(api, p):
    material = must(api, "editor", "POST", p + "/materials",
                    {"name": "Research window fixture source", "body": SOURCE}, 201)
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    return must(typed, "editor", "POST", p + "/fixed-context-snapshots", {
        "contract_version": 2,
        "sources": [pin("material", material["id"], "research-window-source", SOURCE.encode())],
    }, 201)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=lambda x: Path(x).resolve())
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)

    def save(name, result):
        with (args.out / f"{name}.json").open("x", encoding="utf-8") as f:
            json.dump(result, f, ensure_ascii=False, indent=2)

    with TemporaryDirectory(prefix="research-window-db-", dir="/tmp") as name, \
            TemporaryDirectory(prefix="research-window-provider-", dir="/tmp") as pname:
        tmp, ptmp = Path(name), Path(pname)
        with database(tmp) as (dsn, _sql, _restart):
            with provider(ptmp) as (dispatched, _rendered, model_env):
                _binary, env, tokens = environment(tmp, dsn, args.binary)
                env = {k: v for k, v in env.items() if "API_KEY" not in k}
                env.update(model_env)
                app = Service(args.binary, env)
                api = Client(app.start(), tokens)
                try:
                    p, _, _ = prepare(api)
                    grant_scheduler(api, p)
                    grant(api, p)
                    for key in ("model.invoke@1", "words@1"):
                        permission(api, p, key, True)
                    man = manifest(api, p, "research-window")
                    snap = frozen(api, p)

                    unit = "Shared research instruction and boundary sentence. "
                    tail = "Suffix: keep the same citations and evidence discipline. " * 20
                    prefix = unit * 1400
                    prior = prefix + "Historical middle alpha." + "\n" + tail
                    current = prefix + "Current middle beta." + "\n" + tail

                    first_req = must(api, "editor", "POST", p + "/conversations", {
                        "request_key": "research-window-1",
                        "manifest": {"id": man["id"], "version": man["version"]},
                        "context_snapshot_id": snap["id"], "message": prior,
                    }, 201)
                    first = wait(api, p, first_req)
                    save("research-first", first)
                    if first["state"] != "succeeded":
                        raise AssertionError(("first research turn did not finish", first.get("state"),
                                              first.get("capacity_status")))
                    window = first["capacity"]["document_context_window"]
                    assert window["policy_version"] == 2 and window["configured_window_tokens"] == WINDOW
                    assert window["preflight_measurement"] == "exact"
                    assert window["effective_window_tokens"] == WINDOW
                    assert window["available_input_tokens"] == WINDOW - RESERVE - MARGIN
                    assert "history_view" not in first["capacity"]

                    path = f"{p}/conversations/{first_req['id']}"
                    revision = must(api, "editor", "GET", path)["revision"]
                    second_req = must(api, "editor", "POST", path + "/messages", {
                        "request_key": "research-window-2", "revision": revision,
                        "context_snapshot_id": snap["id"], "content": current,
                    }, 202)
                    second = wait(api, p, second_req)
                    save("research-second", second)
                    if second["state"] != "succeeded":
                        raise AssertionError(("second research turn did not finish", second.get("state"),
                                              second.get("capacity_status")))
                    capacity = second["capacity"]
                    assert capacity["history_view"] == "history-excerpt@1"
                    compression = capacity["document_compression"]
                    assert compression["comparable"] is True and compression["saved_tokens"] > 0
                    assert compression["after_tokens"] == capacity["input_tokens"]
                    assert any(m["role"] == "user" and m["content"].startswith('{"view":"history-excerpt@1"')
                               for m in second["effective_messages"])
                    assert capacity["document_context_window"]["policy_version"] == 2
                    assert capacity["input_tokens"] <= WINDOW - RESERVE - MARGIN

                    detail = must(api, "editor", "GET", f"{p}/invocations/{second['id']}?context_meter=1")
                    meter = detail.pop("context_meter")
                    assert detail == second
                    assert meter["configured_window_tokens"] == WINDOW
                    assert meter["effective_window_tokens"] == WINDOW
                    assert meter["compression"]["comparable"] is True
                    assert meter["compression"]["saved_tokens"] == compression["saved_tokens"]

                    huge_req = must(api, "editor", "POST", p + "/conversations", {
                        "request_key": "research-window-oversize",
                        "manifest": {"id": man["id"], "version": man["version"]},
                        "context_snapshot_id": snap["id"], "message": unit * 3000,
                    }, 201)
                    oversize = wait(api, p, huge_req)
                    save("research-window-oversize", oversize)
                    assert oversize["state"] == "input_rejected"
                    assert oversize["capacity_status"] == "budget_exceeded"
                    assert oversize["capacity"]["document_context_window"]["configured_window_tokens"] == WINDOW

                    result = {
                        "research_step_window_policy": window["policy_version"],
                        "configured_window_tokens": meter["configured_window_tokens"],
                        "effective_window_tokens": meter["effective_window_tokens"],
                        "available_input_tokens": meter["available_input_tokens"],
                        "first_input_tokens": first["capacity"]["input_tokens"],
                        "second_input_tokens": capacity["input_tokens"],
                        "oversize_preflight_tokens": oversize["capacity"]["input_tokens"],
                        "oversize_status": oversize["capacity_status"],
                        "history_view": capacity["history_view"],
                        "compression": compression,
                        "local_fixture_dispatches": len(dispatched),
                        "external_requests": 0,
                    }
                    save("checks", result)
                    print(json.dumps(result, ensure_ascii=False))
                finally:
                    app.kill()


if __name__ == "__main__":
    main()
