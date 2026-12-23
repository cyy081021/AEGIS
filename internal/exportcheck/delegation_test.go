package exportcheck

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

func delegationTestPlan() Plan {
	return Plan{
		DelegationContract: SpecialistDelegationContract,
		ResultProfile:      agentruntime.ResearchStep,
		MaxCalls:           8,
		MaxExecutions:      4,
		Tools: []ToolPlan{
			{Control: "read_alpha", Tool: "tool-alpha"},
			{Control: "read_beta", Tool: "tool-beta"},
		},
		Specialists: []SpecialistPlan{{
			Name: "reviewer", Description: "Reviews a fixed research question",
			ManifestID: 20, ManifestVersion: 3,
			Controls: []string{"read_alpha"}, MaxCalls: 3, MaxExecutions: 2,
		}},
	}
}

func delegationTestLedger(t *testing.T) *question.Ledger {
	t.Helper()
	ledger := question.NewLedger()
	ref := &question.EvidenceRef{
		Kind: "observation", ID: 7, Version: 1,
		ProjectID: 2, RunID: 3, SnapshotID: 4, InvocationID: 5,
		Offset: 0, Length: 1,
		SHA256:        "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExcerptSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	if _, err := ledger.Raise(question.Question{
		Key: "q-export", Statement: "Does the exporter omit this field?",
		Origin: question.OriginAgent, RaisedBy: "observation:7", RaisedRef: ref,
		Checks: []question.Check{{Kind: question.CheckReproduce}},
	}); err != nil {
		t.Fatalf("raise test question: %v", err)
	}
	return ledger
}

func delegationTestRun(t *testing.T) run {
	t.Helper()
	p := delegationTestPlan()
	if err := p.validateSpecialists(); err != nil {
		t.Fatalf("test plan should be valid: %v", err)
	}
	return run{
		id: 3, project: 2, revision: 12, actor: "owner",
		plan: p,
		checkpoint: checkpoint{
			CurrentSnapshot: 44, ConversationID: 55, ConversationRevision: 9,
			ModelCapability: "cap.parent", CapabilityEpoch: 6,
			ModelEpoch: 8,
			SpecialistPins: map[string]SpecialistPin{
				"reviewer": {ManifestID: 20, ManifestVersion: 3,
					ManifestSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
					Capability:     "cap.specialist", CapabilityEpoch: 11},
			},
			Invocations: []Round{{ID: 70, ConversationID: 55, Snapshot: 44, State: "succeeded"}},
		},
		ledger: delegationTestLedger(t),
	}
}

func TestValidateSpecialistsPinsAResearchStepSubset(t *testing.T) {
	p := delegationTestPlan()
	if err := p.validateSpecialists(); err != nil {
		t.Fatalf("valid specialist declaration rejected: %v", err)
	}

	bad := delegationTestPlan()
	bad.Specialists[0].Controls = []string{"unregistered"}
	if err := bad.validateSpecialists(); err == nil {
		t.Fatal("specialist control outside the parent allowlist was accepted")
	}

	bad = delegationTestPlan()
	bad.Specialists[0].MaxCalls = bad.MaxCalls - 1
	if err := bad.validateSpecialists(); err == nil {
		t.Fatal("specialist budget that leaves no parent follow-up was accepted")
	}

	legacy := Plan{ResultProfile: agentruntime.ResearchStep}
	if err := legacy.validateSpecialists(); err != nil {
		t.Fatalf("legacy plan without delegation fields changed meaning: %v", err)
	}
}

func TestBeginDelegationPinsQuestionAndParentState(t *testing.T) {
	r := delegationTestRun(t)
	args := map[string]json.RawMessage{"question_key": json.RawMessage(`"q-export"`)}
	if err := r.beginDelegation("reviewer", args, "Check the export boundary"); err != nil {
		t.Fatalf("begin delegation: %v", err)
	}
	if len(r.Delegations) != 1 {
		t.Fatalf("got %d assignments, want one", len(r.Delegations))
	}
	d := r.Delegations[0]
	if d.Ordinal != 1 || d.Specialist != "reviewer" || d.QuestionKey != "q-export" ||
		d.SourceInvocationID != 70 || d.InputSnapshotID != 44 || d.ParentConversationID != 55 || d.ParentRevision != 9 {
		t.Fatalf("assignment did not preserve its source and parent state: %+v", d)
	}
	if r.ConversationID != 0 || r.ConversationRevision != 0 ||
		r.ModelCapability != "cap.specialist" || r.CapabilityEpoch != 11 {
		t.Fatalf("run did not switch to the pinned specialist authority: %+v", r.checkpoint)
	}
}

