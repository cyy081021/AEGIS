"""AUD-016 S04 against an isolated v13 PostgreSQL cluster and local test receiver."""

import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import shutil
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from agent_local_model import local_server
from b12_reference_baseline import frozen_inputs, save, setup_reference
from b12_signed_dispatch import KEY, set_grant
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import ALIAS, write_contract
from core_c31 import freeze, manifest
from document_feedback import begin, envelope, record, result, stepdata
from http_fixture import Client, must
from research_acceptance import environment
from runtime_v030 import raw

BASELINE = "02f3e15c469255c0918770f6771373a362e93ef4"
MODES = ("feedback", "confirmed-ranges@1")
REASON = "feedback_signed_reference_unsupported"
TASK = "Read the inventory reference before answering."


def reply(wire):
    state = json.loads(wire["messages"][-1]["content"])
    if not state.get("tool_result"):
        return envelope({"action": "read", "handles": ["h2"]})
    return envelope({"action": "finish", "result": {
        "status": "partial", "summary": "The inventory reference sets a threshold of 48 crates.", "citations": [2],
    }})


def digest(body):
    return hashlib.sha256(body).hexdigest()


def current_source_contents(ledger):
    return [json.loads(m["content"])["content"] for m in ledger["effective_messages"]
            if m["role"] == "user" and m["content"].startswith('{"source_scope":"current"')]


def counts(sql, calls):
    rows = json.loads(sql("""
        SELECT json_build_object(
            'conversations',(SELECT count(*) FROM coreb_conversations),
            'messages',(SELECT count(*) FROM coreb_messages),
            'invocations',(SELECT count(*) FROM coreb_invocations),
            'feedback',(SELECT count(*) FROM coreb_document_feedback),
            'snapshots',(SELECT count(*) FROM fixed_context_snapshots),
            'source_members',(SELECT count(*) FROM fixed_context_source_members),
            'snapshot_bindings',(SELECT count(*) FROM fixed_context_invocations),
            'audit_events',(SELECT count(*) FROM audit_events))
    """))
    return dict(rows, receiver=len(calls))


def deny(api, actor, path, payload, sql, calls, expected, *, reason=None):
    before = counts(sql, calls)
    status, error = api.request(actor, "POST", path, payload)
    assert status == expected and isinstance(error, dict), (actor, path, status, error)
    assert set(error) <= {"code", "error", "reason"}, error
    if reason is not None:
        assert error == {"code": "conflict", "error": "Conflict", "reason": reason}, error
    after = counts(sql, calls)
    assert after == before, (before, after)
    return {"http_status": status, "error": error, "before": before, "after": after,
            "receiver_requests": 0, "new_candidate_projection": None}


def refs_payload(man, initial, catalog, mode, key):
    return {"request_key": key, "manifest": {"id": man["id"], "version": man["version"]},
            "message": TASK, "context_snapshot_id": initial["id"],
            "document_feedback": {"catalog_snapshot_id": catalog["id"], "mode": mode}}


def advance_payload(api, p, turn, selected, mode, key):
    path = f"{p}/conversations/{turn['id']}"
    detail = must(api, "editor", "GET", path)
    q = {"request_key": key, "revision": detail["revision"]}
    if mode == "confirmed-ranges@1":
        q["confirm_read"] = {"proposal_invocation_id": turn["invocation_id"], "ranges": [{
            "handle": "h2", "version": selected["version"], "original_sha256": selected["original_sha256"],
            "start": selected["range"]["start"], "end": selected["range"]["end"],
        }]}
    return path, q, detail


