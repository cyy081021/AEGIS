"""A07 black-box history-source selection using local, deterministic reply fixtures."""

import argparse
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_local_model import local_server
from agent_v040 import permission
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import sha, tokenized, write_contract
from core_c2_quality import append, create, fixture_response
from core_r1_faults import Service
from http_fixture import Client, must
from migration_core_c1 import save
from research_acceptance import BODY, environment, prepare
from runtime_v030 import raw


CONTRACT = "history-source-selection@1"
OLD_GOAL = "Preserve the superseded inventory objective."
NEW_GOAL = "Compare evidence under the current inventory objective."
UNKNOWN = "The unconfirmed July stocking trial remains unknown."
OLD_DRAFT = "Unreviewed draft: the proposed July stocking trial was not verified."
ANALYZE = "Compare the two explicitly chosen historical inventory excerpts."
HELD = b"Private heading.\n"
OLD_LINE = "旧版：保留 11 个货架。\n".encode("utf-8")
OLD_EXTRA = b"Old uncertainty: the trial's applicability has not been verified.\n"
OLD_DOCUMENT = HELD + OLD_LINE + OLD_EXTRA
NEW_DOCUMENT = "现版：保留 17 个货架。\nCurrent rule applies only to the north storage room.\n".encode("utf-8")


def synthetic_reply(payload):
    question = payload["messages"][-1]["content"]
    if question == UNKNOWN:
        return 502, b'{"error":"controlled transport loss"}', {"X-Aegis-Provider-Outcome": "transport_unknown"}
    if question.startswith("Record the superseded inventory"):
        summary, citations = OLD_DRAFT, [1]
    elif question == ANALYZE:
        summary, citations = "The excerpts document different stock levels under different versions.", [2, 3]
    else:
        return fixture_response(payload)
    content = json.dumps({"summary": summary, "citations": citations})
    return json.dumps({"model": "aegis-synthetic", "choices": [
        {"finish_reason": "stop", "message": {"content": content}}
    ]}).encode()


def project_profiles(api, project, key, goals):
    base = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
    config = dict(base, provider="local", model="aegis-synthetic", budget=64000,
                  system="Read the selected synthetic inventory material and cite the supplied evidence.")
    for capability in {"model.invoke@1", config["capability"]}:
        permission(api, project, capability, True)
    manifests = []
    for version, goal in enumerate(goals, 1):
        payload = dict(config=config | {"goal": goal})
        route = project + "/agent-configs"
        if version == 1:
            must(api, "owner", "POST", route, dict(payload, profile=key), 201)
        else:
            must(api, "owner", "PUT", route + "/" + key, dict(payload, revision=version - 1))
        manifest = must(api, "owner", "POST", project + "/agent-manifests", {
            "request_key": f"{key}-{version}", "profile": key, "version": version,
            "contract_version": 2, "result_profile": "archive-draft",
        }, 201)
        manifests.append(manifest)
    return manifests


