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

The full fixture-file hash and the independent canonical corpus/gold hashes were all reproduced before evaluation. The in-tree generator has since evolved to support a split-file layout; do not run it against this frozen primary directory because it would rewrite the manifest and fixture files. The evaluator refuses to run unless all three frozen commitments match. Any content, ordering, encoding, or scoring change requires a new dataset version and new hashes.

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
