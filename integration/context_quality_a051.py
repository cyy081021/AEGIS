#!/usr/bin/env python3
"""Audit two immutable Sol observations and prepare display-only pairs offline."""
import argparse
import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

from jsonschema import Draft202012Validator

from context_capacity_a04 import raw_member, raw_values, sha, size

ROOT = Path(__file__).resolve().parents[1]
EVIDENCE = ROOT / "docs/verification"
COMPACT = EVIDENCE / "context-compact-a05"
CASES = (
    ("exporter-observation", "b05-sol-observations", "export-native-final", 1, "export_field_check_v1"),
    ("counter-variant-observation-v3", "b051-sol-pairs", "counter-followup-variant", 3, "counter_comparison_v1"),
)
PIN_FIELDS = ("kind", "id", "version", "origin", "role", "representation",
              "original_sha256", "range", "excerpt_sha256")
B05_HEAD = "5bdb3107d9f3732db6472f3aae39647a326730d3"
B052_HEAD = "47ec5a293406bc1a3cd2fddb3ca6443e452619d0"
A05_HEAD = "f1d22ed234d3f839b679c6b0aa9709a743cd1d4a"


def sealed(folder, name):
    hashes = {}
    for line in (folder / "SHA256SUMS").read_text(encoding="utf-8").splitlines():
        digest, path = line.split("  ", 1)
        hashes[path.removeprefix("./")] = digest
    data = (folder / name).read_bytes()
    digest = hashlib.sha256(data).hexdigest()
    assert digest == hashes[name], name
    return json.loads(data), digest


def records(raw):
    return list(raw_values(raw, 1, "]"))


def current_sources(messages, start, refs):
    entries = [json.loads(message["content"]) for message, _ in messages[start:-1]]
    sources = {}
    for index, (entry, ref) in enumerate(zip(entries, refs, strict=True), 1):
        assert entry["citation_index"] == ref["citation_index"] == index
        for key in (*PIN_FIELDS, "output"):
            assert entry.get(key) == ref.get(key), (index, key)
        text = entry["content"]
        interval = entry["range"]
        assert sha(text) == entry["excerpt_sha256"] and size(text) == interval["end"] - interval["start"]
        sources[index] = entry
    return sources


def restore(full_message, compact_message, sources):
    full, compact = map(json.loads, (full_message["content"], compact_message["content"]))
    result = copy.deepcopy(compact)
    assert result.pop("presentation") == "research-view-compact@1"
    assert compact["interpretation"] != full["interpretation"]
    result["interpretation"] = full["interpretation"]
    for note in result["acceptance_conditions"] or []:
        if "current_citation" not in note:
            continue
        source = sources[note.pop("current_citation")]
        identity = note["record"]
        assert (identity["kind"], identity["id"], identity["revision"]) == (
            source["kind"], source["id"], source["version"])
        assert source["representation"] == "original_excerpt" and not source.get("optional")
        assert source["range"] == {"start": 0, "end": source["original_byte_length"]}
        assert sha(source["content"]) == source["original_sha256"]
        note["text"] = source["content"]
    for observation in result["observations"] or []:
        source = sources[observation["current_citation"]]
        assert source["output"]["execution_id"] == observation["execution"]["id"]
        observation["source"] = {key: source[key] for key in PIN_FIELDS if key in source}
        if "input_citation" in observation:
            source = sources[observation["input_citation"]]
            observation["input"] = {key: source[key] for key in PIN_FIELDS if key in source}
    assert result == full
    return full


