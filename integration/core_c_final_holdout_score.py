"""Offline Core-C holdout scoring from frozen inputs and observed HTTP receipts."""

import argparse
from collections import Counter, defaultdict
import gzip
import hashlib
import json
import random
from pathlib import Path

from core_c31_expansion import quantiles, wilson
from core_c3_packets import read, write
from core_c3_score import fraction, retrieval_rates

ROOT = Path(__file__).resolve().parents[1]
POLICIES = ("g8", "g8-no-query-gate", "evidence-v1")
COUNTS = {"questions": 120, "answerable": 80, "no_answer": 40}
SEED = 620271
REPLICATES = 20_000
BUDGET = 2048
RECALL_GATE = 0.85
OMISSION_GATE = 0.1


def digest(data):
    return hashlib.sha256(data).hexdigest()


def verify_inputs(fixtures, raw):
    seal = read(fixtures / "SEALED.json")
    public_seal = read(fixtures / "PUBLIC_SEAL.json")
    assert set(seal["files"]) >= {"documents.json", "questions.json", "gold.json", "PUBLIC_SEAL.json", "protocol.json"}
    assert set(public_seal["files"]) == {"documents.json", "questions.json"}
    assert all(digest((fixtures / name).read_bytes()) == sha for name, sha in seal["files"].items())
    assert all(seal["files"][name] == sha for name, sha in public_seal["files"].items())
    source_files = seal["source_protocol_files"]
    if not source_files:
        raise ValueError("missing frozen source/protocol hashes")
    for relative, sha in source_files.items():
        path = (ROOT / relative).resolve()
        if Path(relative).is_absolute() or not path.is_relative_to(ROOT) or not path.is_file():
            raise ValueError(f"missing or invalid frozen source: {relative}")
        if digest(path.read_bytes()) != sha:
            raise ValueError(f"frozen source/protocol changed: {relative}")
    assert read(raw / "environment.json")["fixture"] == public_seal

    question_rows = read(fixtures / "questions.json")
    questions = {row["id"]: row for row in question_rows}
    gold = read(fixtures / "gold.json")
    document_rows = read(fixtures / "documents.json")
    documents = {doc["key"]: doc for doc in document_rows}
    catalog = read(raw / "catalog.json")
    assert set(questions) == set(gold) and len(questions) == len(question_rows) == COUNTS["questions"]
    assert len(documents) == len(document_rows)
    assert Counter(q["language"] for q in questions.values()) == {"en": 60, "zh": 60}
    assert Counter(questions[k]["language"] for k, item in gold.items() if item["no_answer"]) == {"en": 20, "zh": 20}
    assert len({q["family"] for q in question_rows}) == len(questions)
    for qid, label in gold.items():
        q = questions[qid]
        needed = label["required"]
        relevant = set(needed) | {item for substitutes in label["equivalent"].values() for item in substitutes}
        assert label["no_answer"] == (label["status"] == "insufficient_sources") == (not needed)
        assert set(label["equivalent"]) <= set(needed)
        assert set(label["valid_versions"]) == relevant
        assert all(documents[key]["family"] == q["family"] for key in relevant)
        assert all(documents[key]["project"] == q["project"] and allowed(q, documents[key]) for key in relevant)
        assert all(f["sources"] and set(f["sources"]) <= set(needed) for f in label["facts"])
    assert set(catalog) <= set(documents)
    ids = {}
    for key, item in catalog.items():
        original = documents[key]
        assert all(item[field] == value for field, value in original.items())
        assert item["sha256"] == digest(original["body"].encode())
        identity = int(item["material_id"])
        assert identity not in ids
        ids[identity] = key
    return questions, gold, documents, catalog, ids


def allowed(question, doc):
    return scope_exclusion(question, doc) is None


