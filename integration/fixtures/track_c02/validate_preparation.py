"""Verify Track-C02 draft schema and reproducibility of its fixture mutations."""
from copy import deepcopy
import json
from pathlib import Path

from jsonschema import Draft202012Validator

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]


def change(doc, mutation):
    segments = mutation["path"].strip("/").split("/")
    node = doc
    for key in segments[:-1]:
        node = node[key]
    key = segments[-1]
    operation = mutation["op"]
    if operation == "add":
        assert key not in node, mutation["id"]
    elif operation in {"replace", "remove"}:
        assert key in node, mutation["id"]
    else:
        raise ValueError(operation)

    if operation == "remove":
        del node[key]
    else:
        node[key] = deepcopy(mutation["value"])


def main():
    schema = json.loads((ROOT / "docs/core/contracts/track-c02.workflow-draft.schema.json").read_text(encoding="utf-8"))
    suite = json.loads((HERE / "acceptance.json").read_text(encoding="utf-8"))
    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(suite["definition"])
    ids = [case["id"] for block in ("nominal", "definition_mutations", "execution", "runtime") for case in suite[block]]
    assert len(set(ids)) == len(ids), "fixture IDs must be unique"

    for entry in suite["nominal"]:
        json.loads(suite["data"][entry["input"]])
        assert entry["expected_active"] != entry["expected_skipped"], entry["id"]
        assert entry["expected_skipped"] in suite["definition"]["steps"], entry["id"]
        assert entry["expected_active"] in suite["definition"]["steps"], entry["id"]

    for mutation in suite["definition_mutations"]:
        changed = deepcopy(suite)
        change(changed, mutation)
        actual = "valid" if validator.is_valid(changed["definition"]) else "invalid"
        assert actual == mutation["shape"], (mutation["id"], actual, mutation["shape"])
        print(f"{mutation['id']}: draft_shape={actual}; runtime_result=not_run")

    print(f"PASS JSON Schema, {len(ids)} unique case IDs and {len(suite['definition_mutations'])} reproducible mutations")


if __name__ == "__main__":
    main()
