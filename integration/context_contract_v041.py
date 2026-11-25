"""Black-box checks for the read-only agent context contract and historical view."""
import json
import base64
import hashlib
from pathlib import Path
import tempfile
import urllib.request

from acceptance import database
from agent_v040 import permission, request, wait
from http_fixture import Client, must
from research_acceptance import environment, node, prepare
from runtime_v030 import running_service


def run_case(tmp, dsn):
    binary, env, tokens = environment(tmp, dsn)
    env = dict(env, AEGIS_AGENT_FIXTURES="1")
    with running_service(binary, env) as (url, _proc):
        api = Client(url, tokens)
        p, material, _artifact = prepare(api)
        job = must(api, "editor", "POST", p + "/jobs", {"material_id": material}, 201)["id"]
        secret = "PRIVATE_SYSTEM_PROMPT_MUST_NOT_APPEAR"
        base = must(api, "owner", "GET", p + "/agent-configs/material-analysis")["config"]
        config = dict(base, system=secret)
        must(api, "owner", "POST", p + "/agent-configs", {"profile": "contract-test", "config": config}, 201)
        root = api.base.removesuffix("/v1/projects")
        def public_get(path):
            req = urllib.request.Request(root + path, headers={"Authorization": "Bearer " + tokens["outside"]})
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=20) as response:
                return json.loads(response.read())
        contract = public_get("/v1/agent-config-contract")
        assert contract["summary"]["generated"] is False
        assert "system" in contract["fields"]["runtime_control"]
        assert "generated_source_summary" in contract["fields"]["reserved"]
        try:
            public_get("/v1/agent-config-contract?extra=1")
        except Exception as exc:
            assert getattr(exc, "code", None) == 400
        else:
            raise AssertionError("unknown contract query parameter accepted")
        permission(api, p, "model.invoke@1")
        permission(api, p, "words@1")
        sid = must(api, "editor", "POST", p + "/agent-sessions",
                   request(job, [{"kind": "material", "id": material}], "contract-view", "contract-test"), 202)["id"]
        result = wait(api, p, sid)
        view = must(api, "viewer", "GET", p + f"/agent-sessions/{sid}/context", expected=200)
        encoded = json.dumps(view, ensure_ascii=False)
        assert secret not in encoded and result["snapshot"]["data"] not in encoded
        assert view["delivery"] == "call_recorded"
        assert view["summary_generated"] is False
        assert view["sources"][0]["delivery"] == "raw_content"
        assert view["sources"][0]["hash_scope"] == "UTF-8 source content bytes"
        must(api, "outside", "GET", p + f"/agent-sessions/{sid}/context", expected=403)
        must(api, "viewer", "GET", p + f"/agent-sessions/{sid}/context?unexpected=x", expected=400)
        must(api, "viewer", "GET", p + "/agent-sessions/999999/context", expected=404)
        raw_artifact = b"valid-prefix\xff-invalid-utf8"
        binary_artifact = must(api, "editor", "POST", p + "/artifacts", {
            "material_id": material, "name": "binary", "filename": "binary.bin",
            "content_base64": base64.b64encode(raw_artifact).decode(),
        }, 201)
        asset = node(api, p, binary_artifact["id"], "component", "binary-ref", "binary metadata reference")
        sid2 = must(api, "editor", "POST", p + "/agent-sessions", request(job, [
            {"kind": "artifact", "id": binary_artifact["id"], "version": 1},
            {"kind": "asset", "id": asset["id"], "version": 1},
        ], "binary-contract-view", "contract-test"), 202)["id"]
        wait(api, p, sid2)
        binary_view = must(api, "viewer", "GET", p + f"/agent-sessions/{sid2}/context", expected=200)
        assert binary_view["sources"][0]["delivery"] == "transformed_text"
        assert binary_view["sources"][0]["sha256"] == hashlib.sha256(raw_artifact).hexdigest()
        assert "invalid_utf8" in binary_view["sources"][0]["delivery_reason"]
        assert binary_view["sources"][1]["delivery"] == "metadata_only"
        evidence = must(api, "editor", "POST", p + "/evidence",
                        {"material_id": material, "note": "Private note for the context fixture"}, 201)["id"]
        large = must(api, "editor", "POST", p + "/materials",
                     {"name": "large", "body": "A" * (base["budget"] + 1)}, 201)["id"]
        sid3 = must(api, "editor", "POST", p + "/agent-sessions", request(job, [
            {"kind": "evidence", "id": evidence}, {"kind": "material", "id": large}
        ], "disclosure-budget", "contract-test"), 202)["id"]
        assert wait(api, p, sid3)["state"] == "succeeded"
        disclosure = must(api, "viewer", "GET", p + f"/agent-sessions/{sid3}/context")
        note, omitted = disclosure["sources"]
        assert note["delivery"] == "raw_content" and note["provenance"]["material_id"] == material
        assert omitted["delivery"] == "metadata_only" and omitted["omission_reason"] == "budget"
        assert "Private note for the context fixture" not in json.dumps(disclosure)
        mode = binary.stat().st_mode
        try:
            binary.chmod(0o600)
            skipped = must(api, "editor", "POST", p + "/agent-sessions", request(job, [
                {"kind": "material", "id": material}
            ], "disclosure-skipped", "contract-test"), 202)["id"]
            assert wait(api, p, skipped)["invocation"]["state"] == "skipped"
            context = must(api, "viewer", "GET", p + f"/agent-sessions/{skipped}/context")
            assert context["delivery"] == context["sources"][0]["delivery"] == "unknown"
            assert context["sources"][0]["prepared_delivery"] == "raw_content"
        finally:
            binary.chmod(mode)
        print("PASS config and context disclosure, viewer isolation, source-byte hashes, transformed text, budget omission, skipped model and sensitive fields")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-context-contract-", dir="/tmp") as folder:
        with database(Path(folder)) as (dsn, _sql, _restart):
            run_case(Path(folder), dsn)
