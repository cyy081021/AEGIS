package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/research"
)

func TestResearchRevisionRequiresExplicitContractAndPreservesOldPrompt(t *testing.T) {
	r := delegationTestRun(t)
	r.ConversationID = 0
	r.plan.FindingsContract = FindingAssessmentContractV2
	before, err := roundMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(before, ReopenQuestionControl) || strings.Contains(before, ReviseFindingControl) {
		t.Fatal("legacy configuration gained revision controls")
	}
	r.plan.RevisionContract = ResearchRevisionContract
	if err := r.plan.validateFindings(); err != nil {
		t.Fatal(err)
	}
	after, err := roundMessage(r)
	if err != nil || !strings.Contains(after, ReopenQuestionControl) || !strings.Contains(after, "expected_revision") {
		t.Fatalf("revision contract not delivered: %v", err)
	}
	r.plan.FindingsContract = FindingAssessmentContract
	if r.plan.validateFindings() == nil {
		t.Fatal("revision silently changed v1 finding semantics")
	}
}

func TestFindingBriefKeepsOnlyCurrentAssessmentForOptedInRun(t *testing.T) {
	r := run{}
	r.ModelFindings = []ModelFinding{
		{Assessment: FindingAssessment{QuestionKey: "q", Title: "old"}, Record: research.AgentFindingRecord{FindingID: 7, ConclusionVersion: 1}},
		{Assessment: FindingAssessment{QuestionKey: "q", Title: "old"}, Record: research.AgentFindingRecord{FindingID: 7, ConclusionVersion: 2, FindingRevision: 2}, Revision: &FindingRevisionBasis{Disposition: "withdrawn"}},
	}
	r.plan.RevisionContract = ResearchRevisionContract
	b := r.findingBriefs()
	if len(b) != 1 || b[0].Disposition != "withdrawn" || b[0].ConclusionVersion != 2 || b[0].FindingRevision != 2 {
		t.Fatalf("misleading current findings: %+v", b)
	}
	if !hasLaterFinding(r.ModelFindings, 0) || hasLaterFinding(r.ModelFindings, 1) {
		t.Fatal("supersession identity")
	}
}

func TestRevisionEvidenceRequiresBothOldAndNewCurrentCitations(t *testing.T) {
	ledger := delegationTestLedger(t)
	q, _ := ledger.Get("q-export")
	old := *q.RaisedRef
	newRef := old
	newRef.ID++
	newRef.InvocationID++
	required := []FindingEvidence{publicFindingEvidence(old), publicFindingEvidence(newRef)}
	sources := []questionCitation{{index: 1, ref: old}, {index: 2, ref: newRef}}
	if _, err := matchRevisionEvidence(required, sources, []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := matchRevisionEvidence(required, sources, []int{2}); err == nil {
		t.Fatal("lost original evidence")
	}
	sources[1].ref.SHA256 = strings.Repeat("b", 64)
	if _, err := matchRevisionEvidence(required, sources, []int{1, 2}); err == nil {
		t.Fatal("accepted changed evidence")
	}
	var args reopenQuestionArguments
	if decodeRevisionArguments(map[string]json.RawMessage{"question_key": json.RawMessage(`"q"`), "fake": json.RawMessage(`true`)}, &args) == nil {
		t.Fatal("accepted unknown field")
	}
}
