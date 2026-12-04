package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

// A rejected record_finding ends the whole run, so the round message has to say
// which direction is admissible before the model spends a call on the wrong one.
// These checks pin that projection to the admission rule it mirrors.
func TestRecordFindingOutcomeNamesTheAdmissibleDirection(t *testing.T) {
	ledger := stateViewLedger(t)
	briefs := questionBriefsAtVersion(ledger, ResearchStateVersionV3)
	byKey := map[string]QuestionBrief{}
	for _, brief := range briefs {
		byKey[brief.Key] = brief
	}
	if got := byKey["q-bound"].RecordFindingOutcome; got != string(question.Contradicts) {
		t.Fatalf("a refuted question must offer contradicts, got %q", got)
	}
	if got := byKey["q-label-only"].RecordFindingOutcome; got != "" {
		t.Fatalf("a question with no bound evidence offered %q", got)
	}
}

func TestRecordFindingOutcomeIsEmptyWhileTheQuestionIsOpen(t *testing.T) {
	digest := strings.Repeat("b", 64)
	raised := question.EvidenceRef{Kind: "material", ID: 5, Version: 1, Offset: 0, Length: 12, ProjectID: 1, RunID: 2, SnapshotID: 3,
		InvocationID: 4, SHA256: digest, ExcerptSHA256: digest}
	ledger, err := question.Restore([]question.Question{{
		Key: "q-open", Statement: "An unsettled claim.", Origin: question.OriginAgent,
		RaisedBy: "material:5", RaisedRef: &raised, State: question.Open,
		Checks: []question.Check{{Kind: question.CheckReproduce}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	briefs := questionBriefsAtVersion(ledger, ResearchStateVersionV3)
	if len(briefs) != 1 || briefs[0].RecordFindingOutcome != "" {
		t.Fatalf("an open question offered an outcome: %+v", briefs)
	}
}

func TestRecordFindingOutcomeOffersSupportsOnlyForAnAnsweredQuestion(t *testing.T) {
	digest := strings.Repeat("c", 64)
	raised := question.EvidenceRef{Kind: "material", ID: 6, Version: 1, Offset: 0, Length: 12, ProjectID: 1, RunID: 2, SnapshotID: 3,
		InvocationID: 4, SHA256: digest, ExcerptSHA256: digest}
	checked := question.EvidenceRef{Kind: "observation", ID: 7, Version: 1, Offset: 0, Length: 12, ProjectID: 1, RunID: 2, SnapshotID: 3,
		InvocationID: 8, SHA256: digest, ExcerptSHA256: digest}
	ledger, err := question.Restore([]question.Question{{
		Key: "q-answered", Statement: "The claim holds.", Origin: question.OriginAgent,
		RaisedBy: "material:6", RaisedRef: &raised, State: question.Answered,
		Checks: []question.Check{{Kind: question.CheckReproduce, Evidence: "obs:7", Ref: &checked,
			Outcome: question.Supports, Basis: "The output repeats."}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	briefs := questionBriefsAtVersion(ledger, ResearchStateVersionV3)
	if len(briefs) != 1 || briefs[0].RecordFindingOutcome != string(question.Supports) {
		t.Fatalf("an answered question did not offer supports: %+v", briefs)
	}
}

// The projection must not promise an outcome the admission path would still
// refuse: a mixed check set is answered but not reportable.
func TestRecordFindingOutcomeWithholdsAMixedCheckSet(t *testing.T) {
	digest := strings.Repeat("d", 64)
	raised := question.EvidenceRef{Kind: "material", ID: 9, Version: 1, Offset: 0, Length: 12, ProjectID: 1, RunID: 2, SnapshotID: 3,
		InvocationID: 4, SHA256: digest, ExcerptSHA256: digest}
	checked := question.EvidenceRef{Kind: "observation", ID: 10, Version: 1, Offset: 0, Length: 12, ProjectID: 1, RunID: 2, SnapshotID: 3,
		InvocationID: 11, SHA256: digest, ExcerptSHA256: digest}
	ledger, err := question.Restore([]question.Question{{
		Key: "q-mixed", Statement: "The claim holds.", Origin: question.OriginAgent,
		RaisedBy: "material:9", RaisedRef: &raised, State: question.Answered,
		Checks: []question.Check{
			{Kind: question.CheckReproduce, Evidence: "obs:10", Ref: &checked, Outcome: question.Supports, Basis: "It repeats."},
			{Kind: question.CheckExclude, Evidence: "obs:10", Ref: &checked, Outcome: question.Contradicts, Basis: "One case differed."},
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	briefs := questionBriefsAtVersion(ledger, ResearchStateVersionV3)
	if len(briefs) != 1 || briefs[0].RecordFindingOutcome != "" {
		t.Fatalf("a mixed check set offered an outcome: %+v", briefs)
	}
}

// The exact operation that blocked docs-live-004: a refuted question asked to
// carry a supporting finding. The brief now states the answer in advance.
func TestRecordFindingOutcomeMatchesTheRefusalItReplaces(t *testing.T) {
	ledger := stateViewLedger(t)
	q := ledger.All()[0]
	if q.State != question.Refuted {
		t.Fatalf("expected a refuted question, got %s", q.State)
	}
	if _, err := findingEvidenceForOutcome(q, nil, nil, string(question.Supports)); err == nil ||
		!strings.Contains(err.Error(), "finding_question_not_supported") {
		t.Fatalf("the refused direction changed meaning: %v", err)
	}
	if got := recordableFindingOutcome(q); got != string(question.Contradicts) {
		t.Fatalf("the brief does not name the admitted direction: %q", got)
	}
}

func TestRecordFindingOutcomeStaysOutOfHistoricalWire(t *testing.T) {
	ledger := stateViewLedger(t)
	for _, version := range []int{0, 1, ResearchStateVersionV2} {
		raw, err := json.Marshal(questionBriefsAtVersion(ledger, version))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "record_finding_outcome") {
			t.Fatalf("version %d wire gained the new field: %s", version, raw)
		}
	}
}
