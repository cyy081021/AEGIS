"""Verify case-isolated input ledgers before scoring the disclosed synthetic devset."""

import argparse
from collections import Counter
from decimal import Decimal
import gzip
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys


PACK_SEAL = "9f0933ccdd88067583ee6fa677ce3e0fb88781649922018d49db6255f067d9cc"
COVERAGE = {"sufficient", "partial", "insufficient", "uncertain"}
SCOPE_PREFIX = "Scope for this case: "
IDENTITY = ("kind", "id", "version", "origin", "role", "representation", "range",
            "original_sha256", "original_byte_length", "excerpt_sha256", "name")
FAILED = {
    "invalid_output": "invalid_output", "invalid_reference": "invalid_output",
    "mandatory_source_omitted": "invalid_output", "refused": "provider_refusal",
    "cancelled": "cancelled", "budget_exceeded": "budget_exceeded",
    "unknown": "unknown", "timed_out": "unknown", "provider_error": "unknown",
    "source_unavailable": "unknown", "deployment_changed": "unknown",
    "final_counter_unavailable": "unknown", "not_run": "not_run",
    "input_rejected": "not_run", "selection_ready": "not_run",
}


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def sha(data):
    return sha256(data.encode("utf-8") if isinstance(data, str) else data).hexdigest()


def encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def go_object(value):
    return (encode(dict(sorted(value.items())))
            .replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026")
            .replace("\u2028", "\\u2028").replace("\u2029", "\\u2029"))


def unique(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, "duplicate JSON field")
        result[key] = value
    return result


def decode(raw):
    return json.loads(raw, object_pairs_hook=unique)


def read(path):
    return decode(gzip.decompress(path.read_bytes()) if path.suffix == ".gz" else path.read_bytes())


def rows(path):
    return [decode(line) for line in path.read_text(encoding="utf-8").split("\n") if line]


def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8", newline="\n")


def verify_pack(pack):
    checks = (pack / "SHA256SUMS").read_bytes()
    require(sha(checks) == PACK_SEAL, "unexpected devset package or checksum manifest")
    for line in checks.decode().splitlines():
        digest, name = line.split("  ", 1)
        member = pack / name
        require(member.resolve().is_relative_to(pack.resolve()) and sha(member.read_bytes()) == digest,
                f"devset member digest mismatch: {name}")


def source_identity(source):
    return {key: source[key] for key in IDENTITY}


def check_source(ref, catalog, documents):
    source = documents[catalog[ref["id"]]["source_id"]]
    item = catalog[ref["id"]]
    data = source["content"].encode("utf-8")
    require(source["provenance_kind"] == item["provenance_kind"] == "synthetic_fixture"
            and source["is_real_execution_receipt"] is False and ref["kind"] == "material"
            and not ref.get("output") and not ref.get("lineage"), "source is not fixture material")
    require(ref["version"] == item["version"] == source["artifact_version"]
            and ref["origin"] == "explicit" and ref["representation"] == "original_excerpt"
            and ref["name"] == item["title"], "fixed source version or representation differs")
    require(ref["original_sha256"] == item["sha256"] == source["sha256"] == sha(data)
            and ref["original_byte_length"] == source["byte_length"] == len(data),
            "source digest or length differs from sealed fixture")
    start, end = ref["range"]["start"], ref["range"]["end"]
    require(type(start) is int and type(end) is int and 0 <= start < end <= len(data),
            "invalid source UTF-8 range")
    content = data[start:end].decode("utf-8")
    require(ref["excerpt_sha256"] == sha(content), "excerpt hash differs from sealed range")
    return source["id"], content, start == 0 and end == len(data)


def check_snapshot(snapshot, catalog, documents):
    fixed = snapshot.get("fixed_sources", [])
    require(snapshot["contract_version"] == 2 and bool(snapshot.get("no_sources")) == (not fixed),
            "invalid fixed snapshot")
    require(len({item["role"] for item in fixed}) == len({item["id"] for item in fixed}) == len(fixed),
            "duplicate fixed source or handle")
    for item in fixed:
        _, content, _ = check_source(item, catalog, documents)
        require(content == item["content"], "snapshot bytes differ from fixed source")
    return fixed


