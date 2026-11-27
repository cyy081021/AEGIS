"""Attribute frozen Selector failures using an isolated full-stack, zero-generation replay."""
import argparse
from collections import Counter
from itertools import product
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
from types import SimpleNamespace

from acceptance import database, service
from agent_local_model import local_server
from context_selection_diagnostics import EXPECTED, unique_object
from context_selection_eval import (
    DIR, OUTPUT_MAX, ROOT, capture, encode, source_fixture, target_count, verified_protocol,
)
from context_selection_score import (
    candidate_records, distinct_matches, fact_credit, gold_facts, raw_claim, retained, retained_selector,
)
from context_selection_wire_audit import check_wire
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c3_packets import read, write
from core_c3_run import sha
from http_fixture import Client
from research_acceptance import environment


GO_REPLAY = """
package agentruntime

import (
    "encoding/json"
    "os"
    "testing"
)

func TestArchivedSelectionAdaptation(t *testing.T) {
    var samples []struct {
        Key   string
        Raw   string
        Count int
    }
    input, err := os.ReadFile(os.Getenv("AEGIS_ATTRIBUTION_INPUT"))
    if err != nil {
        t.Fatal(err)
    }
    if err = json.Unmarshal(input, &samples); err != nil {
        t.Fatal(err)
    }
    pin, _, ok := ResultContract(ContextSelection)
    if !ok {
        t.Fatal("missing selection contract")
    }
    type result struct {
        StrictAccepted bool                     `json:"strict_accepted"`
        Adapted        string                   `json:"adapted,omitempty"`
        Accepted       bool                     `json:"accepted"`
        Change         *SelectionProtocolChange `json:"change,omitempty"`
    }
    results := make(map[string]result)
    for _, sample := range samples {
        _, originalErr := validateContractResult(pin, sample.Raw, sample.Count)
        draft, change, adaptedErr := AdaptSelectionJSONObject(
            pin, SelectionChatJSONObjectV1, json.RawMessage(sample.Raw), sample.Count)
        results[sample.Key] = result{
            StrictAccepted: originalErr == nil,
            Adapted:        string(draft),
            Accepted:       adaptedErr == nil,
            Change:         change,
        }
    }
    output, err := json.Marshal(results)
    if err != nil {
        t.Fatal(err)
    }
    if err = os.WriteFile(os.Getenv("AEGIS_ATTRIBUTION_OUTPUT"), output, 0600); err != nil {
        t.Fatal(err)
    }
}
"""


def strict_replay(temp, samples):
    sample_path, result_path = temp / "decode-in.json", temp / "decode-out.json"
    driver, overlay = temp / "attribution_test.go", temp / "overlay.json"
    write(sample_path, samples)
    driver.write_text(GO_REPLAY, encoding="utf8")
    write(overlay, {"Replace": {
        str(ROOT / "internal/agentruntime/selection_attribution_overlay_test.go"): str(driver),
    }})
    subprocess.run(
        ["go", "test", "-count=1", "-overlay", str(overlay), "-run",
         "^TestArchivedSelectionAdaptation$", "./internal/agentruntime"],
        cwd=ROOT,
        env=dict(os.environ, AEGIS_ATTRIBUTION_INPUT=str(sample_path), AEGIS_ATTRIBUTION_OUTPUT=str(result_path)),
        check=True,
    )
    return read(result_path)


class ArchivedReplies:
    """Serve only archived completion envelopes. No provider or local generation is called."""

    def __init__(self, cases, decoded):
        self.cases = cases
        self.decoded = decoded
        self.current = None
        self.failure = None
        self.calls = set()

    def __call__(self, payload):
        key = self.current
        case = self.cases[key]
        original_wire = case["wire"][0]
        if key in self.calls or payload != json.loads(original_wire["request_utf8"]):
            self.failure = f"archived schema/provider request changed at {key}"
            return encode({"error": self.failure})
        self.calls.add(key)
        response = json.loads(original_wire["response_utf8"])
        decoded = self.decoded[key]
        if decoded.get("change") and decoded["accepted"]:
            response["choices"][0]["message"]["content"] = decoded["adapted"]
        return encode(response)


