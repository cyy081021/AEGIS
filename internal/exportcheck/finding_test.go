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
