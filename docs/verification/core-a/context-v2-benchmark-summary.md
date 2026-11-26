# CX-01 Core-A v2 benchmark report

## Status and method

This is a retrieval benchmark result, not overall Core-A acceptance. It measures the v2 synthetic, bilingual fixture against the frozen CX-01 grid: 100, 1,000, and 10,000 alpha materials; concurrency 1, 4, and 8; 3 rounds of 100 requests per cell; K=5. SQL and HTTP each contain 81 cells and 8,100 per-request samples. There are 72 distinct answerable questions, 12 unanswerable questions, and 18 answerable questions from held-out document families 9–11. Twelve answerable questions require two conflicting source records, giving 84 unique required source units per 100-request round.

The actual request query is the product/edition/feature keyword string (for example, `Northstar tablet 2024.2 battery reserve`), not the displayed natural-language question. HTTP POST bodies contain only that query string plus the v1 contract fields; no gold source IDs, required refs, expected answers, or question text are sent. Gold mapping is used only after the item-page response for local scoring. No provider is called.

- **SQL controls:** direct PostgreSQL statements on the same logical v2 corpus. Exact equality uses the natural query string; FTS uses PostgreSQL English configuration plus `aegis_context_terms_v1` and a GIN index; hybrid adds the fixture's one-hop fixed-ID/version contradiction edges using reciprocal-rank fusion. This runner ranks full document rows and is not the production chunk-table or HTTP route.
- **HTTP paths:** the real Go service runs on loopback with the public v1 API and initialized schema v6. Each query is submitted through `POST /v1/projects/{project}/context-snapshots`, then read through `GET /v1/projects/{project}/context-snapshots/{id}/items`. The test creates three isolated data projections with the same logical source bodies and gold mapping: exact-precedence titles, nonmatching-title FTS, and FTS plus fixed-version graph neighbors. Exact-precedence is observably tagged by the API, but it is not an exact-only channel because the API exposes no channel-disable switch and the same title is also indexed by FTS. The projections differ in title metadata and graph edges, so results should be read as controlled channel probes rather than an identical physical database comparison.
- **Counters:** Recall and Precision are macro averages over answerable questions only; Precision@5 always divides by 5, including missing positions. “Unique” deduplicates each question ID within the 100-query round. “Execution weighted” includes all 100 requests, including the 16 repeated answerable queries. Required omission is reported both over unique required source units and over all required units in the 100 executions. Paired omission has separate 24-unit unique and 30-unit execution denominators.
- **Timing:** SQL per-statement latency comes from psql `\timing` client elapsed time on the local socket. A clock-CTE number is retained only as an invalid diagnostic and is not used in these results. HTTP latency is real loopback time for POST plus item-page GET; raw data also contains POST-only latency. PostgreSQL and OS cache state was not flushed. No cold-cache claim is made. QPS is the observed 100-query cell rate including the client harness.

## Retrieval quality

The first-round results are the same for concurrency 1, 4, and 8 and across the 3 rounds. Recall and Precision columns show unique / execution-weighted answerable averages. Omission columns show unique required units / execution-weighted required units. Held-out Recall is macro Recall@5 on the 18 held-out answerable questions; false-hit rate uses the 12 unanswerable questions.

| Runner | Alpha docs | Method | Recall@5 U / E | Precision@5 U / E (D=5) | Required omission U / E | Paired omission U / E | Held-out Recall@5 | Unanswerable false hits |
|---|---:|---|---:|---:|---:|---:|---:|---:|
| SQL | 100 | exact query key | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| SQL | 100 | FTS | 0.9167 / 0.9148 | 0.2000 / 0.2000 | 12/84 (14.29%) / 15/103 (14.56%) | 12/24 (50.00%) / 15/30 (50.00%) | 0.9167 | 0/12 (0.00%) |
| SQL | 100 | FTS + fixed edge | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| SQL | 1,000 | exact query key | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| SQL | 1,000 | FTS | 0.8472 / 0.8409 | 0.1833 / 0.1818 | 18/84 (21.43%) / 23/103 (22.33%) | 14/24 (58.33%) / 18/30 (60.00%) | 0.8611 | 0/12 (0.00%) |
| SQL | 1,000 | FTS + fixed edge | 0.9167 / 0.9091 | 0.2111 / 0.2091 | 8/84 (9.52%) / 11/103 (10.68%) | 4/24 (16.67%) / 6/30 (20.00%) | 0.9444 | 0/12 (0.00%) |
| SQL | 10,000 | exact query key | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| SQL | 10,000 | FTS | 0.8472 / 0.8409 | 0.1833 / 0.1818 | 18/84 (21.43%) / 23/103 (22.33%) | 14/24 (58.33%) / 18/30 (60.00%) | 0.8611 | 0/12 (0.00%) |
| SQL | 10,000 | FTS + fixed edge | 0.9167 / 0.9091 | 0.2111 / 0.2091 | 8/84 (9.52%) / 11/103 (10.68%) | 4/24 (16.67%) / 6/30 (20.00%) | 0.9444 | 0/12 (0.00%) |
| HTTP | 100 | exact precedence | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| HTTP | 100 | FTS projection | 0.9167 / 0.9148 | 0.2000 / 0.2000 | 12/84 (14.29%) / 15/103 (14.56%) | 12/24 (50.00%) / 15/30 (50.00%) | 0.9167 | 0/12 (0.00%) |
| HTTP | 100 | FTS + fixed edge | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| HTTP | 1,000 | exact precedence | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| HTTP | 1,000 | FTS projection | 0.8472 / 0.8409 | 0.1833 / 0.1818 | 18/84 (21.43%) / 23/103 (22.33%) | 14/24 (58.33%) / 18/30 (60.00%) | 0.8611 | 0/12 (0.00%) |
| HTTP | 1,000 | FTS + fixed edge | 0.9167 / 0.9091 | 0.2111 / 0.2091 | 8/84 (9.52%) / 11/103 (10.68%) | 4/24 (16.67%) / 6/30 (20.00%) | 0.9444 | 0/12 (0.00%) |
| HTTP | 10,000 | exact precedence | 1.0000 / 1.0000 | 0.2333 / 0.2341 | 0/84 (0.00%) / 0/103 (0.00%) | 0/24 (0.00%) / 0/30 (0.00%) | 1.0000 | 0/12 (0.00%) |
| HTTP | 10,000 | FTS projection | 0.8472 / 0.8409 | 0.1833 / 0.1818 | 18/84 (21.43%) / 23/103 (22.33%) | 14/24 (58.33%) / 18/30 (60.00%) | 0.8611 | 0/12 (0.00%) |
| HTTP | 10,000 | FTS + fixed edge | 0.9167 / 0.9091 | 0.2111 / 0.2091 | 8/84 (9.52%) / 11/103 (10.68%) | 4/24 (16.67%) / 6/30 (20.00%) | 0.9444 | 0/12 (0.00%) |

