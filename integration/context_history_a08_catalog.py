"""Verify the A08 history catalog through local HTTP and deterministic replies."""
import argparse
import json
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.parse import urlencode

from acceptance import database
from agent_local_model import local_server
from context_history_a07 import (
    ANALYZE, CONTRACT as SELECT_CONTRACT, HELD, NEW_DOCUMENT, NEW_GOAL, OLD_DOCUMENT,
    OLD_DRAFT, OLD_EXTRA, OLD_GOAL, OLD_LINE, UNKNOWN, project_profiles, synthetic_reply,
)
from core_c1_joint import completion, pin, recording_relay
from core_c1_tokenizer import sha, write_contract
from core_c2_quality import append, create
from core_r1_faults import Service
from http_fixture import Client, must
from migration_core_c1 import save
from research_acceptance import BODY, environment, node, prepare
from runtime_v030 import raw


CONTRACT = "context-history-catalog@1"
OBSERVATION = "Recorded observation: synthetic stock count matched the inventory."
RATIONALE = "Named reviewer verified the synthetic observation against its fixed excerpt."


def reviewed_observation(api, project, material, artifact):
    goal = node(api, project, artifact, "goal", "catalog-goal", "Check the inventory.")
    conclusion = node(api, project, artifact, "conclusion", "catalog-finding", "Inventory matched.")
    obs = node(api, project, artifact, "observation", "catalog-observation", OBSERVATION)
    evidence = must(api, "editor", "POST", project + "/evidence",
                    {"material_id": material, "note": "Synthetic recorded evidence."}, 201)
    link = must(api, "editor", "POST", project + "/evidence-links",
                {"evidence_id": evidence["id"], "observation_id": obs["id"], "observation_version": 1}, 201)
    must(api, "editor", "POST", project + f"/graphs/exploration/nodes/{obs['id']}/edges",
         {"from_version": 1, "to_version": 1, "to_node_id": conclusion["id"], "kind": "supports"}, 201)
    finding = must(api, "editor", "POST", project + "/findings",
                   {"goal_id": goal["id"], "goal_version": 1, "conclusion_id": conclusion["id"],
                    "conclusion_version": 1}, 201)
    review = must(api, "owner", "POST", project + f"/findings/{finding['id']}/reviews",
                  {"revision": 1, "status": "confirmed", "link_id": link["id"], "rationale": RATIONALE}, 201)
    return (pin("observation", obs["id"], "recorded-observation", OBSERVATION.encode()),
            pin("review", review["id"], "named-review", RATIONALE.encode(), version=2))


