# Context selection holdout v1

This new cohort contains 40 separately scoped synthetic document families. Each family is one isolated project and one question. English and Chinese each contribute 14 sufficient and six insufficient cases. Coverage includes multilingual evidence, matched version pairs, jointly required passages, contradictory current notices, exact boundaries, and absent applicability. Two budget cases include denser distractor records. Their actual capacity category depends on the frozen deployment and final context limit.

`public.json` contains source documents and question records. The collector uses question text and explicit scope; case identifiers, scenario labels and project tags support orchestration and offline stratification. The model input is built from the original query, authorized source passages and versioned scope. Keep gold and scenario labels outside provider inputs.

`gold.json` maps each question to its sufficiency status, canonical source set, approved substitutions, fact bindings and required missing conditions. A genuine contradiction can have sufficient source coverage when both incompatible records are available. An unresolved choice of applicable version is insufficient for the applicable answer. `equivalent-spans.json` pins exact confirming bytes for each two-document substitution.

All ranges are zero-based UTF-8 byte offsets with an inclusive start and exclusive end. `build.py` regenerates the data, checks question and document family identity against archived fixtures, and verifies all canonical and equivalent spans against their uniquely matching authored source quotations. It does not invoke retrieval or a model.

```powershell
python -X utf8 integration/fixtures/context_selection_holdout/build.py
```

The file digests and counts are in `SEALED.json`. Authoring was performed with Codex and checked against the actual source bytes before generation. This cohort does not carry independent human sign-off or certify generalization outside these synthetic text tasks.
