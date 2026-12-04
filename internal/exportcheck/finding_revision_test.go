package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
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

func TestSameEvidenceReassessmentCannotChangeTheQuestion(t *testing.T) {
	ledger := delegationTestLedger(t)
	q, _ := ledger.Get("q-export")
	previous := ModelFinding{Assessment: FindingAssessment{QuestionKey: q.Key, QuestionOutcome: "supports", Title: "Both samples leak"}, Question: freezeFindingQuestion(q)}
	assessment := previous.Assessment
	assessment.Title = "Only the tested sample is affected"
	args := reviseFindingArguments{Disposition: "revised", Assessment: &assessment}
	if !sameEvidenceReassessment(previous, q, args) {
		t.Fatal("assessment-only scope correction needs no artificial new observation")
	}
	args.Disposition = "withdrawn"
	if sameEvidenceReassessment(previous, q, args) {
		t.Fatal("withdrawal bypassed its correction/reopen basis")
	}
	args.Disposition = "revised"
	assessment.QuestionOutcome = "contradicts"
	if sameEvidenceReassessment(previous, q, args) {
		t.Fatal("same-evidence exception silently changed the question direction")
	}
	assessment.QuestionOutcome = "supports"
	q.State = question.Refuted
	if sameEvidenceReassessment(previous, q, args) {
		t.Fatal("assessment-only exception ignored a changed ledger")
	}
}

func TestCorrectionBasisMustChangeTheSavedAssessment(t *testing.T) {
	l := delegationTestLedger(t)
	q, _ := l.Get("q-export")
	ref := *q.RaisedRef
	for _, check := range q.Checks {
		if _, err := l.Record(q.Key, question.Check{Kind: check.Kind, Outcome: question.Supports,
			Evidence: q.RaisedBy, Ref: &ref, Basis: "Initial reading"}, ref); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Close(q.Key, question.Answered, ""); err != nil {
		t.Fatal(err)
	}
	q, _ = l.Get(q.Key)
	before := freezeFindingQuestion(q)
	if _, err := l.Correct(q.Key, "The same bytes were misread", question.Check{
		Kind: q.Checks[0].Kind, Outcome: question.Contradicts, Basis: "The original observation contradicts it",
	}); err != nil {
		t.Fatal(err)
	}
	r := run{ledger: l}
	if _, ok := lastCorrectionEvidence(r, q.Key, before); !ok {
		t.Fatal("new same-evidence correction cannot revise the mistaken assessment")
	}
	corrected, _ := l.Get(q.Key)
	if _, ok := lastCorrectionEvidence(r, q.Key, freezeFindingQuestion(corrected)); ok {
		t.Fatal("old correction authorized withdrawal of an assessment already based on it")
	}
	if _, ok := lastCorrectionEvidence(r, q.Key, nil); ok {
		t.Fatal("accepted correction without the saved question basis")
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
