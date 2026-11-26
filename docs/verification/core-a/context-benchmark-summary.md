# CX-01 Core-A PostgreSQL retrieval benchmark

## Run and evidence

- Command: python3 integration/context_core_a_benchmark.py through work/core-a-env.sh.
- Exit: 0. Raw output records 8,100 queries across 81 cells (100 queries × 3 rounds × 3 corpus sizes × 3 concurrency levels × 3 methods).
- Environment: Linux-6.18.58.1-microsoft-standard-WSL2-x86_64-with-glibc2.43; PostgreSQL 18.6 (Ubuntu 18.6-0ubuntu0.26.04.1); Python 3.14.4; 32 visible CPUs.
- Corpus levels: 100, 1,000, and 10,000 alpha project blocks; each has a beta copy set for cross-project leakage checks.
- Each corpus uses the same 60 answerable and 12 unanswerable question labels for all three retrieval methods; 15 questions are in held-out families 9–11.
- Fixture token budget: 512 code points, including 64 output reserve and 32 safety margin. This is a deterministic fixture counter, not a provider tokenizer.
- First query per psql session is labeled connection-cold; PostgreSQL and OS caches were not flushed, so these are not cold-cache measurements. Remaining queries are warm in that psql session.

## Results by cell

Recall and precision use top 5; precision denominator stays 5. Required omission includes retrieval misses and budget omissions. P95 and throughput are measured per cell; see raw records for each round.

| Blocks | Concurrent | Method | Recall@5 | Precision@5 | Required omitted | Paired omitted | Warm P95 ms | Mean QPS | Project leaks | Budget violations |
|---:|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 100 | 1 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.001 | 1769.9 | 0 | 0 |
| 100 | 1 | fts | 0.442 | 0.097 | 0.625 | 0.792 | 0.001 | 890.8 | 0 | 0 |
| 100 | 1 | hybrid | 0.408 | 0.100 | 0.562 | 0.542 | 0.002 | 592.9 | 0 | 0 |
| 100 | 4 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.001 | 4321.9 | 0 | 0 |
| 100 | 4 | fts | 0.442 | 0.097 | 0.625 | 0.792 | 0.001 | 2615.2 | 0 | 0 |
| 100 | 4 | hybrid | 0.408 | 0.100 | 0.562 | 0.542 | 0.001 | 1897.9 | 0 | 0 |
| 100 | 8 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.002 | 3919.0 | 0 | 0 |
| 100 | 8 | fts | 0.442 | 0.097 | 0.625 | 0.792 | 0.001 | 3114.9 | 0 | 0 |
| 100 | 8 | hybrid | 0.408 | 0.100 | 0.562 | 0.542 | 0.001 | 2359.5 | 0 | 0 |
| 1000 | 1 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.001 | 1710.2 | 0 | 0 |
| 1000 | 1 | fts | 0.017 | 0.007 | 0.964 | 0.917 | 0.002 | 151.1 | 0 | 0 |
| 1000 | 1 | hybrid | 0.050 | 0.020 | 0.893 | 0.750 | 0.002 | 138.4 | 0 | 0 |
| 1000 | 4 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.001 | 4066.9 | 0 | 0 |
| 1000 | 4 | fts | 0.017 | 0.007 | 0.964 | 0.917 | 0.002 | 580.2 | 0 | 0 |
| 1000 | 4 | hybrid | 0.050 | 0.020 | 0.893 | 0.750 | 0.002 | 461.9 | 0 | 0 |
| 1000 | 8 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.002 | 3484.8 | 0 | 0 |
| 1000 | 8 | fts | 0.017 | 0.007 | 0.964 | 0.917 | 0.002 | 864.5 | 0 | 0 |
| 1000 | 8 | hybrid | 0.050 | 0.020 | 0.893 | 0.750 | 0.002 | 793.5 | 0 | 0 |
| 10000 | 1 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.002 | 1218.7 | 0 | 0 |
| 10000 | 1 | fts | 0.008 | 0.003 | 0.982 | 0.958 | 0.002 | 17.2 | 0 | 0 |
| 10000 | 1 | hybrid | 0.017 | 0.007 | 0.964 | 0.917 | 0.002 | 16.0 | 0 | 0 |
| 10000 | 4 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.002 | 2391.4 | 0 | 0 |
| 10000 | 4 | fts | 0.008 | 0.003 | 0.982 | 0.958 | 0.002 | 58.9 | 0 | 0 |
| 10000 | 4 | hybrid | 0.017 | 0.007 | 0.964 | 0.917 | 0.003 | 53.3 | 0 | 0 |
| 10000 | 8 | exact | 0.033 | 0.013 | 0.929 | 0.833 | 0.003 | 2648.3 | 0 | 0 |
| 10000 | 8 | fts | 0.008 | 0.003 | 0.982 | 0.958 | 0.003 | 93.8 | 0 | 0 |
| 10000 | 8 | hybrid | 0.017 | 0.007 | 0.964 | 0.917 | 0.003 | 92.4 | 0 | 0 |

## Resource and source evidence

- PostgreSQL database counters (cluster-wide; includes setup): {'blks_read': 317, 'blks_hit': 1027404}.
- Peak RSS: Python controller 69848 KiB; psql children 69848 KiB. PostgreSQL backend RSS was not sampled.
- Blob reads were 0 bytes: this benchmark stores the prepared corpus as PostgreSQL text rows and does not exercise BlobStore streaming or corrupt-artifact handling.
- Every raw row records ranked fixed IDs/versions, SHA-256 of source bytes, source byte range, selected excerpt ranges and hashes, omission reasons, fixture token count, query latency, retrieval reason, project-leak count and wrong-version count.
- Per-size source, edge and gold manifests are in context-corpus-100.json, context-corpus-1000.json, context-corpus-10000.json; their SHA-256 values are in context-benchmark-manifest.json and the raw JSON.

## Interpretation and limits

These generated retrieval cases are a capacity probe, not a blinded expert benchmark. Noise documents deliberately repeat topical terms as corpus size grows, so the falling recall and rising required omissions expose ranking limits. Hybrid retrieval adds linked errata candidates, but must still compete with repeated text hits at top 5. Results do not establish application authorization, real HTTP latency, actual snapshot persistence, model delivery, a real tokenizer, long-artifact reads, or a cold-cache baseline.

The Core-A retrieval gates are not met by these raw methods: recall and required-omission results should remain labeled measurements, not acceptance. Use the raw file for held-out-family, unanswerable, per-round, per-query and omission-reason inspection.

## Files

- context-benchmark-raw.json — 8,100 per-query measurements and 81 cell summaries.
- context-benchmark-manifest.json — corpus/gold digests and generator digest.
- context_core_a_benchmark.py — deterministic generator and PostgreSQL runner.
- context-corpus-*.json — UTF-8 source, graph-edge, and gold fixtures.

## v1 historical measurement audit

This is the preserved v1 report. Its generated query labels repeat the same
topical question under multiple IDs and different source IDs, so they are not
independent question coverage. The v1 SQL `db_ms` field and the P50/P95/P99
derived from it use a materialized `clock_timestamp()` CTE; that timestamp
evaluation does not establish when ranking completed. Keep the raw values for
history, but do not present those SQL clock-derived values as query latency.
The separate v1 production file contains real HTTP timings, though its repeated
question gold and wrong-source/version measurements limit its use as a quality
benchmark. See the corrected [v1 audit and v2 results](context-v2-benchmark-summary.md).
