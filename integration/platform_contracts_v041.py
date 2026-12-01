"""Read an archive produced by the exact v0.4.0 service through the public v0.4.1 API."""
import json
from pathlib import Path
import tarfile
import tempfile
import urllib.request

from jsonschema import Draft202012Validator, FormatChecker

from acceptance import EXPECTED_CURRENT_SCHEMA, ROOT, database, run, service
from agent_v040 import configuration, create_fixture, permission, read, request, start, wait
from http_fixture import Client, must
from research_acceptance import environment


def create_old_binary(tmp):
    source = tmp / "source-v040"
    source.mkdir()
    archive = tmp / "v040.tar"
    run(["git", "archive", "-o", archive, "5eef989"], cwd=ROOT)
    with tarfile.open(archive) as package:
        package.extractall(source, filter="data")
    binary = tmp / "aegis-v040"
    run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=source)
    assert run([binary, "version"]).stdout.strip() == "0.4.0"
    return binary


def validate(schema, value):
    Draft202012Validator.check_schema(schema)
    Draft202012Validator(schema, format_checker=FormatChecker()).validate(value)


def exercise(tmp, dsn, sql):
    # Keep the historical database empty until the old program creates its tables.
    sql("CREATE DATABASE fixture_configuration")
    current, env, tokens = environment(tmp, dsn.replace("dbname=postgres", "dbname=fixture_configuration"))
    env["AEGIS_DSN"] = dsn
    old = create_old_binary(tmp)
    run([old, "migrate"], env=env)
    with service(old, env) as base:
        api = Client(base, tokens)
        project, material, _, job = create_fixture(api)
        other, _, _, _ = create_fixture(api)
        for key in ("model.invoke@1", "words@1"):
            permission(api, project, key)
        refs = [{"kind": "material", "id": material}]
        req = request(job, refs, "pre-contract-session")
        sid = start(api, project, req)
        previous = wait(api, project, sid)
        assert previous["state"] == "succeeded"
        old_detail = project + f"/agent-sessions/{sid}"
    assert sql("SELECT version FROM aegis_version") == "5"
    run([current, "migrate"], env=env)
    env["AEGIS_AGENT_FIXTURES"] = "1"
    with service(current, env) as base:
        api = Client(base, tokens)
        platform = Client(base.removesuffix("/projects"), tokens)
        def get(path):
            return must(platform, "viewer", "GET", path)
        assert get("/identity") == {"actor": "viewer"}
        status = get("/system/status")
        assert status == {"api_version": "v1", "service_version": "0.4.1-core-a",
                          "schema_version": EXPECTED_CURRENT_SCHEMA, "database": "ready", "deployment": "single_host",
                          "v040_endurance": "deferred"}
        auth = {"Authorization": "Bearer " + tokens["viewer"]}
        with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(
                urllib.request.Request(platform.base + "/identity", headers=auth)) as response:
            assert response.headers["X-AEGIS-API-Version"] == "v1"
            assert response.headers["Cache-Control"] == "no-store"
        for method, path, code, machine in (
            ("GET", "/missing", 404, "not_found"),
            ("POST", "/workflow-catalog", 405, "method_not_allowed"),
            ("GET", "/feature-status?limit=1&limit=1", 400, "invalid_request"),
            ("GET", "/identity?actor=owner", 400, "invalid_request"),
            ("GET", "/workflow-catalog/1/versions/2", 404, "not_found"),
        ):
            body = must(platform, "viewer", method, path, expected=code)
            assert body["code"] == machine and isinstance(body["error"], str)
        for path in ("/identity", "/system/status", "/workflow-catalog", "/feature-status"):
            code, body = platform.request("viewer", "GET", path, extra_headers={"Authorization": "Bearer invalid"})
            assert (code, body["code"]) == (401, "unauthenticated")
        sql("ALTER TABLE aegis_version RENAME TO offline_version_fixture")
        try:
            body = must(platform, "viewer", "GET", "/system/status", expected=503)
            assert body == {"error": "Service Unavailable", "code": "unavailable"}
        finally:
            sql("ALTER TABLE offline_version_fixture RENAME TO aegis_version")
        features = {row["key"]: row for row in get("/feature-status")["items"]}
        assert features["general-agent-loop"]["implementation"] == "unavailable"
        assert features["work-unit-auto-dispatch"]["availability"] == "disabled"
        assert features["deterministic-model"]["mode"] == "mock"
        all_workflows = get("/workflow-catalog")["items"]
        current_profiles = [w for w in all_workflows if w["implementation"] == "implemented"]
        assert {w["profile"]["profile"] for w in current_profiles} == {"material-analysis", "document-review", "evidence-review", "report"}
        for entry in all_workflows:
            assert get(f"/workflow-catalog/{entry['id']}/versions/{entry['version']}") == entry
            for key in ("input_schema", "output_schema"):
                Draft202012Validator.check_schema(entry[key])
            if entry["profile"]:
                selected = must(api, "viewer", "GET", project + "/agent-configs/" + entry["key"])
                assert selected["config"]["provider"] == "mock-v1" and selected["version"] == entry["version"]
        previews = get("/workflow-catalog?implementation=preview&sort=-id&limit=1")
        assert len(previews["items"]) == 1 and previews["next_after"] == previews["items"][0]["id"]
        last = get("/workflow-catalog?implementation=preview&sort=-id&limit=1&after=" + str(previews["next_after"]))
        assert last["next_after"] is None and last["items"][0]["id"] < previews["next_after"]
        preview = last["items"][0]
        assert preview["profile"] is None and preview["availability"] == "unavailable"
        preview_request = dict(req, request_key="preview-denied", profile={"profile": preview["key"], "version": 1})
        must(api, "editor", "POST", project + "/agent-sessions", preview_request, 400)
        assert read(api, project, sid) == previous
        meta = must(api, "viewer", "GET", old_detail + "/context")
        assert meta["delivery"] == "call_recorded" and meta["sources"][0]["delivery"] == "raw_content"
        exported = must(api, "viewer", "GET", old_detail + "/report")
        schema = get("/report-schemas/archive-session/versions/1")
        validate(schema, exported)
        validate(current_profiles[0]["input_schema"], req)
        validate(current_profiles[0]["output_schema"], exported["draft"])
        assert exported["source_refs"] == refs and exported["draft"] == previous["draft"]
        assert exported["prompt_sha256"] == previous["invocation"]["prompt_sha256"]
        assert exported["snapshot_sha256"] == previous["snapshot"]["digest"]
        assert "Widget manual" not in json.dumps(exported)
        assert exported["work_unit_id"] == job and "accepted" not in exported
        must(api, "viewer", "GET", other + f"/agent-sessions/{sid}/report", expected=404)
        must(api, "outside", "GET", old_detail + "/report", expected=403)
        configuration(api, project, "contract-refusal", "mock-refuse")
        refused = start(api, project, request(job, refs, "reject-report", "contract-refusal"))
        assert wait(api, project, refused)["state"] == "refused"
        must(api, "viewer", "GET", project + f"/agent-sessions/{refused}/report", expected=409)
        # Consume a cursor across writes. No global/project counts or raw material are needed.
        head = must(api, "viewer", "GET", project + "/events/head")["last_event_id"]
        must(api, "editor", "POST", project + "/materials", {"name": "new", "body": "event payload secret"}, 201)
        must(api, "editor", "POST", other + "/materials", {"name": "other", "body": "foreign"}, 201)
        new_events = must(api, "viewer", "GET", project + f"/events?after={head}")
        assert len(new_events["items"]) == 1 and new_events["next_after"] is None
        event = new_events["items"][0]
        assert set(event) == {"id", "actor", "action", "object_id", "recorded_at"}
        assert event["id"] > head
        only = must(api, "viewer", "GET", project + f"/events?after={head}&action={event['action']}")
        assert only == new_events and "event payload secret" not in json.dumps(only)
    with service(current, env) as base:
        api = Client(base, tokens)
        assert must(api, "viewer", "GET", old_detail + "/report") == exported
        assert must(api, "viewer", "GET", project + f"/events?after={head}") == new_events
        # Simulate an administrator revoking membership in this disposable archive.
        sql(f"DELETE FROM members WHERE actor='viewer' AND project_id={int(project[1:])}")
        for path in (old_detail + "/context", old_detail + "/report", project + "/events", project + "/events/head"):
            must(api, "viewer", "GET", path, expected=403)
        assert must(api, "owner", "GET", old_detail) == previous
    print("PASS actual v0.4.0 archive upgraded from schema 5; old session and pinned report survive restart")
    print("PASS public version/error/header/identity/status; catalog pagination, schemas, previews cannot start sessions")
    print("PASS reporting, event cursor replay, two-project isolation, revocation and allowlisted output")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-contracts-", dir="/tmp") as directory:
        tmp = Path(directory)
        with database(tmp) as (dsn, sql, _):
            exercise(tmp, dsn, sql)
