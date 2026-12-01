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
overgeneralization, followed by a real contrary output. It validates action
admission, versioned withdrawal, rollback, access and recovery. It cannot count
as real-model autonomous revision or professional vulnerability quality.
The existing DeepSeek first-run failures remain unchanged. Paid validation of
specialist delegation and automatic Findings remains separately pending.

This slice stays within a running task, its fixed sources and authorized
controls. It does not reopen a terminal run, mutate a prior run's question,
create arbitrary experiment inputs or establish cross-domain generalization.
Those capabilities must be driven by concrete research needs and separately
validated; they are not declared permanent platform limits.