def collect(raw, temp, server, model, native, cases, decoded):
    replies = ArchivedReplies(cases, decoded)
    output = temp / "full-stack"
    output.mkdir()
    with (database(temp) as (dsn, sql, _), encoder() as embedding,
          recording_relay(native, replies) as relay):
        relay[2]["mode"] = "fixture"
        binary, env, tokens = environment(temp, dsn)
        for name in tuple(env):
            if "API_KEY" in name.upper():
                env.pop(name)
        cap = write_contract(temp / "capacity.json", relay[0], server, model, reserve=OUTPUT_MAX)
        contract = read(cap)
        contract.pop("model_path")
        assert contract == read(raw / "environment.json")["local_capacity"]
        env.update(AEGIS_MODEL_ENDPOINT=relay[0], AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(cap), AEGIS_EMBEDDING_URL=embedding)
        with service(binary, env) as url:
            capture(SimpleNamespace(mode="offline-protocol-replay", out=output),
                    Client(url, tokens), Client(url.replace("/v1/projects", "/v2/projects"), tokens),
                    native, relay, replies)
        assert replies.calls == cases.keys()
        assert all(call["mode"] == "fixture" for call in relay[1])
        return output / "cases", sql("SHOW server_version"), contract


def raw_plan(text):
    try:
        result = json.loads(text, object_pairs_hook=unique_object)
        return result if isinstance(result, dict) else {}
    except ValueError:
        return {}


def protocol_findings(plan):
    terms = {}

    def inspect(pointer, items):
        if isinstance(items, list):
            for i, term in enumerate(items):
                if isinstance(term, str) and len(term) > 160:
                    terms[f"{pointer}/{i}"] = len(term)

    coverage = plan.get("coverage")
    if isinstance(coverage, dict):
        for key in ("covered", "missing", "conflicts"):
            inspect(f"/coverage/{key}", coverage.get(key))
    selected = plan.get("selected")
    if isinstance(selected, list):
        for i, row in enumerate(selected):
            if isinstance(row, dict):
                inspect(f"/selected/{i}/covers", row.get("covers"))
    return dict(type_root_field_ordinal=(list(plan).index("type") + 1 if "type" in plan else None),
                terms_over_160_unicode_codepoints=terms)


def proposal(case, plan, candidates, documents, native):
    frames = json.loads(case["wire"][0]["request_utf8"])["messages"]
    projection = json.loads(frames[-1]["content"])
    by_role = {ref["role"]: ref for ref in (json.loads(row["content"]) for row in frames[1:-1])}
    required = {row["span_handle"] for row in projection["presented_spans"] if row["required"]}
    entries = plan.get("selected")
    if not isinstance(entries, list) or any(
        not isinstance(entry, dict) or not isinstance(entry.get("span_handle"), str)
        or type(entry.get("priority")) is not int for entry in entries
    ):
        return {"status": "unreadable_proposal", "mandatory_handles": sorted(required)}, {}
    handles = [row["span_handle"] for row in sorted(entries, key=lambda entry: entry["priority"])]
    invalid = sorted(set(handles) - by_role.keys())
    duplicates = sorted(k for k, count in Counter(handles).items() if count > 1)
    missing = sorted(required - set(handles))
    evidence = {"status": "proposal_matches_scoped_frozen_bytes", "ordered_handles": handles,
                "invalid_handles": invalid, "duplicate_handles": duplicates,
                "mandatory_handles": sorted(required), "missing_mandatory_handles": missing}
    refs = [by_role[k] for k in dict.fromkeys(handles) if k in by_role]
    present = retained(refs, candidates, documents)
    if invalid or duplicates or missing:
        evidence.update(status="invalid_or_mandatory_reference", hypothetical_capacity="uncheckable")
        return evidence, present
    # This independent count also diagnoses valid references behind an earlier decoder failure.
    records = {int(ref["id"]): documents[candidates[int(ref["id"])][0]] for ref in refs}
    count = target_count(native, {"effective": {"system": case["target_system"]}}, case["q"]["query"], refs, records)
    deployed_limit = case["invocation"]["capacity"]["available_input_tokens"]
    limit = min(case["final_limit"], deployed_limit)
    evidence.update(input_tokens=count, effective_input_limit=limit,
                    hypothetical_capacity="fits" if count <= limit else "budget_exceeded")
    return evidence, present


def evidence_counts(label, facts, refs):
    required = set(label["required"])
    return dict(canonical_sources=len(required & refs.keys()), equivalent_sources=len(distinct_matches(refs, label)),
                canonical_facts=sum(fact_credit(f, refs) for f in facts),
                equivalent_facts=sum(fact_credit(f, refs, True) for f in facts),
                sources_expected=len(required), facts_expected=len(facts), source_keys=sorted(refs))


