"""Recompute duplicate candidates and missing required sources from the frozen HTTP archive."""
import gzip
import hashlib
import json
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
RAW = ROOT / "docs/verification/core-a/context-v2-benchmark-production-raw.json.gz"
OUT = ROOT / "docs/verification/core-a1/historical-duplicates.json"
FROZEN = "9d9acd3790af34ac840b7c23b965fe17c4173d918afc8230ae74ffff0d921b5b"


def main():
    assert hashlib.sha256(RAW.read_bytes()).hexdigest() == FROZEN
    with gzip.open(RAW, "rt", encoding="utf-8") as f:
        samples = json.load(f)["samples"]
    question_runs = defaultdict(list)
    totals = Counter()
    fixed = {}
    for i, sample in enumerate(samples):
        if (sample["size"], sample["method"]) != (10000, "fts_plus_fixed_edge"):
            continue
        ranked = sample["ranked"]
        required = set(sample["required"])
        missing = required - {row["ref"] for row in sample["selected"]}
        absent = required - {row["ref"] for row in ranked}
        assert missing == absent and len(missing) == sample["required_omitted"]
        signature = (tuple(sorted(missing)), len(required), sample["recall_at_5"])
        qid = sample["query_id"]
        assert fixed.setdefault(qid, signature) == signature
        totals.update(requests=1, required=len(required), missing=len(missing))
        if missing:
            digests = {row["original_sha256"] for row in ranked}
            assert len(ranked) == 20 and len(digests) == 1 and len({row["ref"] for row in ranked}) == 20
            question_runs[qid].append({"index":i, "digest":next(iter(digests)),
                "missing":sorted(missing),"refs":[row["ref"] for row in ranked]})
    cases = []
    for qid, runs in sorted(question_runs.items()):
        first, *rest = runs
        assert all(all(row[k] == first[k] for k in ("digest", "refs", "missing")) for row in rest)
        cases.append({"query_id":qid,"omitted":first["missing"],"body_sha256":first["digest"],
            "ordered_candidate_refs":first["refs"],"raw_sample_indices":[r["index"] for r in runs]})
    assert totals == {"requests":900,"required":927,"missing":99}
    assert len(cases) == 6
    report = {"archive_sha256":FROZEN,"archive":str(RAW.relative_to(ROOT).as_posix()),
        "fixed_questions":len(fixed),"answerable_questions":sum(bool(v[1]) for v in fixed.values()),
        "fixed_required":sum(v[1] for v in fixed.values()),"fixed_missing":sum(len(v[0]) for v in fixed.values()),
        "fixed_macro_recall_at_5":sum(v[2] for v in fixed.values() if v[1])/sum(bool(v[1]) for v in fixed.values()),
        "scheduled":dict(totals),"zero_based_archive_indices":True,"omitted_units_absent_before_budget":True,"cases":cases}
    OUT.write_bytes((json.dumps(report,indent=2)+"\n").encode())
    print(f"{len(cases)} duplicate-only failures, {totals['missing']}/{totals['required']} scheduled required units missing")


if __name__ == "__main__":
    main()