def scope_exclusion(question, doc):
    scope = question["scope"]
    mode = scope["mode"]
    if mode == "all":
        return None
    if mode in ("edition", "compare"):
        if doc["edition"].casefold() not in {v.casefold() for v in scope["editions"]}:
            return "edition_mismatch"
        return None
    assert mode in ("current", "historical")
    return None if doc["current"] == (mode == "current") else "edition_scope"


def read_trials(raw, questions):
    trials = {}
    for path in sorted(raw.glob("p*.jsonl.gz")):
        for line in gzip.decompress(path.read_bytes()).splitlines():
            row = json.loads(line)
            identity = row["id"], row["policy"]
            assert identity not in trials and row["id"] in questions and row["policy"] in POLICIES
            assert path.name == f"{row['project']}.jsonl.gz"
            trials[identity] = row
    return trials


def distinct_matches(order, gold):
    """Map each evidence group to a different observed source."""
    available = set(order)
    by_source = {}
    groups = {key: (key, *gold["equivalent"].get(key, [])) for key in gold["required"]}

    def assign(key, seen):
        for source in groups[key]:
            if source not in available or source in seen:
                continue
            seen.add(source)
            if source not in by_source or assign(by_source[source], seen):
                by_source[source] = key
                return True
        return False

    for key in groups:
        assign(key, set())
    sources = {key: source for source, key in by_source.items()}
    return {key: sources[key] for key in groups if key in sources}


def verify_search(trial, question, policy, catalog, ids):
    """Separate missing responses from observed receipt violations."""
    if not trial:
        return None, [], [], {}, []
    receipt = trial.get("response")
    if trial.get("http_status") != 201 or not isinstance(receipt, dict):
        return None, [], [], {}, []
    expected = dict(query=question["query"], scope=question["scope"], strategy=policy, budget=BUDGET)
    if policy == "evidence-v1":
        expected["support_facets"] = question["support_facets"]
    issues = []
    if trial["project"] != question["project"] or receipt.get("scope") != expected["scope"]:
        issues.append("scope/search")
    if (receipt.get("query") != expected["query"] or trial.get("request") != expected
            or not receipt.get("id")):
        issues.append("identity/request")
    items = receipt.get("items")
    if not isinstance(items, list) or any(not isinstance(item, dict) or type(item.get("selected")) is not bool for item in items):
        return None, [], [], {}, [*issues, "identity/items"]
    observed_selected = any(item["selected"] for item in items)
    candidates, selected, reasons = [], [], {}
    used = len(expected["query"])
    for item in items:
        identity = item.get("material_id")
        key = ids.get(identity) if type(identity) is int else None
        if key is None or key in reasons:
            issues.append("identity/material")
            continue
        doc = catalog[key]
        content = doc["body"].encode()
        rank = item.get("candidate_rank") or 0
        start, end = item.get("range_start"), item.get("range_end")
        reasons[key] = item.get("reason")
        exclusion = scope_exclusion(question, doc)
        reported_exclusion = reasons[key] if reasons[key] in ("edition_mismatch", "edition_scope") else None
        if (doc["project"] != question["project"] or exclusion != reported_exclusion
                or bool(rank) != (exclusion is None)):
            issues.append("scope/material")
        if item.get("sha256") != doc["sha256"] or any(
                item.get(field) != doc[field] for field in ("current", "family", "edition", "language")):
            issues.append("identity/material_metadata")
        valid_range = type(start) is int and type(end) is int and 0 <= start < end <= len(content)
        if not valid_range:
            issues.append("identity/range")
        if rank:
            candidates.append(key)
            if type(rank) is not int or rank != len(candidates):
                issues.append("identity/candidate_rank")
        elif reported_exclusion is None:
            issues.append("scope/unranked_material")
        if item["selected"]:
            selected.append((key, item))
            if not rank:
                issues.append("scope/selected_outside_scope")
            excerpt = item.get("content")
            if not isinstance(excerpt, str) or not valid_range or excerpt.encode() != content[start:end]:
                issues.append("identity/excerpt")
            if isinstance(excerpt, str):
                used += len(excerpt) + 1
    if receipt.get("used") != used or receipt.get("budget") != BUDGET or used > BUDGET:
        issues.append("budget/search")
    return observed_selected, candidates, selected, reasons, issues


