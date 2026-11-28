"""A06 assertions for the B.04 runner against real local fixtures and PostgreSQL."""

import json

from core_c1_joint import completion, pin
from core_c2_quality import append, create, fixture_response
from counter_research_b04 import fixture_reply
from http_fixture import Client, must
from provider_runtime_b01 import sha
from research_acceptance import prepare
from runtime_v030 import raw


STDERR = "B05.2 synthetic counter diagnostic: input processed\n"
UNKNOWN_QUESTION = "Record this synthetic note with unavailable provider outcome."


def deterministic_reply(payload):
    question = payload["messages"][-1]["content"]
    if question == UNKNOWN_QUESTION:
        return 502, b'{"error":"controlled transport loss"}', {"X-Aegis-Provider-Outcome": "transport_unknown"}
    if "State and constraints: " in question:
        result = fixture_reply(payload)
        # A later historical handoff must preserve the open question as a draft.
        envelope = json.loads(result)
        message = envelope["choices"][0]["message"]
        answer = json.loads(message["content"])
        answer["unresolved"] = ["Behavior outside the pinned samples remains unverified."]
        message["content"] = json.dumps(answer)
        return json.dumps(envelope).encode()
    return fixture_response(payload)


def verify_stderr(ledgers, evidence, frames):
    outcomes = []
    for item in evidence:
        action, execution = item["action"], item["execution"]
        member = next(x for x in execution["output_members"] if x["role"] == "stderr")
        raw_capture = item["output_utf8"]["stderr"]
        assert sha(raw_capture.encode()) == member["sha256"]
        idx = next(i for i, x in enumerate(ledgers) if x["id"] == item["followup_invocation"])
        ledger = ledgers[idx]
        wire = json.loads(frames[idx]["request_utf8"])["messages"]
        assert wire == ledger["effective_messages"]
        state = json.loads(next(x["content"] for x in wire if x["content"].startswith('{"contract":"research-working-state@1"')))
        experiment = next(x for x in state["experiment_evidence"]["runs"] if x["execution_id"] == str(action["execution_id"]))
        stderr = next(x for x in experiment["members"] if x["role"] == "stderr")
        assert not stderr.get("capture_truncated")
        if action["control"] == "compare_reference":
            assert raw_capture == STDERR and len(raw_capture.encode()) == 52 and stderr["coverage"] == "full_text"
            citation = stderr["current_citation"]
            at = next(i for i, row in enumerate(wire) if row["content"].startswith('{"contract":"research-working-state@1"'))
            sent = json.loads(wire[at + citation]["content"])
            assert sent["citation_index"] == citation and sent["id"] == str(member["artifact_id"])
            assert sent["version"] == member["artifact_version"] and sent["range"] == {"start": 0, "end": 52}
            assert sent["content"] == raw_capture and sent["original_sha256"] == sent["excerpt_sha256"] == member["sha256"]
            assert sent["output"] == {"execution_id": str(action["execution_id"]), "role": "stderr", "ordinal": 0}
        else:
            assert raw_capture == "" and stderr["coverage"] == "empty_verified" and not stderr.get("current_citation")
            sent = None
        outcomes.append(dict(member=member, delivery=stderr, sent=sent, invocation_id=ledger["id"],
                             wire_request_sha256=ledger["wire_request_sha256"]))
    assert any(x["delivery"]["coverage"] == "full_text" for x in outcomes)
    return outcomes


