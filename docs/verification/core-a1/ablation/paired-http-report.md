# Core-A1 matched HTTP ablation

The real Go HTTP service was measured on one isolated, unchanged project per corpus size. Policy 1 (G0), policy 2 (G1), and policy 3 (G2) received the same data, source titles, graph edges, 100-request seeded schedules, and resource setup. The run completed 81 cells and 8,100 requests with no HTTP or snapshot-read failures. Every cell contained all 84 unique corpus query IDs plus 16 repeated executions.

G0 policy 1 reproduced the archived CX-01-v2 hybrid result exactly on execution-weighted Recall@5 and omission: 100 materials yielded 1.0000 recall and 0 omissions; 1,000 and 10,000 yielded 0.9091 recall and 99/927 omissions (10.68%). Its unique-query figures at the larger sizes are 0.9167 recall and 8/84 omissions (9.52%). G1 and G2 both reached 1.0000 weighted Recall@5 and zero selected-source omissions at all three sizes. These synthetic-fixture measurements meet the frozen thresholds of Recall@5 ≥ 0.85 and request-weighted omission ≤ 10%; they do not establish quality on expert-authored material.

## Per size and policy

| Materials | Policy | Recall@5 unique / weighted | Precision@5 weighted | Candidate recall | Selected omission unique / weighted | Duplicate material slots (all returned) | POST P95 ms | POST + item/alias GET P95 ms | Source member refs observed / source pages |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 100 | G0 | 1.0000 / 1.0000 | 0.2341 | 1.0000 | 0/84 (0.0000) / 0/927 (0.0000) | 63/990 (0.0636) | 32.2017 | 46.6825 | 1,125 / 0 |
| 1,000 | G0 | 0.9167 / 0.9091 | 0.2091 | 0.9091 | 8/84 (0.0952) / 99/927 (0.1068) | 2,502/3,357 (0.7453) | 26.7389 | 36.4027 | 3,465 / 0 |
| 10,000 | G0 | 0.9167 / 0.9091 | 0.2091 | 0.9091 | 8/84 (0.0952) / 99/927 (0.1068) | 2,502/3,357 (0.7453) | 37.5364 | 46.7497 | 3,465 / 0 |
| 100 | G1 | 1.0000 / 1.0000 | 0.2341 | 1.0000 | 0/84 (0.0000) / 0/927 (0.0000) | 0/927 (0.0000) | 39.5227 | 55.6546 | 1,125 / 63 |
| 1,000 | G1 | 1.0000 / 1.0000 | 0.2341 | 1.0000 | 0/84 (0.0000) / 0/927 (0.0000) | 0/927 (0.0000) | 23.3657 | 38.4894 | 11,250 / 135 |
| 10,000 | G1 | 1.0000 / 1.0000 | 0.2341 | 1.0000 | 0/84 (0.0000) / 0/927 (0.0000) | 0/927 (0.0000) | 29.5168 | 148.7532 | 112,500 / 1,215 |
| 100 | G2 | 1.0000 / 1.0000 | 0.2341 | 1.0000 | 0/84 (0.0000) / 0/927 (0.0000) | 0/927 (0.0000) | 40.7090 | 58.8086 | 1,125 / 63 |
| 1,000 | G2 | 1.0000 / 1.0000 | 0.2341 | 1.0000 | 0/84 (0.0000) / 0/927 (0.0000) | 0/927 (0.0000) | 35.6848 | 55.1971 | 11,250 / 135 |
| 10,000 | G2 | 1.0000 / 1.0000 | 0.2341 | 1.0000 | 0/84 (0.0000) / 0/927 (0.0000) | 0/927 (0.0000) | 28.3360 | 110.4452 | 112,500 / 1,215 |

The duplicate-material metric counts returned material candidate slots beyond distinct `original_sha256` values; asset graph candidates are excluded. At 10,000 materials it measured 2,502/3,357 (74.5%) under G0 and 0/927 under G1 and G2. The separate multi-source-group count in the paired summary is not a duplicate-slot count.