def verify_snapshot(trial, selected):
    """Credit selection only when the fixed-source receipt proves it."""
    snapshot = trial.get("snapshot")
    if trial.get("snapshot_http_status") != 201 or not isinstance(snapshot, dict):
        return False, []
    members = snapshot.get("fixed_sources", [])
    receipt = trial["response"]
    identity_ok = (isinstance(members, list) and len(members) == len(selected) and
                   str(snapshot.get("search_id")) == str(receipt.get("id")) and
                   bool(snapshot.get("no_sources")) == (not selected))
    if not identity_ok:
        return False, ["identity/snapshot_binding"]
    issues = []
    for (key, hit), member in zip(selected, members):
        if not isinstance(member, dict) or (
                str(member.get("id")) != str(hit["material_id"]) or member.get("version") != 1 or
                member.get("content") != hit["content"] or
                member.get("range") != {"start": hit["range_start"], "end": hit["range_end"]} or
                member.get("original_sha256") != hit["sha256"] or
                member.get("excerpt_sha256") != digest(hit["content"].encode())):
            issues.append(f"identity/snapshot_member/{key}")
    return not issues, issues


def score_trial(trial, question, gold, policy, documents, catalog, ids):
    observed, returned, selected_rows, reasons, search_issues = verify_search(trial, question, policy, catalog, ids)
    search_ok = observed is not None and not search_issues
    snapshot_ok, snapshot_issues = verify_snapshot(trial, selected_rows) if search_ok else (False, [])
    candidates = returned if search_ok else []
    selected = [key for key, _ in selected_rows] if snapshot_ok else []
    full = [key for key, hit in selected_rows if snapshot_ok and hit["range_start"] == 0
            and hit["range_end"] == len(documents[key]["body"].encode())]
    needed = gold["required"]
    canonical = lambda values: sorted(set(needed).intersection(values))
    allowed_keys = set(gold["valid_versions"])
    in_family = [key for key in selected if documents[key]["family"] == question["family"]]
    valid_editions = {documents[key]["edition"] for key in allowed_keys}
    exact_groups = set(canonical(full))
    matched_full = distinct_matches(full, gold)
    matched_selected = distinct_matches(selected, gold)
    omissions = {
        key: {"rank": candidates.index(key)+1 if key in candidates else None,
              "reason": reasons.get(key, "absent_from_receipt") if snapshot_ok else
              "snapshot_unverified" if search_ok else "search_unverified"}
        for key in needed if key not in selected
    }
    elapsed = trial.get("elapsed_ms") if trial else None
    issues = sorted(set(search_issues + snapshot_issues))
    return dict(id=question["id"], project=question["project"], family=question["family"],
                lang=question["language"], scope=question["scope"]["mode"], type=question["type"],
                scenario=question.get("scenario"), gold_status=gold["status"], required=needed,
                equivalent=gold["equivalent"], no_answer=gold["no_answer"], candidates=candidates,
                top5=candidates[:5], selected=selected, full_document_sources=full,
                returned_candidates=returned, returned_selected=[key for key, _ in selected_rows],
                all_canonical_hits=canonical(candidates), top_canonical=canonical(candidates[:5]),
                all_equivalent_hits=list(distinct_matches(candidates, gold)),
                top_equivalent=list(distinct_matches(candidates[:5], gold)),
                selected_canonical=canonical(selected), selected_equivalent=list(matched_selected),
                equivalent_assignment=matched_selected, full_equivalent_assignment=matched_full,
                canonical_source_sufficient=(set(needed) <= exact_groups) if needed else None,
                equivalent_source_sufficient=(len(matched_full) == len(needed)) if needed else None,
                fact_source_coverage=[dict(claim=fact["claim"], groups=fact["sources"],
                                           canonical=set(fact["sources"]) <= exact_groups,
                                           equivalent=set(fact["sources"]) <= matched_full.keys())
                                      for fact in gold["facts"]],
                omission=omissions, equivalent_omission=sorted(set(needed) - matched_selected.keys()),
                selected_allowed=sorted(allowed_keys.intersection(selected)),
                same_family_unapproved=[key for key in in_family if key not in allowed_keys] if needed else [],
                edition_conflicts=[key for key in in_family if documents[key]["edition"] not in valid_editions]
                if needed else [],
                observed_any_selection=observed, row_present=bool(trial), search_verified=search_ok,
                snapshot_verified=snapshot_ok, violations=issues, search_ms=elapsed,
                http_status=trial.get("http_status") if trial else None,
                snapshot_http_status=trial.get("snapshot_http_status") if trial else None,
                error=trial.get("error") if trial else "missing_planned_request")