def baseline_response(receipt, schema_file, source_count):
    wire = receipt["provider_response_utf8"]
    assert sha(wire) == receipt["response_sha256"]
    assert receipt["classification"] == "succeeded"
    assert receipt["receipt"]["http_status"] == 200 and receipt["tool_dispatches"] == 0
    response = json.loads(wire)
    assert response["model"] == "gpt-6.2-sol"
    choice = response["choices"][0]
    assert choice["finish_reason"] == receipt["model_finish"] == "stop"
    draft_utf8 = choice["message"]["content"]
    draft = json.loads(draft_utf8)
    # The result registry pins the document after trimming outer whitespace.
    schema_raw = schema_file.read_bytes().strip()
    assert hashlib.sha256(schema_raw).hexdigest() == receipt["schema"]["sha256"]
    Draft202012Validator(json.loads(schema_raw)).validate(draft)
    for entry in [*draft["observations"], draft["recommendation"]]:
        refs = entry["source_indices"]
        assert all(1 <= ref <= source_count for ref in refs)
    return draft, draft_utf8


def pair(b05, case, directory, archive, prompt_version, schema_key, compact):
    baseline, file_sha = sealed(b05 / directory, case + ".json")
    archived, _ = sealed(EVIDENCE / "context-experiment-a04", archive + ".json")
    ledger = archived["invocation_ledgers"][1]
    wire = baseline["request_body_utf8"]
    old_raw = raw_member(wire, "messages")
    assert sha(wire) == baseline["request_sha256"]
    assert sha(old_raw) == baseline["capacity"]["messages_sha256"]
    assert sha(ledger["effective_messages_utf8"]) == ledger["input_sha256"]
    original = records(ledger["effective_messages_utf8"])
    full = records(old_raw)
    assert full[1:] == original[1:]
    assert (full[0] == original[0]) == (prompt_version == 1)

    compact_raw = compact[archive]["a05_effective_messages_utf8"]
    assert sha(compact_raw) == compact[archive]["a05_input_sha256"]
    candidate = records(compact_raw)
    refs = ledger["source_refs"]
    pos = len(full) - len(refs) - 2
    assert candidate[:pos] == original[:pos] and candidate[pos + 1:] == original[pos + 1:]
    sources = current_sources(full, pos + 1, refs)
    state = restore(full[pos][0], candidate[pos][0], sources)
    new_raw = "[" + ",".join(raw for _, raw in [*full[:pos], candidate[pos], *full[pos + 1:]]) + "]"
    assert wire.count(old_raw) == 1
    new_wire = wire.replace(old_raw, new_raw, 1)
    assert raw_member(new_wire, "messages") == new_raw and new_wire.replace(new_raw, old_raw, 1) == wire
    old_body, new_body = map(json.loads, (wire, new_wire))
    params = {key: value for key, value in old_body.items() if key != "messages"}
    assert params == {key: value for key, value in new_body.items() if key != "messages"}
    assert params["model"] == "gpt-6.2-sol" and params["reasoning_effort"] == "high"
    assert params["max_completion_tokens"] == 700 and params["response_format"] == {"type": "json_object"}
    capacity = baseline["capacity"]
    assert capacity["count_mode"] == "cloud_message_bytes@1"
    assert size(new_raw) < size(old_raw) == capacity["input_bytes"] <= capacity["max_input_bytes"] == 32768
    draft, draft_utf8 = baseline_response(baseline, ROOT / f"internal/agentruntime/{schema_key}.schema.json", len(refs))
    return {
        "case": case, "prompt_version": prompt_version, "baseline_archive_sha256": file_sha,
        "baseline_receipt": directory + "/" + case + ".json", "result_contract": baseline["schema"],
        "provider_capacity_contract_sha256": capacity["contract_sha256"],
        "provider_parameters": params, "system_prompt_sha256": sha(full[0][0]["content"]),
        "research_revision": state["revision"], "state_sha256": state["state_sha256"],
        "changed_message_index_zero_based": pos,
        "current_evidence": list(sources.values()),
        "full": {"request_sha256": sha(wire), "messages_sha256": sha(old_raw), "messages_bytes": size(old_raw),
                 "http_body_bytes": size(wire), "response_sha256": baseline["response_sha256"],
                 "archived_classification": baseline["classification"], "offline_schema_and_citation_range": "passed",
                 "usage": baseline["receipt"]["usage"], "draft": draft, "draft_utf8": draft_utf8, "request_body_utf8": wire},
        "compact": {"request_sha256": sha(new_wire), "messages_sha256": sha(new_raw), "messages_bytes": size(new_raw),
                    "http_body_bytes": size(new_wire), "capacity_limit": capacity["max_input_bytes"],
                    "capacity_headroom_bytes": capacity["max_input_bytes"] - size(new_raw),
                    "status": "prepared_not_sent", "response_sha256": None, "usage": None,
                    "semantic_judgment": None, "classification": None, "request_body_utf8": new_wire},
    }


