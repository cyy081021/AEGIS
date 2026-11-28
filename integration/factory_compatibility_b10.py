"""Fixed Factory compositions tested through Core-B on ordinary inventory text."""
import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database, service
from agent_local_model import local_server
from component_trust_b07 import assembly, component, profile, ref
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_c3_run import wait
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, sha
from research_acceptance import environment, prepare


TEXTS = ["Inventory policy. Expected count of blue items: 12.\n",
         "Inventory observation. Observed count of blue items: 9.\n"]
DRAFT = {"summary": "Expected 12 blue items and observed 9.", "citations": [1, 2]}


def compose(api, provider, model, result, edition, protocol=None):
    p, _, _ = prepare(api)
    registry = []
    for version in range(1, 4):
        registry.append(component(api, p, "domain", "inventory", f"inventory-edition-{version}",
                                  revision=version - 1))
    registry.append(component(api, p, "role", "inventory-reader", "ordinary-inventory-reader",
                              requires=[ref("domain", "inventory", 1, max_version=2)]))
    config = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
    config.update(provider=provider, model=model, budget=64000,
                  goal="Report the expected and observed inventory counts from fixed records.")
    pins = {"role": {"key": "inventory-reader", "version": 1},
            "domain": {"key": "inventory", "version": edition}}
    profile(api, p, config, "inventory-analysis", pins)
    request = dict(profile="inventory-analysis", version=1, request_key="pin-analysis", contract_version=2,
                   result_profile=result)
    if protocol:
        request["provider_protocol"] = protocol
    manifest = must(api, "owner", "POST", p + "/agent-manifests", request, 201)
    resolved = manifest["effective"]["assembly"]
    assert {(n["kind"], n["key"], n["version"]) for n in resolved["components"]} == {
        ("role", "inventory-reader", 1), ("domain", "inventory", edition)}
    assert manifest["contracts"]["result_schema_ref"]["key"] == result
    assert manifest["contracts"]["result_schema_ref"]["version"] == 1
    assert manifest["contracts"]["profile_ref"]["version"] == 1
    assert manifest["effective"]["provider"] == provider and manifest["effective"]["model"] == model
    assert manifest["effective"]["config"]["domain"] == f"inventory-edition-{edition}"

    profile(api, p, config, "outside-component-range",
            dict(pins, domain={"key": "inventory", "version": 3}))
    incompatible = must(api, "owner", "POST", p + "/agent-manifests",
                        dict(request, profile="outside-component-range", request_key="bad-edition"), 409)
    assert incompatible["reason"] == "component_version_incompatible"
    rejected = {"component_edition": incompatible}
    if protocol:
        profile(api, p, config, "inventory-feedback", pins)
        feedback = must(api, "owner", "POST", p + "/agent-manifests",
                        dict(request, profile="inventory-feedback", request_key="no-feedback",
                             result_profile="document-feedback"), 400)
        assert feedback["reason"] == "unsupported_result_contract"
        rejected["document_feedback"] = feedback
        wrong = next(x["protocol"] for x in DEPLOYMENTS.values() if x["protocol"] != protocol)
        wrong_protocol = must(api, "owner", "POST", p + "/agent-manifests",
                              dict(request, profile="inventory-feedback", request_key="wrong-protocol",
                                   provider_protocol=wrong), 400)
        assert wrong_protocol["reason"] == "provider_protocol_unavailable"
        rejected["other_provider_protocol"] = wrong_protocol

    registry.append(component(api, p, "role", "inventory-reader", "ordinary-reader-revised", revision=1))
    rebuilt = assembly(api, p, manifest["id"])
    assert rebuilt["reconstruction"] == "verified" and rebuilt["configuration"] == "compatible", rebuilt
    assert rebuilt["manifest"]["effective"] == manifest["effective"]
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    inputs = []
    for label, content in zip(("reference", "observed"), TEXTS):
        material = must(api, "editor", "POST", p + "/materials", dict(name=label, body=content), 201)
        inputs.append(pin("material", material["id"], label, content.encode()))
    snapshot = must(typed, "editor", "POST", p + "/fixed-context-snapshots",
                    dict(contract_version=2, sources=inputs), 201)
    payload = dict(request_key="inventory", manifest={"id": manifest["id"], "version": 1},
                   context_snapshot_id=snapshot["id"],
                   message="Synthetic provider control inventory. In one short sentence state the expected and observed counts, then cite the two sources.")
    rejected["without_model_grant"] = must(api, "editor", "POST", p + "/conversations", payload, 403)
    for capability in ("model.invoke@1", manifest["effective"]["capability"]):
        must(api, "owner", "PUT", p + "/agent-capability-grants",
             dict(actor="editor", key=capability, enabled=True), 204)
    turn = must(api, "editor", "POST", p + "/conversations", payload, 201)
    ledger = wait(api, p, turn)
    assert ledger["effective_messages"] == json.loads(ledger["effective_messages_utf8"])
    assert [json.loads(m["content"])["content"] for m in ledger["effective_messages"][-3:-1]] == TEXTS
    assert ledger["contracts"] == manifest["contracts"] and ledger["context_snapshot_digest"] == snapshot["digest"]
    rejected["viewer_invocation"] = must(api, "viewer", "GET", p + f"/invocations/{ledger['id']}", expected=404)
    must(api, "owner", "PUT", p + "/agent-capability-grants",
         dict(actor="editor", key="model.invoke@1", enabled=False), 204)
    rejected["revoked_model_grant"] = must(api, "editor", "POST", p + "/conversations",
                                          dict(payload, request_key="after-revocation"), 403)
    return dict(registry=registry, manifest=manifest, rebuilt=rebuilt["reconstruction"],
                rejected=rejected, ledger=ledger)