func TestBeginDelegationRejectsNestedOrUnfundedAssignment(t *testing.T) {
	args := map[string]json.RawMessage{"question_key": json.RawMessage(`"q-export"`)}
	r := delegationTestRun(t)
	if err := r.beginDelegation("reviewer", args, "first"); err != nil {
		t.Fatal(err)
	}
	if err := r.beginDelegation("reviewer", args, "nested"); err == nil {
		t.Fatal("nested specialist assignment was accepted")
	}

	r = delegationTestRun(t)
	r.Invocations = append(r.Invocations, Round{ID: 71}, Round{ID: 72}, Round{ID: 73}, Round{ID: 74}, Round{ID: 75}, Round{ID: 76})
	if err := r.beginDelegation("reviewer", args, "no remaining follow-up"); err == nil {
		t.Fatal("assignment without budget for specialist plus parent follow-up was accepted")
	}
}

func TestDelegationRestrictsControlsAndCountsAssignedBudget(t *testing.T) {
	r := delegationTestRun(t)
	r.Delegations = []Delegation{{Ordinal: 1, Specialist: "reviewer", State: "active"}}
	if !r.controlAllowed("read_alpha") || r.controlAllowed("read_beta") {
		t.Fatal("specialist controls did not match its declared subset")
	}
	visible := r.visibleControls()
	if len(visible) != 1 || visible[0].Control != "read_alpha" {
		t.Fatalf("visible controls = %+v, want only read_alpha", visible)
	}
	if len(r.visibleSpecialists()) != 0 {
		t.Fatal("an active specialist can see nested delegation choices")
	}

	r.Invocations = append(r.Invocations,
		Round{Delegation: 1}, Round{Delegation: 1}, Round{Delegation: 2}, Round{},
	)
	r.Actions = append(r.Actions,
		Action{Delegation: 1}, Action{Delegation: 2}, Action{Delegation: 1},
	)
	if got := r.assignedCalls(1); got != 2 {
		t.Fatalf("assigned calls = %d, want 2", got)
	}
	if got := r.assignedExecutions(1); got != 2 {
		t.Fatalf("assigned executions = %d, want 2", got)
	}
}