def semantic_state(coverage, claim):
    if claim is None:
        return "unobserved"
    if coverage["sources_expected"] == 0:
        return "false_sufficient" if claim == "sufficient" else "no_false_sufficient_claim"
    if (coverage["equivalent_sources"] != coverage["sources_expected"]
            or coverage["equivalent_facts"] != coverage["facts_expected"]):
        return "sufficient_claim_without_full_evidence" if claim == "sufficient" else "necessary_evidence_omitted"
    return "covered_and_sufficient" if claim == "sufficient" else "complete_evidence_without_sufficient_claim"


def first_gate(status, coverage, claim):
    if status == "invalid_output":
        return "output_protocol"
    if status in ("invalid_reference", "mandatory_source_omitted"):
        return "invalid_or_mandatory_reference"
    if status == "budget_exceeded":
        return "target_capacity"
    if status != "published":
        return status
    if (coverage["equivalent_sources"] != coverage["sources_expected"]
            or coverage["equivalent_facts"] != coverage["facts_expected"]):
        return "semantic_omission"
    if semantic_state(coverage, claim) in ("complete_evidence_without_sufficient_claim", "false_sufficient"):
        return "sufficiency_mismatch"
    return "none"


def per_case(key, case, replay_case, docs, label, facts, native, intent, receipt, decoded, formal, controls):
    assert case["q"] == replay_case["q"] and case["target_system"] == replay_case["target_system"]
    assert case["final_limit"] == replay_case["final_limit"]
    for arm in ("all", "g8"):
        old, new = (item["baselines"][arm] for item in (case, replay_case))
        assert {k: v for k, v in old.items() if k != "snapshot"} == {
            k: v for k, v in new.items() if k != "snapshot"
        }
        assert bool(old["snapshot"]) == bool(new["snapshot"])
        if old["snapshot"]:
            assert {k: v for k, v in old["snapshot"].items() if k != "id"} == {
                k: v for k, v in new["snapshot"].items() if k != "id"
            }
    assert case["invocation"]["effective_messages"] == replay_case["invocation"]["effective_messages"]
    assert case["invocation"]["wire_request_sha256"] == replay_case["invocation"]["wire_request_sha256"]
    assert case["selection"]["candidate_set_sha256"] == replay_case["selection"]["candidate_set_sha256"]
    assert case["catalog"] == replay_case["catalog"]
    candidates = candidate_records(case, case["q"], docs)
    original_refs = retained_selector(case, candidates, docs, intent, receipt)
    selection = replay_case["selection"]
    raw = receipt["response"]["response"]
    content = raw["choices"][0]["message"]["content"]
    claim = raw_claim(raw)
    doc = raw_plan(content)
    refs, proposal_refs = proposal(case, doc, candidates, docs, native)
    original_coverage = evidence_counts(label, facts, original_refs)
    proposal_coverage = evidence_counts(label, facts, proposal_refs)
    assert all(original_coverage[k] == formal[old] for k, old in (
        ("canonical_sources", "canonical_required"), ("equivalent_sources", "equiv_required"),
        ("canonical_facts", "canonical_facts"), ("equivalent_facts", "equiv_facts"),
    ))
    assert decoded["strict_accepted"] == (case["selection"].get("plan") is not None)
    assert decoded["accepted"] == (selection.get("plan") is not None)
    assert formal["raw_state"] == case["selection"]["status"] and formal["raw_coverage_status"] == claim
    snap = replay_case["snapshot"]
    replay_refs = retained(snap.get("fixed_sources", []), candidates, docs) if snap else {}
    assert bool(snap) == (selection["status"] == "published")
    if decoded.get("change") and decoded["accepted"]:
        assert selection["plan"] == json.loads(decoded["adapted"]) == {k: v for k, v in doc.items() if k != "type"}
    if not decoded.get("change") or not decoded["accepted"]:
        assert case["selection"]["status"] == selection["status"] and original_refs == replay_refs
    if snap:
        assert [r["role"] for r in snap["fixed_sources"]] == refs["ordered_handles"]
        assert replay_refs == proposal_refs
        assert snap["digest"] == selection["snapshot_sha256"]
    capacity = selection.get("final_capacity")
    if capacity:
        assert capacity["count_mode"] == "exact" and capacity["input_tokens"] == refs["input_tokens"]
        assert selection["effective_final_input_limit"] == refs["effective_input_limit"]
    replay_coverage = evidence_counts(label, facts, replay_refs)
    by_role = {r["role"]: r for r in (snap or {}).get("fixed_sources", [])}
    published_pins = [{k: v for k, v in r.items() if k != "content"} for r in by_role.values()]
    old_status = case["selection"]["status"]
    new_status = selection["status"]
    return dict(
        case=key, language=case["q"]["language"], phase=case["phase"],
        capacity_stratum=formal["capacity_category"], gold_necessary_tokens=formal["necessary_input_tokens"],
        original=dict(status=old_status, first_blocker=first_gate(old_status, original_coverage, claim),
                      provider_http=receipt["response"]["http"], provider_finish=raw["choices"][0]["finish_reason"],
                      envelope_receipt_sha256=case["invocation"]["raw_result_sha256"], content_sha256=sha(content.encode()),
                      response_file=f"live/remote/{key}.receipt.json", capture_file=f"live/cases/{key}.json.gz",
                      structured=decoded["strict_accepted"], coverage=original_coverage,
                      claim_alignment=semantic_state(original_coverage, claim)),
        protocol=dict(type_present="type" in doc, type_value=doc.get("type"),
                      type_json_pointer="/type" if "type" in doc else None,
                      type_role=("matches_official_response_format" if doc.get("type") == "json_object" else
                                 "contract_like_alias_not_authorized" if "type" in doc else "absent"),
                      extra_root_fields=sorted(doc.keys() - EXPECTED), missing_root_fields=sorted(EXPECTED - doc.keys()),
                      business_contract_value=doc.get("contract"), raw_claim=claim,
                      actual_official_response_format=intent["sent"]["response_format"],
                      original_go_request_mode="strict_json_schema", adapt_rule_change=decoded.get("change"),
                      exact_adapted_decode=decoded["accepted"], **protocol_findings(doc)),
        archived_proposal=dict(**refs, coverage=proposal_coverage, claim_alignment=semantic_state(proposal_coverage, claim)),
        offline_real_publication=dict(
            status=new_status, first_blocker=first_gate(new_status, replay_coverage, claim),
            invocation_state=replay_case["invocation"]["state"],
            exact_replayed_go_payload_sha256=replay_case["invocation"]["wire_request_sha256"],
            historical_intent_sha256=intent["digest"],
            authorization="fresh isolated PostgreSQL owner/editor/scoped snapshot checks exercised",
            live_authorization_now="not queried",
            final_capacity=capacity, reference_pins=published_pins,
            snapshot_sha256=selection.get("snapshot_sha256"),
            coverage=replay_coverage, claim_alignment=semantic_state(replay_coverage, claim)),
        frozen_controls={
            arm: {name: controls[arm][name] for name in ("completion", "required", "facts",
                   "canonical_required", "equiv_required", "canonical_facts", "equiv_facts")}
            for arm in ("g8", "all")
        },
        revised_live_result="not_run",
    )


