"""Offline checks for the Core-0 design examples. No database, service or model."""
import argparse
import json
from collections import Counter
from copy import deepcopy
from pathlib import Path

HERE = Path(__file__).resolve().parent
# These named ports also specify the accepted input/output types of each step.
PORTS = {
    "material.import_ref@1": ([], ["material_ref"]),
    "document.checksum@1": (["material_ref"], ["verified_material"]),
    "context.extract@1": (["material_ref"], ["cited_excerpt"]),
    "evidence.propose_link@1": (["verified_material", "cited_excerpt"], ["evidence_proposal"]),
    "human.review_gate@1": (["evidence_proposal"], ["gate_decision"]),
}


def read(name):
    return json.loads((HERE / name).read_text(encoding="utf-8"))


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def dependency_layers(definition):
    require(definition["contract_version"] == 1, "version")
    steps = definition["steps"]
    by_key = {step["key"]: step for step in steps}
    require(0 < len(steps) <= 32 and len(by_key) == len(steps), "step_keys")
    for step in steps:
        require(step["kind"] in PORTS, "step_kind")
        _, outputs = PORTS[step["kind"]]
        require(step["outputs"] == outputs, "output_ports")
        require(len(step["needs"]) <= 8, "dependency_limit")
        for edge in step["needs"]:
            require(edge["step"] in by_key, "missing_step")
            require(edge["port"] in by_key[edge["step"]]["outputs"], "missing_port")
    remaining = set(by_key)
    layers = []
    while remaining:
        ready = sorted(key for key in remaining if all(
            edge["step"] not in remaining for edge in by_key[key]["needs"]
        ))
        require(ready, "cycle")
        layers.append(ready)
        require(len(layers) <= 16, "depth")
        remaining.difference_update(ready)
    for step in steps:
        require(Counter(e["port"] for e in step["needs"]) == Counter(PORTS[step["kind"]][0]), "input_ports")
    return layers


def inspect_context(case):
    require(case["contract_version"] == 1, "version")
    require(case["tokenizer"] == "fixture-codepoint@1", "tokenizer")
    require(case["delivery"] == "prepared", "delivery")
    sources = {source["alias"]: source for source in case["sources"]}
    ids = [item["alias"] for item in case["selected"]]
    require(len(ids) == len(set(ids)), "duplicate")
    require(all(sources[key]["project"] == case["project"] for key in ids), "isolation")
    require(all(item["representation"] == "raw_content" for item in case["selected"]), "representation")
    require(not set(ids).intersection(case["gold"]["forbidden"]), "forbidden")
    require(set(case["gold"]["required"]).issubset(ids), "missing_evidence")
    require(not set(ids).intersection(case["gold"]["historical"]), "wrong_version")
    framed = "\n".join([case["policy"], case["query"], *(sources[key]["text"] for key in ids)])
    count = len(framed)  # The fixture tokenizer counts Unicode code points including separators.
    require(count + case["output_reserve"] + case["safety_margin"] <= case["window_tokens"], "budget")
    return count


def rejected(check, case, reason):
    try:
        check(case)
    except ValueError as exc:
        require(str(exc) == reason, f"expected {reason}, got {exc}")
        return
    raise AssertionError(f"accepted invalid example: {reason}")