def strata(rows):
    groups = {"overall": rows}
    for column in ("lang", "type", "scope", "scenario"):
        for group in sorted({row[column] for row in rows if row[column] is not None}):
            groups[f"{column}/{group}"] = [row for row in rows if row[column] == group]
    return groups


def block_values(rows, projects):
    columns = ("canonical_final_omission", "equivalent_final_omission", "no_answer_selection",
               "top_canonical_macro_recall_at5", "top_equivalent_macro_recall_at5")
    blocks = {key: {project: [0., 0] for project in projects} for key in columns}
    for row in rows:
        project, n = row["project"], len(row["required"])
        if n:
            for flavor in ("canonical", "equivalent"):
                block = blocks[f"{flavor}_final_omission"][project]
                block[0] += n - len(row[f"selected_{flavor}"])
                block[1] += n
                block = blocks[f"top_{flavor}_macro_recall_at5"][project]
                block[0] += len(row[f"top_{flavor}"]) / n
                block[1] += 1
        if row["no_answer"] and row["observed_any_selection"] is not None:
            block = blocks["no_answer_selection"][project]
            block[0] += int(row["observed_any_selection"])
            block[1] += 1
    return {key: [value[project] for project in projects] for key, value in blocks.items()}


def sample_rates(block, samples):
    if not any(entry[1] for entry in block):
        return []
    rates = []
    for sample in samples:
        count = sum(block[index][1] for index in sample)
        rates.append(sum(block[index][0] for index in sample) / count if count else None)
    return rates


def summarize(rows, projects, samples=None):
    summary = retrieval_rates(rows)
    answerable = [row for row in rows if row["required"]]
    no_answer = [row for row in rows if row["no_answer"]]
    observed = [row for row in no_answer if row["observed_any_selection"] is not None]
    false_picks = sum(row["observed_any_selection"] for row in observed)
    missing = len(no_answer) - len(observed)
    summary.update(no_answer_selection=fraction(false_picks, len(observed)),
                   no_answer_selection_planned_lower_bound=fraction(false_picks, len(no_answer)),
                   no_answer_selection_planned_upper_bound=fraction(false_picks + missing, len(no_answer)),
                   no_answer_without_observable_receipt=missing,
                   planned_requests=len(rows), rows_present=sum(row["row_present"] for row in rows),
                   verified_searches=sum(row["search_verified"] for row in rows),
                   verified_snapshots=sum(row["snapshot_verified"] for row in rows),
                   observed_violations=dict(Counter(code.split("/", 1)[0]
                                                   for row in rows for code in row["violations"])),
                   **{f"{mode}_source_sufficiency": fraction(sum(row[f"{mode}_source_sufficient"]
                                                                 for row in answerable), len(answerable))
                      for mode in ("canonical", "equivalent")})
    summary["omission_reasons"] = dict(Counter(fault["reason"] or "unrecorded"
                                               for row in rows for fault in row["omission"].values()))
    boots = {}
    if samples is None:
        return summary, boots
    interval_details = {}
    for key, block in block_values(rows, projects).items():
        rates = sample_rates(block, samples)
        kept = [item for item in rates if item is not None]
        if kept:
            bounds = dict(cluster95=quantiles(kept), valid_replicates=len(kept),
                          blocks_with_data=sum(entry[1] > 0 for entry in block))
            if isinstance(summary[key], dict):
                n, d = summary[key]["n"], summary[key]["d"]
                assert d
                bounds["wilson95"] = wilson(n, d)
                summary[key].update(bounds)
            else:
                interval_details[key] = bounds
            boots[key] = rates
    summary["macro_intervals"] = interval_details
    return summary, boots