def group_summary(rows):
    answerable = [r for r in rows if r["original"]["coverage"]["sources_expected"]]
    return dict(
        cases=len(rows),
        original_status=dict(Counter(r["original"]["status"] for r in rows)),
        original_first_blocker=dict(Counter(r["original"]["first_blocker"] for r in rows)),
        replay_status=dict(Counter(r["offline_real_publication"]["status"] for r in rows)),
        replay_first_blocker=dict(Counter(r["offline_real_publication"]["first_blocker"] for r in rows)),
        adapted_with_metadata=sum(r["protocol"]["adapt_rule_change"] is not None for r in rows),
        recovered_published=sum(r["original"]["status"] != "published"
                                and r["offline_real_publication"]["status"] == "published" for r in rows),
        coverage={mode: {
            n: sum(r[mode]["coverage"][n] for r in rows)
            for n in ("canonical_sources", "equivalent_sources", "canonical_facts", "equivalent_facts",
                      "sources_expected", "facts_expected")
        } for mode in ("original", "archived_proposal", "offline_real_publication")},
        answerable_cases=len(answerable),
        answerable_fully_covered={
            **{mode: sum(
                r[mode]["coverage"]["equivalent_sources"] == r[mode]["coverage"]["sources_expected"]
                and r[mode]["coverage"]["equivalent_facts"] == r[mode]["coverage"]["facts_expected"]
                and r[mode]["status"] == "published" for r in answerable
            ) for mode in ("original", "offline_real_publication")},
            **{arm: sum(
                (data := r["frozen_controls"][arm])["equiv_required"] == data["required"]
                and data["equiv_facts"] == data["facts"] and data["completion"] for r in answerable
            ) for arm in ("g8", "all")},
        },
        supported_enough={
            mode: sum(r[mode]["claim_alignment"] == "covered_and_sufficient" and r[mode]["status"] == "published"
                      for r in rows) for mode in ("original", "offline_real_publication")
        },
        aligned_claims={mode: dict(Counter(r[mode]["claim_alignment"] for r in rows))
                        for mode in ("original", "archived_proposal", "offline_real_publication")},
    )


