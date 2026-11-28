"""Verify Workflow rejects signed references without changing the ordinary Artifact path."""
import argparse
from contextlib import ExitStack
import json
from pathlib import Path
import shutil
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from agent_local_model import local_server
from b12_authorization import KEY
from b12_reference_baseline import save, setup_reference
from core_a_fixtures import grant_scheduler
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from http_fixture import Client, must
from research_acceptance import environment
from track_c01 import definition as context_definition, gate_passed, watch
from track_c02 import SUITE, TERMINAL, analysis_payload, approve, begin, fixture_reply, grant, run_body, submit, trace

REASON = "workflow_signed_reference_unsupported"
WRITES = ("workflow_runs", "workflow_context_runs", "workflow_typed_inputs", "workflow_steps",
          "workflow_step_attempts", "workflow_checkpoints", "coreb_invocations", "workflow_step_results", "audit_events")


def counts(sql):
    return {name: int(sql(f"SELECT count(*) FROM {name}")) for name in WRITES}


def exercise(tmp, api, sql, calls, gate, evidence):
    reference = b"---\nname: inventory-reference\n---\n# Fixed inventory reference\n" + SUITE["data"]["reference"].encode()
    observed = SUITE["data"]["mismatch"].encode()
    p, artifact, release, statement = setup_reference(api, tmp, reference)
    material = must(api, "editor", "POST", p+"/materials", dict(name="Inventory observation", body=observed.decode()), 201)
    grant_scheduler(api, p)
    for key in ("words@1", "model.invoke@1", KEY):
        grant(api, p, key, True)

    definition_v3 = context_definition(api, p)
    definition_v4 = must(api, "owner", "POST", p+"/workflow-definitions",
                         dict(SUITE["definition"], request_key="signed-workflow-type"), 201)
    cfg = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    cfg.update(provider="local", model=ALIAS, budget=64000)
    profile = "ordinary-inventory-workflow"
    must(api, "owner", "POST", p+"/agent-configs", dict(profile=profile, config=cfg), 201)
    manifest = must(api, "owner", "POST", p+"/agent-manifests", dict(profile=profile, version=1,
                    request_key="archive-workflow", contract_version=2, result_profile="archive-draft"), 201)

    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    path = p + "/fixed-context-snapshots"
    plain = pin("artifact", artifact, "reference", reference)
    other = pin("material", material["id"], "observed", observed)
    relation = dict(contract_version=1, release_id=str(release), version=statement["version"], revision=1)
    signed = must(typed, "editor", "POST", path,
                  dict(contract_version=2, sources=[dict(plain, signed_reference=relation), other]), 201)
    ordinary = must(typed, "editor", "POST", path, dict(contract_version=2, sources=[plain, other]), 201)
    assert must(typed, "editor", "GET", path+f"/{signed['id']}") == signed
    assert signed["digest"] != ordinary["digest"]
    assert signed["fixed_sources"][0]["signed_reference"] == relation
    assert "signed_reference" not in ordinary["fixed_sources"][0]
    assert signed["fixed_sources"][0]["content"] == ordinary["fixed_sources"][0]["content"] == reference.decode()
    evidence["snapshots"] = {"signed": signed, "ordinary": ordinary}

    before = counts(sql)
    rejected = {}
    for d, contract in ((definition_v3, 3), (definition_v4, 4)):
        payload = dict(contract_version=contract, definition_id=d["id"], version=d["version"],
                       request_key=f"decline-signed-v{contract}", context_snapshot_id=str(signed["id"]))
        if contract == 4:
            payload = run_body(d, signed, payload["request_key"])
        status, problem = api.request("editor", "POST", p+"/workflow-runs", payload)
        assert status == 400 and problem["reason"] == REASON
        unauthorized = {}
        for actor, expected in (("viewer", 403), ("outside", 403), ("owner", 404)):
            denied, answer = api.request(actor, "POST", p+"/workflow-runs", payload)
            assert denied == expected and answer.get("reason") != REASON
            unauthorized[actor] = denied
        rejected[f"v{contract}"] = {"status": status, "body": problem, "unauthorized": unauthorized}
    assert counts(sql) == before and not calls
    evidence["rejections"] = rejected
    evidence["negative_side_effects"] = {"before": before, "after": counts(sql), "provider_requests": len(calls)}

    _, completed_v3 = gate_passed(api, p, definition_v3, ordinary, "ordinary-v3")
    route = begin(api, p, definition_v4, ordinary, "ordinary-v4")
    approve(api, route, "ordinary-v4-confirm")
    proposal = analysis_payload(api, route, manifest, ordinary, "ordinary-v4-analyze",
                                "Read both fixed inventory sources and cite their positions.")
    gate["mode"] = "fixture"
    invocation = submit(api, route, proposal)
    ledger = completion(api, p, invocation, TERMINAL)
    assert ledger["state"] == "succeeded" and len(calls) == 1 and calls[0]["mode"] == "fixture"
    watch(api, route, {"succeeded"})
    evidence["ordinary"] = {"v3": completed_v3, "v4": trace(api, sql, p, route, calls[0], invocation)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("server", "model", "out"):
        parser.add_argument("--"+key, type=Path, required=True)
    parser.add_argument("--expect-schema", type=int, choices=(12,13), default=12)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    evidence = {"schema": None, "test_provider": "deterministic_loopback", "paid_requests": 0}
    try:
        with ExitStack() as stack:
            tmp = Path(stack.enter_context(TemporaryDirectory(prefix="tc03-workflow-signed-", dir="/tmp")))
            model = tmp / args.model.name
            shutil.copyfile(args.model, model)
            dsn, sql, _ = stack.enter_context(database(tmp))
            endpoint = stack.enter_context(local_server(args.server.resolve(), model))
            relay, calls, gate, _ = stack.enter_context(recording_relay(endpoint, fixture_reply))
            binary = tmp / "aegis"
            run(["go", "build", "-tags", "aegis_b12_fixture", "-o", binary, "./cmd/aegis"], cwd=ROOT)
            binary, env, tokens = environment(tmp, dsn, binary)
            for key in ("AEGIS_CLOUD_PROVIDER_FILE", "OPENAI_API_KEY", "DEEPSEEK_API_KEY",
                        "AEGIS_EXPORT_CHECK", "AEGIS_R1_FIXTURES"):
                env.pop(key, None)
            contract = write_contract(tmp/"capacity.json", relay, args.server.resolve(), model)
            env.update(AEGIS_BLOB_DIR=str(tmp/"blobs"), AEGIS_WORKERS="2", AEGIS_SKILL_TRUST_ADMINS="owner",
                       AEGIS_MODEL_ENDPOINT=relay, AEGIS_MODEL_ID=ALIAS, AEGIS_MODEL_CAPACITY_FILE=str(contract))
            evidence["schema"] = int(sql("SELECT version FROM aegis_version"))
            assert evidence["schema"] == args.expect_schema
            api = Client(stack.enter_context(service(binary, env)), tokens)
            exercise(tmp, api, sql, calls, gate, evidence)
            evidence["completed"] = True
    finally:
        save(args.out, "workflow-signed", evidence)
    print("PASS signed v3/v4 rejection, privacy, zero writes/dispatch and same-Artifact ordinary completion")


if __name__ == "__main__":
    main()
