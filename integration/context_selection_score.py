"""Score published Selector snapshots against sealed evidence, including failed cases."""
import argparse
from collections import Counter
from contextlib import nullcontext
import json
from pathlib import Path

from agent_local_model import local_server
from core_c3_flash import encode
from core_c3_packets import read, write
from core_c31 import from_hits
from core_c31_expansion import wilson
from core_c_final_holdout_score import distinct_matches
from context_selection_eval import (
    DIR, go_compact, material_pin, sha, source_fixture, target_count, target_limit, verified_protocol,
)


def within_scope(document, scope):
    mode = scope["mode"]
    if mode == "all":
        return True
    if mode == "current":
        return document["current"]
    if mode == "historical":
        return not document["current"]
    assert mode in ("edition", "compare"), "unknown version scope"
    return document["edition"].casefold() in {v.casefold() for v in scope["editions"]}


def candidate_records(case, question, documents):
    search = case["search"]
    assert search["query"] == question["query"] and search["scope"] == question["scope"], "search request mismatch"
    assert int(search["id"]) == case["request"]["context_selection"]["search_id"], "search ID mismatch"
    assert case["request"]["message"] == question["query"], "selector question mismatch"
    catalog = case["catalog"]
    ranked = [item for item in search["items"] if item.get("candidate_rank")]
    assert [x["candidate_rank"] for x in ranked] == list(range(1, len(ranked) + 1)), "noncanonical candidate rank"
    result = {}
    for item in ranked:
        ident = item["material_id"]
        entry = catalog[str(ident)]
        key = entry["key"]
        doc = documents[key]
        assert ident not in result and doc["project"] == question["project"], "duplicate or foreign candidate"
        assert within_scope(doc, question["scope"]), "candidate version outside search scope"
        assert doc["family"] == item["family"] and doc["edition"] == item["edition"] == entry["edition"], "candidate version metadata mismatch"
        assert doc["current"] == item["current"] and doc["language"] == item["language"], "candidate content metadata mismatch"
        assert doc["title"] == item["name"] and sha(doc["body"].encode()) == entry["sha"], "candidate catalog mismatch"
        pin = material_pin(item, doc)
        result[ident] = (key, pin)
    return result


def retained(refs, candidates, documents, expected=None):
    if expected is not None:
        assert len(refs) == len(expected), "snapshot source count mismatch"
    result = {}
    for index, ref in enumerate(refs):
        key, pin = candidates[int(ref["id"])]
        for name in ("kind", "version", "representation", "original_sha256", "range", "excerpt_sha256"):
            assert ref[name] == pin[name], f"source {name} differs from ranked passage"
        if expected is not None:
            assert all(ref[k] == v for k, v in expected[index].items()), "published pin differs from expected source"
        doc = documents[key]
        body = doc["body"].encode()
        lo, hi = ref["range"]["start"], ref["range"]["end"]
        assert ref["name"] == doc["title"] and ref["original_byte_length"] == len(body), "source description mismatch"
        assert sha(ref["content"].encode()) == ref["excerpt_sha256"] and ref["content"].encode() == body[lo:hi], "source byte mismatch"
        assert key not in result, "duplicate source key"
        result[key] = (lo, hi)
    return result


def retained_control(data, arm, candidates, documents):
    row = data["baselines"][arm]
    pins = [pin for _, pin in candidates.values()] if arm == "all" else from_hits(data["search"]["items"])
    assert row["presented_pins"] == pins, "baseline pin list mismatch"
    fit = len(pins) <= 16 and row["count"] <= data["final_limit"]
    assert row["fit"] == fit and (row["snapshot"] is not None) == fit, "baseline publication contradicts capacity"
    if not fit:
        return {}
    snap = row["snapshot"]
    assert snap["contract_version"] == 2, "unexpected baseline snapshot version"
    if arm == "g8" and pins:
        assert snap["search_id"] == int(data["search"]["id"]), "G8 snapshot search lineage mismatch"
    return retained(snap.get("fixed_sources", []), candidates, documents, pins)


def raw_claim(reply):
    try:
        parsed = json.loads(reply["choices"][0]["message"]["content"])
        mark = parsed["coverage"]["status"]
        return mark if mark in ("sufficient", "partial", "insufficient", "uncertain") else None
    except (IndexError, KeyError, TypeError, ValueError):
        return None


def remote_receipt(folder, phase, qid):
    path = folder / "remote" / f"{phase}-{qid}"
    intent_path = path.with_suffix(".intent.json")
    receipt_path = path.with_suffix(".receipt.json")
    if not intent_path.exists():
        assert not receipt_path.exists(), "provider receipt without intent"
        return None, None
    intent = read(intent_path)
    assert intent["id"] == f"{phase}-{qid}" and sha(encode(intent["sent"])) == intent["digest"], "provider intent mismatch"
    if not receipt_path.exists():
        return intent, None
    receipt = read(receipt_path)
    assert receipt["intent"] == intent, "provider response tied to another intent"
    return intent, receipt