def actual_stderr(b052, paired):
    handoff, handoff_sha = sealed(b052, "handoff-a051.json")
    assert handoff["a05_base"] == A05_HEAD and handoff["preferred_full_view_v3_baseline"] == "counter-variant-observation-v3.json"
    variant, = (row for row in handoff["full_view_v3"] if row["archive"].endswith("/counter-variant-observation-v3.json"))
    assert variant["request_sha256"] == paired["full"]["request_sha256"]
    assert variant["response_sha256"] == paired["full"]["response_sha256"]
    assert variant["system_prompt_utf8"] == json.loads(paired["full"]["request_body_utf8"])["messages"][0]["content"]
    archive, digest = sealed(b052, handoff["stderr_actual_capture"])
    assert archive["kind"] == "synthetic_fixture_actual_local_execution"
    assert archive["external_model_calls"] == 0 and archive["new_execution_count"] == 1
    capture = archive["input_output"]["stderr"]
    member, body, interval = capture["member"], capture["content_utf8"], capture["range"]
    receipt = archive["execution_receipt"]
    registered, = (value for value in receipt["output_members"] if value["role"] == "stderr")
    assert registered == member == handoff["stderr_role"]
    assert member["execution_id"] == archive["execution_id"] == receipt["execution_id"]
    assert member["project_id"] == int(archive["project"].removeprefix("/"))
    assert size(body) == member["byte_length"] > 0 and sha(body) == member["sha256"]
    assert interval == handoff["stderr_range"] == {"start": 0, "end": len(body.encode("utf-8"))}
    assert not receipt["engineering_receipt"]["stderr_truncated"]
    env = archive["terminal"]["environment"]
    assert env["id"] == receipt["environment_id"] and env["digest"] == receipt["deployment_sha256"] == archive["program_sha256"]
    assert archive["terminal"]["state"] == receipt["state"] == "succeeded"
    assert archive["terminal"]["exit_code"] == receipt["exit_code"] == 0
    return {"capture_archive_sha256": digest, "handoff_archive_sha256": handoff_sha,
            "member": member, "content_utf8": body, "range": interval,
            "environment": {"id": str(env["id"]), "tool_version": env["tool_version"],
                            "digest": env["digest"], "os": env["runtime_os"], "arch": env["arch"]},
            "exit_code": receipt["exit_code"], "workflow_run": archive["workflow_run"],
            "actual_model_request_for_capture": None, "project_local_rerun_required": handoff["stderr_requires_project_local_rerun"]}


