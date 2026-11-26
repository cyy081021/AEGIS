"""Verify complete cells in split C.3 traces, including an interrupted gzip stream."""
import argparse
from collections import defaultdict
import hashlib
import itertools
import json
import math
from pathlib import Path
import zlib


STAGES = ("search_ms", "freeze_ms", "read_ms", "end_to_end_ms")


def percentile(rows, field):
    values = sorted(r[field] for r in rows if field in r)
    result = {"n": len(values)}
    if values:
        result.update({f"p{n}": values[math.ceil(len(values) * n / 100) - 1] for n in (50, 95, 99)})
    return result


def merge(paths):
    samples = defaultdict(list)
    trials = {}
    provenance = []
    expected_sha = None
    for batch in paths:
        raw = (batch / "requests.jsonl.gz").read_bytes()
        inflater = zlib.decompressobj(31)
        data = inflater.decompress(raw)
        assert data.endswith(b"\n") and not inflater.unused_data, batch
        rows = [json.loads(line) for line in data.splitlines()]
        summary = json.loads((batch / "summary.json").read_bytes())
        body = summary["bodies"][0].encode()
        digest = hashlib.sha256(body).hexdigest()
        if expected_sha is None:
            expected_sha = digest
        assert digest == expected_sha
        local_cells = {(r["size"], r["concurrency"], r["trial"]): r for r in summary["cells"]}
        assert not (trials.keys() & local_cells.keys())
        assert len(rows) == sum(c["warm_requests"] + 1 for c in local_cells.values())
        provenance.append({"directory": batch.name, "sha256_gzip": hashlib.sha256(raw).hexdigest(),
                           "n": len(rows), "cells": len(local_cells), "gzip_footer": inflater.eof,
                           "env": summary["environment"], "started": summary["started"], "finished": summary.get("finished")})
        trials.update(local_cells)
        for r in rows:
            key = r["size"], r["concurrency"], r["trial"]
            assert key in local_cells
            assert r["phase"] in ("cold", "warm")
            if r["correct"]:
                assert r["policy"] == "g8-parallel-passages-v1" and r["input_source_digest"] == expected_sha
                assert len([hit for hit in r["ranked"] if hit[1]]) == 1
            samples[key].append(r)
    assert set(samples) == set(itertools.product((100, 1000, 10000), (1, 4, 8), (1, 2, 3)))
    aggregates = []
    for size, concurrency in itertools.product((100, 1000, 10000), (1, 4, 8)):
        cold, warm, batch = [], [], []
        for trial in (1, 2, 3):
            key = size, concurrency, trial
            cell = trials[key]
            rs = samples[key]
            a, b = [r for r in rs if r["phase"] == "cold"], [r for r in rs if r["phase"] == "warm"]
            assert len(a) == 1 and a[0]["index"] == -1
            assert sorted(r["index"] for r in b) == list(range(100))
            assert sum(r["correct"] for r in b) == cell["successful_sequences"]
            assert a[0] == {**cell["cold"], "size": size, "concurrency": concurrency, "trial": trial, "phase": "cold"}
            cold.extend(a)
            warm.extend(b)
            batch.append(cell)
        wall = sum(c["seconds"] for c in batch)
        aggregates.append(dict(size=size, concurrency=concurrency, cold={s: percentile(cold, s) for s in STAGES},
                    warm={s: percentile(warm, s) for s in STAGES}, correct=sum(r["correct"] for r in cold + warm),
                    samples=len(cold + warm), warm_rps=len(warm)/wall, go_cpu_seconds=sum(c["go_cpu_seconds"] for c in batch),
                    peak_go_rss_kib=max(c["go_peak_rss_kib"] for c in batch),
                    pg_delta={k: sum(c["pg_counter_delta"][k] for c in batch) for k in batch[0]["pg_counter_delta"]}))
    return {"sources": provenance, "cells": aggregates,
            "failures": sum(r["samples"] - r["correct"] for r in aggregates)}


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("--out", type=Path, required=True)
    cli.add_argument("batches", type=Path, nargs="+")
    args = cli.parse_args()
    result = merge(args.batches)
    args.out.write_text(json.dumps(result, indent=2) + "\n", encoding="utf8", newline="\n")
    print(len(result["cells"]), "scale/concurrency combinations;", result["failures"], "failed sequences")
    raise SystemExit(int(result["failures"] > 0))
