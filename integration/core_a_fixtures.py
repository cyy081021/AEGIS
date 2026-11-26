"""HTTP fixtures for the frozen Core-A document workflow and prepared sources."""
import hashlib
import json
import time
from acceptance import ROOT
from http_fixture import must

DEFINITION = json.loads((ROOT/"docs/core/contracts/document-check.v1.json").read_text())
SCHEMA = json.loads((ROOT/"docs/core/contracts/core-a.v1.schema.json").read_text())
SCHEDULER = "@aegis.scheduler"

def validate(name, value):
    from jsonschema import Draft202012Validator
    validator = Draft202012Validator({"$defs": SCHEMA["$defs"], "$ref": "#/$defs/"+name})
    validator.validate(value)

def publish(api, p, key="publish-one", definition=None):
    payload = dict(definition or DEFINITION, request_key=key)
    validate("publishDefinition", payload)
    return must(api, "owner", "POST", p+"/workflow-definitions", payload, 201)

def launch(definition, material, key):
    payload = dict(contract_version=1, definition_id=str(definition["id"]), version=definition["version"],
                   material_id=str(material), request_key=key)
    validate("startRun", payload)
    return payload

def material_ref(material, body):
    return {"kind":"material", "id":str(material), "sha256":hashlib.sha256(body.encode()).hexdigest()}

def context_request(refs, key, query="Widget format", policy=1):
    payload = dict(contract_version=1, request_key=key, query=query, source_refs=refs, purpose="document_check",
                   retrieval_policy_version=policy, model_profile_ref={"key":"mock-doc","version":1})
    validate("prepareSnapshot", payload)
    return payload

def await_run(api, p, rid, states, timeout=35):
    deadline = time.monotonic()+timeout
    while time.monotonic()<deadline:
        result=must(api,"owner","GET",p+f"/workflow-runs/{rid}")
        if result["state"] in states:
            return result
        if result["state"] in ("failed","cancelled","blocked"):
            raise AssertionError(result)
        time.sleep(.03)
    raise AssertionError(("run timed out",result))

def grant_scheduler(api,p):
    must(api,"owner","PUT",p+"/members",{"member":SCHEDULER,"role":"editor"},204)
