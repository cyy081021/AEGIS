# Evidence-triggered research revision

This is an opt-in application contract on the existing research-step, run,
Conversation, question ledger and Finding objects. It does not add a Runtime,
queue, evidence store, database migration or independent-review operation.

## Fixed configuration

`Plan.revision_contract = research-revision@1` requires `research-step@1` and
`findings_contract = finding-assessment@2`. The two application actions below
are included in the assembled first-turn guidance only for this configuration.
Other Plans retain their existing action interpretation and prompt content.
The prior frozen paid-trial Plan does not enable this extension.

## Explicit model actions

`act / reopen_question` arguments:

```json
{"question_key":"...","evidence":"obs:123","reason":"The new observation changes a premise of the earlier assessment."}
```

The supplied reference must resolve to an actual committed Observation from
this run, delivered and cited in this successful Invocation. A new Invocation
or Snapshot identity does not make the same source excerpt new evidence.
An existing conclusion is reopened without rewriting its statement or origin.
Its checks become pending again; previous checks and conclusion remain in the
append-only event history. Closed and partially completed stale snapshots cannot
restore the former checks or silently close the reopened question.

`act / revise_finding` arguments:

```json
{
  "question_key":"...",
  "finding_id":123,
  "expected_revision":1,
  "expected_conclusion_version":1,
  "disposition":"withdrawn",
  "reason":"The later observed result invalidates the previous generalization."
}
```

The current Finding must belong to this run and question. An evidence-bound
reopen after the earlier assessment is required. Cite both the old fixed
evidence and the new actual observation. `withdrawn` omits `assessment` and
withdraws the earlier Agent claim without pretending to establish another
vulnerability. `revised` requires a complete `finding-assessment@2` assessment
of the same, newly settled proposition, including its direction, current
conditions, impact, severity basis and evidence. It may narrow or correct the
earlier claim. Structural/evidence checks do not prove that interpretation true.

Worker results remain inputs to the main research Agent. A currently active
specialist assignment cannot revise the main Agent's Finding. The main Agent
can make this decision without waiting for a human review.

## Atomic state and provenance

The current project actor/member generation, model grants, run revision,
Conversation revision, successful immutable assistant receipt and delivered
fixed citations are checked with the state write. A Finding revision appends a
new assessment Artifact, a version of the same conclusion node and an immutable
evidence set, then advances the same Finding and run checkpoint in one audited
transaction. An audit failure rolls back all these changes. The retry consumes
the saved Invocation; it does not request another model decision or repeat a
completed tool operation.

`record.finding_revision` is the Finding row CAS value at assessment commit.
`record.conclusion_version` is the immutable conclusion version. These values
may diverge after independent human review; they are not interchangeable.
Concurrent human changes cause the stale Agent write to conflict rather than
overwrite the decision. Supporting uninterrupted Agent reconciliation after
such an intervention is not claimed by this slice.

Private run history retains every `ModelFinding` entry and links a new one with
`revision.contract=finding-revision@1`, `disposition`, `reason` and `previous`.
The public Artifact contains fixed public evidence and an opaque decision key,
not private Invocation, Conversation or run IDs. Old creation and revision
replays return their original record; changed input for the same decision is
rejected. No history is backfilled or overwritten.

## Review state versus current Agent assessment

The SQL Finding review state returns to `candidate` when its conclusion changes.
That field describes the independent review lifecycle, not whether the Agent
still asserts the original vulnerability. Review/Acceptance records are not
created by these actions. Old acceptance is noncurrent after the revision.

Public Finding detail/list responses add `agent_assessment` (contract,
disposition, public Artifact/version, reason and previous public record). A
consumer showing current research findings must honor this field: a latest
`withdrawn` assessment is not an active finding. The generic Finding page,
private research view and Markdown report display this distinction. Historical
assessments remain visible. The next model turn sees only the latest assessment
per Finding, explicitly marked withdrawn/revised; withdrawn briefs omit the
former severity. Older clients that only show `status` do not provide this
current-assessment projection and must not treat `candidate` as a valid issue.

## Evidence and remaining scope

The deterministic service fixture uses two actual local exports and a scripted
overgeneralization followed by a real contrary output. Historical attempt 003 reached
five deterministic requests and two actual exports, then rejected the sixth
input at 34,395 bytes against the 32,768-byte deployment ceiling. Attempt 004
could not start a 65,536-byte configuration because the existing Provider
configuration rejects it. Neither attempt executed the withdrawal transaction.
The shorter fixture's offline estimate still exceeds capacity, so attempt 005
was not started. These historical attempts did not execute audit rollback or
revision HTTP recovery.

With the explicit 64-KiB configuration allowed by `0b22690`, attempts 007/008
reached nine fixture responses, two actual exports, the withdrawal transaction,
an injected audit failure and restart reuse of the original response. Attempt
007 then failed a report wording assertion. Attempt 008 passed that assertion,
public/private permission checks, question events, fixed evidence versions and
old/new assessment Artifact checks, but failed at an incorrectly imported
stdout reader. The corrected helper in `79bae74` has not been rerun. Full
acceptance and the final stored-replay integration test remain incomplete;
the completed earlier checks are now supported by actual service evidence.
See `../verification/codex-specialist/capacity-engineering-001/` for all failures
and partial results. Deterministic responses do not prove model-led revision.

Go logic/race checks, the question-ledger PostgreSQL reopen/stale-write test,
frontend component checks and historical short regressions passed. These are
separate from the incomplete revision service acceptance and from real-model
judgment. The earlier DeepSeek failures remain unchanged. The separately
recorded repair trial has now reached real delegation and one actual Worker
execution, but no automatic Finding; that trial did not enable this revision
extension.

This slice stays within a running task, its fixed sources and authorized
controls. It does not reopen a terminal run, mutate a prior run's question,
create arbitrary experiment inputs or establish cross-domain generalization.
Those capabilities must be driven by concrete research needs and separately
validated; they are not declared permanent platform limits.

## Current question view: opt-in version 3

The real `deepseek-capacity-001` used version 2 and retained its original failed
action: a check against a refuted question. That view still called unperformed
checks `pending_checks`, although `Ledger.Record` accepts only open questions.
Its thought said finish, while its formal action was check; neither cause is
silently repaired in the historical output.

New Plans may explicitly select `research_state_version=3` with research-step
and fixed-source-questions@1. Open questions retain actionable `pending_checks`;
non-open questions expose `unperformed_checks` instead, alongside their existing
state and completed evidence references. Unperformed does not mean passed,
excluded, or no longer relevant. The first-turn guidance explains the existing
open-only check rule, legitimate continued controls and conditional reopening.
It retains the previous fixed-evidence citation instructions when Findings are
enabled. Core-B retains that first turn in later requests, so follow-ups only
need updated state rather than duplicated static guidance.

Versions 0, 1 and 2 retain their original bytes and behavior. This is an opt-in
application view/guidance version, not a new result Schema, Ledger state,
authorization, or automatic retry. The model still chooses its next action;
invalid actions are not converted to finish. The actual capacity trial remains
version 2. Version 3 has engineering tests only, with no new real generation.