def exercise(api, sql, blobs, calls, report):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    project, material, _ = prepare(api)
    old_manifest, new_manifest = project_profiles(api, project, "a08-catalog", (OLD_GOAL, NEW_GOAL))
    count_executions = sql("SELECT count(*) FROM executions")

    def freeze(*sources):
        return must(typed, "editor", "POST", project + "/fixed-context-snapshots",
                    {"contract_version": 2, "sources": list(sources)}, 201)

    artifact = json.loads(raw(api, "editor", "POST", project +
                              f"/artifact-streams?material_id={material}&name=inventory&filename=inventory.txt",
                              OLD_DOCUMENT))["id"]
    raw(api, "editor", "POST", project + f"/artifacts/{artifact}/streams?expected_revision=1&filename=inventory.txt",
        NEW_DOCUMENT)
    locator = dict(kind="artifact", id=str(artifact), role="locator", version=1, origin="explicit",
                   representation="metadata", original_sha256=sha(OLD_DOCUMENT))
    material_pin = pin("material", material, "inventory-reference", BODY)
    v1 = freeze(pin("artifact", artifact, "inventory-v1", OLD_DOCUMENT,
                    span=(len(HELD), len(OLD_DOCUMENT))), locator, material_pin,
                *reviewed_observation(api, project, material, artifact))
    v2 = freeze(pin("artifact", artifact, "inventory-v2", NEW_DOCUMENT, version=2))
    current = freeze(material_pin)
    start = create(api, project, old_manifest, v1, "catalog-v1", "Record the superseded inventory text.")
    source = start["id"]
    first = completion(api, project, start, {"succeeded"})
    second = completion(api, project, append(api, project, source, v2, "catalog-v2",
                                            "Record the updated inventory text."), {"succeeded"})
    unknown = completion(api, project, append(api, project, source, v2, "catalog-unknown", UNKNOWN), {"unknown"})
    summary = must(api, "editor", "POST", project + f"/conversations/{source}/history-summaries",
                   {"request_key": "catalog-summary", "through_seq": 4}, 201)

    def destination(key):
        turn = create(api, project, new_manifest, current, key, "Use the current inventory objective.")
        completion(api, project, turn, {"succeeded"})
        cid = turn["id"]
        grant = must(api, "editor", "POST", project + f"/conversations/{cid}/history-grants",
                     {"request_key": key, "source_conversation_id": source,
                      "summary_version": summary["version"], "summary_sha256": summary["sha256"]}, 201)
        return cid, project + f"/conversations/{cid}/history-grants/{grant['id']}", grant["id"]

    dest, grant_path, grant = destination("catalog-destination")
    _, epoch_path, _ = destination("catalog-epoch")
    catalog = grant_path + "/catalog"
    forbidden_text = (HELD.decode().strip(), OLD_LINE.decode().strip(), OLD_EXTRA.decode().strip(),
                      NEW_DOCUMENT.decode().splitlines()[0], OLD_DRAFT, UNKNOWN, OBSERVATION, RATIONALE)

    def no_body(value):
        wire = json.dumps(value, ensure_ascii=False)
        assert all(piece not in wire for piece in forbidden_text), "catalog disclosed body text"
        if isinstance(value, dict):
            assert not {"content", "body", "effective_messages", "rationale"}.intersection(value)
            for child in value.values():
                no_body(child)
        if isinstance(value, list):
            for child in value:
                no_body(child)

    def get(path):
        count = len(calls)
        page = must(api, "editor", "GET", path)
        assert len(calls) == count, "history GET dispatched a model request"
        return page

    def denied(name, path, expected, actor="editor"):
        count = len(calls)
        code, response = api.request(actor, "GET", path)
        assert code in expected, (name, code, response)
        no_body(response)
        assert len(calls) == count, "rejected catalog GET dispatched a model request"
        report["rejections"][name] = code

    pages, items = [], []
    query = {"limit": 2}
    for _ in range(16):
        page = get(catalog + "?" + urlencode(query))
        assert page["contract"] == CONTRACT and 0 < len(page["items"]) <= query["limit"]
        no_body(page)
        pages.append(page)
        items.extend(page["items"])
        if not page.get("next"):
            break
        last = page["items"][-1]
        assert page["next"] == {"turn_seq": last["turn_seq"], "ordinal": last["ordinal"]}
        query |= {"after_turn_seq": last["turn_seq"], "after_ordinal": last["ordinal"]}
    else:
        raise AssertionError("catalog cursor did not terminate")
    whole = get(catalog + "?limit=32")
    assert items == whole["items"] and not whole.get("next")
    keys = [(int(item["turn_seq"]), int(item["ordinal"])) for item in items]
    assert keys == sorted(set(keys)) and {seq for seq, _ in keys} == {1, 3}
    assert {int(item["origin"]["invocation_id"]) for item in items} == {first["id"], second["id"]}
    by_source = {(int(item["origin"]["invocation_id"]), item["source"]["historical_citation"]): item
                 for item in items if item.get("source")}
    assert len(by_source) == 6
    for inv, number, document, version, availability in (
        (first, 1, OLD_DOCUMENT, 1, "verified_range"),
        (first, 2, OLD_DOCUMENT, 1, "locator_only"),
        (second, 1, NEW_DOCUMENT, 2, "verified_range"),
    ):
        item = by_source[(inv["id"], number)]
        assert item["body_availability"] == availability
        assert str(item["source"]["id"]) == str(artifact)
        assert item["source"]["version"] == version and item["source"]["original_sha256"] == sha(document)
        assert item["applicability"] == ("superseded" if version == 1 else "current")
        assert item.get("current_version", 2) == 2
    assert by_source[(first["id"], 1)]["source"]["range"] == {"start": len(HELD), "end": len(OLD_DOCUMENT)}
    assert not by_source[(first["id"], 2)]["source"].get("range")
    assert {item["record_type"] for item in items} >= {"material", "recorded_observation", "named_review", "model_draft"}
    drafts = [item for item in items if item["record_type"] == "model_draft"]
    assert len(drafts) == 2 and all(item["body_availability"] == "retained_message" for item in drafts)
    assert all(int(item["origin"]["invocation_id"]) != unknown["id"] for item in items)
    draft = next(item for item in drafts if int(item["origin"]["invocation_id"]) == first["id"])
    restored = get(grant_path + f"/handoff?invocation_id={first['id']}&message_seq={draft['message']['seq']}")
    assert restored["message"] == draft["message"] and restored["message"]["role"] == "assistant_draft"
    assert OLD_DRAFT in restored["content"]
    assert restored["message"]["sha256"] == sha(restored["content"].encode())
    report.update(pages=pages, original_draft=restored)

    first_cursor = pages[0]["next"]
    later_page = "?" + urlencode({"limit": 2, "after_turn_seq": first_cursor["turn_seq"],
                                  "after_ordinal": first_cursor["ordinal"]})
    foreign, _, _ = prepare(api)
    denied("cross_project", catalog.replace(project + "/", foreign + "/", 1) + later_page, (403, 404))
    denied("other_member", catalog, (403, 404), "viewer")
    denied("outside", catalog, (403, 404), "outside")
    for key, suffix in (("invalid_limit", "?limit=0"), ("oversized_limit", "?limit=100000"),
                        ("partial_cursor", "?after_turn_seq=1"), ("non_numeric_cursor", "?after_turn_seq=x&after_ordinal=1"),
                        ("negative_cursor", "?after_turn_seq=1&after_ordinal=-1")):
        denied(key, catalog + suffix, (400,))

    blob = blobs / sha(OLD_DOCUMENT)[:2] / (sha(OLD_DOCUMENT) + ".blob")
    moved = blob.with_suffix(".held")
    assert blob.read_bytes() == OLD_DOCUMENT
    blob.rename(moved)
    try:
        denied("missing_original_on_page", catalog + later_page, (409, 500))
    finally:
        moved.rename(blob)
    blob.write_bytes(b"X" + OLD_DOCUMENT[1:])
    try:
        denied("corrupt_original_on_page", catalog + later_page, (409, 500))
    finally:
        blob.write_bytes(OLD_DOCUMENT)
    assert get(catalog + "?limit=32") == whole

    review = next(item for item in items if item["record_type"] == "named_review")
    observation = next(item for item in items if item["record_type"] == "recorded_observation")
    assert review["review"]["actor"] == "owner" and review["review"]["status"] == "confirmed"
    evidence, = review["review"]["evidence"]
    assert evidence["relation"] == "supports" and evidence["observation_id"] == observation["source"]["id"]
    assert evidence["artifact_id"] == str(artifact) and evidence["artifact_sha256"] == sha(OLD_DOCUMENT)
    assert review["applicability"] == observation["applicability"] == "current"
    assert review["object_updated_at"] and observation["object_updated_at"]
    finding_path = project + f"/findings/{review['review']['finding_id']}"
    finding = get(finding_path)
    must(api, "owner", "POST", finding_path + "/reviews",
         {"revision": finding["revision"], "status": "insufficient",
          "rationale": "The new review requests additional synthetic evidence."}, 201)
    must(api, "editor", "DELETE", project + f"/graphs/exploration/nodes/{observation['source']['id']}",
         {"revision": observation["source"]["version"]}, 204)
    changed = get(catalog + "?limit=32")
    no_body(changed)
    changed_items = {(int(item["turn_seq"]), int(item["ordinal"])): item for item in changed["items"]}
    assert list(changed_items) == keys
    superseded = changed_items[(int(review["turn_seq"]), int(review["ordinal"]))]
    archived = changed_items[(int(observation["turn_seq"]), int(observation["ordinal"]))]
    assert superseded["applicability"] == "superseded" and superseded["current_version"] == finding["revision"] + 1
    assert superseded["review"] == review["review"]
    assert archived["applicability"] == "archived"
    for earlier, later in ((review, superseded), (observation, archived)):
        assert earlier["origin"] == later["origin"] and earlier["source"] == later["source"]
        assert later["object_updated_at"] > earlier["object_updated_at"]
    report["lifecycle_transitions"] = {"superseded_review": superseded, "archived_observation": archived}

    def selection(invocation, version, content, interval=None):
        value = dict(invocation_id=invocation, citation=1, version=version, original_sha256=sha(content))
        return value if interval is None else value | {"range": interval}

    choice = [selection(first["id"], 1, OLD_DOCUMENT, {"start": len(HELD), "end": len(HELD + OLD_LINE)}),
              selection(second["id"], 2, NEW_DOCUMENT)]
    selected = completion(api, project, append(api, project, dest, current, "catalog-selected", ANALYZE,
                                               history_grant_id=grant,
                                               history_sources={"contract": SELECT_CONTRACT, "sources": choice}),
                          {"succeeded"})
    assert selected["provider_outcome"]["draft"]["citations"] == [2, 3]
    assert selected["wire_request_sha256"] == calls[-1]["request_sha256"]
    wire = json.loads(calls[-1]["request_utf8"])
    assert wire["messages"] == selected["effective_messages"]
    assert OLD_LINE.decode() in [json.loads(msg["content"]).get("content") for msg in wire["messages"][-3:-1]]
    report["a07_selection"] = {"invocation_id": selected["id"], "wire_sha256": selected["wire_request_sha256"]}

    must(api, "editor", "DELETE", grant_path)
    denied("revoked_grant_later_page", catalog + later_page, (403, 404))
    assert get(epoch_path + "/catalog?limit=32")["contract"] == CONTRACT
    must(api, "owner", "PUT", project + "/members", {"member": "editor", "role": "viewer"}, 204)
    denied("downgraded_member", epoch_path + "/catalog", (403, 404))
    must(api, "owner", "PUT", project + "/members", {"member": "editor", "role": "editor"}, 204)
    denied("old_generation_after_regrant", epoch_path + "/catalog", (403, 404))
    assert sql("SELECT count(*) FROM executions") == count_executions
    assert all(frame["mode"] == "fixture" for frame in calls)
    report.update(items=len(items), receiver_requests=len(calls), real_model_generations=0, tool_executions=0)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", type=Path, required=True)
    parser.add_argument("--model", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if args.out.exists():
        parser.error(f"output already exists: {args.out}")
    args.out.parent.mkdir(parents=True, exist_ok=True)
    report = {"contract": CONTRACT, "status": "unverified", "rejections": {}}
    try:
        with TemporaryDirectory(prefix="a08-catalog-", dir="/tmp") as folder:
            temp = Path(folder)
            with database(temp) as (dsn, sql, _):
                binary, env, tokens = environment(temp, dsn)
                base_env = {"AEGIS_DSN", "AEGIS_ADDR", "AEGIS_IDENTITIES", "AEGIS_WORKERS"}
                env = {key: val for key, val in env.items()
                       if (key in base_env or not key.startswith("AEGIS_")) and not key.upper().endswith("_API_KEY")}
                blobs = temp / "blobs"
                blobs.mkdir(mode=0o700)
                with local_server(args.server.resolve(), args.model.resolve(), 8192) as native:
                    with recording_relay(native, synthetic_reply) as (endpoint, calls, gate, _):
                        gate["mode"] = "fixture"
                        capacity = write_contract(temp / "capacity.json", endpoint, args.server, args.model,
                                                  reserve=700, context_window=8192)
                        env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID="aegis-synthetic",
                                   AEGIS_BLOB_DIR=str(blobs), AEGIS_MODEL_CAPACITY_FILE=str(capacity))
                        app = Service(binary, env)
                        try:
                            exercise(Client(app.start(), tokens), sql, blobs, calls, report)
                        finally:
                            app.kill()
        report["status"] = "passed"
        print(f"PASS A08 catalog, {report['items']} metadata records and {len(report['rejections'])} negative checks")
    except Exception as error:
        report.update(status="failed", failure=repr(error))
        raise
    finally:
        save(args.out, report)


if __name__ == "__main__":
    main()