POST P95 measures the POST handler. POST plus reads includes item and group-source GETs. At 10,000 materials, G1 and G2 each resolved 112,500 alias rows over 1,215 paged source responses; this read amplification raised POST-plus-read P95 to 148.8 ms and 110.4 ms, versus G0 at 46.7 ms. POST-only P95 was 29.5 ms and 28.3 ms under G1/G2, versus G0 at 37.5 ms. The parent’s separate prepare-only 10,000-material retest, without alias downloads in the timed window, reports pooled G0/G1/G2 POST P95 36.06/30.31/32.86 ms and throughput 132.5/147.1/136.6 requests/s in [prepare-perf/summary.json](../prepare-perf/summary.json).

## Six archived G0 omission queries

Each query below omitted all its required source units in every archived G0 execution observed at 10,000 materials (72 failed executions total). G1 and G2 recovered every required source unit for every replay.

| Query ID | G0 failed executions | G0 omitted / required units | G1 failed executions | G2 failed executions |
|---|---:|---:|---:|---:|
| a000 | 18/18 | 36/36 | 0 | 0 |
| a014 | 18/18 | 18/18 | 0 | 0 |
| a028 | 9/9 | 9/9 | 0 | 0 |
| a036 | 9/9 | 18/18 | 0 | 0 |
| a050 | 9/9 | 9/9 | 0 | 0 |
| a064 | 9/9 | 9/9 | 0 | 0 |

## Evidence and measurement boundaries

Reproduction command: `wsl -d Ubuntu -- bash /mnt/c/Users/11279/Documents/Codex/2026-11-25/referenced-chatgpt-conversation-this-is-an/work/core-a-env.sh python3 -u integration/core_a1_ablation.py --out docs/verification/core-a1/ablation/paired-http-summary.json`. Runtime was go1.26.8 linux/amd64, Python 3.14.4, PostgreSQL 18.6 (Ubuntu 18.6-0ubuntu0.26.04.1).

- Each request sent the original product/edition/feature keyword query only, with the policy version and a unique request key. Gold question/source refs were used only after HTTP responses were mapped to fixed project sources.
- The fixture has 72 answerable and 12 unanswerable queries, fixed versions and 12 contradiction edges, with 20 beta-project copies treated as forbidden per project. The summary contains corpus/gold SHA-256 values and forbidden source IDs.
- Raw records preserve receipt policy, ranking reasons, source refs, source hashes, half-open byte ranges, derived excerpt hashes, group digest/size and per-snapshot alias membership. Shared alias records and excerpt strings are de-duplicated into hash-keyed registries. Alias selection is credited only when original source bytes match both the original digest and byte-range excerpt, and the derived digest matches.
- All 8,100 responses had zero failed requests, unknown/unmapped source refs, forbidden cross-project refs, source or derived digest mismatches, range mismatches, graph-version mismatches, alias group-size disagreements, or budget violations.
- Per-cell `/proc` sampling tracked visible Go and PostgreSQL process trees, `VmRSS`, `rchar`/`wchar`, system read/write calls, and storage read/write bytes every 2 ms. RSS sums may double-count shared pages. OS/PostgreSQL cache state was not flushed. Timings and resource deltas are in the raw journal and cell checkpoints.
- No model/provider calls, long soak, or production code changes were made. G0/P1 keeps the archived generic source-title convention (`source doc {id}`) and same fixed graph edges; its weighted score parity is recorded in the JSON summary.

## Artifacts

- [Summary and manifest](paired-http-summary.json): full cell matrix, unique and execution-weighted metrics, resource values, thresholds, corpus/gold hashes, alias registry counts, G0 parity, six-case outcomes, and code hashes.
- [Compressed raw JSONL journal](paired-http-raw.jsonl.gz): all 8,100 compact request records, cell summaries, provenance registries and run footer.
- `paired-http-checkpoints/`: 81 independently compressed cell checkpoints.
- [Progress ledger](paired-http-progress.json) and [archived G0 recomputation](archive/archived-http-recomputation.json).

The journal preserves its original compressed bytes after post-run analysis. SHA-256: `ae84b48275c6e03ddba14e38e40e65815e1966cbf14c15ae977c4de57c22ec5f`. Runner SHA-256: `cb243507d5503aa80bf8a4f106dceee1c74734d2fc05e3e1efce1aacbcae3ed9`. CX-01-v2 generator SHA-256: `ca1de260d96917c70e52ffe28ee79b45fce81f167afae0127a3e77949e08a1ea`.