def exercise(app, api, dsn, sql, blob_dir, endpoint, window, calls, gate, report):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    project, material, _ = prepare(api)
    old_manifest, new_manifest = project_profiles(api, project, "a07-document", (OLD_GOAL, NEW_GOAL))

    def freeze(p, *sources):
        return must(typed, "editor", "POST", p + "/fixed-context-snapshots",
                    {"contract_version": 2, "sources": list(sources)}, 201)

    def convo(cid, p=project):
        return p + f"/conversations/{cid}"

    def draft(p, turn, states=("succeeded",)):
        return completion(api, p, turn, set(states))

    def start(p, manifest, snapshot, key, question):
        turn = create(api, p, manifest, snapshot, key, question)
        return turn["id"], draft(p, turn)

    def issue(source, destination, through, key):
        summary = must(api, "editor", "POST", convo(source) + "/history-summaries",
                       {"request_key": key, "through_seq": through}, 201)
        route = convo(destination) + "/history-grants"
        grant = must(api, "editor", "POST", route, {
            "request_key": key, "source_conversation_id": source,
            "summary_version": summary["version"], "summary_sha256": summary["sha256"],
        }, 201)
        return summary, grant["id"]

    def body(destination, snapshot, key, grant, sources, question=ANALYZE, p=project):
        revision = must(api, "editor", "GET", convo(destination, p))["revision"]
        return {"request_key": key, "revision": revision, "content": question,
                "context_snapshot_id": snapshot["id"], "history_grant_id": grant,
                "history_sources": {"contract": CONTRACT, "sources": sources}}

    def choice(invocation, citation, version, document, interval=None):
        item = {"invocation_id": invocation, "citation": citation, "version": version,
                "original_sha256": sha(document)}
        if interval is not None:
            item["range"] = interval
        return item

    def denied(name, actor, method, route, expected, data=None):
        count = len(calls)
        status, result = api.request(actor, method, route, data)
        assert status in expected, (name, status, result)
        assert len(calls) == count, (name, "unauthorized request reached receiver")
        result_text = json.dumps(result, ensure_ascii=False)
        for private in (OLD_LINE.decode().strip(), NEW_DOCUMENT.decode().splitlines()[0], OLD_DRAFT, UNKNOWN):
            assert private not in result_text, (name, "rejection disclosed historical data")
        report["rejections"][name] = {"status": status, "response": result, "receiver_requests": 0}

    def send(destination, request, p=project, states=("succeeded",)):
        turn = must(api, "editor", "POST", convo(destination, p) + "/messages", request, 202)
        return draft(p, turn, states)

    execution_count = sql("SELECT count(*) FROM executions")
    artifact = json.loads(raw(api, "editor", "POST", project +
        f"/artifact-streams?material_id={material}&name=inventory&filename=inventory.txt", OLD_DOCUMENT))
    artifact_id = artifact["id"]
    raw(api, "editor", "POST", project +
        f"/artifacts/{artifact_id}/streams?expected_revision=1&filename=inventory.txt", NEW_DOCUMENT)
    locator = {"kind": "artifact", "id": str(artifact_id), "role": "inventory-v1-locator",
               "version": 1, "origin": "explicit", "representation": "metadata",
               "original_sha256": sha(OLD_DOCUMENT)}
    old_pin = freeze(project, pin("artifact", artifact_id, "inventory-v1", OLD_DOCUMENT, version=1,
                                  span=(len(HELD), len(OLD_DOCUMENT))), locator)
    new_pin = freeze(project, pin("artifact", artifact_id, "inventory-v2", NEW_DOCUMENT, version=2))
    current_pin = freeze(project, pin("material", material, "recipient-scope", BODY))

    source, first = start(project, old_manifest, old_pin, "historical-v1", "Record the superseded inventory text.")
    second = draft(project, append(api, project, source, new_pin, "historical-v2", "Record the updated inventory text."))
    unknown = draft(project, append(api, project, source, new_pin, "historical-unknown", UNKNOWN), ("unknown",))
    before_source = must(api, "editor", "GET", convo(source))
    destination, recent = start(project, new_manifest, current_pin, "destination", "Use the current inventory objective.")
    summary, grant = issue(source, destination, 4, "two-version-consent")
    route = convo(destination) + "/messages"
    grant_route = convo(destination) + f"/history-grants/{grant}"

    source1 = choice(first["id"], 1, 1, OLD_DOCUMENT, {"start": len(HELD), "end": len(HELD + OLD_LINE)})
    source2 = choice(second["id"], 1, 2, NEW_DOCUMENT)
    location = choice(first["id"], 2, 1, OLD_DOCUMENT)
    request = body(destination, current_pin, "two-history-citations", grant, [source1, source2, location])
    report.update(initial=recent, parents=[first, second], unknown=unknown, summary=summary, selection_request=request)

    for key, override in (
            ("wrong_version", {"version": 2}),
            ("wrong_original_sha", {"original_sha256": "0" * 64}),
            ("outside_retained_range", {"range": {"start": 0, "end": len(HELD)}}),
            ("split_utf8_range", {"range": {"start": len(HELD) + 1, "end": len(HELD + OLD_LINE)}}),
            ("missing_range_endpoint", {"range": {"end": len(HELD + OLD_LINE)}}),
            ("unknown_outside_granted_prefix", {"invocation_id": unknown["id"]}),
            ("citation_missing_from_turn", {"citation": 9})):
        bad = body(destination, current_pin, key, grant, [source1 | override])
        denied(key, "editor", "POST", route, (400, 404, 409), bad)
    locator_with_range = location | {"range": {"start": len(HELD), "end": len(HELD + OLD_LINE)}}
    denied("locator_has_no_body", "editor", "POST", route, (400, 404, 409),
           body(destination, current_pin, "read-locator", grant, [locator_with_range]))
    denied("empty_selection", "editor", "POST", route, (400,),
           body(destination, current_pin, "empty-selection", grant, []))
    denied("null_selection_no_summary_fallback", "editor", "POST", route, (400,),
           dict(request, request_key="null-selection", history_sources=None))

    foreign, foreign_material, _ = prepare(api)
    foreign_manifest, = project_profiles(api, foreign, "a07-other", ("Use foreign synthetic scope.",))
    foreign_pin = freeze(foreign, pin("material", foreign_material, "foreign-scope", BODY))
    foreign_dest, _ = start(foreign, foreign_manifest, foreign_pin, "foreign-destination", "Read only this project.")
    foreign_body = body(foreign_dest, foreign_pin, "cross-project-reuse", grant, [source1], p=foreign)
    denied("cross_project_grant", "editor", "POST", convo(foreign_dest, foreign) + "/messages", (400, 403, 404), foreign_body)
    denied("other_actor", "owner", "POST", route, (403, 404), request)
    sibling, _ = start(project, new_manifest, current_pin, "sibling", "Keep this conversation separate.")
    denied("grant_for_other_destination", "editor", "POST", convo(sibling) + "/messages", (400, 403, 404),
           body(sibling, current_pin, "different-destination", grant, [source2]))

    blob = blob_dir / sha(OLD_DOCUMENT)[:2] / (sha(OLD_DOCUMENT) + ".blob")
    assert blob.read_bytes() == OLD_DOCUMENT
    moved = blob.with_suffix(".held")
    blob.rename(moved)
    try:
        denied("original_absent", "editor", "POST", route, (404, 409, 500), request)
    finally:
        moved.rename(blob)
    blob.write_bytes(b"X" + OLD_DOCUMENT[1:])
    try:
        denied("original_corrupt", "editor", "POST", route, (409, 500), request)
    finally:
        blob.write_bytes(OLD_DOCUMENT)

    call_count = len(calls)
    selected = send(destination, request)
    assert len(calls) == call_count + 1
    sent = calls[-1]
    payload = json.loads(sent["request_utf8"])
    messages = payload["messages"]
    assert messages == selected["effective_messages"]
    assert sha(selected["effective_messages_utf8"].encode()) == selected["input_sha256"]
    assert selected["wire_request_sha256"] == sent["request_sha256"] == sha(sent["request_utf8"].encode())
    assert messages[0]["role"] == "system" and NEW_GOAL in messages[0]["content"]
    assert OLD_GOAL not in sent["request_utf8"] and OLD_DRAFT not in sent["request_utf8"]
    assert UNKNOWN not in sent["request_utf8"] and OLD_EXTRA.decode().strip() not in sent["request_utf8"]
    assert "history_summary" not in sent["request_utf8"] and HELD.decode().strip() not in sent["request_utf8"]
    assert selected["provider_outcome"]["draft"]["citations"] == [2, 3]
    decoded = [json.loads(message["content"]) for message in messages[-5:-1]]
    assert decoded[0]["contract"] == CONTRACT, decoded[0]
    locators = decoded[0]["locators"]
    assert len(locators) == 1 and "content" not in locators[0] and "citation_index" not in locators[0]
    assert locators[0]["historical_origin"]["delivery"] == "reference_only"
    assert locators[0]["historical_origin"]["historical_citation"] == 2
    assert [doc["citation_index"] for doc in decoded[1:]] == [1, 2, 3]
    assert [doc["content"] for doc in decoded[1:]] == [BODY.decode(), OLD_LINE.decode(), NEW_DOCUMENT.decode()]
    for idx, (doc, ref, item, content) in enumerate(zip(decoded[2:], selected["source_refs"][1:],
            (source1, source2), (OLD_LINE, NEW_DOCUMENT), strict=True), 2):
        assert ref["citation_index"] == idx and ref["version"] == item["version"]
        assert str(ref["id"]) == str(artifact_id)
        assert doc["historical_origin"] == ref["historical_origin"]
        origin = ref["historical_origin"]
        assert origin["invocation_id"] == item["invocation_id"]
        assert origin["historical_citation"] == 1 and origin["grant_id"] == grant
        assert origin["source_conversation_id"] == source
        assert origin["input_sha256"] == (first if idx == 2 else second)["input_sha256"]
        assert origin["delivery"] == ("exact_range" if idx == 2 else "full_text")
        assert ref["original_sha256"] == item["original_sha256"]
        assert ref["excerpt_sha256"] == sha(content)
        assert ref["range"] == item.get("range", {"start": 0, "end": len(content)})
    assert [(g["grant_id"], g["direct_use"]) for g in selected["history_grants"]] == [(grant, True)]
    rendered, ids = tokenized(endpoint, messages)
    capacity = selected["capacity"]
    assert capacity["input_tokens"] == len(ids)
    assert capacity["rendered_sha256"] == sha(rendered.encode())
    report["selected"] = {"ledger": selected, "receiver": sent, "recomputed_input_tokens": len(ids)}

    same = must(api, "editor", "POST", route, request, 202)
    assert same["invocation_id"] == selected["id"] and len(calls) == call_count + 1
    changed = request | {"history_sources": {"contract": CONTRACT, "sources": [source1]}}
    denied("changed_selection_same_request_key", "editor", "POST", route, (409,), changed)
    assert must(api, "editor", "GET", convo(source)) == before_source

    # The destination can continue normally. A07 source bodies are not silently
    # repeated without an explicit read in a later turn.
    follow = draft(project, append(api, project, destination, current_pin, "no-reselection",
                                   "Use only the current recipient document now."))
    recent_messages = json.dumps(follow["effective_messages"], ensure_ascii=False)
    assert OLD_LINE.decode().strip() not in recent_messages and NEW_DOCUMENT.decode().splitlines()[0] not in recent_messages
    assert [(g["grant_id"], g["direct_use"]) for g in follow["history_grants"]] == [(grant, False)]
    report["without_reselection"] = follow

    legacy, _ = start(project, new_manifest, current_pin, "legacy-destination", "Open a legacy import control.")
    previous, full_grant = issue(source, legacy, 2, "legacy-grant")
    full = draft(project, append(api, project, legacy, current_pin, "legacy-import",
                                 "Display the original full-summary import.", history_grant_id=full_grant))
    assert json.loads(calls[-1]["request_utf8"])["messages"] == full["effective_messages"]
    import_record = json.loads(full["effective_messages"][-3]["content"])
    assert import_record["representation"] == "history_summary"
    assert import_record["content"] == previous["content"] and import_record["summary_sha256"] == previous["sha256"]
    report["legacy_full_summary"] = {"grant_id": full_grant, "prior_summary_sha256": previous["sha256"],
                                     "ledger": full, "receiver": calls[-1]}

    # Verify that selected sources remain required by the capacity gate.
    count = len(calls)
    over_question = "Limit check" + " x" * window
    oversized = send(destination, body(destination, current_pin, "capacity-over", grant, [source1, source2],
                                       over_question), states=("input_rejected",))
    assert oversized["capacity_status"] == "budget_exceeded"
    assert oversized["capacity"]["input_tokens"] > oversized["capacity"]["available_input_tokens"]
    assert len(oversized["source_refs"]) == 3
    assert len(calls) == count and not oversized.get("wire_request_sha256")
    report["capacity_rejected"] = {"ledger": oversized, "receiver_requests": 0}

    # A derived summary carries upstream consent. Use its recipient-local
    # citation 1 so this case isolates inherited authority rather than range logic.
    child_summary, child_grant = issue(destination, sibling, 4, "derived-consent")
    child_request = body(sibling, current_pin, "child-import", child_grant,
                         [choice(selected["id"], 1, 1, BODY)], "Read one granted older citation.")
    child = send(sibling, child_request)
    assert {(g["grant_id"], g["direct_use"]) for g in child["history_grants"]} == {(grant, False), (child_grant, True)}
    report["derived"] = {"summary": child_summary, "ledger": child}

    # Withdraw while the existing provider checkpoint is in flight, then verify
    # that even an otherwise valid response cannot be persisted.
    gate["mode"] = "pause_fixture"
    gate["entered"].clear()
    gate["release"].clear()
    pending = must(api, "editor", "POST", route,
                   body(destination, current_pin, "in-flight", grant, [source1], "Verify the revocation fence."), 202)
    try:
        assert gate["entered"].wait(20), "receiver never reached the dispatch checkpoint"
        must(api, "editor", "DELETE", grant_route)
    finally:
        gate["release"].set()
        gate["mode"] = "fixture"
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        terminal = sql(f"SELECT state FROM coreb_invocations WHERE id={int(pending['invocation_id'])}")
        if terminal == "revoked":
            break
        time.sleep(.04)
    assert terminal == "revoked", terminal
    report["in_flight"] = {"invocation_id": pending["invocation_id"], "terminal_state": terminal}
    denied("revoked_idempotent_reuse", "editor", "POST", route, (403, 404, 409), request)
    denied("revoked_prepared_invocation", "editor", "GET", project + f"/invocations/{selected['id']}", (403, 404))
    denied("transitive_reuse_after_upstream_revocation", "editor", "POST", convo(sibling) + "/messages",
           (403, 404, 409), child_request)
    denied("transitive_ledger_after_upstream_revocation", "editor", "GET", project + f"/invocations/{child['id']}", (403, 404))

    parked_dest, _ = start(project, new_manifest, current_pin, "parked-destination", "Prepare a separate source check.")
    _, parked_grant = issue(source, parked_dest, 2, "parked-consent")
    parked_body = body(parked_dest, current_pin, "parked", parked_grant, [source1], "Read the earlier pinned excerpt.")
    expected_id = int(sql("SELECT last_value+1 FROM coreb_invocations_id_seq"))
    count = len(calls)
    psql = Path(os.environ.get("PGBIN", "/usr/lib/postgresql/18/bin")) / "psql"
    with subprocess.Popen([psql, "-XqAt", "-v", "ON_ERROR_STOP=1", dsn],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as owner:
        try:
            owner.stdin.write(f"SELECT pg_try_advisory_lock(hashtextextended('coreb:invocation:'||{expected_id}::text,0));\n")
            owner.stdin.flush()
            assert owner.stdout.readline().strip() == "t"
            accepted = must(api, "editor", "POST", convo(parked_dest)+"/messages", parked_body, 202)
            assert accepted["invocation_id"] == expected_id and accepted["state"] == "accepted"
            assert sql(f"SELECT state FROM coreb_invocations WHERE id={expected_id}") == "accepted"
            app.kill()
            blob.rename(moved)
        finally:
            owner.communicate("\\q\n", timeout=8)
    try:
        api = Client(app.start(), api.tokens)
        rejected = draft(project, accepted, ("input_rejected",))
        assert rejected["capacity_status"] == "input_changed" and not rejected.get("wire_request_sha256")
        assert len(calls) == count
        report["pre_dispatch_source_lost"] = {"ledger": rejected, "after_restart": True, "receiver_requests": 0}
    finally:
        moved.rename(blob)

    # A different live grant is invalidated by membership epoch change.
    epoch_dest, _ = start(project, new_manifest, current_pin, "epoch-destination", "Read the member-scoped recipient note.")
    _, epoch_grant = issue(source, epoch_dest, 2, "epoch-consent")
    epoch_route = convo(epoch_dest) + "/messages"
    epoch_body = body(epoch_dest, current_pin, "epoch-reuse", epoch_grant, [source1], "Use an explicitly granted earlier range.")
    member = project + "/members"
    must(api, "owner", "PUT", member, {"member": "editor", "role": "viewer"}, 204)
    denied("member_revoked", "editor", "POST", epoch_route, (403, 404), epoch_body)
    must(api, "owner", "PUT", member, {"member": "editor", "role": "editor"}, 204)
    denied("old_member_generation_after_regrant", "editor", "POST", epoch_route, (403, 404), epoch_body)

    assert all(frame["mode"] in ("fixture", "pause_fixture") for frame in calls)
    assert sql("SELECT count(*) FROM executions") == execution_count
    report["local_receiver_requests"] = len(calls)
    report["real_model_generations"] = 0
    report["tool_executions"] = 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--context-window", default=4096, type=int, choices=(4096, 8192))
    args = parser.parse_args()
    if args.out.exists():
        parser.error(f"output already exists: {args.out}")
    args.out.parent.mkdir(parents=True, exist_ok=True)
    report = {"contract": CONTRACT, "status": "unverified", "rejections": {}, "context_window": args.context_window}
    try:
        with TemporaryDirectory(prefix="a07-history-", dir="/tmp") as folder:
            tmp = Path(folder)
            with database(tmp) as (dsn, sql, _):
                binary, env, tokens = environment(tmp, dsn)
                base_env = {"AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES", "AEGIS_WORKERS"}
                env = {k: v for k, v in env.items()
                       if (k in base_env or not k.startswith("AEGIS_")) and not k.upper().endswith("_API_KEY")}
                blobs = tmp / "blobs"
                blobs.mkdir(mode=0o700)
                with local_server(args.server.resolve(), args.model.resolve(), args.context_window) as native:
                    with recording_relay(native, synthetic_reply) as (endpoint, calls, gate, timings):
                        gate["mode"] = "fixture"
                        deployment = write_contract(tmp / "capacity.json", endpoint, args.server, args.model,
                                                    reserve=700, context_window=args.context_window)
                        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                                   AEGIS_BLOB_DIR=str(blobs), AEGIS_MODEL_CAPACITY_FILE=str(deployment))
                        report.update(receiver_frames=calls, receiver_timings=timings)
                        app = Service(binary, env)
                        try:
                            api = Client(app.start(), tokens)
                            exercise(app, api, dsn, sql, blobs, endpoint, args.context_window, calls, gate, report)
                        finally:
                            app.kill()
        report["status"] = "passed"
        print(f"PASS A07 actual selection, {len(report['rejections'])} negative checks, and capacity rejection without dispatch")
    except Exception as error:
        report.update(status="failed", failure=repr(error))
        raise
    finally:
        save(args.out, report)


if __name__ == "__main__":
    main()
