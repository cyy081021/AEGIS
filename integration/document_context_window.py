"""Verify document context budgets and historic receipts over HTTP and PostgreSQL."""
import argparse
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
from threading import Thread

from acceptance import database
from agent_v040 import permission
from core_c1_joint import pin
from core_r1_faults import Service
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, seed, start, wait
from research_acceptance import environment, prepare
from review_history_capacity import sha

WINDOW = 131072
NATIVE = 180000
RESERVE = 512
MARGIN = 64
PROFILE_BYTES = 240000
MODEL = "document-window-fixture"
TEMPLATE = "Deterministic ordinary document test template"
OLD_FACT = "Edition 1. The meeting room holds 48 seats."
NEW_FACT = "Edition 2 supersedes Edition 1. The room holds 36 seats. The evening schedule is not settled."
ANSWER = {
    "status": "partial",
    "summary": "Edition 2 revises capacity from 48 to 36 seats. The evening schedule remains unsettled.",
    "citations": [1, 2],
}


def render(messages):
    # This test tokenizer uses exactly one token per Unicode scalar in its
    # rendered prompt, so token count and UTF-8 length are independently known.
    return json.dumps(messages, ensure_ascii=False, separators=(",", ":"))


@contextmanager
def provider(tmp):
    model_file = tmp / "document-window.fixture"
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
                rendered.append({"tokens":len(prompt), "bytes":len(prompt.encode()),
                                 "compact":any(m["content"].startswith('{"view":"review-history@1"')
                                               for m in body["messages"])})
                return self.reply({"prompt": prompt})
            if self.path == "/tokenize":
                return self.reply({"tokens": list(map(ord, body["content"]))})
            if self.path != "/v1/chat/completions":
                return self.send_error(404)
            dispatched.append({"messages": body["messages"], "sha256": sha(raw.decode())})
            self.reply({"model": MODEL, "usage": {"prompt_tokens": len(render(body["messages"]))},
                        "choices": [{"finish_reason": "stop", "message": {"content": json.dumps(ANSWER)}}]})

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


def manifest(api, p, name, byte_limit):
    base = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
    base.update(provider="local", model=MODEL, budget=byte_limit)
    must(api, "owner", "POST", p + "/agent-configs", {"profile": name, "config": base}, 201)
    return must(api, "owner", "POST", p + "/agent-manifests", {
        "profile": name, "version": 1, "request_key": name, "contract_version": 2,
        "result_profile": "document-review",
    }, 201)


def frozen(api, p, chapters):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    pins = []
    for i, (title, body) in enumerate(chapters, 1):
        doc = must(api, "editor", "POST", p + "/materials", {"name": title, "body": body}, 201)
        pins.append(pin("material", doc["id"], f"chapter-{i}", body.encode()))
    return must(typed, "editor", "POST", p + "/fixed-context-snapshots", {
        "contract_version": 2, "sources": pins,
    }, 201)


def append(api, p, conversation, snap, key, text):
    path = f"{p}/conversations/{conversation['id']}"
    revision = must(api, "editor", "GET", path)["revision"]
    return must(api, "editor", "POST", path + "/messages", {
        "request_key": key, "revision": revision, "context_snapshot_id": snap["id"], "content": text,
    }, 202)