def cloud_case(tmp, binary, env, tokens, provider, result, edition):
    deployment = DEPLOYMENTS[provider]
    config = tmp / "provider.json"
    config.write_text(json.dumps({"version": 1, "providers": [deployment]}), encoding="utf-8")
    draft = DRAFT if result == "archive-draft" else dict(DRAFT, status="complete")

    def reply(_body, wire, _mode):
        return {"model": wire["model"], "choices": [{"finish_reason": "stop",
                "message": {"content": json.dumps(draft)}}]}

    with cloud_fixture(tmp, respond=reply, provider=provider) as (proxy, cert, seen, _):
        settings = dict(env, AEGIS_CLOUD_PROVIDER_FILE=str(config), HTTPS_PROXY=proxy, SSL_CERT_FILE=str(cert),
                        NO_PROXY="127.0.0.1,localhost", OPENAI_API_KEY=FIXTURE_KEY if provider == "openai" else "",
                        DEEPSEEK_API_KEY=FIXTURE_KEY if provider == "deepseek" else "")
        with service(binary, settings) as base:
            case = compose(Client(base, tokens), provider, deployment["model"], result, edition, deployment["protocol"])
        ledger = case["ledger"]
        assert ledger["state"] == "succeeded" and ledger["provider_outcome"]["draft"] == draft
        assert seen == [{"mode": "inventory", "sha256": sha(check_wire(ledger, deployment).encode())}]
        assert FIXTURE_KEY not in json.dumps(case)
        return dict(endpoint_type="synthetic_loopback_https", transport=seen, **case)


def local_case(tmp, binary, env, tokens, executable, model):
    with local_server(executable, model) as native, recording_relay(native) as (endpoint, calls, _, _):
        capacity = write_contract(tmp / "capacity.json", endpoint, executable, model)
        settings = dict(env, AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID=ALIAS, AEGIS_MODEL_CAPACITY_FILE=str(capacity))
        with service(binary, settings) as base:
            case = compose(Client(base, tokens), "local", ALIAS, "archive-draft", 1)
    ledger = case["ledger"]
    assert len(calls) == 1 and calls[0]["mode"] == "native" and calls[0]["status"] == 200
    assert calls[0]["request_sha256"] == ledger["wire_request_sha256"]
    assert json.loads(calls[0]["request_utf8"])["messages"] == ledger["effective_messages"]
    return dict(endpoint_type="real_local_loopback_model", transport=calls, **case)


def main():
    parser = argparse.ArgumentParser()
    for flag in ("server", "model", "out"):
        parser.add_argument("--" + flag, type=Path, required=True)
    args = parser.parse_args()
    with TemporaryDirectory(prefix="aegis-b10-factory-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _):
            binary, env, tokens = environment(tmp, dsn)
            assert sql("SELECT version FROM aegis_version") == "11"
            for key in tuple(env):
                if key.startswith(("AEGIS_MODEL_", "AEGIS_CLOUD_")) or key.endswith("_API_KEY"):
                    env.pop(key)
            blobs = tmp / "blobs"
            blobs.mkdir(mode=0o700)
            env["AEGIS_BLOB_DIR"] = str(blobs)
            results = {}
            for provider, result, edition in (("openai", "archive-draft", 2), ("deepseek", "document-review", 1)):
                directory = tmp / provider
                directory.mkdir()
                results[provider] = cloud_case(directory, binary, env, tokens, provider, result, edition)
            results["local"] = local_case(tmp, binary, env, tokens, args.server.resolve(), args.model.resolve())
    report = dict(schema=11, external_provider_calls=0, cases=results)
    args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print("PASS Factory composition and wire checks:", {k: v["ledger"]["state"] for k, v in results.items()})


if __name__ == "__main__":
    main()
