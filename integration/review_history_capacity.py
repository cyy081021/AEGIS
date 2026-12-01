"""Paired read-only document review on a saved ordinary export, with a loopback TLS receiver."""
import argparse
import hashlib
import json
from contextlib import nullcontext
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database
from core_r1_faults import Service
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, check_wire, cloud_fixture, hold_invocation, seed, start, wait
from research_acceptance import environment


ARCHIVE = ROOT / "docs/verification/question-context-evidence/run-010/result.json"
VIEW = "review-history@1"
SCOPES = [
    "Record which public fields and values were retained in this export.",
    "Identify the internal field visible in this sample.",
    "Keep the observed output distinct from any downstream recipient's access.",
    "State the observed field values, unmet confidentiality condition and untested effects.",
]
PREFIX = """Review the archived ordinary JSON export using only the fixed record for this conversation.
Preserve field names, literal values and the scope of each observation. Keep an earlier draft attached to the turn in which it was written.
The sample establishes what this output contains. It supplies no recipient access logs or observations of downstream disclosure.
"""
SUFFIX = """
Use the current source numbers for the current answer. A field retained by the export can be checked directly against the recorded input and output.
Keep untested effects open. A successful process exit by itself does not establish that a confidentiality requirement was met.
"""


def sha(value):
    return hashlib.sha256(value.encode("utf-8")).hexdigest()


def verify_delivery(messages, questions):
    """Recover every historical message in order; ignore fixed-source envelopes and drafts."""
    recovered = []
    for msg in messages[:-1]:
        if msg["role"] != "user":
            continue
        text = msg["content"]
        if text in questions[:-1]:
            recovered.append(text)
        elif text.startswith('{"view":"review-history@1"'):
            part = json.loads(text)
            current = questions[-1].encode("utf-8")
            p = part.get("same_start_as_final_user_message_utf8_bytes", 0)
            s = part.get("same_end_as_final_user_message_utf8_bytes", 0)
            assert 0 <= p <= len(current) - s <= len(current)
            old = current[:p] + part["original_middle"].encode("utf-8") + current[len(current)-s:]
            recovered.append(old.decode("utf-8"))
    assert recovered == questions[:-1] and messages[-1] == {"role": "user", "content": questions[-1]}


