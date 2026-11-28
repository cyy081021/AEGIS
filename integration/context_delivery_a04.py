#!/usr/bin/env python3
"""Independently check saved A04 loopback frames against committed inputs and receipts."""
import argparse
import json
from pathlib import Path

from context_capacity_a04 import classify, raw_values, sha, size


def projection(ledger, messages):
    count = len(ledger["source_refs"])
    message = messages[-count - 2]
    assert message["role"] == "user"
    state = json.loads(message["content"])
    assert state["contract"] == "research-working-state@1"
    assert state["experiment_evidence"]["contract"] == "experiment-evidence@1"
    current = {entry["citation_index"]: entry for entry in
               (json.loads(m["content"]) for m in messages[-count - 1:-1])}
    assert len(current) == count
    for ref in ledger["source_refs"]:
        source = current[ref["citation_index"]]
        for field in ("id", "version", "kind", "representation", "range", "original_sha256", "excerpt_sha256", "output"):
            assert ref.get(field) == source.get(field), (field, ref["role"])
        if "content" in source:
            assert sha(source["content"]) == source["excerpt_sha256"]
            assert size(source["content"]) == source["range"]["end"] - source["range"]["start"]
    return state, current


def check(path):
    p = json.loads(path.read_bytes())
    if "first_terminal" in p:
        terminal, frames = p["first_terminal"], p["provider_frames"]
        evidence = p["actual_execution_evidence"]
        captures = {str(r["execution"]["execution_id"]): r["execution"] for r in evidence}
        stdout = {r["action"]["control"]: r["output_utf8"]["stdout"] for r in evidence}
        receipts = {}
    else:
        terminal, frames = p["result"], p["loopback_model_requests"]
        receipts = {str(r["id"]): r for r in p["execution_receipts"]}
        captures = {str(r["execution_id"]): r for r in p.get("fixture_receipts", [])}
        stdout = {r["control"]: r["utf8"] for r in p["stdout_artifacts"]}
    actions = {str(a["execution_id"]): a for a in terminal["actions"] or [] if a.get("execution_id")}
    rows, frame_index = [], 0
    for ledger in p["invocation_ledgers"]:
        raw = ledger["effective_messages_utf8"]
        assert sha(raw) == ledger["input_sha256"]
        messages = json.loads(raw)
        assert messages == ledger["effective_messages"]
        if ledger["capacity_status"] == "budget_exceeded":
            assert ledger["state"] == "input_rejected"
            # Capacity evidence was persisted before reaching the local model.
            frame = None
        else:
            frame = frames[frame_index]
            frame_index += 1
            assert sha(frame["request_utf8"]) == frame["request_sha256"]
            assert json.loads(frame["request_utf8"])["messages"] == messages
        state, sources = projection(ledger, messages)
        groups = {}
        for i, (msg, text) in enumerate(raw_values(raw, 1, "]")):
            category = classify(i, len(messages), len(sources), msg)
            groups[category] = groups.get(category, 0) + size(text)
        groups["array_framing"] = len(messages) + 1
        assert sum(groups.values()) == size(raw)
        experiments = []
        for projected in state["experiment_evidence"]["runs"]:
            execution = str(projected["execution_id"])
            execution_result, action = receipts.get(execution) or captures[execution], actions[execution]
            assert execution_result["state"] == projected["state"]
            assert execution_result["exit_code"] == projected["exit_code"]
            if execution in receipts:
                assert str(execution_result["environment_id"]) == str(projected["environment"]["id"])
                assert execution_result["environment"]["digest"] == projected["environment"]["digest"]
            else:
                assert execution_result["deployment_sha256"] == projected["environment"]["digest"]
            obs = action["observation"]
            assert projected["observation"] == {"kind": "observation", "id": str(obs["observation_id"]), "revision": 1}
            assert sources[projected["observation_citation"]]["content"] == obs["label"]
            delivered = []
            for member in projected["members"]:
                source = sources.get(member.get("current_citation"))
                if member["direction"] == "input":
                    admitted = action["inputs"][member["ordinal"]]
                    assert admitted["role"] == member["role"]
                    identity = source or member["locator"]
                    assert (str(identity["id"]), identity["version"], identity["original_sha256"]) == (
                        str(admitted["id"]), admitted["version"], admitted["sha256"])
                if member["direction"] == "output" and execution in captures:
                    capture = next((m for m in captures[execution]["output_members"] if
                                    (m["role"], m["ordinal"]) == (member["role"], member["ordinal"])), None)
                    if member["coverage"] == "unavailable":
                        assert capture is None
                    else:
                        identity = source or member["locator"]
                        assert capture and (str(identity["id"]), identity["version"], identity["original_sha256"],
                                            member["byte_length"]) == (str(capture["artifact_id"]), capture["artifact_version"],
                                                                       capture["sha256"], capture["byte_length"])
                if member["role"] in ("stderr", "stdout") and member["direction"] == "output":
                    if member["coverage"] == "empty_verified":
                        assert member["locator"]["original_sha256"] == sha("") and member["byte_length"] == 0
                    elif member["coverage"] == "full_text":
                        if member["role"] == "stdout":
                            assert source["content"] == stdout[action["control"]]
                        assert str(source["output"]["execution_id"]) == execution
                        assert source["output"]["role"] == member["role"]
                delivered.append({**member, "sent_text": source.get("content") if source else None})
            experiments.append({"execution_id": execution, "environment_id": projected["environment"]["id"],
                                "observation_id": obs["observation_id"], "members": delivered})
        reply = None if frame is None else json.loads(frame["response_utf8"])
        response = None if not reply or not reply.get("choices") else reply["choices"][0]["message"].get("content")
        rows.append({"invocation": ledger["id"], "state": ledger["state"],
                     "input_sha256": ledger["input_sha256"], "bytes_by_category": groups,
                     "capacity": {k: v for k, v in (ledger.get("capacity") or {}).items() if k != "segments"},
                     "wire_mode": None if frame is None else frame["mode"],
                     "wire_request_sha256": None if frame is None else frame["request_sha256"],
                     "model_or_fixture_response": response, "experiments": experiments})
    assert frame_index == len(frames)
    return {"archive": path.name, "run_state": terminal["state"], "reason": terminal.get("reason"),
            "finding_model_scope": "fixed synthetic experiment with independent program checks",
            "requests": rows}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    args.output.write_text(json.dumps(check(args.archive), indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