def prepare(api, tmp, body, calls):
    p, artifact, release, signed_statement = setup_reference(api, tmp, body)
    for key in ("model.invoke@1", "words@1", KEY):
        set_grant(api, p, key, True)
    for key in ("model.invoke@1", "words@1", KEY):
        must(api, "owner", "PUT", p+"/agent-capability-grants",
             {"actor": "owner", "key": key, "enabled": True}, 204)
    man = manifest(api, p, "aud016-feedback", "document-feedback")
    released = must(api, "editor", "GET", f"{p}/skill-releases/{release}")
    assert released["verification"] == "signature_verified"
    assert base64.b64decode(released["content_base64"], validate=True) == body
    fixed = pin("artifact", artifact, "signed-reference", body)
    signed = dict(fixed, signed_reference={
        "contract_version": 1, "release_id": str(release), "version": released["release"]["version"],
        "revision": released["release"]["revision"],
    })
    plain = dict(fixed, role="ordinary-reference")
    guide_body = b"The inventory threshold is stated in the approved reference."
    guide_id = must(api, "editor", "POST", p+"/materials",
                    {"name": "Inventory question", "body": guide_body.decode()}, 201)["id"]
    guide = pin("material", guide_id, "guide", guide_body)
    typed = Client(api.base.replace("/v1/", "/v2/"), api.tokens)
    initial = freeze(typed, p, [guide])
    plain_catalog = freeze(typed, p, [guide, plain])
    signed_catalog = freeze(typed, p, [guide, signed])
    same_artifact = freeze(typed, p, [guide, plain, signed])
    owner_initial = must(typed, "owner", "POST", p+"/fixed-context-snapshots",
                         {"contract_version": 2, "sources": [guide]}, 201)
    assert plain_catalog["digest"] != signed_catalog["digest"]
    assert plain_catalog["fixed_sources"][1]["content"] == signed_catalog["fixed_sources"][1]["content"] == body.decode()
    assert "signed_reference" not in plain_catalog["fixed_sources"][1]
    assert signed_catalog["fixed_sources"][1]["signed_reference"] == signed["signed_reference"]
    cases = {}
    for mode in MODES:
        offset = len(calls)
        turn = begin(api, p, man, initial, signed_catalog, "historical-"+mode, mode, TASK)
        first = record(api, p, turn, calls, offset)
        assert result(first) == {"action": "read", "handles": ["h2"]}
        projection = stepdata(first)
        candidate = projection["candidates"][1]
        assert candidate["handle"] == "h2" and "content" not in candidate
        if mode == "confirmed-ranges@1":
            assert candidate["source"]["signed_reference"] == signed["signed_reference"]
            assert "content" not in candidate["source"]
        else:
            assert "source" not in candidate
        assert current_source_contents(first["ledger"]) == [guide_body.decode()]
        path, q, detail = advance_payload(api, p, turn, signed, mode, "after-cutover-"+mode)
        cases[mode] = {"path": path, "proposal": first, "request": q, "before": detail}
    return (p, man, initial, owner_initial, plain_catalog, signed_catalog, same_artifact,
            plain, signed, cases, {"release_envelope": released, "import_statement": signed_statement})