def check_remote(root, key, payload, response):
    path = root / "remote"
    intent_path = path / f"{key}.intent.json"
    if not intent_path.exists():
        return "not_run", False
    intent = read(intent_path)
    sent = intent["request"]
    require(intent["id"] == key and sha(encode(sent)) == intent["request_sha256"],
            "remote intent identity or digest mismatch")
    batch = read(root / "run.json")["batch"]
    provider = batch.get("provider", "deepseek-chat-completions@legacy")
    require(provider in {"deepseek-chat-completions@legacy", "openai-chat-completions@1"},
            "unsupported security devset provider contract")
    require(sent["messages"] == payload["messages"] and sent["stream"] is False
            and "tools" not in sent, "remote generation differs from app request")
    if provider == "openai-chat-completions@1":
        require(set(sent) == {"model", "messages", "stream", "reasoning_effort",
                              "max_completion_tokens", "response_format"}
                and sent["model"] == "gpt-6.2-sol" and sent["reasoning_effort"] == "high"
                and sent["max_completion_tokens"] == batch["output_ceiling_per_call"] == 8192
                and batch["application_output_ceiling_per_call"] == 700
                and payload["max_tokens"] == batch["application_output_ceiling_per_call"]
                and sent["response_format"] == {"type": "json_object"}
                and not {"temperature", "thinking", "max_tokens", "tool_choice"}.intersection(sent),
                "unexpected OpenAI model or output protocol")
        require(batch["reasoning_effort"] == "high", "OpenAI reasoning effort differs from batch contract")
    else:
        require(sent["temperature"] == payload["temperature"] and sent["max_tokens"] == payload["max_tokens"]
                and sent["model"] == "deepseek-flash" and sent["thinking"] == {"type": "disabled"}
                and sent["response_format"] == {"type": "json_object"} and "tool_choice" not in sent,
                "unexpected remote model or output protocol")
    receipt_path = path / f"{key}.receipt.json"
    if not receipt_path.exists():
        return "unknown", False
    receipt = read(receipt_path)
    require(receipt["id"] == key, "remote reply refers to a different request")
    state, result = receipt["state"], receipt["response"]
    if state not in {"model_response", "refused", "length"}:
        return state, False
    if provider == "openai-chat-completions@1" and state == "model_response":
        reply_model = result["response"].get("model", "")
        require(reply_model == "gpt-6.2-sol" or reply_model.startswith("gpt-6.2-sol-"),
                "OpenAI response model differs from requested model")
    require(result["http"] == 200 and response is not None and
            decode(result["response_utf8"]) == result["response"] and
            dict({k: v for k, v in result["response"].items() if k != "usage"}, model=payload["model"]) == response,
            "application reply differs from provider capture")
    return state, True


def verify_wire(record, snapshot, mode, root, key):
    ledger = record["invocation"]
    frames = record["wire"]
    require(len(frames) <= 1, "duplicate dispatch for one invocation")
    require(ledger["context_snapshot_id"] == snapshot["id"]
            and ledger["context_snapshot_digest"] == snapshot["digest"], "invocation-bound snapshot differs")
    if not frames:
        require(not ledger.get("raw_result") and ledger["state"] not in {"succeeded", "refused", "invalid_output"},
                "invocation reports an unrecorded reply")
        state = "unknown" if ledger.get("wire_request_sha256") else "not_run"
        return None, None, state, False
    frame = frames[0]
    request = frame["request_utf8"]
    require(sha(request) == frame["request_sha256"] == ledger["wire_request_sha256"], "wire digest mismatch")
    payload = decode(request)
    exact = ledger["effective_messages_utf8"]
    require(sha(exact) == ledger["input_sha256"] and decode(exact) == ledger["effective_messages"] == payload["messages"],
            "effective messages differ from ledger or wire")
    capacity = ledger["capacity"]
    require(capacity["count_mode"] == "exact" and capacity["input_tokens"] <= capacity["available_input_tokens"]
            and capacity["messages_sha256"] == sha(exact), "actual wire input has no valid exact capacity report")
    require("tools" not in payload and "tool_choice" not in payload, "devset role received a tool declaration")
    if ledger.get("raw_result") is not None or ledger["state"] in {"succeeded", "refused", "invalid_output"}:
        require(ledger["raw_result"] == frame["response_utf8"]
                and ledger["raw_result_sha256"] == sha(frame["response_utf8"]), "raw reply digest mismatch")
    response = decode(frame["response_utf8"]) if "response_utf8" in frame else None
    state, proved = check_remote(root, key, payload, response) if mode == "live" else ("fixture", False)
    return payload, response, state, proved


