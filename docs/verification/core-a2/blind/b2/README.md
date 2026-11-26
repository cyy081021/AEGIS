# Core-A2 B2 multilingual blind evaluation

This is the formal corrected blind set. It uses 15 new fictional handbook
families, held out from A1 and B1. Each family has separate English and Chinese
current-version documents and corresponding conflicting archived editions.
Same-name directory decoys live in a separate project and carry no release
values. The question and evidence strings are each authored in one language.

## Frozen schema

The corpus contains `documents[]` with `source_id`, project, family, edition,
version, active state, kind, directory, language, and exact UTF-8 `text`; it
also contains `edges[]` with fixed source-version endpoints. Gold is a separate
`questions[]` file. Each question records `qid`, family, `query_language`,
`evidence_language`, `direction`, literal question, answerability, and gold
source-version references. Each answerable gold reference carries exact
half-open UTF-8 byte ranges and SHA-256 digests. Unanswerable questions carry
an empty gold list.

The generator checks actual strings against declared language: English text
must contain no Han characters; Chinese text must contain Han characters,
while allowing Latin product identifiers and edition digits. It separately
checks each query, source body, and gold byte span. It also verifies that all
four query-to-evidence directions have 15 questions each, that source versions
match, and that decoys do not expose either the current or archived answer.

## Evaluation

The live harness uses real PostgreSQL and HTTP for policy versions 3 (G2), 4
(G3/v4), and 5 (G4/v5). It sends the verbatim question only; source references,
gold ranges, and language labels never enter the request. The raw gzip archive
keeps one sample per question and policy, including all HTTP request and
response bodies, candidate ranks, source digests, excerpt ranges, and timings.
It reports per-language and per-direction counts, candidate Recall@5,
Precision@5, final selected coverage, false evidence on unanswerable questions,
and conflicting archived-version co-selection with their denominators.
No model is called, so answer generation correctness is not measured.
