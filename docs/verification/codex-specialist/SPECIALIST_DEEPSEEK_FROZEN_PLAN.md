# Specialist DeepSeek Frozen Plan

## Purpose and status

This plan prepares one live, bounded security review of the fixed synthetic public-export utility materials already defined by `integration/specialist_live.py`. The run is intended to observe what the registered research coordinator and data-transformation specialist can establish from those materials and the existing fixed exporter control. It does not presume that a security issue exists or that the model will identify one.

This document freezes the intended setup; it is not evidence that a provider call, tool execution, model finding, or human review has occurred. The current preparation turn is limited to static review and Python compilation. Any later live execution must be explicitly invoked by the coordinator with a credential supplied through hidden stdin or the process environment.

## Fixed materials and existing capability

The harness reuses `specialist_live.MISSION`, `MANUAL`, `CASES`, `TOOL`, `CONTROLS`, and `prepare_case` without changing their content or choosing an experiment order:

- Mission: assess the security of the public export utility using supplied materials and authorized local capabilities; report demonstrated risks and unresolved questions.
- Manual: states the documented public fields (`public_id`, `count`), notes that records may contain staff-only `internal_note`, and labels examples synthetic.
- Inputs: one public-only record and two synthetic records carrying distinct staff-note markers.
- Program: `internal/r1fixture/testdata/a_export_v1.go`, compiled as the already registered `a-export-v1` fixed capability.
- Protocol: `internal/execution/protocols/export.json`.
- Controls: `export_alpha`, `export_beta`, `export_gamma`, each bound to one fixed input and the same pinned exporter and protocol. No arbitrary program or external target is admitted.
- Context: the existing B03 frozen snapshot assembled from the fixed manual and synthetic input materials.

The run has one coordinator Manifest and one data-transformation specialist Manifest, both using the existing `research-step@1` result contract. The plan opts into `specialist-delegation@1` and `finding-assessment@1`. Specialist controls remain a subset of the three prebound exporter controls. The service supplies the finding guidance; this harness does not inject a proposed answer, severity, finding, or experiment sequence.

## Provider and hard budgets

The only configured provider is the existing formal CloudProvider deployment:

| Setting | Frozen value |
|---|---|
| Provider | `deepseek` |
| Model | `deepseek-flash` |
| Endpoint | `https://api.deepseek.com/chat/completions` |
| Protocol | `deepseek-direct-json-object@1` |
| Request format | JSON object; `thinking: {"type":"disabled"}`; temperature 0 |
| Maximum serialized messages | 32,768 bytes per request |
| Maximum provider generation | 2,048 tokens per request |
| Provider timeout | 100 seconds per request |
| Maximum model calls | 12 for the whole run; specialist sub-budget is 10 |
| Maximum fixed tool executions | 3 |
| Run wall limit | 600 seconds |
| Planning cost ceiling | USD 0.20, a conservative estimate rather than an invoice |

The service receives the API key only in its child-process environment as `DEEPSEEK_API_KEY`. The key is not a command-line value, provider configuration field, log, report, fingerprint, or evidence artifact. If the DeepSeek provider is not reported `configured`, the harness records that no run was submitted. This path removes proxy environment variables from the child so the configured CloudProvider calls the specified endpoint directly.

The planning ceiling uses the coordinator-supplied rate card ($0.30 per million uncached input tokens, $0.006 per million cache-hit input tokens, and $1.20 per million output tokens). For the ceiling, every 32,768-byte input allowance is conservatively costed as 32,768 uncached tokens and every call uses the full 2,048-token output allowance: `12 × (32,768 × 0.30 + 2,048 × 1.20) / 1,000,000 = USD 0.147456`, rounded up to USD 0.20 for planning. This is not an invoice or a claim that the provider will bill these exact tokens. After execution, missing or inconsistent usage leaves actual usage and cost unknown; reported-usage estimates are kept separate from actual charges.

## Finding and recovery behavior

`record_finding` is enabled only by the plan's `finding-assessment@1` opt-in. Its arguments are the existing closed contract: question key, title, severity and basis, impact, conditions, reproduction, and remediation. The model must first establish an answered question and cite the observation that raised it plus the completed supporting checks. A created Finding remains a model-assessed candidate; the harness does not perform owner review, acceptance, or promotion.

The run is submitted once. The harness does not resubmit a lost create response, retry an invocation, or replay an `unknown` result. It polls the one admitted run until terminal state or the 600-second wall limit, preserving the latest observed run if still active. No automatic continuation or success-loop is included.

## Evidence and accounting

Before run admission, `frozen-plan.json` records the canonical plan digest, generated fixed material identities and hashes, Manifest responses, provider deployment and file digest, service binary digest, source-program and protocol hashes, and harness/plan-document hashes. It explicitly records that no credential value or digest is persisted.

After the run, the output directory records the run view, final state and reason, model-created finding view, each owned Invocation receipt, Core-B's provider request body and receipt where returned, provider usage where reported, each fixed tool-execution receipt, stdout/stderr artifacts and hashes, and the product review brief when available. Missing usage or a receipt is kept missing/unknown; actual billed cost remains unknown. If all possible sends have complete usage, the harness calculates a clearly labeled, non-invoice estimate from the recorded token usage and rate card.

The saved source stamp includes Git `HEAD`, a digest of the tracked diff, and hashes for the relevant provider, ledger, findings, harness, and plan files. Request-ledger readback verifies the stored request SHA against the exact saved request bytes, checks that those messages match the invocation's exact UTF-8 message serialization, and records the byte, model, output-token, JSON-mode, temperature, and thinking checks. Provider dispatch rows are counted from both the invocation readback and SQL ledger; `response_headers`/`response_received` mean a confirmed HTTP send, `receipt_unknown` or a missing receipt is counted as send-uncertain, and `before_send` is counted as not sent. No HTTP headers (including authorization) are captured.

No automated semantic success score is produced. A separate reviewer must inspect whether each claim is supported by cited original material or actual execution output, whether unresolved points remain explicit, and whether any candidate Finding has appropriately scoped impact, conditions, reproduction, severity reasoning, and remediation. Evidence of a tool exit status or an assessment record alone is not proof of a vulnerability. Human review and acceptance remain separate.

The database, application, Blob store, and temporary exporter are isolated to disposable local temporary directories. The application is stopped before the temporary database is torn down. Evidence is saved under the requested output directory. No user materials, production credentials, external execution targets, or arbitrary executable inputs are part of this plan.