def main(args):
    seal = verified_protocol()
    assert read(args.raw / "environment.json")["seal"] == seal
    cases, receipts, samples = {}, {}, []
    for path in sorted((args.raw / "cases").glob("*.json.gz")):
        key = path.name.removesuffix(".json.gz")
        case = read(path)
        assert key == f'{case["phase"]}-{case["id"]}'
        check_wire(args.raw, key, case)
        receipt = read(args.raw / "remote" / f"{key}.receipt.json")
        content = receipt["response"]["response"]["choices"][0]["message"]["content"]
        cases[key], receipts[key] = case, receipt
        samples.append(dict(Key=key, Raw=content, Count=len(case["invocation"]["source_refs"])))
    assert len(cases) == read(args.raw / "complete.json")["upstream_calls"] == 160
    formal_rows = read(args.formal / "per-question.json")
    formal = {key: {} for key in cases}
    for row in formal_rows:
        formal[f'{row["phase"]}-{row["id"]}'][row["arm"]] = row
    assert all({"llm", "g8", "all"} == rows.keys() for rows in formal.values())
    args.out.mkdir(parents=True, exist_ok=True)
    assert not any((args.out / name).exists() for name in ("per-case.json", "summary.json"))

    with TemporaryDirectory(prefix="selector-attribution-", dir="/tmp") as folder:
        temp = Path(folder)
        decoded = strict_replay(temp, samples)
        assert decoded.keys() == cases.keys()
        with local_server(args.server.resolve(), args.model.resolve()) as native:
            captures, postgres, deployment = collect(
                args.raw, temp, args.server, args.model, native, cases, decoded,
            )
            rows = []
            for phase in ("history", "holdout"):
                docs, questions = source_fixture(phase)
                docs = {d["key"]: d for d in docs}
                fixture = DIR / ("core_c_final_holdout" if phase == "history" else "context_selection_holdout")
                alternatives = read(fixture / "equivalent-spans.json") if phase == "holdout" else {}
                gold = read(fixture / "gold.json")
                for q in questions:
                    key = f'{phase}-{q["id"]}'
                    case, receipt = cases[key], receipts[key]
                    label = gold[q["id"]]
                    rows.append(per_case(key, case, read(captures / f"{key}.json.gz"), docs, label,
                                         gold_facts(label, docs, alternatives.get(q["id"], {})), native,
                                         receipt["intent"], receipt, decoded[key], formal[key]["llm"], formal[key]))
    assert len(rows) == len(cases)
    strata = sorted({row["capacity_stratum"] for row in rows})
    group = {}
    for phase, lang in product(("overall", "history", "holdout"), ("overall", "en", "zh")):
        subset = [row for row in rows if phase in ("overall", row["phase"]) and lang in ("overall", row["language"])]
        for stratum in ("overall", *strata):
            selection = [row for row in subset if stratum in ("overall", row["capacity_stratum"])]
            if selection:
                group[f"{phase}/{lang}/{stratum}"] = group_summary(selection)
    write(args.out / "per-case.json", rows)
    write(args.out / "summary.json", dict(
        protocol="selector-protocol-attribution@1", primary_denominator="frozen 120 history + 40 holdout",
        phase_revised_model_results="not_run", new_generation_calls=0, postgres=postgres, deployment=deployment,
        protected_gold_usage="offline only after serving unchanged request payloads; no gold accessed by the reply bridge",
        scope=("Full-stack replay of recorded model completions. Fresh authorization in isolated fixture; "
               "no statement about live authorization or post-change model behavior."),
        provider_metadata_counts=dict(Counter(
            str(r["protocol"]["type_value"]) if r["protocol"]["type_present"] else "absent" for r in rows)),
        groups=group,
    ))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("raw", "formal", "server", "model", "out"):
        parser.add_argument("--" + name, type=Path, required=True)
    assert __debug__
    main(parser.parse_args())