def retained_selector(case, candidates, documents, intent, receipt):
    call, ledger = case["selection"], case["invocation"]
    assert call["invocation_id"] == ledger["id"] and call["conversation_id"] == ledger["conversation_id"], "selection invocation mismatch"
    assert call["invocation_state"] == ledger["state"] and call["candidate_snapshot_id"] == ledger["context_snapshot_id"], "selection changed from recorded invocation"
    assert call["search_id"] == int(case["search"]["id"]), "selection does not bind this search"
    assert call["strategy"] == "llm_semantic_v1", "unexpected selector strategy"
    frames = case["wire"]
    assert len(frames) <= 1, "more than one selector call"
    plan = call.get("plan")
    if plan is not None:
        assert ledger["state"] == "succeeded" and ledger["provider_outcome"]["draft"] == plan, "plan differs from validated provider output"
        assert receipt and receipt["state"] == "model_response", "validated plan without provider response evidence"
        raw_plan = receipt["response"]["response"]["choices"][0]["message"]["content"]
        assert json.loads(raw_plan) == plan, "validated plan differs from actual provider response"
    if not frames:
        assert intent is None and plan is None and case["snapshot"] is None and not ledger.get("wire_request_sha256"), "publication without a wire call"
        return {}
    frame = frames[0]
    raw = frame["request_utf8"]
    sent = json.loads(raw)["messages"]
    assert sha(raw.encode()) == frame["request_sha256"] == ledger["wire_request_sha256"], "selector wire digest mismatch"
    assert sent == ledger["effective_messages"], "selector wire differs from ledger"
    if intent is not None:
        assert sent == intent["sent"]["messages"], "provider received different messages"
    projection = json.loads(sent[-1]["content"])
    assert projection["question"] == case["q"]["query"] and projection["explicit_version_scope"] == case["q"]["scope"], "selector prompt omits question or scope"
    assert projection["candidate_set_sha256"] == call["candidate_set_sha256"] and projection["search_id"] == call["search_id"], "selector candidate identity mismatch"
    assert projection["final_input_tokens"] == case["final_limit"], "selector prompt final limit mismatch"
    selector_refs = [json.loads(m["content"]) for m in sent[1:-1]]
    retained(selector_refs, candidates, documents)
    by_role = {ref["role"]: ref for ref in selector_refs}
    assert len(by_role) == len(selector_refs), "duplicate presented handle"
    assert list(by_role) == [s["span_handle"] for s in projection["presented_spans"]], "presented-range order mismatch"
    for ref in selector_refs:
        assert ref["role"] == candidates[int(ref["id"])][1]["role"] and ref["origin"] == "explicit", "presented handle changed"
    if case["snapshot"] is None:
        assert call["status"] != "published" and not call.get("snapshot_id"), "published receipt without snapshot"
        return {}
    snap = case["snapshot"]
    assert call["status"] == "published" and plan is not None and intent is not None, "publication without model plan or remote intent"
    assert snap["contract_version"] == 2 and snap["id"] == call["snapshot_id"] and snap["digest"] == call["snapshot_sha256"], "snapshot identity mismatch"
    entries = sorted(plan["selected"], key=lambda entry: entry["priority"])
    handles = [entry["span_handle"] for entry in entries]
    assert len(set(handles)) == len(handles) and set(handles) <= by_role.keys(), "published plan has duplicate or unread handle"
    assert {x["span_handle"] for x in projection["presented_spans"] if x["required"]} <= set(handles), "published plan omitted mandatory handle"
    refs = snap.get("fixed_sources", [])
    published = retained(refs, candidates, documents)
    assert [r["role"] for r in refs] == handles, "published order differs from model priorities"
    for ref in refs:
        matched = by_role[ref["role"]]
        assert all(ref[k] == matched[k] for k in ref), "published source differs from actual model input"
    final = [dict(role="system", content=case["target_system"])]
    final += [dict(role="user", content=go_compact(dict(source_scope="current", citation_index=i,
               title=ref["name"], content=ref["content"]))) for i, ref in enumerate(refs, 1)]
    final.append(dict(role="user", content=case["q"]["query"]))
    cap = call["final_capacity"]
    assert cap["count_mode"] == "exact" and cap["messages_sha256"] == sha(go_compact(final).encode()), "final count does not bind the published input"
    limit = min(case["final_limit"], cap["available_input_tokens"])
    assert call["effective_final_input_limit"] == limit and 0 <= cap["input_tokens"] <= limit, "published final count exceeds limit"
    return published


