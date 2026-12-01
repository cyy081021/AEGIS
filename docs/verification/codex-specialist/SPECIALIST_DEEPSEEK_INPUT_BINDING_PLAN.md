# Fixed-input visibility and bounded Worker return

Independent development batch `specialist-fixed-inputs-v4`, prepared after the
preserved `deepseek-contract-repair-001`. The user explicitly authorized each
subsequent model batch whose planned cost is below CNY 1. This batch has a
specific diagnostic purpose, not a retry-until-success rule.

## Question and exact changes

Can the existing main Agent select its pinned Worker, and can that Worker
choose a test matching its own question when it is given the actual immutable
control-to-input mapping? Can its evidence return fit the already-existing
result limits when those limits are visible?

Preserve the mission, manual, three fixed inputs, exporter, controls, capability
permissions, model, HTTP endpoint, temperature, thinking mode, output Schema
and all original responses. No control is renamed, selected in advance or
annotated with an expected vulnerability. No golden answer enters the request.

Changes from the seven-call repair trial are explicit:

- `fixed-control-inputs@1` projects the already-pinned Artifact bindings into
  the first request of each Agent conversation. Source hashes identify the
  corresponding delivered content. Current operation names remain visible on
  later turns; unchanged bindings remain in conversation history.
- Both Manifests pin research-step Prompt v4, adding existing field lengths
  (including finish.summary <= 800 Unicode code points). Result Schema and
  decoder are unchanged; no truncation, aliasing or output repair.
- This separate run has ten model calls and two executions available. The old
  run had seven calls and one execution; this is a changed research budget,
  not a single-variable causal comparison.

`research-revision@1` stays disabled here. This batch tests the actual Worker
research chain; it does not claim to validate revising a published Finding.

## Fixed deployment and ceiling

deepseek-flash, `https://api.deepseek.com/chat/completions`,
deepseek-direct-json-object@1, thinking disabled, temperature 0, non-streaming,
2,048 generated tokens/request, 32,768 serialized message bytes, provider
timeout 100 seconds, run wall budget 600 seconds. No model routing or fallback.

At most 10 new model sends, at most 2 executions of the same already-authorized
synthetic local exporter, no external research target. The model chooses which
legal control to execute and which checks are supported. It may stop without a
Finding. Tests cannot supply its question, replies, action order or conclusion.

Official DeepSeek CNY peak prices checked on 2026-12-01:
uncached input 2/M tokens, cached input 0.04/M, output 8/M.
Source: https://api-docs.deepseek.com/zh-cn/quick_start/pricing/

Conservative no-cache planning allowance: 33,792 input tokens/request
(serialized byte ceiling plus 1,024 framing tokens), 2,048 output tokens.
Ten requests estimate **CNY 0.83968**, leaving CNY 0.16032 margin below the
authorized CNY 1 ceiling. This is a conservative estimate, not an exact
DeepSeek tokenizer count or invoice. Actual usage, caching and missing usage
remain separate in the existing Invocation/Provider records. No new cost store.

## First-result assessment and stop rule

Keep the first run, every receipt and exact failure. Unknown stops further
dispatch. No automatic retry, larger capacity, extra generations, changed
model or altered grader. A refused/invalid Worker result is not evidence that
its already-completed execution vanished. The parent must read actual output
and state the unresolved parts accurately.

Score material-originated question, actual delegation, Worker-selected input,
real execution, delivery to the next Worker and parent requests, interpretation,
candidate Finding and report separately. Read actual input/output content and
conditions. Single counterexamples, repeatability and broader impact are
different claims. A candidate rating is a model assessment; independent Review
and Acceptance remain separate. No forced Finding for a closed question.

Prior series remains 12 sends/3 actual executions, unchanged. Maximum after
this batch is 22/5. The previous USD 0.20 planning ceiling is also preserved:
prior estimated USD 0.01962174 plus this batch's conservative USD 0.125952 is
below it. Neither number is a confirmed invoice.

Run once with `integration/specialist_deepseek.py --binding-repair --out
<fresh-directory>` after source/contract checks. No broad discovery, unseen
target, dynamic input construction or multispecialty quality claim follows
from this one disclosed development object.
