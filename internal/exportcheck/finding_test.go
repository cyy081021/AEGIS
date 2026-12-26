package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/question"
)

func findingArgs() map[string]json.RawMessage {
	var args map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"question_key":"q-export","title":"Internal field is exposed","severity":"medium","severity_basis":"Observed output contains a nonpublic field; distribution remains conditional","impact":"Internal notes reach the public output","conditions":["input contains an internal note"],"reproduction":["Run the recorded input against the pinned exporter and compare stdout"],"remediation":"Filter output fields according to the public schema"}`), &args)
	return args
}

func TestFindingAssessmentStrictShape(t *testing.T) {
	if _, err := decodeFindingAssessment(findingArgs()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, value string }{
		{"severity", `"definitely exploited"`}, {"impact", `""`}, {"reproduction", `[]`},
		{"conditions", `null`}, {"evidence_id", `999`}, {"title", `"` + strings.Repeat("界", 181) + `"`},
	} {
		a := findingArgs()
		a[tc.key] = json.RawMessage(tc.value)
		if _, err := decodeFindingAssessment(a); err == nil {
			t.Errorf("accepted %s", tc.key)
		}
	}
	// Single-string conditions/reproduction are normalized cleanly to 1-element arrays.
	single := findingArgs()
	single["conditions"] = json.RawMessage(`"input contains an internal note"`)
	single["reproduction"] = json.RawMessage(`"run pinned binary with oversized --tag"`)
	got, err := decodeFindingAssessment(single)
	if err != nil || len(got.Conditions) != 1 || len(got.Reproduction) != 1 {
		t.Fatalf("expected single-string normalization to succeed, got %+v err=%v", got, err)
	}
}

func TestFindingRequiresSupportedDeliveredEvidence(t *testing.T) {
	ledger := delegationTestLedger(t)
	q, _ := ledger.Get("q-export")
	q.State = question.Answered
	q.Checks[0].Outcome, q.Checks[0].Evidence, q.Checks[0].Basis = question.Supports, "obs:7", "Actual output demonstrates the stated property"
	ref := *q.RaisedRef
	q.Checks[0].Ref = &ref
	current := ref
	current.InvocationID = 100
	current.SnapshotID = 101
	sources := []questionCitation{{index: 3, ref: current}}
	if ev, err := findingEvidence(q, sources, []int{3}); err != nil || len(ev) != 1 {
		t.Fatalf("later actual delivery: %v %v", ev, err)
	}
	for _, state := range []question.State{question.Open, question.Refuted, question.Unanswerable, question.Unresolved} {
		copy := q
		copy.State = state
		if _, err := findingEvidence(copy, sources, []int{3}); err == nil {
			t.Errorf("accepted %s", state)
		}
	}
	if _, err := findingEvidence(q, sources, []int{2}); err == nil {
		t.Fatal("accepted uncited evidence")
	}
	sources[0].ref.RunID++
	if _, err := findingEvidence(q, sources, []int{3}); err == nil {
		t.Fatal("accepted cross-run evidence")
	}
}

func TestFindingOptInAndSpecialistBoundary(t *testing.T) {
	r := delegationTestRun(t)
	if strings.Contains(findingGuidance(r), RecordFindingControl) {
		t.Fatal("legacy prompt changed")
	}
	r.plan.FindingsContract = FindingAssessmentContract
	r.ConversationID = 0
	if err := r.plan.validateFindings(); err != nil {
		t.Fatal(err)
	}
	msg, err := roundMessage(r)
	if err != nil || !strings.Contains(msg, "severity_basis") || !strings.Contains(msg, RecordFindingControl) {
		t.Fatalf("actual assembled prompt omitted finding contract: %v", err)
	}
	r.ConversationID = 55
	next, err := roundMessage(r)
	if err != nil || !strings.Contains(next, RecordFindingControl) || strings.Contains(next, "severity_basis") {
		t.Fatalf("followup must reference the preserved contract without repeating all field guidance: %v", err)
	}
	if err := r.beginDelegation("reviewer", map[string]json.RawMessage{"question_key": json.RawMessage(`"q-export"`)}, "Independent analysis"); err != nil {
		t.Fatal(err)
	}
	if findingGuidance(r) != "" {
		t.Fatal("specialist received publish instruction")
	}
	for _, c := range r.visibleControls() {
		if c.Control == RecordFindingControl {
			t.Fatal("specialist can publish")
		}
	}
	r.plan.ResultProfile = agentruntime.DocumentReview
	if r.plan.validateFindings() == nil {
		t.Fatal("wrong profile accepted")
	}
}

func TestMaterialQuestionFindingStillNeedsActualChecks(t *testing.T) {
	q, _ := delegationTestLedger(t).Get("q-export")
	q.State = question.Answered
	material := *q.RaisedRef
	material.Kind = "material"
	q.RaisedRef = &material
	observed := material
	observed.Kind = "observation"
	q.Checks[0] = question.Check{Kind: question.CheckReproduce, Ref: &observed, Evidence: "obs:7", Outcome: question.Supports, Basis: "actual stdout"}
	sources := []questionCitation{{index: 1, ref: material}, {index: 2, ref: observed}}
	ev, err := findingEvidence(q, sources, []int{1, 2})
	if err != nil || len(ev) != 2 || ev[0].Kind != "material" || ev[1].Kind != "observation" {
		t.Fatalf("equal numeric IDs from different kinds were conflated: %+v %v", ev, err)
	}
	if _, err := findingEvidence(q, sources, []int{2}); err == nil {
		t.Fatal("uncited originating material accepted")
	}
	q.Checks[0].Ref = &material
	if _, err := findingEvidence(q, sources, []int{1, 2}); err == nil {
		t.Fatal("reference text substituted for an actual check")
	}
}

func TestFindingV2RequiresExplicitRelationAndRealContradiction(t *testing.T) {
	args := findingArgs()
	if _, err := decodeFindingAssessmentForContract(args, FindingAssessmentContractV2); err == nil {
		t.Fatal("v2 accepted an unstated proposition relation")
	}
	args["question_outcome"] = json.RawMessage(`"contradicts"`)
	if _, err := decodeFindingAssessment(args); err == nil {
		t.Fatal("new relation silently accepted by v1")
	}
	if _, err := decodeFindingAssessmentForContract(args, FindingAssessmentContractV2); err != nil {
		t.Fatal(err)
	}
	args["question_outcome"] = json.RawMessage(`"refutes"`)
	if _, err := decodeFindingAssessmentForContract(args, FindingAssessmentContractV2); err == nil {
		t.Fatal("unsupported outcome alias accepted")
	}
	q, _ := delegationTestLedger(t).Get("q-export")
	q.Statement = "The public export omits internal fields"
	q.State = question.Refuted
	ref := *q.RaisedRef
	q.Checks = []question.Check{
		{Kind: question.CheckReproduce, Ref: &ref, Evidence: "obs:7", Outcome: question.Contradicts, Basis: "Actual stdout includes a staff-only field"},
		{Kind: question.CheckAttribute},
	}
	sources := []questionCitation{{index: 3, ref: ref}}
	if _, err := findingEvidence(q, sources, []int{3}); err == nil {
		t.Fatal("historical v1 behavior changed")
	}
	if ev, err := findingEvidenceForOutcome(q, sources, []int{3}, "contradicts"); err != nil || len(ev) != 1 {
		t.Fatalf("actual counterexample rejected: %+v %v", ev, err)
	}
	basis := freezeFindingQuestion(q)
	if len(basis.PendingChecks) != 1 || basis.PendingChecks[0] != "attribute" || basis.Checks[0].Evidence == nil || basis.Checks[0].Outcome != "contradicts" {
		t.Fatal("Finding lost the counterexample or unperformed checks")
	}
	basisJSON, _ := json.Marshal(basis)
	if strings.Contains(string(basisJSON), "invocation_id") || strings.Contains(string(basisJSON), "snapshot_id") {
		t.Fatal("public question basis exposed private call provenance")
	}
	report, err := RenderReviewReport(ReviewBrief{ContractVersion: 1, Run: RunSummary{ID: 1, ContractVersion: 1, State: "blocked"}, ModelFindings: []ModelFinding{{
		Contract: FindingAssessmentContractV2, Question: basis, Assessment: FindingAssessment{QuestionKey: q.Key, QuestionOutcome: "contradicts"},
	}}})
	if err != nil || !strings.Contains(report, "Checks not performed") || !strings.Contains(report, "attribute") || !strings.Contains(report, "contradicts") {
		t.Fatal("report lost question direction or unperformed checks", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*question.Question)
	}{
		{"no contradiction", func(q *question.Question) { q.Checks[0].Outcome = question.Supports }},
		{"unbound", func(q *question.Question) { q.Checks[0].Ref = nil }},
		{"no basis", func(q *question.Question) { q.Checks[0].Basis = "" }},
		{"still open", func(q *question.Question) { q.State = question.Open }},
		{"unknown", func(q *question.Question) { q.State = question.Unresolved }},
	} {
		copy := q
		copy.Checks = append([]question.Check(nil), q.Checks...)
		tc.mutate(&copy)
		if _, err := findingEvidenceForOutcome(copy, sources, []int{3}, "contradicts"); err == nil {
			t.Errorf("accepted %s", tc.name)
		}
	}
	if _, err := findingEvidenceForOutcome(q, sources, nil, "contradicts"); err == nil {
		t.Fatal("uncited counterexample accepted")
	}
	sources[0].ref.RunID++
	if _, err := findingEvidenceForOutcome(q, sources, []int{3}, "contradicts"); err == nil {
		t.Fatal("cross-run counterexample accepted")
	}
}

func TestFindingV2IsExplicitAndDoesNotPromoteRefutation(t *testing.T) {
	r := delegationTestRun(t)
	r.plan.FindingsContract = FindingAssessmentContractV2
	if err := r.plan.validateFindings(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(findingGuidance(r), "question_outcome") || !strings.Contains(findingGuidance(r), "does not demonstrate that defect") {
		t.Fatal("direction and assessment requirements missing")
	}
	found := false
	for _, c := range r.visibleControls() {
		if c.Control == RecordFindingControl {
			found = c.Tool == FindingAssessmentContractV2
		}
	}
	if !found {
		t.Fatal("v2 control unavailable")
	}
	q, _ := delegationTestLedger(t).Get("q-export")
	q.State = question.Refuted
	brief := ReviewBrief{ContractVersion: 1, Run: RunSummary{ID: 1, ContractVersion: 1, State: "finished"}, Draft: &ReviewDraft{
		Questions: []ReviewQuestion{{Key: q.Key, Statement: q.Statement, State: string(q.State)}},
	}}
	report, err := RenderReviewReport(brief)
	if err != nil || !strings.Contains(report, "No saved agent security assessment") {
		t.Fatalf("refuted question became a finding: %v", err)
	}
	r.plan.FindingsContract = "finding-assessment@3"
	if r.plan.validateFindings() == nil {
		t.Fatal("unimplemented contract accepted")
	}
}