def verify_plan(plan, ledger, response):
    original = response["choices"][0]["message"]["content"]
    raw = decode(original)
    metadata = ledger["selector_wire_result"]
    require(metadata["status"] == "valid" and metadata["assistant_content_sha256"] == sha(original),
            "Selector normalization does not refer to raw reply")
    normalization = metadata.get("change")
    if normalization:
        require(normalization["rule"] == "context-selection-json-object-type@1"
                and normalization["removed_path"] == "/type"
                and raw.pop("type") == normalization["removed_value"] == "json_object"
                and normalization["before_sha256"] == sha(original)
                and normalization["after_sha256"] == sha(go_object(raw)), "unexpected Selector normalization")
    require(raw == ledger["provider_outcome"]["draft"] == plan, "accepted plan differs from the raw business result")
    require(plan["coverage"]["status"] in COVERAGE, "unrecognized coverage label")


def audit_case(root, row, model, documents, used_projects, used_materials, mode):
    cid, catalog, project = row["id"], row["catalog"], row["project_id"]
    require(cid == model["case_id"] and row["question"] == model["question"] and row["target"] == model["target"],
            "capture case identity, question or target differs from sealed input")
    require(type(project) is int and project > 0 and project not in used_projects, "reused or invalid project ID")
    for mid in catalog:
        require(mid.isdecimal() and int(mid) > 0 and str(int(mid)) == mid, "invalid registered material ID")
    require(not used_materials.intersection(catalog), "material identity shared across case projects")
    used_projects.add(project)
    used_materials.update(catalog)
    expected = [item["source_id"] for item in model["source_pool"]]
    require(Counter(item["source_id"] for item in catalog.values()) == Counter(expected), "case input pool differs")
    for mid, item in catalog.items():
        source = documents[item["source_id"]]
        require(item["provenance_kind"] == source["provenance_kind"] == "synthetic_fixture"
                and item["version"] == source["artifact_version"] and item["sha256"] == source["sha256"],
                f"invalid fixture registration: {mid}")
        title = f"[synthetic_fixture | {source['id']} | {source['subject_version']}] {source['title']}"
        require(item["title"] == title and item["subject_version_label"] == source["subject_version"]
                and item["kind"] == source["kind"], f"invalid fixture provenance: {mid}")

    result = row["selection"]
    if result is None:
        pending = (root / "remote" / f"{cid}-selector.intent.json").exists()
        outcome = "unknown" if pending else "not_run"
        return (dict(case_id=cid, project_id=project, application_outcome=outcome, capture_complete=False),
                dict(case_id=cid, outcome=outcome, selected_source_ids=[], delivered_sources=[],
                     coverage_status=None, request_record_ref=None))
    record = dict(case_id=cid, outcome="not_run", selected_source_ids=[], delivered_sources=[],
                  coverage_status=None, request_record_ref=None)
    diag = dict(case_id=cid, project_id=project, candidate_source_ids=expected, presented_sources=[],
                selected_sources=[], published_sources=[], delivered_spans=[], application_outcome=result["status"],
                coverage=None, selector_capture_state="not_run", consumer_capture_state="not_run",
                answer_state="not_run", evidence=None)
    selector = row["selector"]
    if selector is None:
        require(result["status"] in FAILED and row["consumer"] is None, "missing Selector invocation")
        record["outcome"] = FAILED[result["status"]]
        return diag, record
    fixed_snapshot = row["candidate_snapshot"]
    fixed = check_snapshot(fixed_snapshot, catalog, documents)
    require([(catalog[item["id"]]["source_id"], item["role"], item["range"], item["content"]) for item in fixed] ==
            [(item["source_id"], item["span_handle"], item["range"], item["content"]) for item in model["source_pool"]],
            "candidate snapshot order or identities differ from sealed input")
    require(result["candidate_snapshot_id"] == fixed_snapshot["id"] and result["search_id"] == 0
            and result["candidate_set_sha256"] == fixed_snapshot["digest"],
            "selection receipt refers to another candidate snapshot")
    ledger = selector["invocation"]
    require(result["invocation_id"] == ledger["id"] and result["conversation_id"] == ledger["conversation_id"]
            and result["invocation_state"] == ledger["state"], "selection receipt refers to another invocation")
    payload, response, state, proved = verify_wire(selector, fixed_snapshot, mode, root, f"{cid}-selector")
    diag["selector_capture_state"] = state
    handle_map = {item["role"]: item for item in fixed}
    scope = SCOPE_PREFIX + encode(model["target"])
    if payload is not None:
        require(ledger["selector_wire_request"] == selector["wire"][0]["request_utf8"], "unconfirmed Selector wire")
        messages = payload["messages"]
        require(len(messages) == len(fixed) + 2 and messages[0]["role"] == "system"
                and scope in messages[0]["content"] and all(item["role"] == "user" for item in messages[1:]),
                "unexpected Selector history, target scope or message shape")
        question = decode(messages[-1]["content"])
        require(question["question"] == model["question"]
                and question["candidate_set_sha256"] == result["candidate_set_sha256"]
                and question["explicit_version_scope"] == {"mode": "fixed_snapshot"}
                and question["packing"] == "fixed-explicit-passages@1"
                and question["candidate_snapshot_id"] == result["candidate_snapshot_id"]
                and question["search_id"] == result["search_id"], "wrong question or candidate set in Selector request")
        require([item["span_handle"] for item in question["presented_spans"]] == list(handle_map)
                and not question["unread_spans"]
                and not any(item["required"] for item in question["presented_spans"]), "unexpected candidate hints")
        refs = ledger["source_refs"]
        require(len(refs) == len(fixed), "unexpected Selector ledger source count")
        for ord_, (pin, reference, message) in enumerate(zip(fixed, refs, messages[1:-1]), 1):
            visible = decode(message["content"])
            sid, content, complete = check_source(visible, catalog, documents)
            require(source_identity(pin) == source_identity(reference) == source_identity(visible)
                    and reference["snapshot_ordinal"] == visible["snapshot_ordinal"] == ord_
                    and reference["citation_index"] == visible["citation_index"] == ord_
                    and visible["content"] == content, "Selector wire source differs from fixed source")
            diag["presented_sources"].append(dict(source_id=sid, full_content=complete, range=pin["range"],
                                                   role=pin["role"], sha256=pin["excerpt_sha256"]))

    plan = result.get("plan")
    selected = []
    if plan is not None:
        verify_plan(plan, ledger, response)
        diag["coverage"] = plan["coverage"]
        for entry in sorted(plan["selected"], key=lambda value: value["priority"]):
            if entry["span_handle"] in handle_map:
                selected.append(handle_map[entry["span_handle"]])
            else:
                require(result["status"] == "invalid_reference", "unpresented handle was not rejected")
        diag["selected_sources"] = [catalog[item["id"]]["source_id"] for item in selected]
    if result["status"] != "published":
        require(row["consumer"] is None and not row.get("snapshot"), "unpublished selection dispatched to a consumer")
        record["outcome"] = "unknown" if state == "transport_unknown" else FAILED[result["status"]]
        if record["outcome"] == "budget_exceeded" and plan is not None and proved:
            record.update(coverage_status=plan["coverage"]["status"], selected_source_ids=diag["selected_sources"],
                          request_record_ref=f"remote/{cid}-selector.intent.json")
        return diag, record

    snapshot = row["snapshot"]
    published = check_snapshot(snapshot, catalog, documents)
    require(plan is not None and snapshot["id"] == result["snapshot_id"] and snapshot["digest"] == result["snapshot_sha256"]
            and [source_identity(item) for item in published] == [source_identity(item) for item in selected],
            "published snapshot differs from accepted plan")
    diag["published_sources"] = [catalog[item["id"]]["source_id"] for item in published]
    consumer = row["consumer"]
    if consumer is None:
        return diag, record
    payload, _, consumer_state, consumer_proved = verify_wire(consumer, snapshot, mode, root, f"{cid}-consumer")
    diag["answer_state"] = consumer["invocation"]["state"]
    diag["consumer_capture_state"] = consumer_state
    if payload is None:
        if mode == "live" and consumer_state == "unknown":
            record["outcome"] = "unknown"
        elif mode == "live" and proved and consumer["invocation"].get("capacity_status") == "budget_exceeded":
            record.update(outcome="budget_exceeded", coverage_status=plan["coverage"]["status"],
                          selected_source_ids=diag["selected_sources"],
                          request_record_ref=f"remote/{cid}-selector.intent.json")
        return diag, record
    messages = payload["messages"]
    refs = consumer["invocation"]["source_refs"]
    reported = result["final_capacity"]
    admitted = consumer["invocation"]["capacity"]
    require(reported["input_tokens"] <= result["effective_final_input_limit"]
            and all(reported[key] == admitted[key] for key in ("messages_sha256", "input_tokens", "token_ids_sha256")),
            "published target capacity differs from final consumer input")
    require(len(messages) == len(refs) + 2 and len(refs) == len(published)
            and messages[0]["role"] == "system" and scope in messages[0]["content"]
            and all(item["role"] == "user" for item in messages[1:])
            and messages[-1]["content"] == model["question"], "consumer question, history or message shape differs")
    delivered = []
    for ord_, (pin, reference, message) in enumerate(zip(published, refs, messages[1:-1]), 1):
        visible = decode(message["content"])
        sid, body, complete = check_source(reference, catalog, documents)
        require(visible == dict(source_scope="current", citation_index=ord_, title=pin["name"], content=body)
                and reference["citation_index"] == reference["snapshot_ordinal"] == ord_
                and source_identity(pin) == source_identity(reference), "consumer did not receive the fixed source bytes")
        diag["delivered_spans"].append(dict(source_id=sid, full_content=complete, range=pin["range"],
                                            sha256=pin["excerpt_sha256"], citation_index=ord_))
        if complete:
            delivered.append(dict(source_id=sid, content=body))
    diag["evidence"] = "provider_receipt" if consumer_proved else "app_wire_only"
    if mode == "live" and proved and consumer_proved:
        record.update(outcome="published", coverage_status=plan["coverage"]["status"],
                      delivered_sources=delivered, selected_source_ids=diag["selected_sources"],
                      request_record_ref=f"remote/{cid}-consumer.intent.json")
    elif mode == "live" and (state not in {"not_run", "model_response"} or consumer_state != "not_run"):
        record["outcome"] = "unknown"
    return diag, record


