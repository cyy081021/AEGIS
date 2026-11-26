"""Independent extractive retention evaluation on a synthetic document holdout.

Run via integration/core_c2_joint.py. Both arms begin at the identical archived
C.1 DB/Blob checkpoint. Native inference is used for both final answers.
"""
import base64
import json
import time
from pathlib import Path

from acceptance import ROOT
from core_c1_joint import completion, pin
from core_c1_tokenizer import tokenized
from http_fixture import Client, must
from migration_core_c1 import sha


GOLD = json.loads((ROOT / "integration/fixtures/core_c2_holdout.json").read_bytes())


def fixture_response(payload):
    draft = {"summary": "Logged as an unreviewed document note.", "citations": [1]}
    envelope = {"model": "aegis-synthetic", "choices": [
        {"finish_reason": "stop", "message": {"content": json.dumps(draft)}}]}
    if payload["messages"][-1]["content"] == "Capture the long fixture envelope.":
        envelope["fixture_padding"] = "Synthetic paper trail. " * 7000
    return json.dumps(envelope).encode()


def create(api, p, manifest, snapshot, key, question):
    return must(api, "editor", "POST", p + "/conversations", {
        "request_key": key, "manifest": {"id": manifest["id"], "version": manifest["version"]},
        "message": question, "context_snapshot_id": snapshot["id"]}, 201)


def append(api, p, cid, snap, key, question, **opts):
    path = f"{p}/conversations/{cid}"
    rev = must(api, "editor", "GET", path)["revision"]
    return must(api, "editor", "POST", path + "/messages", dict(
        request_key=key, revision=rev, context_snapshot_id=snap["id"], content=question, **opts), 202)


def seed(api, p, material):
    typed = Client(api.base.replace("/v1/projects", "/v2/projects"), api.tokens)
    base = must(api, "owner", "GET", p + "/agent-configs/document-review")["config"]
    config = dict(base, provider="local", model="aegis-synthetic", budget=64000,
                  system="Read the supplied documents and return a cited draft.", goal="Review versioned inventory.")
    must(api, "owner", "POST", p + "/agent-configs", dict(profile="holdout", config=config), 201)
    man = must(api, "owner", "POST", p + "/agent-manifests", dict(
        request_key="publish", profile="holdout", version=1, contract_version=2, result_profile="archive-draft"), 201)
    snaps = []
    aid = None
    for version, doc in enumerate(GOLD["manual"], 1):
        data = doc.encode()
        body = dict(filename="binder.txt", content_base64=base64.b64encode(data).decode())
        if aid is None:
            aid = must(api, "editor", "POST", p + "/artifacts", dict(body, name="binder", material_id=material), 201)["id"]
        else:
            must(api, "editor", "POST", f"{p}/artifacts/{aid}/versions", dict(body, expected_revision=version-1), 201)
        snaps.append(must(typed, "editor", "POST", p + "/fixed-context-snapshots", dict(contract_version=2,
            sources=[pin("artifact", aid, "manual", data, version=version)]), 201))
    cid = None
    historical = []
    for i, (edition, question) in enumerate(GOLD["messages"]):
        snap = snaps[edition-1]
        if cid is None:
            turn = create(api, p, man, snap, "seed", question)
            cid = turn["id"]
        else:
            turn = append(api, p, cid, snap, f"seed-{i}", question)
        historical.append(completion(api, p, turn, {"succeeded"}))
    return dict(id=cid, manifest=man, snaps=snaps, ledgers=historical)