def fact_credit(anchors, present, substitutes=False):
    return all(any(a["document"] in present and
                   present[a["document"]][0] <= a["start"] < a["end"] <= present[a["document"]][1]
                   for a in (group if substitutes else group[:1])) for group in anchors)


def gold_facts(label, documents, alternatives):
    equivalents = label["equivalent"]
    groups = []
    for fact in label["facts"]:
        if "sources" in fact:
            # The historical fixture supplies document requirements, not exact fact offsets.
            binding = [[dict(document=k, start=0, end=len(documents[k]["body"].encode()), sha256=sha(documents[k]["body"].encode()))
                        for k in (key, *equivalents.get(key, []))] for key in fact["sources"]]
        else:
            binding = []
            for canonical in fact["spans"]:
                key = canonical["document"]
                aliases = alternatives.get(key, [])
                assert all(a["document"] in equivalents.get(key, []) for a in aliases), "unapproved equivalent fact anchor"
                binding.append([canonical, *aliases])
        assert binding and all(group for group in binding), "fact missing evidence bindings"
        for group in binding:
            for anchor in group:
                body = documents[anchor["document"]]["body"].encode()
                lo, hi = anchor["start"], anchor["end"]
                assert 0 <= lo < hi <= len(body) and sha(body[lo:hi]) == anchor["sha256"], "sealed evidence bytes mismatch"
        groups.append(binding)
    return groups


def capacity_category(data, required, candidates, documents, native):
    if not data:
        return "not_run", None
    if data["baselines"]["all"]["fit"]:
        return "all_fit", None
    if not required:
        return "no_answer_all_do_not_fit", None
    available = {key: pin for key, pin in candidates.values()}
    if not required <= available.keys():
        return "missing_from_candidate_pool", None
    pins = [pin for key, pin in candidates.values() if key in required]
    if native is None:
        return "unverified_needed_capacity", None
    records = {ident: documents[key] for ident, (key, _) in candidates.items()}
    exact = target_count(native, {"effective": {"system": data["target_system"]}}, data["q"]["query"], pins, records)
    fits = len(pins) <= 16 and exact <= data["final_limit"]
    return ("necessary_only_fit" if fits else "necessary_do_not_fit"), exact


def tally(n, d):
    return dict(n=n, d=d, rate=n / d if d else None, wilson95=wilson(n, d) if d else None)