func TestDelegationDoesNotDuplicateObservationReferences(t *testing.T) {
	r := delegationTestRun(t)
	r.Actions = []Action{{
		Ordinal: 1, Control: "read_alpha", State: "observed",
		Observation: &research.ExecutionObservation{ObservationID: 91, Label: "fixed observation", SHA256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"},
	}}
	before := observationRefs(r)
	args := map[string]json.RawMessage{"question_key": json.RawMessage(`"q-export"`)}
	if err := r.beginDelegation("reviewer", args, "Check the export boundary"); err != nil {
		t.Fatal(err)
	}
	if after := observationRefs(r); !reflect.DeepEqual(after, before) {
		t.Fatalf("starting an assignment changed evidence references: before=%+v after=%+v", before, after)
	}
}

func TestReturnDelegationRestoresParentAndStoresResult(t *testing.T) {
	r := delegationTestRun(t)
	args := map[string]json.RawMessage{"question_key": json.RawMessage(`"q-export"`)}
	if err := r.beginDelegation("reviewer", args, "Check the export boundary"); err != nil {
		t.Fatal(err)
	}
	r.ConversationID, r.ConversationRevision, r.CurrentSnapshot = 88, 14, 49
	if err := r.returnDelegation("returned", "The field is absent in this sample.", 93, []int{1, 3}); err != nil {
		t.Fatalf("return delegation: %v", err)
	}
	d := r.Delegations[0]
	if d.State != "returned" || d.ConversationID != 88 || d.ResultInvocationID != 93 || d.ResultSnapshotID != 49 ||
		d.Summary != "The field is absent in this sample." || !reflect.DeepEqual(d.Citations, []int{1, 3}) {
		t.Fatalf("assignment result was not retained: %+v", d)
	}
	if r.ConversationID != 55 || r.ConversationRevision != 9 ||
		r.ModelCapability != "cap.parent" || r.CapabilityEpoch != 6 {
		t.Fatalf("parent conversation authority was not restored: %+v", r.checkpoint)
	}
	if r.activeDelegation() != nil {
		t.Fatal("returned assignment remains active")
	}
}

func TestReturnDelegationRestoresSavedParentRevisionAfterCheckpointRoundTrip(t *testing.T) {
	r := delegationTestRun(t)
	args := map[string]json.RawMessage{"question_key": json.RawMessage(`"q-export"`)}
	if err := r.beginDelegation("reviewer", args, "Check the export boundary"); err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(r.checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	var restored checkpoint
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	r.checkpoint = restored
	r.ConversationID, r.ConversationRevision = 88, 14
	if err := r.returnDelegation("returned", "review complete", 93, nil); err != nil {
		t.Fatal(err)
	}
	if r.ConversationID != 55 || r.ConversationRevision != 9 {
		t.Fatalf("checkpoint recovery lost parent conversation revision: id=%d revision=%d", r.ConversationID, r.ConversationRevision)
	}
	if r.ModelCapability != "cap.parent" || r.CapabilityEpoch != 6 {
		t.Fatalf("checkpoint recovery lost parent capability generation: capability=%q epoch=%d", r.ModelCapability, r.CapabilityEpoch)
	}
}

func TestRemainingRoundBudgetCountsWorkerCallsAndRestoresParentBudget(t *testing.T) {
	r := delegationTestRun(t)
	r.plan.MaxCalls, r.plan.MaxExecutions = 10, 5
	r.plan.Specialists[0].MaxCalls, r.plan.Specialists[0].MaxExecutions = 6, 4
	r.Invocations = []Round{
		{ID: 70, Delegation: 0},
		{ID: 71, Delegation: 1},
		{ID: 72, Delegation: 1},
		{ID: 73, Delegation: 1},
	}
	r.Actions = []Action{{Ordinal: 1}, {Ordinal: 2, Delegation: 1}}
	r.Delegations = []Delegation{{Ordinal: 1, Specialist: "reviewer", State: "active"}}

	calls, executions := r.remainingRoundBudget()
	if calls != 2 || executions != 3 {
		t.Fatalf("worker budget = (%d calls, %d executions), want (2, 3)", calls, executions)
	}
	if err := r.returnDelegation("returned", "done", 73, nil); err != nil {
		t.Fatal(err)
	}
	calls, executions = r.remainingRoundBudget()
	if calls != 5 || executions != 3 {
		t.Fatalf("restored parent budget = (%d calls, %d executions), want (5, 3)", calls, executions)
	}
}

func TestUnknownDelegationIsTerminalAndCannotBeReconciled(t *testing.T) {
	r := delegationTestRun(t)
	r.state = "unknown"
	r.Delegations = []Delegation{{Ordinal: 1, Specialist: "reviewer", State: "unknown", ResultInvocationID: 71}}
	if active(r.state) {
		t.Fatal("unknown run remains in the scheduler's active states")
	}
	if r.activeDelegation() != nil {
		t.Fatal("unknown assignment remains eligible to send another specialist round")
	}
}

func TestWorkUnitRequestKeyIsStableAcrossCheckpointRecovery(t *testing.T) {
	r := delegationTestRun(t)
	r.Actions = []Action{{Ordinal: 2, Control: "read_alpha", State: "admitted"}}
	key := r.key("work", r.Actions[0].Ordinal)

	raw, err := json.Marshal(r.checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	var restored checkpoint
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	r.checkpoint = restored
	if got := r.key("work", r.Actions[0].Ordinal); got != key {
		t.Fatalf("work request key changed after recovery: got %q, want %q", got, key)
	}
	if other := r.key("work", r.Actions[0].Ordinal+1); other == key {
		t.Fatalf("distinct work ordinal reused request key %q", key)
	}
}

// An agent that has not yet formed a question may still send a specialist to look
// around. Everything else about the assignment stays as it was.
func TestExploratoryDelegationNeedsNoOpenQuestion(t *testing.T) {
	r := delegationTestRun(t)
	explore := map[string]json.RawMessage{"explore": json.RawMessage(`"查清记录的归属与可见性，带回实际响应"`)}
	if err := r.beginDelegation("reviewer", explore, "understand the object"); err != nil {
		t.Fatalf("exploratory assignment rejected: %v", err)
	}
	if len(r.Delegations) != 1 {
		t.Fatalf("the assignment was not recorded")
	}
	d := r.Delegations[0]
	if d.QuestionKey != "" || d.Scope == "" || d.State != "active" {
		t.Fatalf("exploratory assignment recorded wrongly: %+v", d)
	}
	if r.ConversationID != 0 || r.ModelCapability != "cap.specialist" {
		t.Fatalf("the parent was not handed over to the specialist")
	}
}

func TestExploratoryDelegationRejectsBadArguments(t *testing.T) {
	long := strings.Repeat("长", exploreScopeLimit+1)
	cases := map[string]map[string]json.RawMessage{
		"empty scope":               {"explore": json.RawMessage(`"  "`)},
		"over long scope":           {"explore": json.RawMessage(`"` + long + `"`)},
		"unknown argument":          {"explore": json.RawMessage(`"x"`), "extra": json.RawMessage(`"y"`)},
		"question with empty scope": {"question_key": json.RawMessage(`"q-export"`), "explore": json.RawMessage(`"   "`)},
		"no arguments":              {},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			r := delegationTestRun(t)
			if err := r.beginDelegation("reviewer", args, "purpose"); err == nil {
				t.Fatalf("invalid exploratory arguments were accepted")
			}
			if len(r.Delegations) != 0 {
				t.Fatalf("a rejected assignment was recorded")
			}
		})
	}
}

func TestQuestionDelegationAcceptsFocusedExploreBrief(t *testing.T) {
	r := delegationTestRun(t)
	scope := "验证指定接口在不同身份下的状态码与响应体差异，优先测试弱守卫路径。"
	args := map[string]json.RawMessage{
		"question_key": json.RawMessage(`"q-export"`),
		"explore":      json.RawMessage(`"` + scope + `"`),
	}
	if err := r.beginDelegation("reviewer", args, "verify open question"); err != nil {
		t.Fatalf("question_key + explore mission brief rejected: %v", err)
	}
	brief := r.assignmentBrief()
	if brief == nil || brief.QuestionKey != "q-export" || brief.Scope != scope {
		t.Fatalf("unexpected combined brief: %+v", brief)
	}
}

// The worker must receive the task description, not just the fact that it was
// given an assignment.
func TestExploratoryScopeReachesTheWorkerBrief(t *testing.T) {
	r := delegationTestRun(t)
	scope := "查清记录的归属与可见性，带回实际响应"
	args := map[string]json.RawMessage{"explore": json.RawMessage(`"` + scope + `"`)}
	if err := r.beginDelegation("reviewer", args, "understand the object"); err != nil {
		t.Fatalf("exploratory assignment rejected: %v", err)
	}
	brief := r.assignmentBrief()
	if brief == nil || brief.Scope != scope {
		t.Fatalf("the worker brief does not carry the scope: %+v", brief)
	}
	if brief.QuestionKey != "" {
		t.Fatalf("an exploratory brief must not carry a question key")
	}
}

// The brief is serialized into the worker's message as its assignment member, so
// the scope must survive that serialization under its own field name.
func TestExploratoryScopeIsSerializedForTheWorkerMessage(t *testing.T) {
	r := delegationTestRun(t)
	scope := "查清记录的归属与可见性"
	if err := r.beginDelegation("reviewer", map[string]json.RawMessage{"explore": json.RawMessage(`"` + scope + `"`)}, "understand"); err != nil {
		t.Fatalf("exploratory assignment rejected: %v", err)
	}
	raw, err := json.Marshal(struct {
		Assignment *DelegationBrief `json:"assignment,omitempty"`
	}{Assignment: r.assignmentBrief()})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"scope":"`+scope+`"`) {
		t.Fatalf("the worker message would not carry the scope: %s", raw)
	}
}

// The return half of an exploratory assignment: the worker's summary and citations
// come back, the scope survives, and the parent is restored.
func TestExploratoryDelegationReturnsToTheParent(t *testing.T) {
	r := delegationTestRun(t)
	scope := "查清记录的归属与可见性"
	if err := r.beginDelegation("reviewer", map[string]json.RawMessage{"explore": json.RawMessage(`"` + scope + `"`)}, "understand"); err != nil {
		t.Fatalf("exploratory assignment rejected: %v", err)
	}
	// The worker starts without a conversation of its own; it is created when the
	// worker sends its first round.
	if r.ConversationID != 0 || r.ModelCapability != "cap.specialist" {
		t.Fatalf("the parent was not handed over cleanly: id=%d cap=%s", r.ConversationID, r.ModelCapability)
	}
	if err := r.returnDelegation("completed", "两条租户边界已确认", 91, []int{2}); err != nil {
		t.Fatalf("return rejected: %v", err)
	}
	d := r.Delegations[0]
	if d.State != "completed" || d.Summary == "" || d.Scope != scope || d.QuestionKey != "" {
		t.Fatalf("the return lost part of the assignment: %+v", d)
	}
	if len(d.Citations) != 1 || d.Citations[0] != 2 || d.ResultInvocationID != 91 {
		t.Fatalf("the returned evidence was not recorded: %+v", d)
	}
	if r.ConversationID != 55 || r.ModelCapability != "cap.parent" {
		t.Fatalf("the parent was not restored: id=%d cap=%s", r.ConversationID, r.ModelCapability)
	}
}

// After an exploratory assignment starts, the next turn must be built for the
// worker: its own subset of controls and an assignment brief. If this fails, the
// product path is wrong regardless of what a test script does.
func TestExploratoryAssignmentRebuildsTheNextTurnForTheWorker(t *testing.T) {
	r := delegationTestRun(t)
	if err := r.beginDelegation("reviewer", map[string]json.RawMessage{
		"explore": json.RawMessage(`"查清归属与可见性"`)}, "understand"); err != nil {
		t.Fatalf("exploratory assignment rejected: %v", err)
	}
	if r.activeDelegation() == nil {
		t.Fatalf("the assignment is not active after it was accepted")
	}
	visible := r.visibleControls()
	names := make([]string, 0, len(visible))
	for _, c := range visible {
		names = append(names, c.Control)
	}
	if len(names) != 1 || names[0] != "read_alpha" {
		t.Fatalf("the worker would see %v, not only its pinned subset", names)
	}
	if brief := r.assignmentBrief(); brief == nil || brief.Scope == "" {
		t.Fatalf("the worker turn would carry no exploratory brief")
	}
}

// If a checkpoint round trip dropped the assignment, the worker turn would be
// built from an empty brief — which is what the scripted run showed.
func TestExploratoryAssignmentSurvivesCheckpointRoundTrip(t *testing.T) {
	r := delegationTestRun(t)
	scope := "查清归属与可见性"
	if err := r.beginDelegation("reviewer", map[string]json.RawMessage{
		"explore": json.RawMessage(`"` + scope + `"`)}, "understand"); err != nil {
		t.Fatalf("begin: %v", err)
	}
	raw, err := json.Marshal(r.checkpoint)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var restored checkpoint
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	r.checkpoint = restored
	brief := r.assignmentBrief()
	if brief == nil {
		t.Fatalf("the assignment disappeared after the round trip")
	}
	if brief.Specialist == "" || brief.Scope != scope {
		t.Fatalf("the round trip emptied the brief: %+v", brief)
	}
	if a := r.activeDelegation(); a == nil || a.Scope != scope {
		t.Fatalf("the delegation lost its scope: %+v", a)
	}
}

// The worker's message is built by roundMessage. If the assignment or the
// narrowed controls are missing there, no script plumbing can help.
func TestRoundMessageCarriesExploratoryAssignment(t *testing.T) {
	r := delegationTestRun(t)
	scope := "查清归属与可见性"
	if err := r.beginDelegation("reviewer", map[string]json.RawMessage{
		"explore": json.RawMessage(`"` + scope + `"`)}, "understand"); err != nil {
		t.Fatalf("begin: %v", err)
	}
	msg, err := roundMessage(r)
	if err != nil {
		t.Fatalf("roundMessage: %v", err)
	}
	if !strings.Contains(msg, `"scope":"`+scope+`"`) {
		t.Fatalf("the assignment does not carry the scope")
	}
	if !strings.Contains(msg, `"control":"read_alpha"`) {
		t.Fatalf("the worker message does not list its pinned control")
	}
	if strings.Contains(msg, `"control":"delegate_reviewer"`) {
		t.Fatalf("the worker message still offers delegation")
	}
}

// A plan that enables revision advertises the controls to withdraw or revise. If
// the message does not list them, the capability cannot be used however it is
// implemented underneath.
func TestRevisionControlsReachTheModel(t *testing.T) {
	r := delegationTestRun(t)
	r.plan.RevisionContract = ResearchRevisionContract
	r.plan.FindingsContract = FindingAssessmentContractV2
	msg, err := roundMessage(r)
	if err != nil {
		t.Fatalf("roundMessage: %v", err)
	}
	for _, want := range []string{ReopenQuestionControl, ReviseFindingControl} {
		if !strings.Contains(msg, `"control":"`+want+`"`) {
			t.Fatalf("%s is not offered in the message", want)
		}
	}
}
