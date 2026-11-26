# CORE-A1-BLIND-1

This directory contains a family-held-out, self-authored fictional software-manual benchmark. It is not part of the public test corpus. The generator states the authoring method; no human has signed off the gold. The blind set contains 15 distinct product families, 150 answerable English/Chinese questions (five distinct facts per family in both languages), and 15 unanswerable English/Chinese questions. The separate development split contains three other product families.

The original frozen fixture and manifest are UTF-8. Source ranges are half-open byte offsets into each exact UTF-8 body, with a SHA-256 for every acceptable range. Source/version IDs are canonical. Requests must contain the full natural-language question verbatim; gold references and answer observations are scoring-only data and must not be added to a request.

## Coverage limits of the frozen primary set

The primary corpus includes bilingual full questions, 15 held-out families, current and stale near-duplicate editions, repeated same-title documents, fixed descriptive graph links (loaded as `documents` edges), separate-project same-title decoys, answerable and unanswerable questions, and source byte-range gold. The authoring metadata assigns repeated directory labels, but the public `materials` API has no directory field, so directory retrieval behavior is not measured. It has no identical same-project bodies, so G1/G2 paged content-group aliases are not exercised by this corpus. The stale pages say they are historical but do not state a competing numeric fact; the primary set therefore measures stale-document selection, not explicit rebuttal arbitration. These are untested categories, not successes. No supplementary alias/rebuttal stress set was run.

## Frozen commitments

Dataset: `CORE-A1-BLIND-1`
Fixture file SHA-256: `8052913c65b5224ce3a895e019bae5211106341a8bbcc8d47a251a47a7886f7a`
Blind corpus SHA-256: `4c472deeca6e8332132fe5ffc8dce19392a55ffaae703f9368cc154394845a01`
Blind gold SHA-256: `c33b948c56c869240593d9e1625cf324f58a848957cd55440984967b157fa2d5`

The full fixture-file hash and the independent canonical corpus/gold hashes were all reproduced before evaluation. The in-tree generator has since evolved; its ordinary entry point now verifies this combined frozen fixture and returns without rewriting it. The manifest's generator hash records the original generator that produced the fixture; the current script hash differs. The evaluator refuses to run unless all three frozen commitments match. Any content, ordering, encoding, or scoring change requires a new dataset version and new hashes.

## Primary LIVE HTTP result

The run used production freeze `0e68628fdfce713d83e7d94cb438852059d2e205`, WSL2, Python 3.14.4, and PostgreSQL 18.6. It loaded one identical fixture project (30 alpha materials, 6 separate-project decoys, 15 fixed descriptive graph links) and sent the same 165 requests in the same order to each policy. Every query was the full natural-language question; no gold reference was sent. There were 495 successful snapshots and no failed samples.

| Policy | Recall@5 | Selected recall | Precision@5 | Selected omissions | No-answer empty rate | False evidence | p50 / p95 / p99 POST+GET ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| G0 / v1 | 0.2133 | 0.2133 | 0.0427 | 118/150 | 15/15 | 0/15 | 12.65 / 15.78 / 32.67 |
| G1 / v2 | 0.2133 | 0.2133 | 0.0427 | 118/150 | 15/15 | 0/15 | 13.23 / 17.63 / 28.93 |
| G2 / v3 | 0.6600 | 0.6600 | 0.1320 | 51/150 | 11/15 | 4/15 | 15.07 / 37.67 / 41.46 |

All returned source hashes and claimed byte ranges validated (range integrity denominator includes only rows with both content and a byte-range claim; 64 claims for G0/G1 and 402 for G2). Gold byte-range equality was zero because returned excerpts were larger than the exact gold line; full interval containment matched 32/150 answerable questions for G0/G1 and 99/150 for G2. This is reported separately from source integrity and retrieval relevance. There were no budget omissions or budget violations. G2 selected a stale edition in 99/150 answerable queries. The primary set did not exercise content aliases: alias pages and duplicate groups were both zero.

All four negative authorization/project probes passed: the beta source reference was rejected in alpha with 404, two outsider requests returned 403, and a foreign-project snapshot read returned 404. See the original full HTTP trace [gzip](live-http-summary.json.gz), corrected offline-scored [summary](live-http-rescored-summary.json) and [gzip](live-http-rescored-summary.json.gz), and [495 per-sample gzip files](live-http-rescored-samples/index.json). The corrected score is a rescore of the captured HTTP responses; no second primary HTTP run occurred.

## Separate alias/rebuttal stress result

`stress/` is independently versioned as `CORE-A1-BLIND-STRESS-1`; its denominator is six questions (four answerable, two unanswerable), and it is not pooled with the primary 165. It places repeated shared-directory paths in the actual source text, contains three identical version-3 handbook bodies in separate folders, gives explicit conflicting edition-2 and edition-3 limits, and pins a supersedes graph link. Its directory and duplicate-alias behavior is measured over the HTTP API.

| Policy | Recall@5, question macro | Recall@5, source-unit weighted | Selected omissions | Alias groups fully paged and hash-checked | No-answer empty rate |
| --- | ---: | ---: | ---: | ---: | ---: |
| G0 / v1 | 0.000 | 0.000 | 5/5 | 0/0 | 2/2 |
| G1 / v2 | 0.000 | 0.000 | 5/5 | 0/0 | 2/2 |
| G2 / v3 | 0.750 | 0.600 | 2/5 | 3/3 | 2/2 |

G2 selected and byte-validated the pinned evidence for the current limit, directory question, and fixed edition-2 question. It missed both required source units in the bilingual question asking the current limit and the superseded prior value. All nine alias members across three groups were returned and their body digests matched. G2's full-gold-interval coverage was 3/5 required source units; exact interval equality was zero because full handbook excerpts were returned. The graph reference carried graph node version 1 while mapping to the edition-3 or edition-2 source body; those versions are reported separately and were not compared as if they were the same version namespace. All three project/permission probes passed. See the corrected [stress summary](stress/live-http-rescored-summary.json), [raw gzip](stress/live-http-rescored-summary.json.gz), and [18 per-sample gzip files](stress/live-http-rescored-samples/index.json). The first captured score summary is preserved separately as the original raw HTTP evidence.

## Evaluation contract

- Each answerable question requires its fixed material ID/version. Recall@5 uses the number of required source/version units as denominator. Precision@5 always divides by five.
- For each ranked item, score a gold hit when its canonical source/version is the gold source, or when the policy's paged content-group membership contains that gold material ID and the content SHA-256 matches the group commitment.
- A source is byte-correct only when the reported half-open UTF-8 byte range indexes the exact original body and the resulting bytes match an acceptable range SHA-256. Report source/version correctness separately from byte correctness.
- Required omission is a required source/version unit absent from final selected snapshot items. Report retrieval misses and budget omissions separately and together.
- For unanswerable questions, success requires that no returned source is treated as answer evidence. Report empty-result rate and false-evidence rate.
- Duplicate occupancy counts repeated members represented by one content group, while duplicate-waste counts duplicate bodies taking more than one ranked/selected slot.
- Project leakage counts returned canonical source IDs outside the request project. Permission denial and cross-project denials are explicit HTTP checks and their response bodies are retained.
- Report execution-level and unique-question metrics. Latency includes snapshot POST plus all required item and alias pages; include per-request p50/p95, throughput, peak controller/service RSS, and full budgets.

The automated gold is not an expert assessment of retrieval quality. The task's results should be reported as measurements on this held-out constructed benchmark, with that authoring limitation stated plainly.