def exercise(api, sql, calls, body, fixtures):
    (p, man, initial, owner_initial, plain_catalog, signed_catalog, same_artifact,
     plain, signed, historical, _) = fixtures
    signed_path = p + "/conversations"
    tests = {"mode_rejections": {}, "same_artifact": {}, "privacy": {}, "historical": {}, "ordinary": {}}
    for mode in MODES:
        tests["mode_rejections"][mode] = deny(api, "editor", signed_path,
            refs_payload(man, initial, signed_catalog, mode, "reject-"+mode), sql, calls, 409, reason=REASON)
        tests["same_artifact"][mode] = deny(api, "editor", signed_path,
            refs_payload(man, initial, same_artifact, mode, "same-"+mode), sql, calls, 409, reason=REASON)

        owner_errors = {}
        for label, catalog in (("signed", signed_catalog), ("ordinary", plain_catalog)):
            owner_errors[label] = deny(api, "owner", signed_path,
                refs_payload(man, owner_initial, catalog, mode, f"foreign-catalog-{mode}-{label}"), sql, calls, 404)
        assert owner_errors["signed"]["error"] == owner_errors["ordinary"]["error"]
        tests["privacy"][mode] = {"same_project_different_owner": owner_errors,
            "outside_project": deny(api, "outside", signed_path,
                refs_payload(man, initial, signed_catalog, mode, "outsider-"+mode), sql, calls, 403)}
        assert all("reason" not in row["error"] for row in (*owner_errors.values(), tests["privacy"][mode]["outside_project"]))

        old = historical[mode]
        assert must(api, "editor", "GET", old["path"]) == old["before"]
        rejection = deny(api, "editor", old["path"]+"/document-feedback/advance",
                         old["request"], sql, calls, 409, reason=REASON)
        after = must(api, "editor", "GET", old["path"])
        invoke = old["proposal"]["ledger"]["id"]
        assert after == old["before"]
        assert must(api, "editor", "GET", f"{p}/invocations/{invoke}") == old["proposal"]["ledger"]
        tests["historical"][mode] = dict(old, rejection=rejection, after=after, ledger_preserved=True)

        offset = len(calls)
        turn = begin(api, p, man, initial, plain_catalog, "ordinary-"+mode, mode, TASK)
        first = record(api, p, turn, calls, offset)
        assert result(first) == {"action": "read", "handles": ["h2"]}
        assert not any("signed_reference" in item.get("source", {}) for item in stepdata(first)["candidates"])
        path, request, _ = advance_payload(api, p, turn, plain, mode, "ordinary-advance-"+mode)
        offset = len(calls)
        pushed = must(api, "editor", "POST", path+"/document-feedback/advance", request, 202)
        second = record(api, p, pushed, calls, offset)
        assert second["ledger"]["state"] == "succeeded" and result(second)["action"] == "finish"
        sources = second["ledger"]["source_refs"]
        delivered = sources[1]
        for key in ("id", "version", "original_sha256", "excerpt_sha256", "range"):
            assert delivered[key] == plain[key]
        assert "signed_reference" not in delivered
        assert current_source_contents(second["ledger"])[1] == body.decode()
        if mode == "confirmed-ranges@1":
            receipt = stepdata(second)["tool_result"]["confirmed_ranges"][0]
            assert receipt["source"]["range"] == plain["range"] and receipt["content_state"] == "prepared"
        tests["ordinary"][mode] = {"request": request, "initial": first, "after_read": second}

    original = raw(api, "editor", "GET", f"{p}/artifacts/{plain['id']}/versions/{plain['version']}/content")
    assert original == body and digest(original) == plain["original_sha256"]
    typed = Client(api.base.replace("/v1/", "/v2/"), api.tokens)
    assert must(typed, "editor", "GET", f"{p}/fixed-context-snapshots/{plain_catalog['id']}") == plain_catalog
    assert must(typed, "editor", "GET", f"{p}/fixed-context-snapshots/{signed_catalog['id']}") == signed_catalog
    tests["ordinary_artifact_read"] = {"bytes": len(original), "sha256": digest(original)}
    return tests


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("server", "model", "out"):
        parser.add_argument("--"+key, type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    _, body = frozen_inputs()
    source = run(["git", "rev-parse", "HEAD"], cwd=ROOT).stdout.strip()
    with TemporaryDirectory(prefix="aud016-feedback-", dir="/tmp") as directory:
        tmp = Path(directory)
        baseline = tmp/"baseline"
        baseline.mkdir()
        tar = tmp/"baseline.tar"
        run(["git", "archive", "-o", tar, BASELINE], cwd=ROOT)
        run(["tar", "-xf", tar, "-C", baseline])
        old, new = tmp/"predecessor", tmp/"candidate"
        for binary, repository in ((old, baseline), (new, ROOT)):
            run(["go", "build", "-buildvcs=false", "-tags", "aegis_b12_fixture", "-o", binary, "./cmd/aegis"], cwd=repository)
        model = tmp/"fixture.gguf"
        shutil.copyfile(args.model, model)
        pg = tmp/"pg"
        pg.mkdir()
        with database(pg) as (dsn, sql, _), local_server(args.server.resolve(), model) as native, \
                recording_relay(native, reply) as (endpoint, calls, gate, _):
            gate["mode"] = "fixture"
            capacity = write_contract(tmp/"capacity.json", endpoint, args.server.resolve(), model, reserve=700)
            _, env, tokens = environment(tmp, dsn, new)
            keep = {"AEGIS_DSN", "AEGIS_IDENTITIES", "AEGIS_ADDR", "AEGIS_WORKERS"}
            env = {k:v for k,v in env.items() if (k in keep or not k.startswith("AEGIS_")) and not k.endswith("_API_KEY")}
            env.update(AEGIS_BLOB_DIR=str(tmp/"blobs"), AEGIS_SKILL_TRUST_ADMINS="owner", AEGIS_MODEL_ENDPOINT=endpoint,
                       AEGIS_MODEL_CAPACITY_FILE=str(capacity), AEGIS_MODEL_ID=ALIAS, NO_PROXY="localhost,127.0.0.1")
            assert sql("SELECT version FROM aegis_version") == "13"
            save(args.out, "source", {"source_commit": source, "predecessor_commit": BASELINE, "schema": 13,
                 "build_tag": "aegis_b12_fixture", "candidate_binary_sha256": digest(new.read_bytes()),
                 "predecessor_binary_sha256": digest(old.read_bytes()), "provider": "deterministic local receiver"})
            with service(old, env) as base:
                fixtures = prepare(Client(base, tokens), tmp, body, calls)
            save(args.out, "signed-envelope", fixtures[-1])
            save(args.out, "catalogs", {"ordinary": fixtures[4], "signed": fixtures[5], "mixed": fixtures[6]})
            assert len(calls) == 2
            with service(new, env) as base:
                evidence = exercise(Client(base, tokens), sql, calls, body, fixtures)
            assert len(calls) == 6 and all(item["mode"] == "fixture" for item in calls)
            save(args.out, "receiver", calls)
            save(args.out, "checks", dict(evidence, status="passed", groups=7, receiver_requests=len(calls),
                                        real_model_generations=0, signed_result_t1_t2_records_created=0))
    print("PASS AUD-016 S04 all seven groups on isolated v13; no real model generation")


if __name__ == "__main__":
    main()