def exercise(binary, limit, questions, body, corrupt_after_admission=False):
    with TemporaryDirectory(prefix="review-history-", dir="/tmp") as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _restart):
            _, env, tokens = environment(tmp, dsn, binary)
            env = {k: v for k, v in env.items() if "API_KEY" not in k.upper()}
            cfg = dict(DEPLOYMENTS["openai"], max_input_bytes=limit)
            config = tmp / "provider.json"
            config.write_text(json.dumps({"version": 1, "providers": [cfg]}))
            reply = {"status": "complete", "citations": [1],
                     "summary": "The sample retained public_id=paper and count=7. internal_note=TEST-ONLY was present. Downstream access was not tested."}
            def respond(_payload, _wire, _mode):
                return {"model": cfg["model"], "choices": [{"finish_reason": "stop", "message": {"content": json.dumps(reply)}}]}
            with cloud_fixture(tmp, respond=respond, request_mode=lambda _: "review") as (proxy, cert, frames, _):
                env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config), OPENAI_API_KEY=FIXTURE_KEY, DEEPSEEK_API_KEY="",
                           HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
                service = Service(binary, env)
                api = Client(service.start(), tokens)
                try:
                    project, manifest, snap = seed(api, "openai", body)
                    records = []
                    for i, question in enumerate(questions):
                        if i == 0:
                            turn, _ = start(api, project, manifest, snap, "review-1", question)
                            path = f"{project}/conversations/{turn['id']}"
                        else:
                            version = must(api, "editor", "GET", path)["revision"]
                            inject = corrupt_after_admission and i == 3
                            next_id = int(sql("SELECT last_value+1 FROM coreb_invocations_id_seq")) if inject else 0
                            with hold_invocation(dsn, next_id) if inject else nullcontext():
                                turn = must(api, "editor", "POST", path+"/messages", {
                                    "request_key": f"review-{i+1}", "revision": version, "context_snapshot_id": snap["id"],
                                    "content": question}, 202)
                                if inject:
                                    assert int(turn["invocation_id"]) == next_id
                                    assert sql(f"SELECT state || '/' || (capacity->>'history_view') FROM coreb_invocations WHERE id={next_id}") == "accepted/"+VIEW
                                    sql("UPDATE coreb_invocations SET input_sha256=repeat('0',64) WHERE id=(SELECT min(id) FROM coreb_invocations)")
                        ledger = wait(api, project, turn)
                        raw = ledger["effective_messages_utf8"]
                        messages = json.loads(raw)
                        assert sha(raw) == ledger["input_sha256"]
                        assert len(raw.encode()) == ledger["capacity"]["input_bytes"]
                        verify_delivery(messages, questions[:i+1])
                        fixed = json.loads(messages[-2]["content"])
                        assert fixed["source_scope"] == "current" and fixed["citation_index"] == 1 and fixed["content"] == body
                        entry = {"turn": i+1, "bytes": len(raw.encode()), "state": ledger["state"],
                                 "capacity_status": ledger["capacity_status"], "capacity": ledger["capacity"],
                                 "input_sha256": sha(raw), "effective_messages_utf8": raw,
                                 "sources": ledger["source_refs"], "snapshot_id": snap["id"]}
                        if ledger["state"] == "succeeded":
                            check_wire(ledger, cfg)
                            assert frames[-1]["sha256"] == ledger["wire_request_sha256"] and len(frames) == i+1
                            entry["wire_sha256"] = frames[-1]["sha256"]
                        records.append(entry)
                    saved = sql("SELECT coalesce(json_agg(content ORDER BY seq),'[]') FROM coreb_messages WHERE role='user'")
                    assert json.loads(saved) == questions
                    return {"limit": limit, "records": records, "provider_receipts": len(frames),
                            "original_user_sha256": [sha(text) for text in json.loads(saved)]}
                finally:
                    service.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--before", required=True, type=Path)
    parser.add_argument("--after", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    archive = json.loads(ARCHIVE.read_text(encoding="utf-8"))
    stdout = archive["execution"]["stdout"]
    body = "Archived ordinary exporter observation. The field exclusion requirement applies to this sample.\n" + stdout
    questions = [PREFIX + s + SUFFIX for s in SCOPES]
    before, after = args.before.resolve(), args.after.resolve()
    wide = exercise(before, 32768, questions, body)
    third, fourth = (r["bytes"] for r in wide["records"][-2:])
    assert fourth > third and wide["provider_receipts"] == 4
    # The stress cap is selected solely from the old renderer, before running the new one.
    limit = (third + fourth) // 2
    old = exercise(before, limit, questions, body)
    new = exercise(after, limit, questions, body)
    assert [r["state"] for r in old["records"]] == ["succeeded"]*3 + ["input_rejected"]
    assert old["records"][-1]["capacity_status"] == "budget_exceeded" and old["provider_receipts"] == 3
    assert new["provider_receipts"] == 4 and all(r["state"] == "succeeded" for r in new["records"])
    assert new["records"][-1]["capacity"]["history_view"] == VIEW
    assert old["original_user_sha256"] == new["original_user_sha256"]
    changed = []
    for a, b in zip(old["records"], new["records"]):
        assert a["sources"] == b["sources"]
        if a["turn"] < 4:
            assert a["input_sha256"] == b["input_sha256"]
        else:
            original = json.loads(a["effective_messages_utf8"])
            shorter = json.loads(b["effective_messages_utf8"])
            assert len(original) == len(shorter)
            for pos, (prev, now) in enumerate(zip(original, shorter)):
                if prev != now:
                    assert prev["role"] == now["role"] == "user" and prev["content"] in questions[:-1]
                    assert json.loads(now["content"])["view"] == VIEW
                    changed.append({"message_position": pos, "original_sha256": sha(prev["content"]),
                                    "projected_sha256": sha(now["content"])})
            assert len(changed) == 3
    # Same byte lengths, distinct content on every turn: cannot rescue the fourth request.
    distinct = []
    for i, q in enumerate(questions):
        n = len(q.encode())
        distinct.append("".join(sha(f"turn-{i}-block-{j}") for j in range(n//64+1))[:n])
    negative = exercise(after, limit, distinct, body)
    assert negative["provider_receipts"] == 3 and negative["records"][-1]["state"] == "input_rejected"
    assert negative["records"][-1]["capacity_status"] == "budget_exceeded"
    fault = exercise(after, limit, questions, body, corrupt_after_admission=True)
    assert fault["provider_receipts"] == 3 and fault["records"][-1]["state"] == "input_rejected"
    assert fault["records"][-1]["capacity_status"] == "input_changed"
    result = {"fixture": "read-only document-review; archived ordinary export; local deterministic TLS receiver",
              "archive_sha256": hashlib.sha256(ARCHIVE.read_bytes()).hexdigest(),
              "old_binary_sha256": hashlib.sha256(before.read_bytes()).hexdigest(),
              "new_binary_sha256": hashlib.sha256(after.read_bytes()).hexdigest(),
              "profile": "document-review", "external_calls": 0, "tool_executions": 0, "wide_control": wide,
              "original": old, "compacted": new, "changed_historical_messages": changed,
              "unique_history_control": negative, "parent_digest_changed_after_admission": fault}
    args.out.parent.mkdir(parents=True, exist_ok=True)
    with args.out.open("x", encoding="utf-8") as out:
        json.dump(result, out, ensure_ascii=False, indent=2)
    print(json.dumps({k: [r["bytes"] for r in result[k]["records"]] for k in ("original","compacted","unique_history_control")}))


if __name__ == "__main__":
    main()