def check_wire_contracts(definition):
    from jsonschema import Draft202012Validator

    schema = read("core-a.v1.schema.json")
    Draft202012Validator.check_schema(schema)
    start = {"contract_version": 1, "definition_id": "7", "version": 1,
             "material_id": "19", "request_key": "manual-042"}
    context = {"contract_version": 1, "request_key": "sample-ctx", "query": "TXT?",
               "source_refs": [{"kind": "artifact", "id": "17", "version": 2}],
               "purpose": "document_check", "retrieval_policy_version": 1,
               "model_profile_ref": {"key": "mock-doc", "version": 1}}
    gate = {"decision": "accept", "expected_revision": 3, "request_key": "review-1",
            "rationale": "Compared fixed evidence."}
    cases = [
        ("definition", definition, True),
        ("publishDefinition", dict(definition, request_key="publish-a"), True),
        ("startRun", start, True),
        ("runAccepted", {"contract_version": 1, "id": "8", "state": "queued",
                         "revision": 1, "definition_version": 1}, True),
        ("runAction", {"action": "cancel", "expected_revision": 1,
                       "request_key": "cancel-1", "reason": "User requested"}, True),
        ("gateDecision", gate, True),
        ("prepareSnapshot", context, True),
        ("snapshotReceipt", {"contract_version": 1, "id": "1", "state": "ready",
                             "index_watermark": "0", "tokenizer_ref": "fixture-codepoint@1",
                             "budget": {"window": 64, "input_tokens": 53, "output_reserve": 8,
                                        "safety_margin": 2, "measurement": "exact"},
                             "selected_count": 2}, True),
        ("startRun", dict(start, definition_id=7), False),
        ("startRun", dict(start, contract_version=2), False),
        ("gateDecision", dict(gate, actor="owner"), False),
        ("gateDecision", dict(gate, decision="confirmed"), False),
        ("prepareSnapshot", dict(context, source_refs=[{"kind": "artifact", "id": "17"}]), False),
        ("prepareSnapshot", dict(context, granted=True), False),
        ("prepareSnapshot", dict(context, source_refs=[{"kind": "material", "id": "9"}]), False),
    ]
    for name, payload, valid in cases:
        # All references are internal. Route selection must not accept another route's shape.
        scoped = {"$ref": "#/$defs/" + name, "$defs": schema["$defs"]}
        require(Draft202012Validator(scoped).is_valid(payload) == valid, "wire:" + name)
    print(f"PASS Draft 2020-12 schema and {len(cases)} route-specific wire examples")


def main():
    workflow = read("document-check.v1.json")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--schema", action="store_true", help="also validate wire examples using jsonschema")
    if parser.parse_args().schema:
        check_wire_contracts(workflow)
    expected = [["import"], ["summary", "verify"], ["evidence"], ["review"]]
    require(dependency_layers(workflow) == expected, "unexpected layers")
    shuffled = deepcopy(workflow)
    shuffled["steps"].reverse()
    require(dependency_layers(shuffled) == expected, "unstable order")
    for field, value, reason in [
        ("key", "verify", "step_keys"),
        ("kind", "unregistered@1", "step_kind"),
        ("needs", [{"step": "absent", "port": "material_ref"}], "missing_step"),
        ("needs", [{"step": "review", "port": "gate_decision"}], "cycle"),
        ("outputs", ["other"], "output_ports"),
    ]:
        invalid = deepcopy(workflow)
        invalid["steps"][0][field] = value
        rejected(dependency_layers, invalid, reason)
    invalid = deepcopy(workflow)
    invalid["steps"][3]["needs"].pop()
    rejected(dependency_layers, invalid, "input_ports")
    print("PASS document workflow: four deterministic layers, six invalid definitions rejected")

    case = read("context-sample.v1.json")
    count = inspect_context(case)
    for aliases, reason in [
        (["manual", "private"], "isolation"),
        (["manual", "manual"], "duplicate"),
        (["manual"], "missing_evidence"),
        (["manual", "review", "old"], "wrong_version"),
    ]:
        invalid = deepcopy(case)
        invalid["selected"] = [{"alias": key, "representation": "raw_content"} for key in aliases]
        rejected(inspect_context, invalid, reason)
    boundary = deepcopy(case)
    boundary["window_tokens"] = count + case["output_reserve"] + case["safety_margin"]
    inspect_context(boundary)
    boundary["window_tokens"] -= 1
    rejected(inspect_context, boundary, "budget")
    print(f"PASS prepared context: {count} fixture tokens, isolation, evidence and exact budget boundary")
    print("Design examples only. No runtime, retrieval benchmark or database acceptance executed.")


if __name__ == "__main__":
    main()