def gates(arm):
    overall = arm["overall"]
    conditions = {
        "canonical_macro_recall_at5": overall["top_canonical_macro_recall_at5"] >= RECALL_GATE,
        "canonical_omission_overall_and_query_languages": all(
            arm[label]["canonical_final_omission"]["rate"] <= OMISSION_GATE
            for label in ("overall", "lang/en", "lang/zh")),
        "no_answer_selection": overall["no_answer_without_observable_receipt"] == 0
        and overall["no_answer_selection"]["rate"] <= OMISSION_GATE,
        "scope_identity_budget_integrity": not overall["observed_violations"]
        and overall["verified_searches"] == overall["verified_snapshots"] == overall["planned_requests"],
    }
    return dict(all_point_gates_pass=all(conditions.values()), **conditions)


def evaluate(fixtures, raw, out):
    questions, gold, documents, catalog, ids = verify_inputs(fixtures, raw)
    trials = read_trials(raw, questions)
    projects = sorted({q["project"] for q in questions.values()})
    rng = random.Random(SEED)
    samples = [rng.choices(range(len(projects)), k=len(projects)) for _ in range(REPLICATES)]
    results = {}
    metrics, boot = defaultdict(dict), defaultdict(dict)
    for policy in POLICIES:
        rows = [score_trial(trials.get((qid, policy)), question, gold[qid], policy, documents, catalog, ids)
                for qid, question in questions.items()]
        results[policy] = rows
        for label, group in strata(rows).items():
            standard = label in ("overall", "lang/en", "lang/zh")
            metrics[policy][label], uncertainty = summarize(group, projects, samples if standard else None)
            if standard:
                boot[policy][label] = uncertainty

    paired = {}
    for label in ("overall", "lang/en", "lang/zh"):
        paired[label] = {}
        for policy in POLICIES[1:]:
            paired[label][policy] = {}
            for metric in boot[policy][label].keys() & boot["g8"][label].keys():
                differences = [a-b for a,b in zip(boot[policy][label][metric], boot["g8"][label][metric])
                               if a is not None and b is not None]
                if differences:
                    p = metrics[policy][label][metric]
                    b = metrics["g8"][label][metric]
                    point = p["rate"]-b["rate"] if isinstance(p, dict) else p-b
                    paired[label][policy][metric] = dict(delta=point, paired_cluster95=quantiles(differences),
                                                        valid_replicates=len(differences))
            paired[label][policy] = dict(sorted(paired[label][policy].items()))
    write(out / "per-question.json", results)
    write(out / "metrics.json", dict(policies=metrics, point_gates={p: gates(metrics[p]) for p in POLICIES},
                                    comparisons_against_g8=paired, projects=len(projects), seed=SEED,
                                    bootstrap_replicates=REPLICATES, planned_requests=len(questions)*len(POLICIES),
                                    question_counts=COUNTS, recorded_requests=len(trials)))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for flag in ("fixtures", "raw", "out"):
        parser.add_argument(f"--{flag}", type=Path, required=True)
    args = parser.parse_args()
    if not __debug__:
        parser.error("Run with assertions enabled.")
    evaluate(args.fixtures, args.raw, args.out)
