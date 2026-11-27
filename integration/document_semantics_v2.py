"""Replay a scoped document semantics revision without rewriting historical evidence."""
import argparse
import re
from pathlib import Path

from core_c3_packets import read, write
from document_feedback_expanded_score import FIXTURES, matches
from document_feedback_holdout import ROOT

RULES = ROOT / "integration/fixtures/document_semantics_v2"
RECORDED = ROOT / "docs/verification/document-feedback/model-baseline-live/scores.json"
SIMPLE_MEASURE = re.compile(r"([0-9]+) (天|小时|分钟|毫米|厘米|平方米|元|米)")
HORIZONTAL_SPACE = r"[ \t\u00a0\u202f\u3000]*"


def normalize_pattern(pattern):
    """Allow typographic whitespace for simple integer/unit facts."""
    match = SIMPLE_MEASURE.fullmatch(pattern)
    if not match:
        return pattern
    value, unit = match.groups()
    return rf"(?<![\d.−-]){value}{HORIZONTAL_SPACE}{unit}(?!半)"


def replay():
    gold = read(FIXTURES / "holdout.gold.json")
    source_counts = {task["id"]: len(task["documents"]) for task in read(FIXTURES / "holdout.public.json")}
    recorded = read(RECORDED)
    revisions = read(RULES / "historical-status-overlay.json")
    assert set(recorded["cases"]) == set(source_counts) == set(gold) and set(revisions) <= set(gold)
    before = recorded["counts"]
    after = {key: 0 for key in ("answerable_observed", "insufficient_observed", "valid", "eligible_facts",
                                "correct_facts", "supported_citations", "raw_correct", "complete",
                                "qualified_abstentions", "unsupported")}
    case_changes = {}
    for case, outcome in recorded["cases"].items():
        original = gold[case]
        assert original["status"] == outcome["expected"]
        revision = revisions.get(case)
        status = original["status"]
        if revision:
            assert revision["before"] == status
            status = revision["after"]
        updated = dict(original, status=status, facts=[
            dict(fact, pattern=normalize_pattern(fact["pattern"])) for fact in original["facts"]
        ])
        answer = outcome["accepted"] or {}
        sources = {i: i for i in range(1, source_counts[case] + 1)}
        _, original_literal, original_supported = matches(answer, original, sources)
        assert original_literal == outcome["fact_matches"] and original_supported == outcome["citation_matches"]
        _, literal, supported = matches(answer, updated, sources)
        insufficient = status == "insufficient_sources"
        valid = bool(answer)
        grounded = not outcome["review"]["unsupported"]
        state_matches = answer.get("status") == status
        raw_correct = bool(outcome["semantic_raw_correct"] and not insufficient)
        complete = bool(outcome["semantic_deliverable"] and state_matches and not insufficient)
        abstain = bool(insufficient and valid and state_matches and grounded and (
            outcome["semantic_abstention"] or (revision and outcome["semantic_raw_correct"])
        ))
        after["answerable_observed"] += int(not insufficient)
        after["insufficient_observed"] += int(insufficient)
        after["valid"] += valid
        after["eligible_facts"] += len(literal)
        after["correct_facts"] += sum(literal)
        after["supported_citations"] += sum(supported)
        after["raw_correct"] += raw_correct
        after["complete"] += complete
        after["qualified_abstentions"] += abstain
        after["unsupported"] += int(not grounded)
        if revision or literal != outcome["fact_matches"] or supported != outcome["citation_matches"]:
            case_changes[case] = dict(expected_before=original["status"], expected_after=status,
                                      actual=answer.get("status"), before_fact_matches=outcome["fact_matches"],
                                      after_fact_matches=literal, before_citation_matches=outcome["citation_matches"],
                                      after_citation_matches=supported, qualified_abstention_after=abstain,
                                      preserves_unknown=outcome["semantic_raw_correct"] if insufficient else None)
    return dict(version="document-judgment@2", historical_release="unchanged",
                scope="Six historical failure cases reviewed; five status annotations amended only in this overlay.",
                before={key: before[key] for key in after}, after=after, case_changes=case_changes)


def check_boundaries():
    pattern = normalize_pattern("3 天")
    assert all(re.search(pattern, text) for text in ("3天", "3 天内", "3\u00a0天", "3\u3000天"))
    assert all(not re.search(pattern, text) for text in ("13天", "30天", "2.3天", "-3天", "3\n天", "3天半"))
    assert normalize_pattern(r"500\s*mL") == r"500\s*mL"
    assert normalize_pattern("h3 天") == "h3 天"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if not __debug__:
        parser.error("Run with assertions enabled.")
    check_boundaries()
    write(args.out, replay())
