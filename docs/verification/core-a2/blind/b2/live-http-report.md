# Core-A2 B2 live HTTP results

Dataset: `CORE-A2-BLIND-B2`

Production freeze: `f629866be34a799f84426511534f6d077b3c3c76`

Corpus SHA-256: `07d90559db6e2913af73c8d48c0ed4a3d7d0f8093847d4192d65733bddc73fb8`

Gold SHA-256: `9518923bc1bf2101be842566b48aff52960f556f36255f114eaaa63f34bcf751`

The live run used real PostgreSQL and HTTP for retrieval policy versions 3
(G2), 4 (G3/v4), and 5 (G4/v5). Each policy completed 90/90 questions. The
raw aggregate contains 270 per-question samples; every sample retains its
literal POST, item GET, response, ranked candidates, source digests, excerpt
ranges, and status. Its SHA-256 is
`e212681296533f52e44defe707b576b8aa94010f3acf3cecae235dc15fbd7795`.

## Retrieval results

| Policy | Strict target source Recall@5 | Final selected target source | Reported Precision@5 by ranked item | Parent wire review: deduplicated source Precision@5 | Archived/current co-selection | Unanswerable with selected content |
|---|---:|---:|---:|---:|---:|---:|
| v3 / G2 | 27/60 (45%) | 27/60 (45%) | 42/300 (14%) | 27/300 (9%) | 27/60 | 13/30 |
| v4 / G3 | 30/60 (50%) | 30/60 (50%) | 60/300 (20%) | 30/300 (10%) | 30/60 | 20/30 |
| v5 / G4 | 30/60 (50%) | 30/60 (50%) | 60/300 (20%) | 30/300 (10%) | 30/60 | 22/30 |

The evaluator's existing `precision_at_5` field counts relevant ranked items
out of five slots, so the same logical source can occupy more than one slot
through its material and graph references. The separate parent wire review
deduplicates by fixed source reference; its counts are shown alongside the
original field without changing that field's meaning.

## Evidence and limits

All four permission and scope probes passed: cross-project source reference
returned 404, unauthorized project GET and snapshot POST returned 403, and
cross-project snapshot read returned 403/404. Every source digest and reported
excerpt range in the returned candidate set matched the fixture bytes: v3
220/220, v4 314/314, v5 324/324. The exact-gold-boundary counter is zero; that
counter requires the returned excerpt boundaries to equal the gold interval
exactly and does not measure whether a wider excerpt contains the fact.

The cross-language questions ask for the same fact without naming a required
answer language. The two current-language source documents express the same
release fact. Therefore the table's recall and final-selection counts measure
strict retrieval of the frozen target source/version only. A miss there does
not establish that an equivalent fact was absent or that a model answer would
be wrong. The primary project intentionally contains both language versions;
the parent ran a separate single-language project control. No model was
called, so answer generation correctness was not measured.

Files: [`live-http-summary.json`](live-http-summary.json) is the metric summary;
[`live-http-summary.json.gz`](live-http-summary.json.gz) is the raw aggregate
with top-level `samples`; [`live-http-summary-samples/`](live-http-summary-samples/)
contains per-question archives and their hash index.
