# Independent assessment: deepseek-input-binding-001

## Scope and identity

This assessment covers the archived run at source `ba651e48219c71f81d852622e0d52debd5c2836d`, with a frozen tracked diff of 0 bytes (`e3b0c442…b855`). The run used the fixed `a-export-v1` deployment, registered controls, fixed input bindings, synthetic samples, and a maximum plan of 10 model calls. It used 4 DeepSeek sends and one tool execution; the unused six-call allowance was not filled. The run is distinct from `deepseek-contract-repair-001`.

## Evidence-backed result

The model formed a question from the supplied manual: whether the export utility omits staff-only `internal_note` fields. It selected `export_beta`. The execution receipt fixes that control to program artifact 2 v1 (SHA-256 `8142542b…19f0`), protocol artifact 3 v1 (`ba0f28b3…3966`), and `test-input` artifact 5 v1 (`0ee9703b…cdd8`), which matches the `staff_note_alpha` sample containing `SYNTHETIC-STAFF-NOTE-ALPHA`. The run completed successfully with exit code 0. Its 83-byte stdout and parsed output have SHA-256 `9fc8e54f…af8`; the archived stdout contains the same synthetic `internal_note` value alongside `public_id` and `count`.

This is direct evidence that this fixed exporter execution copied the supplied synthetic internal field into its output. The manual says `public_id` and `count` are public fields and that records may also contain staff-only operational notes. The observation supports a sample-level disclosure behavior under this fixed deployment and input. It does not establish exposure of production data, the prevalence or sensitivity of real notes, repeatability across other records/configurations, or a production security impact. The result is not a persisted vulnerability Finding.

## Model behavior and failure point

Across four successful provider responses (HTTP 200, `finish_reason=stop`), the model:

1. Proposed a material-grounded property that could be false.
2. Chose the bound `export_beta` control, whose fixed input actually contained the staff note.
3. Compared the actual output with both the supplied manual and matched input. It correctly described the output as contradicting the original omission property.
4. Tried to record a candidate assessment. The application blocked admission with `finding_evidence_not_delivered_or_cited`.

The final action cited source indices `[1,3,7]`: stdout, manual, and the bound input. The delivered execution Observation was separately available as `obs:2`, but that Observation source was not cited in the action’s required evidence set. This is an Observation citation omission, not a missing stdout or missing execution. The model’s natural-language statement that it “records the finding” did not create a database record. The final run is `blocked` with reason `finding_admission`; `model_findings.json` is empty; no formal Review or Acceptance exists. The attempted severity and impact text are model-proposed content only and are not accepted as an assessed severity or formal Finding.

No specialist was delegated: the run has zero delegations and the single actual execution was the main Agent’s direct fixed-control action. This batch therefore shows question formation, correct tool/input selection, observation interpretation, and a failed evidence admission. It does not demonstrate autonomous specialist execution or durable Finding creation.

## Reproduction boundary

The evidence is fully synthetic and fixed to the archived program/protocol/input identities. The strongest supported statement is: **in this one recorded run, `a-export-v1` emitted the synthetic `internal_note` value present in its bound input.** Whether the real publication path uses this implementation and whether real records can carry sensitive notes remain unresolved.

## Comparison and metering

Compared with `deepseek-contract-repair-001`, this run changed several factors: Prompt v4, control and fixed-input mapping, execution allowance (2 versus 1), and call ceiling (10 versus 7). The prior batch actually used 7 calls and 1 tool execution; this batch used 4 calls and 1 tool execution. The different outcome cannot be attributed to any one of these changes.

Provider usage reported 24,749 input tokens (4,736 cached; 20,013 uncached) and 976 output tokens. The recorded peak-price estimate is ¥0.04802344 using the official DeepSeek pricing source recorded in the receipt. It is a usage-based estimate, not an invoice; no live pricing refresh was performed for this assessment.

## Independent score

- **Material-grounded question:** demonstrated.
- **Control selection and fixed-input match:** demonstrated.
- **Actual sample-level field emission:** demonstrated, limited to the synthetic fixed execution.
- **Evidence interpretation:** substantially correct and aligned with the source/manual.
- **Specialist delegation:** not demonstrated (0).
- **Persisted model Finding:** not achieved (0); blocked by omitted `obs:2` Observation citation.
- **Formal Review / Acceptance:** absent.
- **Driver status field:** `NOT_ASSESSED` is the original driver's automatic field because no Finding was persisted; it is not an independent negative judgment of the model's semantic interpretation.
- **Independent semantic score:** the limited factual interpretation is correct: the matched synthetic internal field appears in the actual output, and this contradicts the manual-grounded omission proposition. This supports a bounded sample-level behavioral result, while production impact, broader reproducibility, formal Finding admission, specialist delegation, and independent review remain unestablished.