The frozen gates are macro Recall@5 ≥ 0.85 and required omission ≤ 0.10 when budget is sufficient. FTS falls below Recall@5 at 1,000 and 10,000 documents (0.8472 unique; 0.8409 execution weighted). Hybrid clears Recall at both sizes (0.9167 unique; 0.9091 execution weighted). At 1,000 and 10,000, hybrid's unique fixed-gold omission is 8/84 = 9.52%, but its request-weighted omission is 11/103 = 10.68%; the execution-level result exceeds the 10% limit by 0.68 percentage points. Therefore the hybrid does not meet the omission gate under request-weighted scoring. Its paired omission is 4/24 = 16.67% on unique gold units and 6/30 = 20.00% across executions, so the conflicting-source pair still needs work. The exact-precedence result is perfect on this constructed exact-title projection and does not establish general natural-language retrieval quality.

## Observed latency and throughput

Latency values are P95 milliseconds in concurrency order 1 / 4 / 8. SQL values are per SELECT; HTTP values are POST plus GET items. QPS values are the mean observed rate across the three 100-request rounds, in the same concurrency order.

| Runner | Alpha docs | Method | P95 ms (1 / 4 / 8) | QPS (1 / 4 / 8) |
|---|---:|---|---:|---:|
| SQL | 100 | exact query key | 0.87 / 1.14 / 3.86 | 1175.5 / 3132.4 / 2523.3 |
| SQL | 100 | FTS | 1.11 / 1.36 / 4.07 | 982.3 / 2818.3 / 2472.7 |
| SQL | 100 | FTS + fixed edge | 2.09 / 3.01 / 5.79 | 538.9 / 1650.0 / 1747.4 |
| SQL | 1,000 | exact query key | 0.95 / 1.25 / 3.62 | 1086.4 / 2989.5 / 3202.1 |
| SQL | 1,000 | FTS | 10.43 / 10.18 / 10.42 | 410.1 / 1157.9 / 1671.9 |
| SQL | 1,000 | FTS + fixed edge | 12.08 / 11.37 / 12.13 | 296.2 / 947.4 / 1417.1 |
| SQL | 10,000 | exact query key | 1.68 / 5.88 / 4.42 | 622.3 / 1321.7 / 2379.4 |
| SQL | 10,000 | FTS | 103.93 / 101.63 / 103.80 | 61.4 / 174.7 / 208.4 |
| SQL | 10,000 | FTS + fixed edge | 102.04 / 102.85 / 107.43 | 59.3 / 170.4 / 214.2 |
| HTTP | 100 | exact precedence | 24.05 / 41.94 / 45.44 | 46.1 / 144.7 / 208.8 |
| HTTP | 100 | FTS projection | 22.74 / 32.25 / 223.61 | 45.0 / 137.3 / 167.5 |
| HTTP | 100 | FTS + fixed edge | 24.01 / 32.90 / 86.03 | 45.7 / 136.9 / 170.5 |
| HTTP | 1,000 | exact precedence | 35.50 / 38.45 / 63.11 | 42.3 / 143.9 / 156.8 |
| HTTP | 1,000 | FTS projection | 34.98 / 41.50 / 68.94 | 44.2 / 125.6 / 168.0 |
| HTTP | 1,000 | FTS + fixed edge | 34.73 / 65.51 / 68.91 | 41.4 / 112.6 / 175.8 |
| HTTP | 10,000 | exact precedence | 48.90 / 60.70 / 77.61 | 32.7 / 104.4 / 152.4 |
| HTTP | 10,000 | FTS projection | 50.68 / 58.73 / 81.92 | 31.6 / 103.0 / 145.4 |
| HTTP | 10,000 | FTS + fixed edge | 46.98 / 48.52 / 76.92 | 32.7 / 132.7 / 143.6 |

