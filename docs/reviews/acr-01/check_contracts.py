"""Read-only ACR-01 controls for frozen contract examples and archived receipt."""
import hashlib
import json
from copy import deepcopy
from pathlib import Path

from jsonschema import Draft202012Validator


DOCS = Path(__file__).resolve().parents[2]
CONTRACTS = DOCS / "core" / "contracts"


def read(path):
    return json.loads(path.read_bytes())


def check_case(definitions, route, label, payload, expected):
    schema = {"$ref": f"#/$defs/{route}", "$defs": definitions}
    errors = list(Draft202012Validator(schema).iter_errors(payload))
    accepted = not errors
    if accepted != expected:
        raise ValueError(f"{route}/{label}: unexpected verdict, {errors}")
    reasons = sorted({f"{e.json_path}:{e.validator}" for e in errors})
    print(f"{label}: {'accepted' if accepted else 'rejected'}", *reasons)


def main():
    definitions = read(CONTRACTS / "core-a.v1.schema.json")["$defs"]
    start = dict(contract_version=1, definition_id="7", version=1,
                 material_id="19", request_key="acr-pair")
    inputs = [dict(kind="artifact", id="17", version=v) for v in (1, 2)]
    check_case(definitions, "startRun", "v1 single material", start, True)
    pair = dict(start, inputs=inputs)
    del pair["material_id"]
    check_case(definitions, "startRun", "two fixed versions", pair, False)

    doc = read(CONTRACTS / "document-check.v1.json")
    check_case(definitions, "definition", "v1 document steps", doc, True)
    revised = deepcopy(doc)
    revised["steps"][0]["kind"] = "fixture.compare_outputs@1"
    check_case(definitions, "definition", "additional fixture step", revised, False)

    context = dict(contract_version=1, request_key="acr-ctx", query="Compare.",
                   source_refs=inputs, purpose="document_check", retrieval_policy_version=1,
                   model_profile_ref={"key": "mock-doc", "version": 1})
    check_case(definitions, "prepareSnapshot", "accepted purpose", context, True)
    check_case(definitions, "prepareSnapshot", "property retest purpose",
               dict(context, purpose="property_retest"), False)

    receipt = read(DOCS / "verification" / "core-c0" / "local-model.json")
    invocation = receipt["invocation"]
    raw = invocation["effective_messages_utf8"].encode("utf-8")
    digest = hashlib.sha256(raw).hexdigest()
    sent = json.loads(receipt["calls"][0]["request_utf8"])
    if digest != invocation["input_sha256"] or json.loads(raw) != sent["messages"]:
        raise ValueError("historical input hash or received messages differ")
    if sent["response_format"]["json_schema"]["name"] != "archive_draft":
        raise ValueError("unexpected historical response schema")
    print("archived receiver/ledger messages identical; archive_draft;", digest)


if __name__ == "__main__":
    main()