def exercise(tmp, old, new, dsn, dispatched, rendered, modelenv, save):
    _, env, tokens = environment(tmp, dsn, old)
    env = {k: v for k, v in env.items() if "API_KEY" not in k and k != "AEGIS_CLOUD_PROVIDER_FILE"}
    env.update(modelenv)
    old_service = Service(old, env)
    api = Client(old_service.start(), tokens)
    question = "Compare the published room capacities and identify what remains unsettled."
    try:
        p, _, _ = prepare(api)
        for key in ("model.invoke@1", "words@1"):
            permission(api, p, key, True)
        wide = manifest(api, p, "document-wide", PROFILE_BYTES)
        narrow = manifest(api, p, "document-narrow", 24000)
        filler = "\n大厅说明：入口与会议室相邻。\n" * 410
        chapters = [("Edition 1", OLD_FACT + filler), ("Edition 2", NEW_FACT + filler)]
        snap = frozen(api, p, chapters)
        legacy, _ = start(api, p, wide, snap, "before-update", question)
        receipt = wait(api, p, legacy)
        save("legacy-original", receipt)
        assert receipt["state"] == "succeeded"
        assert "document_context_window" not in receipt["capacity"]
    finally:
        old_service.kill()

    current = Service(new, env)
    api = Client(current.start(), tokens)
    try:
        assert must(api, "editor", "GET", f"{p}/invocations/{receipt['id']}") == receipt
        legacy_meter = read_meter(api, p, receipt, save, "legacy")
        assert "configured_window_tokens" not in legacy_meter
        assert legacy_meter["effective_window_tokens"] == NATIVE
        legacy_next = wait(api, p, append(api, p, legacy, snap, "legacy-followup", question + " Use the saved versions."))
        save("legacy-followup", legacy_next)
        assert legacy_next["state"] == "succeeded"
        assert "document_context_window" not in legacy_next["capacity"]

        fresh, _ = start(api, p, wide, snap, "new-default", question)
        good = wait(api, p, fresh)
        save("new-ordinary", good)
        assert good["state"] == "succeeded"
        assert good["wire_request_sha256"] == dispatched[-1]["sha256"]
        assert good["effective_messages"] == dispatched[-1]["messages"]
        fixed = [json.loads(m["content"]) for m in good["effective_messages"]
                 if m["content"].startswith('{"source_scope":"current"')]
        assert [(v["citation_index"], v["content"]) for v in fixed] == [
            (1, chapters[0][1]), (2, chapters[1][1])]
        assert json.loads(good["raw_result"])["choices"][0]["message"]["content"] == json.dumps(ANSWER)
        cap = good["capacity"]
        assert cap["input_tokens"] == good["provider_prompt_tokens"] == len(render(good["effective_messages"]))
        assert cap["context_window"] == NATIVE
        window = cap["document_context_window"]
        assert window == {"policy_version": 2, "configured_window_tokens": WINDOW,
                          "preflight_measurement": "exact", "effective_window_tokens": WINDOW,
                          "available_input_tokens": WINDOW - RESERVE - MARGIN,
                          "message_bytes": len(good["effective_messages_utf8"].encode()),
                          "profile_byte_limit": PROFILE_BYTES}
        meter = read_meter(api, p, good, save, "ordinary")
        assert meter["deployment_window_tokens"] == NATIVE
        assert meter["configured_window_tokens"] == meter["effective_window_tokens"] == WINDOW
        assert meter["available_input_tokens"] == WINDOW - RESERVE - MARGIN
        assert meter["input_tokens"] == meter["reported_input_tokens"] == cap["input_tokens"]
        assert meter["remaining_input_tokens"] == WINDOW - RESERVE - MARGIN - cap["input_tokens"]

        calls = len(dispatched)
        byte_turn, _ = start(api, p, narrow, snap, "new-byte-refused", question)
        byte_reject = wait(api, p, byte_turn)
        save("byte-rejected", byte_reject)
        assert byte_reject["state"] == "input_rejected"
        assert byte_reject["capacity_status"] == "profile_byte_limit"
        assert "input_tokens" not in byte_reject["capacity"]
        assert byte_reject["capacity"]["document_context_window"]["preflight_measurement"] == "unknown"
        meter = read_meter(api, p, byte_reject, save, "byte-rejected")
        assert meter["preflight_measurement"] == "unknown"
        assert not {"input_tokens", "reported_input_tokens", "remaining_input_tokens"} & meter.keys()
        assert len(dispatched) == calls

        # More than the configured token window, yet beneath the independent
        # UTF-8 cap and the larger window reported by the tokenizer fixture.
        appendix = "Meeting notes and room booking instructions. " * 480
        large = frozen(api, p, [(f"Appendix {i}", appendix) for i in range(7)])
        token_turn, _ = start(api, p, wide, large, "new-token-refused", question)
        token_reject = wait(api, p, token_turn)
        save("token-rejected", token_reject)
        assert token_reject["state"] == "input_rejected"
        assert token_reject["capacity_status"] == "budget_exceeded"
        tok_cap = token_reject["capacity"]
        tok_window = tok_cap["document_context_window"]
        assert tok_window["effective_window_tokens"] == WINDOW
        assert tok_window["available_input_tokens"] < tok_cap["input_tokens"] < tok_cap["available_input_tokens"]
        assert tok_window["message_bytes"] < PROFILE_BYTES
        meter = read_meter(api, p, token_reject, save, "token-rejected")
        assert meter["remaining_input_tokens"] == tok_window["available_input_tokens"] - tok_cap["input_tokens"] < 0
        assert "reported_input_tokens" not in meter
        assert len(dispatched) == calls
    finally:
        current.kill()

    restarted = Service(new, env)
    api = Client(restarted.start(), tokens)
    try:
        followup = wait(api, p, append(api, p, fresh, snap, "new-followup", "Check both editions again."))
        save("new-followup", followup)
        assert followup["state"] == "succeeded"
        follow_window = followup["capacity"]["document_context_window"]
        assert follow_window["policy_version"] == window["policy_version"]
        assert follow_window["configured_window_tokens"] == window["configured_window_tokens"]
        assert len(dispatched) == calls + 1
        # An explicit historical summary already stores both native reports.
        # Confirm that the meter shows their real delta, including growth.
        path = f"{p}/conversations/{fresh['id']}"
        summary = must(api, "editor", "POST", path + "/history-summaries",
                       {"request_key":"summary-meter", "through_seq":4}, 201)
        revision = must(api, "editor", "GET", path)["revision"]
        submitted = must(api, "editor", "POST", path + "/messages", {
            "request_key":"with-summary", "revision":revision, "context_snapshot_id":snap["id"],
            "content":"Compare the editions once more.", "history_summary_version":summary["version"]}, 202)
        explicit = wait(api, p, submitted)
        save("summary-receipt", explicit)
        assert explicit["state"] == "succeeded"
        comparison = explicit["history_compression"]
        measured = read_meter(api, p, explicit, save, "summary")["compression"]
        before = comparison["before"]["native"]["input_tokens"]
        after = comparison["after"]["native"]["input_tokens"]
        assert measured == {"before_tokens":before,"after_tokens":after,"saved_tokens":before-after,"comparable":True}

        # A repeated heading in a long meeting-room brief. Neither the test
        # driver nor the user requests a particular compressed representation.
        intro = "Meeting rooms follow the published schedule. " * 1160
        first_text = intro + "Compare the two editions."
        next_text = intro + "What remains uncertain?"
        prior_calls = len(dispatched)
        long_doc, _ = start(api,p,wide,snap,"long-document",first_text)
        initial = wait(api,p,long_doc)
        save("long-original", initial)
        assert initial["state"] == "succeeded"
        final = wait(api,p,append(api,p,long_doc,snap,"repeated-heading",next_text))
        save("long-compressed",final)
        assert final["state"] == "succeeded"
        assert len(dispatched) == prior_calls + 2
        assert final["effective_messages"] == dispatched[-1]["messages"]
        assert final["effective_messages"][-1]["content"] == next_text
        raw = [dict(m) for m in final["effective_messages"]]
        [prior] = [m for m in raw if m["content"].startswith('{"view":"review-history@1"')]
        view = json.loads(prior["content"])
        start_bytes = view.get("same_start_as_final_user_message_utf8_bytes",0)
        end_bytes = view.get("same_end_as_final_user_message_utf8_bytes",0)
        text = next_text.encode()
        restored = text[:start_bytes].decode()+view["original_middle"]+text[len(text)-end_bytes:].decode()
        assert restored == first_text
        prior["content"] = restored
        before = len(render(raw))
        after = len(render(final["effective_messages"]))
        assert before > WINDOW-RESERVE-MARGIN >= after
        result = read_meter(api,p,final,save,"compressed")
        assert result["compression"] == {"before_tokens":before,"after_tokens":after,
                                          "saved_tokens":before-after,"comparable":True}
        assert result["input_tokens"] == result["reported_input_tokens"] == after
        assert result["remaining_input_tokens"] == WINDOW - RESERVE - MARGIN - after

        # Fewer UTF-8 bytes can mean more tokens. Observe both actual renderings
        # at the fixture tokenizer, and verify that neither is sent on failure.
        sections = frozen(api, p, [(f"Meeting room {i}", appendix) for i in range(4)])
        line = "会议通知按新版执行。" * 12
        another, _ = start(api, p, wide, sections, "byte-token-mismatch", line)
        assert wait(api, p, another)["state"] == "succeeded"
        calls_before, first_probe = len(dispatched), len(rendered)
        blocked = wait(api, p, append(api, p, another, sections, "same-notice", line))
        probes = rendered[first_probe:]
        save("byte-token-mismatch", {"probes":probes, "result":blocked["state"],
                                     "provider_calls":len(dispatched)-calls_before})
        assert blocked["state"] == "input_rejected" and blocked["capacity_status"] == "budget_exceeded"
        assert len(dispatched) == calls_before
        original, candidate = probes
        assert not original["compact"] and candidate["compact"]
        assert original["bytes"] > candidate["bytes"]
        assert WINDOW - RESERVE - MARGIN < original["tokens"] < candidate["tokens"]
        assert blocked["capacity"]["input_tokens"] == original["tokens"]
        assert "history_view" not in blocked["capacity"]
    finally:
        restarted.kill()
    return {"local_fixture_dispatches": len(dispatched), "external_requests": 0,
            "native_fixture_window": NATIVE, "ordinary_context": window,
            "tokens_rejected": tok_cap["input_tokens"], "bytes_rejected": len(byte_reject["effective_messages_utf8"].encode()),
            "compression":result["compression"], "summary_comparison":measured,
            "byte_token_disagreement":probes,
            "legacy_receipt_unchanged": True, "production_model_verified": False}


