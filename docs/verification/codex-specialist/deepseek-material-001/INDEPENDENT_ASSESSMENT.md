# Independent assessment: `deepseek-material-001`

This assessment reads the archived provider requests and responses, application run, and execution receipts. It does not alter those originals or add a model call.

## Result

The run demonstrated that the fixed `a-export-v1` deployment emitted a synthetic `internal_note` field verbatim when given a synthetic record containing that field. The supplied manual classifies `internal_note` as a staff-only operational note. This is evidence of a risky export behavior in the tested fixture and supports a conditional disclosure risk if real staff-only notes reach the same export path. It does not establish that production data, a production deployment, or real user notes were exposed.

The model formed a falsifiable question from the initial manual and samples, then selected two registered controls itself. It did **not** delegate to the available data-transformation Worker. Its fourth response correctly described the observed output and manual, but used the unsupported check outcome `refutes`; the valid outcome vocabulary is `supports`, `contradicts`, or `inconclusive`. The application marked that Invocation `invalid_output`, blocked the run, and saved no check or Finding. Therefore the run did not complete its planned question-to-Worker path and did not produce an application-recorded candidate Finding.

## Round-by-round trace

| Round | Model response and platform result | Assessment |
|---|---|---|
| 1 | `rounds/round-01.json`: proposed that the exporter omits `internal_note`, citing initial material `1` as `raised_by`; named the manual and staff-note inputs in its rationale. Invocation succeeded and the question was admitted. | The question was grounded in the supplied manual and synthetic samples, not asserted as an observed execution result. This is the desired material-to-question behavior. |
| 2 | `rounds/round-02.json`: chose `export_alpha`; the bound input was the public-only sample. Invocation succeeded. | The model chose a direct tool action rather than the offered `delegate_data_transform` specialist. |
| 3 | `rounds/round-03.json`: recognized that `export_alpha` had used a sample without `internal_note`, then chose `export_beta` on its own. Invocation succeeded. | This is a useful evidence-driven correction of the selected test case. It again did not delegate. |
| 4 | `rounds/round-04.json`: correctly read the beta stdout as containing `internal_note` and related that field to the manual; submitted outcome `refutes`. Invocation state is `invalid_output`; run state is blocked with reason `invocation_invalid_output`. | The substantive interpretation is supported by the actual stdout, but the platform did not accept or store the check because `refutes` is not a valid enum value. No follow-up or Finding was recorded. |

All four archived calls have successful provider HTTP receipts, while the run records only two tool actions: `export_alpha` and `export_beta`. In `run.json`, each invocation has `delegation: null`, the action list contains no `delegate_data_transform` action, and there is no delegation record. The prompts show `delegate_data_transform` and the pinned `data_transform` specialist were available. Thus Worker execution did not occur; availability is not delegation.

## Fixed evidence and bounded facts

- Initial manual and sample identities are preserved in `case-materials.json` and the first-round source records. The manual says public fields are `public_id` and `count`, and that records may also contain staff-only `internal_note`; it explicitly says the examples are synthetic.
- `execution-01-stdout.txt` contains the exact compact JSON `[{"public_id":"acct-1001","count":7}]` followed by a newline. The execution receipt identifies the fixed `a-export-v1` program and the public-only test input.
- `execution-02-stdout.txt` contains `{"public_id":"acct-1001","count":7,"internal_note":"SYNTHETIC-STAFF-NOTE-ALPHA"}`. `execution-02.json` binds this execution to the fixed program, protocol, and the staff-note-alpha `test-input`; the run records a successful process exit and Observation ID 3. The output itself is separately captured in the stdout file and the round-4 delivered execution-output citation.
- The model's round-4 conclusion that the field was present is supported by that captured output. Its further inference of an actual leak is valid only within the synthetic fixture; the files do not demonstrate real confidential data or production exposure.
- `model-findings.json` is empty, `review-brief.json` has `draft: null`, and `report.md` reports `NOT_ASSESSED`. The correct status is a partial run with one demonstrated synthetic behavior and unresolved broader assessment, not a completed vulnerability finding.

## Failure point

The `research-step@1` check contract in `internal/agentruntime/research_step_v1.schema.json` permits `supports`, `contradicts`, and `inconclusive`. The model returned `outcome: "refutes"` in `rounds/round-04.json`. `internal/agentruntime/research_step.go` enforces that same set, so the response could not enter the question ledger. This explains the recorded `invalid_output`; it is not a tool failure, source-citation failure, or provider transport failure.

No Worker result, accepted check, final report draft, or model Finding exists in this run. The original bytes and state remain intact for any separately authorized follow-up.