def verify_handoff(api, project, plan, check, evidence, blobs):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    material = must(api, "editor", "POST", project+"/materials", {"name":"A06 manual", "body":"Synthetic inventory"}, 201)["id"]
    original = "Version one: retain 11 bins.\n".encode()
    amended = "Version two: retain 17 bins.\n".encode()
    artifact = json.loads(raw(api, "editor", "POST", project+f"/artifact-streams?material_id={material}&name=inventory&filename=inventory.txt", original))
    item = project+f"/artifacts/{artifact['id']}"
    raw(api, "editor", "POST", item+"/streams?expected_revision=1&filename=inventory.txt", amended)
    snapshots = [
        must(typed, "editor", "POST", project+"/fixed-context-snapshots", {
            "contract_version": 2, "sources": [pin("artifact", artifact["id"], "manual", body, version=version)]
        }, 201)
        for version, body in enumerate((original, amended), 1)
    ]

    config = must(api, "owner", "GET", project+"/agent-configs/document-review")["config"]
    config.update(provider="local", model="aegis-synthetic", budget=64000, system="Read the fixed manual and cite it.")
    profile = "a06-manual"
    manifests = []
    for version, goal in enumerate(("Review the old inventory rule.", "Review the current inventory rule."), 1):
        if version == 1:
            must(api, "owner", "POST", project+"/agent-configs", {"profile": profile, "config": dict(config, goal=goal)}, 201)
        else:
            must(api, "owner", "PUT", project+f"/agent-configs/{profile}", {"revision": 1, "config": dict(config, goal=goal)})
        manifests.append(must(api, "owner", "POST", project+"/agent-manifests", {
            "request_key": f"manual-manifest-{version}", "profile": profile, "version": version,
            "contract_version": 2, "result_profile": "archive-draft",
        }, 201))
    old, current = manifests
    a = create(api, project, old, snapshots[0], "old-session", "Record the first inventory version.")
    a_ledger = completion(api, project, a, {"succeeded"})
    b = append(api, project, a["id"], snapshots[1], "later-source", "Record the second inventory source.")
    b_ledger = completion(api, project, b, {"succeeded"})
    latest = append(api, project, a["id"], snapshots[1], "unknown-note", UNKNOWN_QUESTION)
    unknown = completion(api, project, latest, {"unknown"})
    dest = create(api, project, current, snapshots[1], "dest-session", "Adopt the new inventory objective.")
    completion(api, project, dest, {"succeeded"})
    dest_path = project+f"/conversations/{dest['id']}"
    destination_before = must(api, "editor", "GET", dest_path)

    def grant(source, through, key):
        summary = must(api, "editor", "POST", project+f"/conversations/{source}/history-summaries",
                       {"request_key": key, "through_seq": through}, 201)
        entry = must(api, "editor", "POST", dest_path+"/history-grants",
                     {"request_key": key, "source_conversation_id": source,
                      "summary_version": summary["version"], "summary_sha256": summary["sha256"]}, 201)
        return dest_path+f"/history-grants/{entry['id']}/handoff"

    def base_read(path):
        return must(api, "editor", "GET", path)

    route = grant(a["id"], 4, "manual-handoff")
    historical = base_read(route+f"?unknown_invocation_id={unknown['id']}")
    assert historical["source_manifest"]["manifest_version"] == 1
    assert historical["destination_manifest"]["manifest_version"] == 2
    assert historical["source_manifest"]["configured_goal"] != historical["destination_manifest"]["configured_goal"]
    assert historical["historical_research"] is None
    assert historical["unknown_invocation"] == {"invocation_id": unknown["id"], "user_seq": 5, "state": "unknown"}
    assert historical["origin"]["input_sha256"] == b_ledger["input_sha256"]
    assert all("content" not in x for x in historical["sources"])
    second = base_read(route+"?citation=1")["source"]
    first_route = route+f"?invocation_id={a_ledger['id']}"
    first = base_read(first_route+"&citation=1")["source"]
    assert first["content"].encode() == original and first["version"] == 1 and first["excerpt_sha256"] == sha(original)
    assert second["content"].encode() == amended and second["version"] == 2 and second["excerpt_sha256"] == sha(amended)
    old_question = base_read(first_route+"&message_seq=1")
    assert old_question["origin"]["input_sha256"] == a_ledger["input_sha256"]
    assert old_question["content"] == "Record the first inventory version."
    assert old_question["message"]["sha256"] == sha(old_question["content"].encode())
    statuses = {}

    def deny(name, url, expected, actor="editor"):
        code, result = api.request(actor, "GET", url)
        assert code in expected and "content" not in result, (name, code, result)
        statuses[name] = code

    deny("unknown_input_outside_prefix", route+f"?invocation_id={unknown['id']}&message_seq=5", (404,))
    deny("other_actor", route, (403, 404), "owner")
    other, _, _ = prepare(api)
    deny("other_project", route.replace(project+"/", other+"/", 1), (403, 404))
    blob = blobs / sha(original)[:2] / (sha(original)+".blob")
    assert blob.read_bytes() == original
    blob.rename(blob.with_suffix(".held"))
    try:
        deny("missing_original", first_route+"&citation=1", (404, 409, 500))
    finally:
        blob.with_suffix(".held").rename(blob)
    blob.write_bytes(b"X"+original[1:])
    try:
        deny("corrupt_original", first_route+"&citation=1", (409, 500))
    finally:
        blob.write_bytes(original)
    assert base_read(first_route+"&citation=1")["source"] == first

    study = grant(check["conversation_id"], len(check["invocations"])*2, "study-handoff")
    research = base_read(study)
    state = research["historical_research"]
    assert state["goal"]["record"]["id"] == str(plan["goal_id"])
    assert state["goal"]["record"]["revision"] == plan["goal_version"]
    assert any("outside the pinned samples" in x["text"] for x in state["unresolved"])
    assert len(state["observations"]) == len(evidence)
    for obs in state["observations"]:
        mapped = next(x for x in research["sources"] if x["historical_citation"] == obs["current_citation"])
        assert mapped["output"]["execution_id"] == obs["execution"]["id"]
        restored = base_read(study+f"?citation={obs['current_citation']}")["source"]
        assert restored["content"] == next(x["output_utf8"]["stdout"] for x in evidence
                                           if str(x["action"]["execution_id"]) == obs["execution"]["id"])
    assert must(api, "editor", "GET", dest_path) == destination_before
    must(api, "editor", "DELETE", route.removesuffix("/handoff"))
    deny("revoked_source", first_route+"&citation=1", (403, 404))
    deny("revoked_message", first_route+"&message_seq=1", (403, 404))
    deny("revoked_summary", route.removesuffix("/handoff"), (403, 404))
    must(api, "owner", "PUT", project+"/members", {"member":"editor", "role":"viewer"}, 204)
    deny("old_member_generation", study, (403, 404))
    deny("no_project_access_to_original_blob", item+"/versions/1/content", (403, 404), "outside")
    must(api, "owner", "PUT", project+"/members", {"member":"editor", "role":"editor"}, 204)
    deny("regranted_member_old_generation", study, (403, 404))
    return dict(ordinary=historical, version1=first, version2=second, original_message=old_question,
                research=research, unknown_ledger_state=unknown["state"], rejection_statuses=statuses, restored=True)