def verify_usage(remote, intent_paths, batch):
    openai = batch.get("provider") == "openai-chat-completions@1"
    measured = {"prompt_tokens": 0, "completion_tokens": 0, "reported_calls": 0, "unreported_calls": 0}
    if openai:
        measured["reasoning_tokens"] = 0
    for path in intent_paths:
        intent = read(path)
        key = path.name.removesuffix(".intent.json")
        require(intent["id"] == key and sha(encode(intent["request"])) == intent["request_sha256"],
                "remote request identity or content seal mismatch")
        ceiling = intent["reserved_prompt_tokens"]
        if openai:
            require(type(ceiling) is int and ceiling == 12000
                    and ceiling <= batch["input_ceiling_per_call"], "OpenAI input safety reservation differs")
        else:
            require(type(ceiling) is int and 0 < ceiling <= batch["input_ceiling_per_call"], "remote input reservation exceeds ceiling")
        receipt = remote / f"{key}.receipt.json"
        reply = read(receipt)["response"].get("response") if receipt.exists() else None
        usage = reply.get("usage") if isinstance(reply, dict) else None
        if usage is None:
            measured["unreported_calls"] += 1
            continue
        ip, op = usage["prompt_tokens"], usage["completion_tokens"]
        output_ceiling = (batch["output_ceiling_per_call"] if openai
                          else batch["output_ceiling_per_call"])
        require(type(ip) is int and 0 < ip <= ceiling and type(op) is int and 0 <= op <= output_ceiling,
                "reported token usage exceeds reserved limits")
        if openai:
            details = usage.get("completion_tokens_details") or {}
            reasoning = details.get("reasoning_tokens", 0)
            require(type(reasoning) is int and 0 <= reasoning <= op,
                    "invalid OpenAI reported reasoning token count")
            measured["reasoning_tokens"] += reasoning
        measured["reported_calls"] += 1
        measured["prompt_tokens"] += ip
        measured["completion_tokens"] += op
    price = batch["pricing_usd_per_million"]
    estimate = (measured["prompt_tokens"] * Decimal(price["input_no_cache"])
                + measured["completion_tokens"] * Decimal(price["output"])) / Decimal(1000000)
    return dict(measured, reported_usage_price_estimate_usd=str(estimate))


