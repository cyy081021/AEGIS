"""Validate the named frozen design contracts independently of the HTTP slice."""
import hashlib
import json
from pathlib import Path

from jsonschema import Draft202012Validator


schema = json.loads((Path(__file__).resolve().parents[1] / "docs/core/contracts/core-r1.v2.schema.json").read_bytes())
Draft202012Validator.check_schema(schema)
digest = hashlib.sha256(b"fixture").hexdigest()
ref = {"key": "fixture", "version": 1, "sha256": digest}
src = dict(kind="artifact", id="1", version=1, origin="explicit", role="data",
           representation="metadata", original_sha256=digest)
manifest = dict(contract_version=2, **{k: dict(ref, key=k.split("_")[0])
                for k in ("policy_ref", "profile_ref", "provider_protocol_ref", "result_schema_ref")})
draft = {"schema_version": 1, "observations": [{"text": "The fixture wrote two records.", "source_indices": [1]}],
         "limitations": ["One input and one software revision."]}
success = dict(invocation_id="7", status="succeeded", result_schema_ref=ref, draft=draft)
workflow = dict(contract_version=2, profile_ref=ref, step_contract="source.bind@2", resume_class="pure",
                slots=[dict(role=k, kind="artifact", cardinality="one") for k in ("program","protocol","test-input")])
bound = dict(invocation_id="7", snapshot_ref=dict(namespace="fixed_context_snapshot",id="9",contract_version=2,sha256=digest),
             effective_messages_sha256=digest)
cases = [
    ("manifest", manifest, True), ("manifest", dict(manifest, grant=True), False),
    ("manifest", dict(manifest, policy_ref={"key":"policy","version":1}), False),
    ("versionedWorkflowProfile", workflow, True), ("versionedWorkflowProfile", dict(workflow, resume_class="repeat_unknown"), False),
    ("fixedSource", src, True), ("fixedSource", dict(src, excerpt_sha256=digest), False),
    ("fixedSource", dict(src, representation="original_excerpt", excerpt_sha256=digest), False),
    ("fixedSource", dict(src, representation="original_excerpt", range={"start":0,"end":7},excerpt_sha256=digest), True),
    ("invocationBinding", bound, True), ("invocationBinding", dict(bound, snapshot_ref=dict(bound["snapshot_ref"], namespace="material")), False),
    ("providerOutcome", success, True), ("providerOutcome", dict(success, status="refused"), False),
    ("providerOutcome", {k:v for k,v in dict(success,status="unknown").items() if k!="draft"}, True),
    ("experimentDraft", dict(draft, confirmed=True), False),
    ("providerOutcome", dict(success, draft={"summary":"Two public fields.", "citations":[1]}), True),
    ("experimentDraft", {"summary":"Two public fields.", "citations":[1]}, False),
    ("versionedWorkflowProfile", dict(workflow, steps=[]), False),
    ("versionedWorkflowProfile", dict(contract_version=2,profile_ref=ref,
        slots=[dict(role="observation",kind="observation",cardinality="one")],
        steps=[dict(key="review",step_contract="human.review_gate@1",resume_class="human_gate",needs=[])]), True),
]
for name, value, expected in cases:
    validator = Draft202012Validator({"$defs": schema["$defs"], "$ref": "#/$defs/"+name})
    assert validator.is_valid(value) == expected, (name, value)
# A pinned result description is selected independently of the provider or role.
# These fixtures exercise the two-stage validation contract without invoking a model.
def result_ref(key, spec):
    encoded = json.dumps(spec, sort_keys=True, separators=(",", ":")).encode()
    return {"key": key, "version": 1, "sha256": hashlib.sha256(encoded).hexdigest()}

archive = {"type":"object","additionalProperties":False,"required":["summary","citations"],
           "properties":{"summary":{"type":"string"},"citations":{"type":"array","items":{"type":"integer","minimum":1}}}}
registry = {k: (result_ref(k,v),v) for k,v in (("archive-draft",archive),("experiment-draft",schema["$defs"]["experimentDraft"]))}
envelope = Draft202012Validator({"$defs":schema["$defs"],"$ref":"#/$defs/providerOutcome"})

def accepts(message):
    pin = message["result_schema_ref"]
    configured = registry.get(pin["key"])
    return bool(configured and pin == configured[0] and envelope.is_valid(message)
                and Draft202012Validator(configured[1]).is_valid(message["draft"]))

archive_message = dict(success,result_schema_ref=registry["archive-draft"][0],draft={"summary":"Two fields.", "citations":[1]})
experiment_message = dict(success,result_schema_ref=registry["experiment-draft"][0])
assert accepts(archive_message) and accepts(experiment_message)
assert not accepts(dict(experiment_message,draft=archive_message["draft"]))
assert not accepts(dict(archive_message,result_schema_ref=dict(registry["archive-draft"][0],sha256="0"*64)))
print(f"PASS {len(cases)} shape examples and 4 profile-specific result checks, including refused outcomes and exact schema digest")
