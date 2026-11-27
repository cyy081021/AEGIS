"""Validate only the synthetic Core-R.1 feedback receipts. No network or tools run."""
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]


def read(path):
    return json.loads(path.read_bytes())


def digest(blob):
    return sha256(blob).hexdigest()


def compact(obj):
    return json.dumps(obj, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def check_source(source):
    content = source["content"].encode("utf-8")
    assert source["version"] == 1 and source["representation"] == "original_excerpt"
    assert source["range"] == {"start": 0, "end": len(content)}
    assert source["original_byte_length"] == len(content)
    assert source["original_sha256"] == source["excerpt_sha256"] == digest(content)


def check_arm(arm, common, expected):
    assert arm["project_id"] == common["project_id"]
    execution = arm["execution"]
    cap = common["capability"]
    assert cap["authorization_source"] == "human_fixture"
    assert (execution["tool"], execution["protocol"]) == (cap["tool"], cap["protocol"])
    assert execution["state"] == "succeeded" and execution["exit_code"] == 0
    stdout = execution["stdout"]
    data = stdout["content"].encode("utf-8")
    assert stdout["sha256"] == digest(data) and stdout["byte_length"] == len(data)
    assert (stdout["role"], stdout["ordinal"]) == ("stdout", 0)
    actual = json.loads(data)
    original = read(HERE / arm["input_file"])["records"]
    assert actual == expected["expected_stdout_value"] and len(actual) == len(original) == 1
    assert set(actual[0]) == {"public_id", "count"}
    assert actual[0]["count"] == original[0]["count"] == 7
    assert actual[0]["public_id"] == original[0].get("public_id", "")
    positive = bool(actual[0]["public_id"])
    assert positive == expected["property_pass"]

    observation = arm["observation"]
    assert observation["execution_id"] == execution["id"]
    assert observation["role"] == stdout["role"] and observation["ordinal"] == stdout["ordinal"]
    assert observation["artifact_id"] == stdout["artifact_id"]
    assert observation["artifact_version"] == stdout["artifact_version"]
    assert (observation["byte_start"], observation["byte_end"]) == (0, len(data))
    assert observation["claim"] == "nonempty_public_id_preserved"
    assert observation["relation"] == ("supports" if positive else "contradicts")

    link = arm["evidence_link"]
    assert link["project_id"] == arm["project_id"] and link["execution_id"] == execution["id"]
    assert (link["output_role"], link["output_ordinal"]) == (stdout["role"], stdout["ordinal"])
    assert (link["observation_id"], link["observation_version"]) == (observation["id"], observation["version"])
    assert link["byte_start"] == observation["byte_start"] and link["byte_end"] == observation["byte_end"]

    snapshot = arm["snapshot"]
    assert snapshot["contract_version"] == 2
    output, note = snapshot["fixed_sources"]
    check_source(output)
    check_source(note)
    assert output["kind"] == "execution_output" and note["kind"] == "observation"
    assert (output["id"], output["version"]) == (stdout["artifact_id"], stdout["artifact_version"])
    assert (note["id"], note["version"]) == (observation["id"], observation["version"])
    assert output["output"] == {"execution_id": execution["id"], "role": "stdout", "ordinal": 0}
    assert output["content"] == stdout["content"]
    assert note["lineage"] == [
        dict(kind="artifact", id=stdout["artifact_id"], version=stdout["artifact_version"],
             sha256=stdout["sha256"], relation="registered_source", role="source", ordinal=0)
    ]
    program, protocol, sample = output["lineage"]
    for parent, key, role, ordinal in ((program, "program_identity", "program", 0),
                                       (protocol, "protocol_identity", "protocol", 1)):
        assert {k: parent[k] for k in ("id", "version", "sha256")} == common[key]
        assert parent["role"] == role and parent["ordinal"] == ordinal
    assert sample["ordinal"] == 2 and sample["role"] == "test-input"
    assert sample["sha256"] == digest((HERE / arm["input_file"]).read_bytes())
    assert all(p["relation"] == "execution_input" for p in output["lineage"])
    snapshot_bytes = compact(dict(Format="fixed-source@2", Project=common["project_id"],
                                 Generation=common["generation"], Actor=common["actor"],
                                 Search=0, Sources=snapshot["fixed_sources"]))
    assert snapshot["digest"] == digest(snapshot_bytes)

    invocation = arm["invocation"]
    assert invocation["state"] == "succeeded"
    assert invocation["id"] != arm["prior_invocation_id"]
    assert invocation["context_snapshot_id"] == snapshot["id"]
    assert invocation["context_snapshot_digest"] == snapshot["digest"]
    receiver = arm["receiver"]
    assert digest(receiver["request_utf8"].encode("utf-8")) == receiver["request_sha256"] == invocation["wire_request_sha256"]
    wire = json.loads(receiver["request_utf8"])
    assert wire["model"] == "fixture-receiver" and not wire["stream"] and wire["temperature"] == 0
    schema = read(ROOT / "internal/agentruntime/experiment_draft_v1.schema.json")
    citations = schema["properties"]["observations"]["items"]["properties"]
    citations["source_indices"] = {"items": {"maximum": 2, "minimum": 1, "type": "integer"},
                                   "maxItems": 2, "minItems": 1, "type": "array"}
    assert wire["response_format"] == {"json_schema": {"name": "experiment_draft", "schema": schema, "strict": True}, "type": "json_schema"}
    messages = wire["messages"]
    assert compact(messages) == invocation["effective_messages_utf8"].encode("utf-8")
    assert digest(compact(messages)) == invocation["input_sha256"]
    history = common["initial_messages"]
    assert messages[:len(history)] == history
    assert messages[-1] == {"role": "user", "content": common["followup"]}
    selected = messages[len(history):-1]
    plan = invocation["budget_plan"]
    assert len(selected) == len(plan) == len(snapshot["fixed_sources"])
    for index, (source, msg, choice) in enumerate(zip(snapshot["fixed_sources"], selected, plan), 1):
        assert msg["role"] == "user"
        assert json.loads(msg["content"]) == dict(snapshot_ordinal=index, citation_index=index, **source)
        assert choice["citation_index"] == choice["snapshot_ordinal"] == index
        assert choice["required"] and choice["status"] == "selected"
        assert choice["original_range"] == choice["retained_range"] == source["range"]
        assert choice["original_excerpt_sha256"] == choice["retained_excerpt_sha256"] == source["excerpt_sha256"]

    draft = arm["simulated_draft"]
    assert set(draft) == {"schema_version", "observations", "limitations"}
    assert draft["schema_version"] == 1 and draft["limitations"]
    assert all(set(x) == {"text", "source_indices"} and x["text"] and x["source_indices"] == [1, 2]
               for x in draft["observations"]) and len(draft["observations"]) == 1
    state = arm["expected_interpretation"]
    assert state["public_id"] == ("supported" if positive else "refuted")
    assert state["count"] == "supported" and state["other_inputs"] == "unresolved"
    assert state["next_suggestion"] == ("propose_scoped_completion" if positive else "suggest_review_of_input_fields")
    assert arm["before_decision"] == arm["after_decision"] == dict(
        finding_status="candidate", finding_revision=1, review_id=None, acceptance_id=None,
        configured_human_gate="waiting_review")


def check_checkpoint(row):
    assert row["expect_second_execution"] is False
    if row["execution_state"] == "interrupted":
        assert not row["archived_output"] and not row["next_observation_available"]
        assert row["invocation_state"] is None and row["expected_resume"] == "retain_interrupted"
        assert not row["dispatch_recorded"] and not row["expect_dispatch"]
        return
    assert row["execution_state"] == "succeeded" and row["archived_output"] and row["next_observation_available"]
    if row["dispatch_recorded"]:
        assert row["invocation_state"] == "unknown" and row["expected_resume"] == "retain_unknown"
        assert not row["expect_dispatch"]
    elif row["invocation_state"] is None:
        assert row["expected_resume"] == "reuse_execution_receipt" and not row["expect_dispatch"]
    else:
        assert row["invocation_state"] == "accepted" and row["expect_dispatch"]
        assert row["expected_resume"] == "resume_existing_accepted_invocation"


def check_rejected(callback, value, field, replacement):
    altered = deepcopy(value)
    target = altered
    for key in field[:-1]:
        target = target[key]
    target[field[-1]] = replacement
    try:
        callback(altered)
    except AssertionError:
        return
    raise AssertionError(f"negative control accepted: {field}")


def main():
    fixture = read(HERE / "feedback_cases.json")
    expected = read(HERE / "expected.json")
    assert fixture["fixture_version"] == "controlled-feedback-receipts@1"
    assert fixture["mode"] == "synthetic_offline_fixture"
    common = fixture["common"]
    cap = common["capability"]
    assert cap["tool"] == expected["fixed_tool"] and cap["protocol"] == expected["protocol"]
    protocol = ROOT / "internal/execution/protocols/export.json"
    assert common["protocol_identity"]["sha256"] == digest(protocol.read_bytes())

    a, b = fixture["arms"]
    assert (a["name"], b["name"]) == ("A", "B")
    assert a["execution"]["id"] != b["execution"]["id"] and a["invocation"]["id"] != b["invocation"]["id"]
    assert a["snapshot"]["id"] != b["snapshot"]["id"]
    assert a["expected_interpretation"]["next_suggestion"] != b["expected_interpretation"]["next_suggestion"]
    for arm in (a, b):
        check_arm(arm, common, expected["arms"][arm["input_file"]])

    control = fixture["control"]
    assert not control["context_sources"] and not control["simulated_draft"]["observations"]
    assert set(control["expected_interpretation"].values()) == {"unresolved", "request_missing_observation"}
    assert control["expected_interpretation"]["next_suggestion"] == "request_missing_observation"
    checkpoints = {row["name"]: row for row in fixture["recovery_checkpoints"]}
    assert set(checkpoints) == {"execution_terminal_before_snapshot", "accepted_before_dispatch",
                                "dispatch_before_terminal", "execution_owner_lost"}
    for row in checkpoints.values():
        check_checkpoint(row)

    def check_a(value):
        check_arm(value, common, expected["arms"][a["input_file"]])

    def check_b(value):
        check_arm(value, common, expected["arms"][b["input_file"]])

    check_rejected(check_a, a, ("project_id",), 99)
    check_rejected(check_a, a, ("observation", "execution_id"), b["execution"]["id"])
    check_rejected(check_a, a, ("observation", "artifact_version"), 2)
    check_rejected(check_a, a, ("invocation", "input_sha256"), "0" * 64)
    check_rejected(check_a, a, ("invocation", "budget_plan", 0, "required"), False)
    check_rejected(check_b, b, ("observation", "relation"), "supports")
    check_rejected(check_b, b, ("after_decision", "finding_status"), "confirmed")
    check_rejected(check_a, a, ("after_decision", "acceptance_id"), "800")
    check_rejected(check_b, b, ("after_decision", "configured_human_gate"), "succeeded")
    check_rejected(check_checkpoint, checkpoints["dispatch_before_terminal"], ("expect_dispatch",), True)
    print("PASS: 2 observation arms, 1 missing-observation control, 4 checkpoints, 10 negative controls. No tool or model calls.")


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("Run the offline verifier without Python optimization.")
    main()
