#!/usr/bin/env python3
"""Recompute historical HTTP retrieval summaries without modifying evidence."""
import gzip
import hashlib
import json
from collections import defaultdict
from pathlib import Path
import statistics

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "docs/verification/core-a1/ablation/archive"


def load(path):
    data = path.read_bytes()
    if path.suffix == ".gz":
        raw = gzip.decompress(data)
    else:
        raw = data
    return json.loads(raw), hashlib.sha256(data).hexdigest()


def summarize(rows):
    buckets = defaultdict(list)
    for row in rows:
        buckets[(row.get("size"), row.get("method"))].append(row)
    result = []
    for (size, method), items in sorted(buckets.items(), key=lambda x: (x[0][0], x[0][1])):
        answerable = [x for x in items if x.get("required_count", 0)]
        latencies = [x.get("post_and_items_ms") for x in items if x.get("post_and_items_ms") is not None]
        result.append({
            "size": size, "method": method, "sample_count": len(items),
            "failed_count": sum(x.get("state") != "ready" for x in items),
            "answerable_count": len(answerable),
            "recall_at_5_macro": statistics.mean(x["recall_at_5"] for x in answerable) if answerable else None,
            "precision_at_5_macro": statistics.mean(x["precision_at_5"] for x in answerable) if answerable else None,
            "required_omitted_units": sum(x.get("required_omitted", 0) for x in items),
            "required_units": sum(x.get("required_count", 0) for x in items),
            "project_leaks": sum(x.get("project_leaks", 0) for x in items),
            "wrong_source_or_version": sum(x.get("wrong_source_or_version", 0) for x in items),
            "budget_violations": sum(bool(x.get("budget_violation")) for x in items),
            "p95_post_and_items_ms": sorted(latencies)[max(0, int(.95 * len(latencies) + .999) - 1)] if latencies else None,
        })
    return result


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    paths = [ROOT / "docs/verification/core-a/context-benchmark-production-raw.json",
             ROOT / "docs/verification/core-a/context-v2-benchmark-production-raw.json.gz"]
    reports = []
    g0_cases = []
    for path in paths:
        data, digest = load(path)
        rows = data["samples"]
        if path.name == "context-v2-benchmark-production-raw.json.gz":
            case_ids = ("a000", "a014", "a028", "a036", "a050", "a064")
            selected = [x for x in rows if x.get("size") == 10000 and
                        x.get("method") == "fts_plus_fixed_edge" and x.get("query_id") in case_ids]
            for query_id in case_ids:
                case_rows = [x for x in selected if x.get("query_id") == query_id]
                g0_cases.append({
                    "query_id": query_id, "sample_count": len(case_rows),
                    "required_source_units": sum(x.get("required_count", 0) for x in case_rows),
                    "omitted_required_source_units": sum(x.get("required_omitted", 0) for x in case_rows),
                    "failed_executions": sum(bool(x.get("required_omitted", 0)) for x in case_rows),
                    "distinct_omitted_refs": sorted({ref for x in case_rows for ref in x.get("required", [])
                                                      if ref not in {r.get("ref") for r in x.get("selected", [])}}),
                })
        reports.append({"archive": path.relative_to(ROOT).as_posix(),
                        "sha256_compressed_or_file_bytes": digest,
                        "status": data.get("status"), "recorded_rows": len(rows),
                        "recorded_nonready_rows": sum(x.get("state") != "ready" for x in rows),
                        "summaries": summarize(rows)})
    report = {
        "schema": "core-a1-ablation-archive-v1",
        "purpose": "Recompute summaries from archived HTTP rows only; no fresh requests, labels, or source history modified.",
        "archived_g0_case_failures": {
            "definition": "G0 is the archived CX-01-v2 production HTTP hybrid at 10,000 documents; the six target queries are supplied by the run owner.",
            "failed_query_count": sum(x["failed_executions"] > 0 for x in g0_cases),
            "failed_execution_count": sum(x["failed_executions"] for x in g0_cases),
            "cases": g0_cases,
            "note": "Quality omissions are counted separately from HTTP readiness; every archived HTTP response was ready."
        },
        "reports": reports,
    }
    target = OUT / "archived-http-recomputation.json"
    target.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"output": str(target), "archives": [{"path": r["archive"], "rows": r["recorded_rows"], "nonready": r["recorded_nonready_rows"]} for r in reports]}))


if __name__ == "__main__":
    main()
