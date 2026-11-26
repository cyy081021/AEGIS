"""Capture the actual local model request for an explicitly pinned UTF-8 excerpt."""
import argparse
from contextlib import contextmanager
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import tempfile
import threading
import urllib.request

from acceptance import ROOT, database, service
from agent_local_model import local_server
from agent_v040 import permission
from core_a3_encoder_fixture import encoder
from core_b_acceptance import wait
from http_fixture import Client, must
from research_acceptance import prepare
from migration_v4 import blob_backup
import runtime_v030 as local


@contextmanager
def capture(endpoint):
    calls = []

    class Relay(BaseHTTPRequestHandler):
        def do_POST(self):
            raw = self.rfile.read(int(self.headers["Content-Length"]))
            request = urllib.request.Request(endpoint, data=raw, headers={"Content-Type": "application/json"})
            opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
            with opener.open(request, timeout=45) as reply:
                body = reply.read()
                calls.append({"request_utf8": raw.decode(), "response_utf8": body.decode()})
                self.send_response(reply.status)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        def log_message(self, *args):
            pass

    with HTTPServer(("127.0.0.1", 0), Relay) as proxy:
        thread = threading.Thread(target=proxy.serve_forever, daemon=True)
        thread.start()
        try:
            yield f"http://127.0.0.1:{proxy.server_port}/v1/chat/completions", calls
        finally:
            proxy.shutdown()
            thread.join()


def exercise(tmp, dsn, sql, embed, chat, calls):
    exe, env, tokens = local.setup(tmp, dsn)
    env.update(AEGIS_EMBEDDING_URL=embed, AEGIS_MODEL_ENDPOINT=chat, AEGIS_MODEL_ID="aegis-synthetic")
    with service(exe, env) as origin:
        api = Client(origin, tokens)
        project, _, _ = prepare(api)
        excerpt = "The supported export format is plain text."
        body = "修订说明。 " + excerpt + " Internal appendix: PURPLE-MARBLE."
        material = must(api, "owner", "POST", project + "/materials", {"name": "Museum calendar manual", "body": body}, 201)
        mid = material["id"]
        must(api, "owner", "POST", project + "/semantic-index",
             dict(material_id=mid, edition="1.2", family="Calendar", language="en", current=True))
        receipt = must(api, "editor", "POST", project + "/semantic-searches", {"query": body, "strategy": "g8"}, 201)
        item = next(x for x in receipt["items"] if x["selected"] and x["material_id"] == mid)
        start = body.encode().index(excerpt.encode())
        pin = dict(material_id=mid, sha256=item["sha256"], range_start=start, range_end=start + len(excerpt.encode()))
        selection = dict(search_id=int(receipt["id"]), sources=[pin])
        snapshot = must(api, "editor", "POST", project + "/fixed-context-snapshots", selection, 201)
        assert must(api, "editor", "POST", project + "/fixed-context-snapshots", selection, 201) == snapshot

        asset = b"Calendar readback fixture.\n" * 60000
        upload = project + f"/artifact-streams?material_id={mid}&name=manual&filename=calendar.txt"
        blob = json.loads(local.raw(api, "editor", "POST", upload, asset))
        blob_path = project + f"/artifacts/{blob['id']}/versions/1/content"
        for capability in ("model.invoke@1", "words@1"):
            permission(api, project, capability, True)
        base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
        config = dict(base, provider="local", model="aegis-synthetic", goal="Identify the supported file format.",
                      system="Use source 1. State the supported file format and cite source 1.")
        must(api, "owner", "POST", project + "/agent-configs", dict(profile="museum-review", config=config), 201)
        manifest = must(api, "owner", "POST", project + "/agent-manifests",
                        dict(request_key="publish", profile="museum-review", version=1), 201)
        turn = must(api, "editor", "POST", project + "/conversations", {
            "request_key": "fixed", "manifest": {"id": manifest["id"], "version": 1},
            "message": "Which file format does source 1 support?", "context_snapshot_id": snapshot["id"],
        }, 201)
        result = wait(api, project, turn["id"], 1, {"succeeded", "invalid_output", "refused", "unknown", "provider_error"})
        ledger_path = project + f"/invocations/{turn['invocation_id']}"
        ledger = must(api, "editor", "GET", ledger_path)
        assert len(calls) == 1
        wire = calls[0]["request_utf8"]
        assert ledger["effective_messages_utf8"] in wire
        assert json.loads(wire)["messages"] == ledger["effective_messages"]
        assert hashlib.sha256(ledger["effective_messages_utf8"].encode()).hexdigest() == ledger["input_sha256"]
        assert excerpt in wire and "PURPLE-MARBLE" not in wire
        assert ledger["context_snapshot_digest"] == snapshot["digest"] and ledger["input_evidence"] == "response_recorded"

    bundle = tmp / "paired"
    blob_backup.backup(dsn, Path(env["AEGIS_BLOB_DIR"]), bundle)
    sql("CREATE DATABASE c0_fixed_restore")
    other = dsn.replace("dbname=postgres", "dbname=c0_fixed_restore")
    destination = tmp / "restore-blobs"
    blob_backup.restore(other, bundle, destination)
    with service(exe, dict(env, AEGIS_DSN=other, AEGIS_BLOB_DIR=str(destination))) as origin:
        restored = Client(origin, tokens)
        assert must(restored, "editor", "GET", project + f"/fixed-context-snapshots/{snapshot['id']}") == snapshot
        assert must(restored, "editor", "GET", ledger_path) == ledger
        assert must(restored, "editor", "GET", project + f"/conversations/{turn['id']}") == result
        assert local.raw(restored, "editor", "GET", blob_path) == asset
        assert len(calls) == 1
    return {
        "fixture": "ordinary synthetic manual", "model": "Qwen2.5-0.5B-Instruct Q4_K_M",
        "search_id": receipt["id"], "snapshot": snapshot, "invocation": ledger,
        "calls": calls, "messages": result["messages"], "state": result["invocations"][0]["state"],
        "paired_restore": {
            "exact_snapshot": True, "exact_ledger": True, "exact_conversation": True, "blob_bytes": len(asset),
            "blob_sha256": hashlib.sha256(asset).hexdigest(), "provider_calls_after_restore": len(calls),
        },
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    for name in ("server", "model"):
        parser.add_argument("--" + name, type=Path, required=True)
    args = parser.parse_args()
    historical = json.loads((ROOT / "docs/benchmarks/v0.4.0/local-model.json").read_bytes())
    for name in ("server", "model"):
        with getattr(args, name).open("rb") as f:
            assert hashlib.file_digest(f, "sha256").hexdigest() == historical[name + "_sha256"]
    with (
        tempfile.TemporaryDirectory(dir="/tmp") as folder,
        database(Path(folder)) as (dsn, sql, _),
        encoder() as embed,
        local_server(args.server.resolve(), args.model.resolve()) as endpoint,
        capture(endpoint) as (chat, calls),
    ):
        result = exercise(Path(folder), dsn, sql, embed, chat, calls)
    result.update(model_sha256=historical["model_sha256"], server_sha256=historical["server_sha256"])
    out = ROOT / "docs/verification/core-c0/local-model.json"
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    assert result["state"] == "succeeded"
    draft = json.loads(result["messages"][-1]["content"])
    assert draft["citations"] == [1] and "plain text" in draft["summary"].lower()
    print("PASS real model, exact wire input, fixed excerpt, cited answer and independent DB/blob restore:", draft)
