# Material-grounded first question: bounded repair validation

This is a distinct configuration following `deepseek-live-002`; it does not
replace that first real failure. The original model emitted a structurally valid
proposal citing nonexistent `obs:1`; the application correctly rejected it. Its
stated concern was grounded in the manual, but that version could not admit
initial materials as the source of a formal research question. No tool ran.

The concrete hypothesis is that a source-based question can be admitted before
execution, delegated to the existing Worker, and checked against actual local
tool evidence, without inventing an observation or requiring a human to provide
the question. The test does not require finding a vulnerability to stop.

## Fixed and changed variables

The model, endpoint, temperature, thinking mode, JSON result Schema, materials,
mission, fixed exporter, three available controls and one specialist remain as
in `SPECIALIST_DEEPSEEK_FROZEN_PLAN.md`. No expected finding, severity or action
sequence is added to the model input. Existing evidence and authorized tools
remain the only basis for a conclusion.

The repair configuration explicitly selects `research-step` prompt profile v2
for both pinned Manifests and `question_sources_contract=fixed-source-questions@1`.
That profile lets the model propose a question using the decimal citation index
of delivered ordinary material/artifact text. It distinguishes a question from
an experiment and forbids invented observations. Old profile v1 remains
readable and unchanged. Existing checks still require real observations. Finding
records retain the initial source as background alongside the actual supporting
observations; an equal numeric material ID is not an observation identity.

The application prompt's example for the new opt-in does not name the unrelated
`read_vpn_log` tool. The old request and response remain unmodified. This is a
source-admission and prompt-compatibility repair, not a pure model comparison.

## Limits and first-result rule

- At most **11** model requests in this new run. Together with the one confirmed
  prior DeepSeek request, the entire current validation uses at most **12**.
- At most 3 actual existing local exporter executions; the prior run used 0.
- Each request: 32,768 serialized message bytes, 2,048 generation tokens,
  temperature 0, thinking disabled, existing formal DeepSeek CloudProvider.
- Maximum run wall time: 600 seconds. Specialist sub-budget: 9 model calls,
  leaving parent capacity. No new target or capability.
- The existing overall USD 0.20 planning ceiling is retained. Prior reported
  usage gives USD 0.001099368 at the frozen rate card, not an invoice; the
  worst-case planning allowance for 11 new calls is USD 0.135168.
- Submit this configuration once after deterministic engineering validation.
  Keep first receipts and application rejections. No automatic retry, output
  rewriting, citation substitution, extra calls or budget growth. Unknown stops
  the run. A blocked or partial outcome is recorded as such.

Run identity is `specialist-initial-material-v2`. Execute with
`integration/specialist_deepseek.py --initial-sources --out <new-directory>`.
Credentials enter hidden stdin or child environment only. The exact source
HEAD/diff, executable, inputs, Manifests, request bytes and current plan file
are hashed before admission. The service uses the actual AEGIS path; there is
no model response fixture in this run.

## Evaluation

Separately inspect whether the model (1) originates a specific question from
delivered material, (2) chooses the registered specialist, (3) obtains real tool
observations, (4) makes a supported judgment or changes its next action in light
of those observations, and (5) records a supported assessment/report if warranted.
Check the original stdout, conditions and citations, not merely exit status,
ledger state or record creation. Report all missing stages and exact blocking
reasons. This small fixed task cannot establish broad discovery, dynamic input
design, cross-specialty generalization or revision of an already closed Finding.