def summary_score(summary, seeded):
    """Reconstruct each turn from dictionary offsets, then check against original receipts and external labels."""
    packed = json.loads(summary["content"])
    entries = packed["entries"]
    assert len(set(entries)) == len(entries)
    assert sha(summary["content"].encode()) == summary["sha256"]
    assert len(packed["turns"]) == len(seeded["ledgers"]) == len(summary["parents"])
    used = set()
    matches = []
    gold = GOLD["gold"]
    for i, turn in enumerate(packed["turns"]):
        edition, question = GOLD["messages"][i]
        old = seeded["ledgers"][i]
        parent = summary["parents"][i]
        assert turn["user_seq"] == old["user_seq"] == i*2+1
        assert (parent["invocation_id"], parent["input_sha256"]) == (old["id"], old["input_sha256"])
        assert (parent["context_snapshot_id"],parent["context_snapshot_sha256"]) == (old["context_snapshot_id"],old["context_snapshot_digest"])
        assert len(turn["fixed_citations"]) == 1
        fixed_index = turn["fixed_citations"][0]
        cited = json.loads(entries[fixed_index-1])
        assert entries[fixed_index-1] == old["effective_messages"][-2]["content"]
        assert int(cited["version"]) == edition and cited["content"] == GOLD["manual"][edition-1]
        assert cited["excerpt_sha256"] == sha(cited["content"].encode())
        assert cited["range"] == {"start": 0, "end": len(cited["content"].encode())}
        assert entries[turn["user"]-1] == question == old["effective_messages"][-1]["content"]
        assert json.loads(entries[turn["assistant_draft"]-1]) == old["provider_outcome"]["draft"]
        for msg in parent["messages"]:
            exact = entries[msg["entry"]-1].encode()
            assert msg["start"] == 0 and msg["end"] == len(exact) and msg["sha256"] == sha(exact)
        used.update((fixed_index, turn["user"], turn["assistant_draft"]))
        for unit in gold:
            source = unit["part"] == "source" and edition == unit["edition"]
            user = unit["part"] == "user" and unit["seq"] == turn["user_seq"]
            if (source or user) and unit["text"] in (cited["content"] if source else question):
                matches.append({"concept":unit["concept"], "seq":turn["user_seq"], "edition":edition,
                                "invocation":old["id"], "snapshot":old["context_snapshot_id"]})
    assert used == set(range(1, len(entries)+1)), "unattributed entry"
    assert {x["concept"] for x in matches} == {x["concept"] for x in gold}
    return {"required":len(gold), "retained":len({x["concept"] for x in matches}),
            "original_turns":len(packed["turns"]), "unique_entries":len(entries), "extra_entries":0, "matches":matches}


def native_arm(api, native, calls, p, seeded, summary=None):
    opts = {"history_summary_version": summary["version"]} if summary else {}
    index = len(calls)
    start = time.perf_counter()
    row = append(api, p, seeded["id"], seeded["snaps"][-1], "paired", GOLD["question"], **opts)
    ledger = completion(api, p, row, {"succeeded", "invalid_output", "refused", "provider_error"})
    elapsed = time.perf_counter() - start
    assert len(calls) == index+1
    wire = calls[index]
    msg = json.loads(wire["request_utf8"])["messages"]
    prompt, ids = tokenized(native, msg)
    assert msg == ledger["effective_messages"]
    assert ledger["input_sha256"] == sha(ledger["effective_messages_utf8"].encode())
    assert ledger["wire_request_sha256"] == wire["request_sha256"]
    assert len(ids) == ledger["capacity"]["input_tokens"] == ledger["provider_prompt_tokens"]
    assert sha(prompt.encode()) == ledger["capacity"]["rendered_sha256"]
    assert json.loads(msg[-2]["content"])["content"] == GOLD["manual"][-1]
    if summary:
        assert msg[1]["role"] == "user" and msg[1]["content"] == summary["content"]
    draft = ledger.get("provider_outcome", {}).get("draft", {})
    checks = {phrase: phrase in draft.get("summary", "") for phrase in GOLD["answer_checks"]}
    return dict(ledger=ledger, wire=wire, input_tokens=len(ids), input_bytes=len(ledger["effective_messages_utf8"].encode()),
                response_seconds=elapsed, answer_unit_presence=checks, structurally_valid=ledger["state"]=="succeeded",
                answer_scoring="literal date and quantity presence; entailment requires independent review")
