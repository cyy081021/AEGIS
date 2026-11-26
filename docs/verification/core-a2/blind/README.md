# Core-A2 independent blind set

This directory holds a separately authored, sealed collection of fictional
handbook sources and gold questions. Its family names are held out from the
Core-A1 corpus. The files are data for evaluation and must not be copied into
the development fixtures or sent as request fields.

## Frozen data contract

`manifest.json` commits the corpus and gold files separately and also commits
canonical JSON digests. The corpus has `documents` and `edges`. Every document
has a stable `source_id`, project, family, edition, integer source `version`,
active flag, kind, and exact UTF-8 `text`. Supersession edges name fixed
`source_id@version` endpoints.

The gold file is a list of questions. A row has a stable `qid`, held-out family,
language, direction (`en_to_en`, `en_to_zh`, `zh_to_zh`, `zh_to_en`, or
`unanswerable`), literal question, project, answerability, and `gold`. For
answerable rows each gold member identifies a required source id and version,
half-open UTF-8 byte ranges in that exact source body, and SHA-256 digests of
the accepted bytes. Unanswerable rows have an empty gold list. The independent
source-version key and byte-range key let retrieval coverage and excerpt
coverage be scored separately.

## Evaluation contract

The live evaluator uses real PostgreSQL and HTTP and sends the literal question
to policy versions 3, 4, and 5 (G2, G3/v4, G4/v5), with the same loaded source
project for each policy. Policy versions 6 and later are outside this HTTP
comparison; local offline comparisons can consume the same canonical fields.
No model is invoked, so model answer correctness is explicitly not measured.

Raw samples preserve request and response bodies, source candidates, selected
items, source and excerpt hashes, byte ranges, language, direction, status,
and timing. Summaries retain question and source-unit denominators for
candidate Recall@5, Precision@5, final selected coverage, unanswerable false
evidence, and conflicting archived-version co-selection. Language and query
direction slices keep their own counts. The evaluator's correctness signal is
limited to source identity, body digest, and verifiable excerpt coverage.

## Status note for B1

`CORE-A2-BLIND-1` is retained as an initial frozen record, not as the formal
multilingual blind evaluation. Its source handbooks contain both English and
Chinese facts, and its cross-language question text does not consistently
match the declared query language. The evaluator does not infer language from
those strings. Use the corrected single-language `b2/` dataset for formal
language-direction measurements.
