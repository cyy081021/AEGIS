"""Recompute Core-C.3 costs from measured arms and search traces. No access to answers or gold."""
import argparse
from collections import Counter, defaultdict
import gzip
import json
import math
from pathlib import Path


def read_gzip(path):
    with gzip.open(path, "rt", encoding="utf8") as stream:
        return json.load(stream)


def percentiles(values):
    ordered = sorted(v for v in values if v is not None)
    if not ordered:
        return {"n": 0}
    result = {"n": len(ordered), "sum": sum(ordered)}
    for p in (50, 95, 99):
        result[f"p{p}"] = ordered[math.ceil(p * len(ordered) / 100) - 1]
    return result


def sample(raw, searches):
    cost = raw["cost"]
    native = raw["native"] or {}
    times = native.get("timings") or {}
    usage = native.get("usage") or {}
    calls = cost.get("native_http", [])
    assembly = cost.get("assembler_calls", [])
    before, after = cost["service_before"], cost["service_after"]

    def http(path):
        matching = [c["elapsed_ms"] for c in calls if c["path"] == path]
        return sum(matching) if matching else None

    obj = dict(id=raw["id"], arm=raw["arm"], history_turns=len(raw["history"]),
               status=raw["status"], input_tokens=usage.get("prompt_tokens"),
               output_tokens=usage.get("completion_tokens"), cache_tokens=times.get("cache_n"),
               prompt_tokens_evaluated=times.get("prompt_n"), assembler_calls=len(assembly),
               assembler_ms=sum(c["ns"] for c in assembly) / 1e6 if assembly else None,
               tokenize_ms=http("/tokenize"), template_ms=http("/apply-template"),
               generation_http_ms=http("/v1/chat/completions"), prefill_ms=times.get("prompt_ms"),
               decode_ms=times.get("predicted_ms"), tokenize_calls=sum(c["path"] == "/tokenize" for c in calls),
               snapshot_ms=cost.get("snapshot_ms"), summary_ms=cost.get("summary_ms") if raw.get("history_summary") else None,
               final_e2e_ms=cost.get("final_e2e_ms"), setup_and_final_ms=cost.get("total_with_setup_ms"),
               retrieval_ms_shared=searches[raw["id"]]["latency_ms"] if raw["arm"] in ("T3", "T4") else None,
               go_rss_before_kib=before.get("vm_rss_kib"), go_rss_after_kib=after.get("vm_rss_kib"),
               go_high_water_kib=after.get("vm_peak_rss_kib"))
    for name in before["proc_io"]:
        obj["go_io_" + name] = after["proc_io"][name] - before["proc_io"][name]
    return obj


def group(rows):
    groups = defaultdict(list)
    for row in rows:
        groups[row["arm"], "all"].append(row)
        groups[row["arm"], str(row["history_turns"])].append(row)
    return {f"{arm}/history-{history}": {k: percentiles(r[k] for r in items)
            for k in items[0] if k not in {"id", "arm", "status", "history_turns"}}
            for (arm, history), items in sorted(groups.items())}


def pairs(rows):
    lookup = {(r["id"], r["arm"]): r for r in rows}
    output = []
    for qid in sorted({r["id"] for r in rows}):
        for left, right in (("T1", "T2"), ("T3", "T4")):
            base, packed = lookup[qid, left], lookup[qid, right]
            assert base["history_turns"] == packed["history_turns"]
            b, p = base["input_tokens"], packed["input_tokens"]
            comparable = b is not None and p is not None
            saved = (b - p) if comparable else None
            output.append(dict(id=qid, pair=left + "-" + right, history_turns=base["history_turns"],
                               original_tokens=b, packed_tokens=p, saved=saved,
                               saved_fraction=saved / b if comparable and b else None))
    groups = defaultdict(list)
    for row in output:
        groups[row["pair"], row["history_turns"]].append(row)
    detail = {f"{key[0]}/history-{key[1]}": dict(
        n=len(items), saved=percentiles(v["saved"] for v in items),
        negative=[v["id"] for v in items if v["saved"] is not None and v["saved"] < 0],
        neutral=sum(v["saved"] == 0 for v in items), missing=sum(v["saved"] is None for v in items))
        for key, items in sorted(groups.items())}
    return output, detail


def compute(primary):
    searches = read_gzip(primary / "searches.json.gz")
    rows = [sample(read_gzip(path), searches) for path in sorted((primary / "arms").glob("*.json.gz"))]
    expected = {(qid, arm) for qid in searches for arm in ("T0", "T1", "T2", "T3", "T4")}
    assert len(rows) == len(expected) and expected == {(r["id"], r["arm"]) for r in rows}
    paired, pair_stats = pairs(rows)
    return dict(unit="ms except token counts and explicitly labelled I/O and KiB fields",
                method="nearest rank; n excludes unobserved operations; shared retrieval executed once per question",
                status_counts=dict(Counter(r["status"] for r in rows)), samples=rows, by_arm_history=group(rows),
                unique_retrieval_ms=percentiles(s["latency_ms"] for s in searches.values()),
                compression_pairs=paired, compression_by_history=pair_stats)


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("--primary", type=Path, required=True)
    cli.add_argument("--out", type=Path, required=True)
    args = cli.parse_args()
    result = compute(args.primary)
    args.out.write_text(json.dumps(result, indent=2) + "\n", encoding="utf8", newline="\n")
    print(len(result["samples"]), "arms;", len(result["compression_pairs"]), "paired comparisons")
