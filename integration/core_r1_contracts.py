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
]
for name, value, expected in cases:
    validator = Draft202012Validator({"$defs": schema["$defs"], "$ref": "#/$defs/"+name})
    assert validator.is_valid(value) == expected, (name, value)
print(f"PASS {len(cases)} design-schema examples, including refusal, immutable pins and fixed-source namespaces")