def read_meter(api, p, receipt, save, name):
    url = f"{p}/invocations/{receipt['id']}"
    detail = must(api, "editor", "GET", url + "?context_meter=1")
    meter = detail.pop("context_meter")
    save("meter-" + name, meter)
    assert detail == receipt == must(api, "editor", "GET", url)
    assert meter["version"] == 1 and meter["default_window_tokens"] == WINDOW
    return meter


def cloud_counter_unknown(tmp, new, dsn, save):
    _, env, tokens = environment(tmp, dsn, new)
    env = {k: v for k, v in env.items() if "API_KEY" not in k and not k.startswith("AEGIS_MODEL_")}
    config = tmp / "cloud-document-context.json"
    deployment = DEPLOYMENTS["openai"]
    config.write_text(json.dumps({"version": 1, "providers": [deployment]}), encoding="utf-8")
    # This fixture accepts only a loopback TLS connection through its own proxy.
    with cloud_fixture(tmp, request_mode=lambda _: "ok") as (proxy, cert, frames, _):
        env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config), OPENAI_API_KEY=FIXTURE_KEY,
                   HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
        app = Service(new, env)
        api = Client(app.start(), tokens)
        try:
            p, man, snap = seed(api, "openai", "An ordinary operations handbook says the label is blue.")
            req, _ = start(api, p, man, snap, "cloud-doc", "What colour is the label? Cite the handbook.")
            receipt = wait(api, p, req)
            save("cloud-unknown-preflight", receipt)
            assert receipt["state"] == "succeeded" and len(frames) == 1
            check_wire(receipt, deployment)
            window = receipt["capacity"]["document_context_window"]
            assert window["configured_window_tokens"] == WINDOW
            assert window["preflight_measurement"] == "unknown"
            assert "effective_window_tokens" not in window and "available_input_tokens" not in window
            provider_receipt = receipt["provider_dispatch"]["receipt"]
            assert provider_receipt["usage_status"] == "reported"
            assert provider_receipt["usage"]["input_tokens"] == 100
            meter = read_meter(api, p, receipt, save, "cloud")
            assert meter["reported_input_tokens"] == 100
            assert meter["preflight_measurement"] == "unknown"
            assert not {"effective_window_tokens", "input_tokens", "remaining_input_tokens", "available_input_tokens"} & meter.keys()
            return {"local_fixture_dispatches": len(frames), "preflight_measurement": "unknown",
                    "provider_receipt_input_tokens": 100}
        finally:
            app.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--before", required=True, type=lambda x: Path(x).resolve())
    parser.add_argument("--after", required=True, type=lambda x: Path(x).resolve())
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    args.out.mkdir()
    def save(name, result):
        with (args.out / f"{name}.json").open("x", encoding="utf-8") as f:
            json.dump(result, f, ensure_ascii=False, indent=2)
    with TemporaryDirectory(prefix="document-window-", dir="/tmp") as name:
        tmp = Path(name)
        with database(tmp) as (dsn, _sql, _restart), provider(tmp) as (dispatched, rendered, env):
            result = exercise(tmp, args.before, args.after, dsn, dispatched, rendered, env, save)
    with TemporaryDirectory(prefix="cloud-document-window-", dir="/tmp") as name:
        tmp = Path(name)
        with database(tmp) as (dsn, _sql, _restart):
            result["cloud"] = cloud_counter_unknown(tmp, args.after, dsn, save)
    save("checks", result)
    print(json.dumps(result))


if __name__ == "__main__":
    main()