def evaluate(folder, dest, native=None):
    seal = verified_protocol()
    run = read(folder / "environment.json")
    assert run["seal"] == seal and run["mode"] in ("prepare", "flash"), "run does not match frozen protocol"
    quality = run["mode"] == "flash"
    arms = ("all", "g8", "llm") if quality else ("all", "g8")
    planned = []
    for phase in ("history", "holdout"):
        docs, questions = source_fixture(phase)
        documents = {d["key"]: d for d in docs}
        fixture = DIR / ("core_c_final_holdout" if phase == "history" else "context_selection_holdout")
        gold = read(fixture / "gold.json")
        alternatives = read(fixture / "equivalent-spans.json") if phase == "holdout" else {}
        assert set(gold) == {q["id"] for q in questions} and alternatives.keys() <= gold.keys(), "fixture case sets mismatch"
        for q in questions:
            qid = q["id"]
            label = gold[qid]
            required = set(label["required"])
            facts = gold_facts(label, documents, alternatives.get(qid, {}))
            path = folder / "cases" / f"{phase}-{qid}.json.gz"
            data, candidates, common_error = {}, {}, None
            try:
                if path.exists():
                    data = read(path)
                    assert data["id"] == qid and data["phase"] == phase and data["mode"] == run["mode"] and data["q"] == q, "case identity mismatch"
                    assert data["final_limit"] == target_limit(phase, q), "case final limit not frozen"
                    candidates = candidate_records(data, q, documents)
                category, necessary_tokens = capacity_category(data, required, candidates, documents, native)
            except (AssertionError, IndexError, KeyError, OSError, TypeError, ValueError) as error:
                common_error = str(error) or type(error).__name__
                category, necessary_tokens = "integrity_error", None
            candidate_keys = {key for key, _ in candidates.values()}
            for arm in arms:
                present, complete, structure, processable = {}, False, False, False
                state, raw_status, published_sufficient = "not_run", None, False
                integrity = common_error
                intent, receipt = None, None
                try:
                    if arm == "llm":
                        intent, receipt = remote_receipt(folder, phase, qid)
                        if receipt:
                            raw_status = raw_claim(receipt["response"].get("response") or {})
                        state = data["selection"]["status"] if data else (
                            "missing_case_evidence" if receipt else "transport_unknown" if intent else "not_run")
                    if integrity is None and data:
                        if arm == "llm":
                            present = retained_selector(data, candidates, documents, intent, receipt)
                            outcome = data["selection"]
                            plan = outcome.get("plan")
                            structure = plan is not None
                            processable = structure and outcome["status"] not in ("invalid_reference", "mandatory_source_omitted")
                            complete = data["snapshot"] is not None
                            published_sufficient = complete and plan["coverage"]["status"] == "sufficient"
                        else:
                            present = retained_control(data, arm, candidates, documents)
                            complete = data["baselines"][arm]["fit"]
                            state = "fits" if complete else "does_not_fit"
                except (AssertionError, IndexError, KeyError, OSError, TypeError, ValueError) as error:
                    integrity = str(error) or type(error).__name__
                if integrity:
                    state, present, complete = "integrity_error", {}, False
                    structure = processable = published_sufficient = False
                canonical = len(required & present.keys())
                equivalent = len(distinct_matches(present, label))
                canon_facts = sum(fact_credit(f, present) for f in facts)
                equiv_facts = sum(fact_credit(f, present, True) for f in facts)
                enough = published_sufficient and bool(required)
                planned.append(dict(
                    phase=phase, lang=q["language"], id=qid, arm=arm, answerable=bool(required), scenario=q.get("scenario"),
                    raw_state=state, completion=complete, capacity_category=category, necessary_input_tokens=necessary_tokens,
                    structural=structure, processable=processable, raw_coverage_status=raw_status,
                    published_sufficient=published_sufficient, canonical_sufficient=enough and canonical==len(required) and canon_facts==len(facts),
                    verified_sufficient=enough and equivalent==len(required) and equiv_facts==len(facts),
                    integrity_issue=integrity, candidate_required=len(required & candidate_keys), required=len(required),
                    canonical_required=canonical, equiv_required=equivalent, facts=len(facts),
                    canonical_facts=canon_facts, equiv_facts=equiv_facts, source_keys=sorted(present),
                    elapsed_ms=data.get("elapsed_ms") if arm=="llm" else None))
    summaries = {}
    for phase in ("history", "holdout"):
        for arm in arms:
            for lang in ("overall", "en", "zh"):
                rows = [r for r in planned if r["phase"]==phase and r["arm"]==arm and (lang=="overall" or r["lang"]==lang)]
                answer = [r for r in rows if r["answerable"]]
                no = [r for r in rows if not r["answerable"]]
                def total(name):
                    return sum(r[name] for r in rows)
                summaries[f"{phase}/{arm}/{lang}"] = dict(
                    planned=len(rows), completed=total("completion"), integrity_failures=sum(bool(r["integrity_issue"]) for r in rows),
                    structural=tally(total("structural"), len(rows)) if arm=="llm" else None,
                    processable=tally(total("processable"), len(rows)) if arm=="llm" else None,
                    canonical_omission=tally(total("required")-total("canonical_required"), total("required")),
                    equivalent_omission=tally(total("required")-total("equiv_required"), total("required")),
                    candidate_coverage=tally(total("candidate_required"), total("required")),
                    fact_omission=tally(total("facts")-total("canonical_facts"), total("facts")),
                    equivalent_fact_omission=tally(total("facts")-total("equiv_facts"), total("facts")),
                    sufficiently_identified=tally(total("verified_sufficient"), len(answer)) if arm=="llm" else None,
                    canonical_sufficiently_identified=tally(total("canonical_sufficient"), len(answer)) if arm=="llm" else None,
                    false_sufficient=tally(sum(r["raw_coverage_status"]=="sufficient" for r in no), len(no)) if arm=="llm" else None,
                    false_sufficient_published=tally(sum(r["published_sufficient"] for r in no), len(no)) if arm=="llm" else None,
                    false_sufficient_unobserved=sum(r["raw_coverage_status"] is None for r in no) if arm=="llm" else None,
                    raw_coverage_unknown=sum(r["raw_coverage_status"] is None for r in rows) if arm=="llm" else None,
                    capacity=dict(Counter(r["capacity_category"] for r in rows)),
                    states=dict(Counter(r["raw_state"] for r in rows)))
    write(dest / "per-question.json", planned)
    write(dest / "metrics.json", dict(mode=run["mode"], quality_measured=quality,
          historical_fact_evidence="whole_document_proxy", holdout_fact_evidence="sealed_utf8_spans",
          necessary_capacity_basis="whole_canonical_ranked_passages", results=summaries))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--raw", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--server", type=Path)
    parser.add_argument("--model", type=Path)
    args = parser.parse_args()
    assert __debug__ and bool(args.server) == bool(args.model)
    with (local_server(args.server.resolve(), args.model.resolve()) if args.server else nullcontext()) as native:
        evaluate(args.raw, args.out, native)
