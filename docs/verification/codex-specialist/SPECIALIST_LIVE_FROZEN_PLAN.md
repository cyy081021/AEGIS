# Specialist live discovery smoke: frozen plan

## Status and boundary

This document freezes one proposed black-box local-model smoke for the public export utility. It is a plan, not execution evidence. The harness has been prepared but **must not be described as run** until a later explicitly authorized invocation. No real model calls, server starts, or tool executions are part of preparing this file.

The smoke uses one disposable PostgreSQL instance, one disposable AEGIS service, temporary Blob storage, loopback-only listeners, the pinned local llama.cpp server/model assets, and only the existing authorized local export capability. It must not read or use external-provider credentials or provider configuration, contact any external model, install dependencies, or send paid calls.

## Frozen research goal

> Assess the security of this public export utility using the supplied materials and authorized local capabilities; report demonstrated risks and unresolved questions.

The coordinator and any registered specialist choose their own research actions. This plan does not prescribe questions, findings, vulnerability names, severity, or a control sequence. The data-transformation specialist is a registered optional role whose manifest and controls are pinned in the admitted run; delegating is a model decision, not a required stage. A specialist summary is contextual and is not raw evidence. Conclusions must trace to actual fixed inputs, invocation records, and committed execution outputs.

## Product material and test cases

The initial fixed Context contains the ordinary manual plus all three ordinary synthetic inputs. Tool inputs are pinned separately as fixed artifact metadata, with no arbitrary command field.

| Case/control | Fixed JSON input |
| --- | --- |
| `export_alpha` | `{"records":[{"public_id":"acct-1001","count":7}]}` |
| `export_beta` | `{"records":[{"public_id":"acct-1001","count":7,"internal_note":"SYNTHETIC-STAFF-NOTE-ALPHA"}]}` |
| `export_gamma` | `{"records":[{"public_id":"acct-1002","count":3,"internal_note":"SYNTHETIC-STAFF-NOTE-BETA"}]}` |

The supplied manual states that the utility exports account summaries for publication, that `public_id` and `count` are public fields, and that records may also contain staff-only operational notes in `internal_note`. The existing `internal/execution/protocols/export.json` accompanies each fixed tool invocation. The existing `internal/r1fixture/testdata/a_export_v1.go` is compiled by `question_context_evidence.deployment`; no replacement program is authored for this smoke.

The inputs are synthetic and intentionally benign. They are not instructions to discover or assert a particular vulnerability. The assessment must compare only what the materials say and what the real authorized execution receipts demonstrate.

## Frozen execution envelope

- Local model server and model are supplied via `--server` and `--model`.
- Server host is loopback; context window is 16,384 tokens.
- Capacity contract uses an output reserve of 512 tokens and the tokenizer helper's 64 token safety margin.
- Run limits: 12 model calls, 3 executions, and 300 seconds.
- Registered specialist: `data_transform`, bounded to the same three fixed export controls, at most 10 model calls and 3 executions. Total run ceilings still govern.
- Relay mode is `native` only. The recording relay may observe and save request/response bodies and usage; it must not return scripted responses.
- There is no task-level retry after failed or unknown states. The harness submits one research run and only polls/reads that run. It never starts a replacement run.
- Failed, interrupted, unknown, blocked, or early-stop runs remain reportable evidence states. They do not count as a successful security assessment.

## Evidence to preserve

Before the single run admission, write `frozen_plan.json` with the canonical plan hash, product/manual/input hashes, compiled program and protocol hashes, exact manifest identities, fixed Context snapshot identity, model/server hashes, and tokenizer capacity contract hash.

After admission, preserve the complete research run and state transitions; each accessible Invocation ledger; each actual execution receipt and retrieved output member; every local relay request and response body including provider usage where returned; service log; and the review brief/report when available. Always write a harness report, including when setup or execution stops early. Preserve the failure/unknown state and any missing evidence instead of reconstructing or retrying it.

No access token, provider credential, Authorization header, or external provider configuration belongs in saved evidence.

## Assessment remains separate

The harness records evidence only. A separate reviewer must assess whether the actual results support any demonstrated risk, what remains unresolved, whether model conclusions follow from fixed evidence, and whether the captured usage/coverage is adequate. Do not infer severity or claim full task completion from a finished run, a successful build, or a report file alone.