def stderr_audit(nonempty_actual):
    rows = []
    for prefix, path in (("export-runtime", "export-runtime/export-check.json"),
                         ("counter-runtime", "counter-runtime.json"),
                         ("counter-variant-runtime", "counter-variant-runtime.json")):
        evidence, _ = sealed(COMPACT, path)
        delivery, _ = sealed(COMPACT, prefix + "-delivery.json")
        counters = evidence.get("actual_execution_evidence")
        receipts = evidence["fixture_receipts"] if counters is None else [row["execution"] for row in counters]
        items = {}
        for index, receipt in enumerate(receipts):
            member, = (value for value in receipt["output_members"] if value["role"] == "stderr")
            assert member["byte_length"] == 0 and member["sha256"] == sha("")
            raw = None if counters is None else counters[index]["output_utf8"]["stderr"]
            assert raw is None or size(raw) == member["byte_length"] and sha(raw) == member["sha256"]
            items[str(member["execution_id"])] = (member, raw)
        for request, ledger in zip(delivery["requests"], evidence["invocation_ledgers"], strict=True):
            emitted = ledger["effective_messages_utf8"]
            assert sha(emitted) == request["input_sha256"] == ledger["input_sha256"]
            if "provider_frames" in evidence:
                frame = evidence["provider_frames"][request["invocation"] - 1]
            else:
                frame = evidence["loopback_model_requests"][request["invocation"] - 1]
            assert sha(frame["request_utf8"]) == frame["request_sha256"] == request["wire_request_sha256"]
            assert json.loads(frame["request_utf8"])["messages"] == json.loads(emitted)
            messages = json.loads(emitted)
            state = json.loads(messages[-len(ledger["source_refs"]) - 2]["content"])
            for run in state["experiment_evidence"]["runs"]:
                execution = str(run["execution_id"])
                row, = (value for value in run["members"] if value["role"] == "stderr")
                member, raw = items[execution]
                assert row["coverage"] == "empty_verified" and row["byte_length"] == 0
                assert row["locator"] == {"id": str(member["artifact_id"]), "version": member["artifact_version"],
                                          "original_sha256": member["sha256"]}
                assert "current_citation" not in row
                rows.append({"archive": path, "invocation": request["invocation"], "execution_id": execution,
                             "capture": "verified_empty", "receipt": member, "raw_body_archived": raw is not None,
                             "actual_message_member": row, "input_sha256": sha(emitted)})
    return {"verified_empty_appearances": len(rows), "nonempty_actual": nonempty_actual,
            "uncaptured_actual": "no eligible execution receipt in these archives", "verified_empty": rows}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--b05", type=Path, required=True, help="B line docs/verification")
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    items, _ = sealed(COMPACT, "sealed-compact-inputs.json")
    compact = {row["archive"]: row for row in items if row["round"] == 2}
    pairs = [pair(args.b05, *case, compact) for case in CASES]
    nonempty = actual_stderr(args.b05 / "b052-budget-contract", pairs[1])
    result = {"a05_commit": A05_HEAD, "b051_reference_commit": B05_HEAD,
              "b052_capture_commit": B052_HEAD,
              "new_model_requests": 0, "new_tool_executions": 0,
              "pairs": pairs, "stderr_delivery": stderr_audit(nonempty)}
    args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8", newline="\n")
    with tempfile.TemporaryDirectory(prefix="aegis-a051-") as tmp:
        overlay = Path(tmp) / "overlay.json"
        fixtures = {"agentruntime": "context_quality_a051", "contextmanager": "context_stderr_a051"}
        replace = {str(ROOT / f"internal/{package}/{name}_test.go"):
                   str(ROOT / f"integration/fixtures/{name}_test.go.txt") for package, name in fixtures.items()}
        overlay.write_text(json.dumps({"Replace": replace}), encoding="utf-8")
        stderr_replay = args.out.with_name("stderr-render-replay.json")
        subprocess.run(["go", "test", "-count=1", "-v", f"-overlay={overlay}",
                        "-run", "^TestA051(WirePreflight|CapturedStderrPresentation)$",
                        "./internal/agentruntime", "./internal/contextmanager"], check=True,
                       cwd=ROOT, env={**os.environ, "AEGIS_A051_PREFLIGHT": str(args.out.resolve()),
                                      "AEGIS_A051_STDERR_REPLAY": str(stderr_replay.resolve())})
    for row in pairs:
        print(row["case"], row["full"]["messages_bytes"], "->", row["compact"]["messages_bytes"],
              row["full"]["archived_classification"], row["compact"]["status"])
    print("Verified empty stderr appearances:", result["stderr_delivery"]["verified_empty_appearances"])


if __name__ == "__main__":
    main()
