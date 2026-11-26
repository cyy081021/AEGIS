# A3 holdout seal and release history

The initial sealed commitment changed during fixture authoring. This record preserves each version and states which measured run used it. Corpus answers were never changed to fit a retrieval result.

| Version | Sealed file SHA-256 | Canonical plaintext SHA-256 | Change |
| --- | --- | --- | --- |
| v1 | `4bc8692dafde5a07ac373cd9b8603f5692ee6e7d93a60717b9e4e591c9aa7de9` | `318b83416f7fcacca27368197617dd3466c76ffdf6aa5ca2f7860c3e0e6715a2` | First fixture seal. All 60 answerable questions stated an explicit release edition. |
| v2 | `34edaca0a370e14d7cd4a7dffbce92de3358cc69089acf45fa45fe14e485e884` | `2993eda457396afa49ed786765d7cb82feac59d1e0eb015802f2f6ba05e1052d` | Before the first successful G7 HTTP run: 36 current-version questions changed to implicit-current wording and omitted the edition request field; 12 explicit-current and 12 historical-explicit questions remained. Added an edition-intent label and one distinct alternate-language equivalent source key per answerable question. Source records and bodies did not change. |
| v3 | `5ffb6a98563c2dcad0e0d1ea2c0ff33ac38e82d815dbd0b5f8e96240bc7cb039` | `8f59a11cf72839d7a7b4cd81176c543e79059085503e54ecaa4e982100b985b5` | After the first successful G7 HTTP run: added one exact byte span and SHA-256 for each equivalent-language source. Questions, requests, source records, and source bodies did not change. The original G7 responses were rescored with these additional spans; no HTTP result was altered. |

The first successful live run was against v2. The later G7 and G8 paired disclosure runs use the published v3 fixture. They use the same 76 question texts, project materials, model encoder, response schema, and scoring rules; only the explicitly supplied strategy differs (`g7` or `g8`). Scoring reports fixed-source and fixed-plus-equivalent-language source denominators separately. Equivalent-language coverage is reported both as at-least-one acceptable source per question and as a per-material denominator.

After ranking freeze, the v3 plaintext fixture was released as `core-a3-holdout.json` with SHA-256 `8f59a11cf72839d7a7b4cd81176c543e79059085503e54ecaa4e982100b985b5`. It can be independently scored without a private key. The encrypted v3 envelope remains available and is committed by the sealed-file hash in `manifest.json`.

This is a synthetic benchmark with 15 fictional software handbook families. It measures retrieval ranking, source/version/range selection, omission, budget reporting, and project-scope exposure. It does not measure generated answer correctness or establish performance on real vendor documentation.
