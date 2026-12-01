# Evidence return under an explicit 48-KiB deployment

Development batch `specialist-capacity-48k-v1`. This is a new bounded test of
the observed capacity obstruction, not a retry relabeling any old result.
The user preauthorized batches conservatively below CNY 1.

## Research purpose and retained evidence

The previous `deepseek-role-evidence-001` made five actual model requests and
two actual Worker executions. Its next Worker input was 38,380 bytes and its
parent continuation 33,445 bytes. Both were rejected before dispatch by the
32,768-byte deployment. The second observation never reached a subsequent
model. Preserve those failures, statements, citations and request bodies.

Test whether an explicit larger input deployment lets the actual second
observation return through the existing Worker and coordinator conversations,
and permits an evidence-supported conclusion or an accurate unresolved report.
Finding count is not the success criterion. The model still selects its actions.

The application already uses `research-view-compact@1`, fixed-source aliases
and reduced follow-up instructions. Keep all current evidence, the first-turn
input bindings, original model statements and chronology. This batch does not
replace history with a new summary, truncate sources or change Context code.

## Explicit changes and compatibility

- The implementation accepts explicitly configured input budgets up to 64 KiB.
  This is a deployment guard, not the model's vocabulary or context limit.
- This batch fixes **49,152 serialized message bytes** in a new deployment and
  Manifest. Existing 32-KiB configurations, their digest and rejection boundary
  remain unchanged. A changed deployment invalidates an old capacity binding.
- Maximum calls are **8**, reduced from 10 to keep the conservative cost under
  CNY 1. This is a budget difference, so results are not a pure single-variable
  model-quality comparison. Maximum actual local executions remain **2**.

All other task variables remain those of the previous role/evidence batch:
deepseek-flash, official direct Chat Completions Provider, thinking disabled,
temperature 0, JSON object, nonstreaming, 2,048 maximum output tokens,
100-second request timeout, 600-second run, Prompt version 4,
`research-step@1`, `finding-assessment@2`, `fixed-source-questions@1`,
`fixed-control-inputs@1`, `research_state_version=2`, coordinator controls empty,
same data-transform Worker and the same fixed exporter/manual/three inputs.
`research-revision@1` remains disabled. No preferred order or conclusion is added.

## Cost, stop and attribution

Official peak prices rechecked on 2026-12-01 at
https://api-docs.deepseek.com/zh-cn/quick_start/pricing/:
CNY 2 per million uncached input tokens, CNY 0.04 cached, CNY 8 output.
Conservative planning uses one token per serialized UTF-8 byte plus 1,024
framing tokens for each request, and no cache discount:

`8 * ((49152 + 1024) * 2 + 2048 * 8) / 1000000 = CNY 0.933888`.

This is a planning allowance, not exact tokenization or an invoice. Record
reported usage independently, with missing usage left unknown. Up to 29 total
DeepSeek requests / 8 tools across preserved development batches, starting
from the independently archived totals of 21 requests / 6 tools.

Run once after offline capacity checks. Preserve any schema/semantic failure,
unknown or exhaustion; do not resend an unknown, change prompts, enlarge the
budget or run again to obtain a Finding. Unused calls are not reassigned.

Freeze actual source/binary, deployment, Plan, Manifest, source bytes, provider
requests/receipts and execution outputs. Independently assess whether each
observation actually arrived, whether reasoning uses its contents and whether
the final report limits its claims. A complete narrow synthetic flow does not
establish broad discovery, comprehensive coverage, multispecialty selection,
or autonomous decisions about whether to delegate under unconstrained roles.

Run: `integration/specialist_deepseek.py --capacity-repair --out <new-dir>`.
No external targets, new professional tools, human signoff or production
deployment are included. Long-running history growth remains a separate real
limitation; this bounded configuration does not claim to solve it generally.