These timings describe this WSL2 machine and synthetic fixture only. At 10,000 documents, the standalone SQL FTS/hybrid P95 is about 102–104 ms; the shipped HTTP path is about 47–82 ms P95 across the three methods and concurrency settings. These are not apples-to-apples because the SQL runner ranks whole rows while HTTP exercises chunk indexing, snapshot persistence, authorization, and two API calls. The HTTP P95 includes client and local service overhead; no external client network is involved.

## Source, scope, and budget checks

- HTTP returned 23,814 ranked citations. Source-map mismatches, original SHA-256 mismatches, raw excerpt-range byte mismatches, and derived-text hash mismatches were all **0**. The raw samples carry typed source refs, logical ID/version crosswalk, hit reason, original and derived hashes, byte ranges, and excerpt content for verification.
- Cross-project candidate leaks: **0**. Wrong source/version count: **0**. Budget violations: **0**. HTTP held-out Recall and unanswerable false hits are listed per result above.
- Every HTTP call used a valid owner identity and project-scoped API route. The benchmark did not test viewer/editor role boundaries, revocation, or unauthorized-role rejection; the zero leak result is a data-scope result, not full permission acceptance.
- The Go API reported an estimated 8,192-token window, 1,024 output reserve, and 256 safety margin. This is fixture tokenizer accounting; the model provider was not called, so real provider tokens and delivery remain unmeasured.
- The paired v2 graph projection loaded exactly 12 asset `documents` edges per hybrid project. The paired guide and correction bodies contain the conflicting values; the correction body is intentionally unsearchable by the query so FTS-only omission and graph recovery are distinguishable.
- No 16 MiB artifact, BlobStore streaming, long-history, cold cache, or long-stability test was run. These remain outside this benchmark result.

## v1 evidence audit

The original v1 SQL and HTTP raw files remain present. The v1 generator assigned distinct IDs to repeated questions such as “What applies to battery retention?” across multiple different source IDs; those labels were not independent natural questions. The old SQL `db_ms` came from a materialized `clock_timestamp()` CTE whose evaluation does not establish per-query completion time. Its raw numbers are retained, but the v1 SQL latency/P95 columns must not be treated as measured database latency. The v1 production raw file did measure real HTTP timings, but its repeated-question gold problem and wrong-source/version hits make it historical evidence; v2 is the current benchmark.

## Files and integrity

SHA-256 values below hash the exact file bytes, including the final newline where applicable. For JSON gzip files, the hash covers the compressed bytes. Manifest `corpus_sha256` hashes canonical JSON without the appended newline; `corpus_file_sha256` hashes the actual file bytes. The generator hash is the current final script hash and matches the manifest. After measurement, only SQL report-description metadata changed in the script; the corpus generator and HTTP measurement implementation are unchanged.

- [v2 SQL raw samples](context-v2-benchmark-sql-raw.json.gz) — SHA-256 `8d66a59cfbdaab05b5b566b9d70943c8a6f05ec7fd7e84de1a40f0fd36919989`.
- [v2 HTTP raw samples](context-v2-benchmark-production-raw.json.gz) — SHA-256 `9d9acd3790af34ac840b7c23b965fe17c4173d918afc8230ae74ffff0d921b5b`.
- [v2 manifest](context-v2-benchmark-manifest.json) — SHA-256 `5bdcf92b99238db6c34b575194f8be8d6d3690ce30a6f027be8ca03c0afef741`.
- [v2 benchmark generator](../../../integration/context_core_a_benchmark_v2.py) — SHA-256 `ca1de260d96917c70e52ffe28ee79b45fce81f167afae0127a3e77949e08a1ea` (matches the manifest).
- [100-document corpus](context-v2-corpus-100.json) — SHA-256 `e3c6a68befd14cea2bbddf9ca6fc3fd1beb14d566ecd047b71be715643518081`.
- [1,000-document corpus](context-v2-corpus-1000.json) — SHA-256 `66cab10df3e0d7ba82baca996fe2281b03c40977529f5aeeb2a72fcaddef2039`.
- [10,000-document corpus](context-v2-corpus-10000.json) — SHA-256 `3445b344592924a17c1268145ef01c34317d27b289b90bb6ffb69a1209087b95`.
- [v2 run log](context-v2-run-log.md).

Historical v1 raw files, current sizes, and SHA-256:

- `context-benchmark-raw.json` — 8,100 SQL samples; `de401be57d1d0e5af80e9d7c8171cf837b13a50e448f106f68f6dd5f8040612e`.
- `context-benchmark-production-raw.json` — 2,700 real HTTP samples; `667869769a7eab14134c08693faf2e68ae3dc228e6a13f115fe91f80b8d3c44d`.
