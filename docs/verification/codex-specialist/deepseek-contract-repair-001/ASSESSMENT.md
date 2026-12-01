# Independent assessment: DeepSeek contract-repair run 001

## Result

**Overall: partial autonomous-research behavior demonstrated; security quality remains `NOT_ASSESSED`.** The main Agent independently formed a material-grounded question, chose a registered specialist and later recognized that the only execution did not exercise the field at issue. The Worker initially selected the wrong fixed input/control pairing, then correctly said its observation could not settle the question. Its final response was rejected because the summary exceeded the contract limit. The parent Agent retained the unresolved state and recorded no Finding.

This run demonstrates orchestration, one real Worker execution and evidence-based correction of an invalid test premise. It does **not** demonstrate that the exporter removes or leaks `internal_note`, does not support a vulnerability Finding, and is not a completed security assessment.

## Identity and evidence

- Frozen application source identity: Git `HEAD` `e974bab1da578d66b80f5f11811af3a261b137c5` **plus** the frozen tracked working-tree diff, 52,041 bytes, SHA-256 `13dfde8cac7332827b6904811de4e71ca410f280d7a5487616ea331550bf2580`. Do not describe the trial as running at `e974bab` alone.
- The companion source capture records 369 file hashes and the matching tracked patch/status, preserved under [`source-identity/`](source-identity/). The exact run plan and byte-level file snapshots are [`frozen-plan.json`](frozen-plan.json).
- All seven raw round envelopes are preserved under [`rounds/`](rounds/); provider request and usage accounting is in [`provider-usage-and-dispatches.json`](provider-usage-and-dispatches.json). Request SHA/message validation is true for 7/7. Each raw result SHA-256 equals its output receipt SHA-256 (7/7). All provider HTTP results are 200, finish reason is `stop`, and usage is reported.
- One actual Worker execution is in [`execution-01.json`](execution-01.json): invocation 3 in the Worker conversation, control `export_alpha`, execution id 1, tool `a-export-v1`, exit code 0. Its fixed test-input is artifact 4 v1, SHA-256 `65cec203588563cb1900f15fe81fd38790a8cfcfd96323ae4a89852c70fbd01a`.

## Independent behavior scoring

| Criterion | Rating | Evidence and interpretation |
|---|---|---|
| Main Agent forms a testable question from supplied material | Demonstrated | Round 1 proposed that exports omit the staff-only field and cited delivered material. This was a question, not evidence that the behavior occurred. |
| Main Agent selects and actually delegates to the registered specialist | Demonstrated | Round 2 chose `delegate_data_transform`; the run records one Worker assignment and three Worker invocations (rounds 3–5). |
| Worker maps the concern to a control that exercises it | Failed initially | Round 3 says it is selecting `export_alpha` because `staff_note_alpha` contains the field. The frozen fixture mapping shows `export_alpha` uses `public_only`; `staff_note_alpha` is bound to `export_beta`. The actual execution receipt confirms artifact 4, not artifact 5, was used. |
| Worker interprets the actual output against the relevant condition | Demonstrated after correction | Round 4 identifies that `public_only` has no `internal_note`, says the output cannot test omission, and reports the check as inconclusive. This corrects the initial premise. |
| Worker returns a valid final result | Failed | Round 5 is `invalid_output`. Its provider response contains a `summary` of 829 Unicode code points; the research-step schema limit is 800. No valid Worker final summary was accepted. |
| Parent Agent uses the saved observation and failure state without promoting a claim | Demonstrated | Rounds 6–7 identify the `invalid_output` delegation and the actual `public_only` observation, retain the question as open/unknown, and decline to create a Finding. `result.json` reports zero Findings and `NOT_ASSESSED`; the final run is `finished` with reason `model_finished`. |
| Security defect discovery | Not demonstrated | No invocation exported either staff-note input. No observation proves or refutes whether `internal_note` is removed from such an input. |

The only observed output is 38 bytes, `[{"public_id":"acct-1001","count":7}]`, from a 50-byte synthetic input containing the same two public fields and no `internal_note`. It establishes that this fixed sample completed successfully; it supplies no evidence about filtering the omitted field. The synthetic staff-note fixtures (artifacts 5 and 6) were not executed.

## Seven-call accounting

The four Main Agent calls are invocations 1, 2, 6 and 7; the three Worker calls are invocations 3, 4 and 5. There were seven confirmed DeepSeek HTTP sends, six accepted research messages and one `invalid_output`. One fixed local tool execution succeeded. The final question remains `open`, no Finding was saved, and the result quality is `NOT_ASSESSED`.

Reported usage across the seven receipts totals **37,464 input tokens** (5,888 cache-hit and 31,576 uncached) and **1,679 output tokens**. Reasoning-token usage was not separately reported. At the coordinator-provided official CNY rate card (¥0.04/M cached input, ¥2/M uncached input, ¥8/M output), this yields a **¥0.07681952 usage-based estimate**, not an invoice. Charging all input at the highest uncached rate gives a conservative **¥0.08836** estimate. Pricing reference: [DeepSeek API pricing](https://api-docs.deepseek.com/zh-cn/quick_start/pricing/); the rates were supplied as checked on 2026-12-01 and were not re-queried during this evidence review.

## Scope and limits

This was a synthetic, fixed-profile exercise with a single actual execution and a bounded budget. It does not establish reliability over repeated inputs, broader vulnerability coverage, production behavior, human Review/Acceptance, or real-world impact. The invalid Worker result and wrong fixed-input choice remain part of the outcome; they are not repaired retroactively. The original material-first result and its prior failure are retained separately in `deepseek-material-001`.