def examine(args):
    run = read(args.run / "run.json")
    mode = run["mode"]
    require(mode in {"prepare", "live"}, "unsupported capture mode")
    call_count = run["provider_calls"]
    require(type(call_count) is int and 0 <= call_count <= 32, "invalid provider call count")
    require(run["actual_tool_calls"] == 0, "capture is outside static devset evaluation")
    remote = args.run / "remote"
    intent_paths = sorted(remote.glob("*.intent.json"))
    require(len(intent_paths) == call_count, "provider call count differs from intent count")
    require(mode == "live" or not call_count, "prepare capture contains external calls")
    documents = {item["id"]: item for item in rows(args.pack / "model" / "sources.jsonl")}
    inputs = {item["case_id"]: item for item in rows(args.pack / "model" / "inputs.jsonl")}
    checks = run["isolation_checks"]
    if mode == "prepare" and run["complete"]:
        require([(check["id"], check["kind"]) for check in checks] == [
            (cid, "ambiguous_candidate" if i == 0 else "foreign_candidate") for i, cid in enumerate(inputs)]
            and all(check["status"] in ({400} if check["kind"] == "ambiguous_candidate" else {403, 404})
                    for check in checks), "application isolation checks missing or did not reject")
    paths = sorted((args.run / "cases").glob("*.json.gz"))
    require({path.name[:-8] for path in paths} <= inputs.keys(), "capture includes unknown case files")
    require({path.name[:-12] for path in intent_paths} <= {
        f"{cid}-{role}" for cid in inputs for role in ("selector", "consumer")}, "capture includes unknown dispatch intent")
    require({path.name[:-13] for path in remote.glob("*.receipt.json")} <= {
        path.name[:-12] for path in intent_paths}, "capture contains a receipt without an intent")
    usage = verify_usage(remote, intent_paths, run["batch"])
    capture_paths = [args.run / "run.json", *paths, *sorted(remote.glob("*.json"))]
    hashes = {path.relative_to(args.run).as_posix(): sha(path.read_bytes()) for path in capture_paths}
    projects, materials, diagnostics, records = set(), set(), [], []
    for cid, item in inputs.items():
        path = args.run / "cases" / f"{cid}.json.gz"
        if not path.exists():
            pending = bool(list(remote.glob(f"{cid}-*.intent.json")))
            state = "unknown" if pending else "not_run"
            diagnostics.append(dict(case_id=cid, application_outcome=state, capture_present=False))
            records.append(dict(case_id=cid, outcome=state, selected_source_ids=[], delivered_sources=[],
                                coverage_status=None, request_record_ref=None))
            continue
        try:
            diagnostic, record = audit_case(args.run, read(path), item, documents, projects, materials, mode)
            diagnostics.append(diagnostic)
            records.append(record)
        except (TypeError, KeyError, ValueError, IndexError, AttributeError, OSError) as error:
            diagnostics.append(dict(case_id=cid, application_outcome="unverified", integrity_issue=str(error)))
    require(all(sha(path.read_bytes()) == hashes[path.relative_to(args.run).as_posix()] for path in capture_paths),
            "raw capture changed during audit")
    require(not run["complete"] or len(paths) == len(inputs), "complete capture is missing case records")
    valid = len(records) == len(inputs)
    args.out.mkdir(parents=True, exist_ok=True)
    audit = args.out / "capture-audit.json"
    require(not audit.exists(), "audit already exists; choose a new output directory")
    write(audit, dict(contract="aegis-security-devset-capture-audit@1", mode=mode, captures_verified=valid,
                      real_quality_measured=valid and mode == "live" and any(row["outcome"] == "published" for row in records),
                      quality_scope="context_delivery_only" if mode == "live" else "fixture_linkage_only",
                      provider_calls=call_count, captured_cases=len(paths), integrity_issue_count=len(inputs)-len(records),
                      actual_tool_calls=run["actual_tool_calls"], usage=usage, run_complete=run["complete"],
                      offline_isolation_checks=len(checks),
                      application_outcomes=Counter(item["application_outcome"] for item in diagnostics),
                      captured_files=hashes, per_case=diagnostics))
    require(valid, f"capture did not pass integrity verification: {audit}")
    if mode == "live" and call_count:
        export = args.out / "selection-records.jsonl"
        export.write_text("".join(encode(item) + "\n" for item in records), encoding="utf-8", newline="\n")
        write(args.out / "scorer-input-seal.json", {p.name: sha(p.read_bytes()) for p in (audit, export)})
        subprocess.run([sys.executable, str(args.pack / "tools" / "score_selection.py"), "--pack", str(args.pack),
                        "--records", str(export), "--output", str(args.out / "selection-score.json")], check=True)
    print(audit)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pack", type=Path, required=True)
    parser.add_argument("--run", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    verify_pack(args.pack)
    examine(args)


if __name__ == "__main__":
    main()
