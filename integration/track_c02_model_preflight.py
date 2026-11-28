"""Measure one existing v2 Core-B invocation before any Track-C02 shared changes."""
import argparse
import hashlib
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, service
from agent_local_model import local_server
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from http_fixture import Client, must
from research_acceptance import environment, prepare
from runtime_v030 import raw


def exercise(tmp, dsn, server, model, endpoint, calls):
    binary, env, tokens = environment(tmp, dsn)
    for secret in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY"):
        env.pop(secret, None)
    blob_dir = tmp / "blobs"
    blob_dir.mkdir(mode=0o700)
    contract = write_contract(tmp / "capacity.json", endpoint, server, model)
    env.update(AEGIS_MODEL_ID=ALIAS, AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_CAPACITY_FILE=str(contract),
               AEGIS_BLOB_DIR=str(blob_dir))
    case = json.loads((ROOT / "integration/fixtures/track_c02/acceptance.json").read_text(encoding="utf-8"))["data"]
    observed = case["mismatch"].encode()
    expected = case["reference"].encode()
    with service(binary, env) as url:
        api = Client(url, tokens)
        typed = Client(url.replace("/v1/projects", "/v2/projects"), tokens)
        p, _, _ = prepare(api)
        mid = must(api, "editor", "POST", p + "/materials", dict(name="Inventory policy", body=expected.decode()), 201)["id"]
        aid = json.loads(raw(api, "editor", "POST",
                             f"{p}/artifact-streams?material_id={mid}&name=snapshot&filename=snapshot.txt", observed))["id"]
        for key in ("model.invoke@1", "words@1"):
            must(api, "owner", "PUT", p + "/agent-capability-grants", dict(actor="editor", key=key, enabled=True), 204)
        config = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
        config.update(provider="local", model=ALIAS, budget=64000, goal="Report the expected and observed counts in two supplied sources.")
        must(api, "owner", "POST", p + "/agent-configs", dict(profile="ordinary-inventory", config=config), 201)
        manifest = must(api, "owner", "POST", p + "/agent-manifests", dict(request_key="publish-inventory", profile="ordinary-inventory",
                        version=1, contract_version=2, result_profile="archive-draft"), 201)
        snapshot = must(typed, "editor", "POST", p + "/fixed-context-snapshots", dict(contract_version=2, sources=[
            pin("material", mid, "reference", expected), pin("artifact", aid, "observed", observed)
        ]), 201)
        turn = must(api, "editor", "POST", p + "/conversations", dict(request_key="ordinary-preflight",
                    message="In one short sentence state both the expected and observed counts for blue, then cite both sources.",
                    manifest={"id": manifest["id"], "version": manifest["version"]}, context_snapshot_id=snapshot["id"]), 201)
        states = {"succeeded", "invalid_output", "refused", "input_rejected", "failed", "unknown", "provider_error", "timed_out"}
        ledger = completion(api, p, turn, states)
        detail = must(api, "editor", "GET", p + "/conversations/" + str(turn["id"]))
        assert len(calls) == 1 and calls[0]["mode"] == "native"
        wire = calls[0]
        payload = json.loads(wire["request_utf8"])
        assert json.loads(ledger["effective_messages_utf8"]) == payload["messages"]
        assert wire["request_sha256"] == ledger["wire_request_sha256"]
        assert hashlib.sha256(ledger["effective_messages_utf8"].encode()).hexdigest() == ledger["input_sha256"]
        received = [json.loads(m["content"]) for m in payload["messages"][-3:-1]]
        assert [item["content"].encode() for item in received] == [expected, observed]
        assert [item["role"] for item in received] == ["reference", "observed"]
        assert ledger["context_snapshot_digest"] == snapshot["digest"]
        return {"scope": "existing_coreb_v2_no_workflow", "manifest": manifest, "snapshot": snapshot,
                "state": ledger["state"], "capacity": ledger["capacity"], "wire": wire,
                "input_sha256": ledger["input_sha256"], "messages": detail["messages"],
                "external_generations": 0}


def main():
    parser = argparse.ArgumentParser()
    for name in ("server", "model", "out"):
        parser.add_argument("--" + name, type=Path, required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="track-c02-preflight-", dir="/tmp") as folder:
        tmp = Path(folder)
        server, model = args.server.resolve(), args.model.resolve()
        with database(tmp) as (dsn, _, _), local_server(server, model) as native, recording_relay(native) as (endpoint, calls, _, _):
            result = exercise(tmp, dsn, server, model, endpoint, calls)
    args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print("PASS existing Runtime request/ledger reconciliation; result state", result["state"])


if __name__ == "__main__":
    main()
