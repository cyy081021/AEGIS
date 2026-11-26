# Core-A3 held-out retrieval fixture

This folder contains an independently authored synthetic manual-family holdout for ordinary software. The corpus and gold records were sealed in `core-a3-holdout.aesgcm` during the blind phase. After the G7 ranking freeze, the v3 plaintext fixture was released as `core-a3-holdout.json` for independent rescoring. `manifest.json` contains public fixture metadata and SHA-256 commitments; `seal-history.md` records the plaintext and sealed hashes for all authoring versions and explains their differences.

The encrypted fixture contains 72 source records in the local shape `{key, project, family, edition, language, current, title, body}` and 76 questions. There are 60 answerable questions, split evenly across `en_to_en`, `en_to_zh`, `zh_to_en`, and `zh_to_zh`, plus 16 unsupported questions. Version intent is split into 36 implicit-current, 12 explicit-current-edition, and 12 explicit-historical-edition queries. Every answerable record stores one fixed expected source key, one distinct-language equivalent source key, the answer, and a UTF-8 byte span with SHA-256. English and Chinese editions are separate material sources, including historical editions with changed values.

Unsupported cases include four current-edition contradictions, eight facts absent from the primary project, and four facts present only in a separate denied project. The denied project is loaded and indexed as a decoy; all questions are searched within the primary project. The request includes only the literal question plus an edition and historical flag when explicitly present in the wording. It never includes the target evidence language, gold source IDs, expected answer, or answer span.

Run the live experiment after the ranking freeze with the pinned local encoder available:

```sh
wsl -d Ubuntu --exec bash ../../work/dual-env.sh python3 integration/core_a3_holdout.py --run-live docs/verification/core-a3/holdout/measured.jsonl
```

The scorer accepts one JSONL record per question: `{qid, status, response, materials}`. `materials` maps returned service material IDs to fixture source keys. Missing question records or duplicate IDs fail closed. Failed HTTP questions are recorded with empty results and remain in answerable/unanswerable denominators. Ranking metrics use `k=5`; precision has five fixed slots, and a relevant hit must match material key, source digest, edition, and the gold byte interval. Fixed-source and fixed-plus-equivalent-language-source denominators are reported independently, along with candidate/selected omissions and per-language-direction and per-version-intent results. The run does not measure answer generation or final answer correctness.

The scorer verifies and reads the released plaintext fixture by default. If that file is unavailable, the sealed envelope can be unlocked with `AEGIS_A3_HOLDOUT_KEY` (or `--key`); the key is not stored in the repository. Both paths validate the plaintext commitment and fixture evidence spans.
