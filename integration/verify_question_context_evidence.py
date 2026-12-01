"""Verify an archived ordinary-export ledger fixture without a service or model."""
import argparse
import hashlib
import json
from pathlib import Path


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def digest(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def resolve(ref, invocation):
    require(invocation["id"] == ref["invocation_id"] and invocation["snapshot_id"] == ref["snapshot_id"],
            "invocation or snapshot differs")
    sources = invocation["source_refs"]
    messages = json.loads(invocation["effective_messages_utf8"])
    require(len(messages) >= len(sources) + 2, "missing current message block")
    matches = []
    for index, (source, message) in enumerate(zip(sources, messages[-len(sources)-1:-1], strict=True), 1):
        if (source["kind"], int(source["id"]), source["version"]) != (ref["kind"], ref["id"], ref["version"]):
            continue
        if source["range"] != {"start": ref["offset"], "end": ref["offset"] + ref["length"]}:
            continue
        require(message["role"] == "user" and source["citation_index"] == index, "wrong source message")
        sent = json.loads(message["content"])
        body = sent.pop("content")
        require(sent == source and source["representation"] == "original_excerpt", "source header differs")
        require(ref["sha256"] == source["original_sha256"] and ref["excerpt_sha256"] == source["excerpt_sha256"],
                "stored reference digest differs")
        require(len(body.encode("utf-8")) == ref["length"] and digest(body) == ref["excerpt_sha256"],
                "delivered excerpt bytes differ")
        matches.append((index, body, source))
    require(len(matches) == 1, "expected exactly one matching source")
    return matches[0]


def verify(path):
    r = json.loads(path.read_bytes())
    q, run = r["question"], r["execution"]
    raised, checked = q["raised_ref"], q["checks"][0]["ref"]
    require(all(raised[k] == checked[k] for k in ("project_id", "run_id", "snapshot_id")),
            "the two records are from different batches")
    require(raised["invocation_id"] != checked["invocation_id"], "separate receipts required")
    require([e for e in q["events_evidence_refs"] if e is not None] == [raised, checked], "audit refs disagree")
    require(digest(run["stdout"]) == run["stdout_sha256"], "stdout digest differs")
    invocations = {inv["id"]: inv for inv in r["invocations"]}
    steps = {step["kind"]: step for step in r["fixture_steps"]}
    readings = []
    for step, ref in (("propose", raised), ("check", checked)):
        ordinal, body, source = resolve(ref, invocations[ref["invocation_id"]])
        require(ref["kind"] == "observation" and len(source["lineage"]) == 1, "unexpected observation origin")
        parent = source["lineage"][0]
        outputs = [s for s in invocations[ref["invocation_id"]]["source_refs"]
                   if s["kind"] == "execution_output" and s["id"] == parent["id"] and s["version"] == parent["version"]]
        require(len(outputs) == 1 and parent["sha256"] == run["stdout_sha256"] == outputs[0]["original_sha256"] and
                int(outputs[0]["output"]["execution_id"]) == run["id"] and outputs[0]["output"]["role"] == "stdout",
                "observation does not refer to this captured output")
        require(steps[step]["source_index"] == ordinal, "step does not cite the delivered position")
        locator = steps[step]["raised_by"] if step == "propose" else steps[step]["evidence"]
        expected = str(ordinal) if step == "propose" else f"obs:{ref['id']}"
        require(locator == expected, "wrong fixture citation")
        readings.append({"invocation": ref["invocation_id"], "citation": ordinal, "observation": ref["id"],
                         "offset": ref["offset"], "length": ref["length"], "text": body})
    return readings


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("receipt", type=Path)
    print(json.dumps(verify(parser.parse_args().receipt), ensure_ascii=False, indent=2))
