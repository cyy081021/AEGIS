package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

func ledgerWithQuestion(t *testing.T) run {
	t.Helper()
	r := runWithObservations()
	r.ledger = question.NewLedger()
	if _, err := r.ledger.Raise(question.Question{
		Key:       "q-1",
		Statement: "the second identity reads the first document",
		Origin:    question.OriginAgent,
		RaisedBy:  "obs:11",
		RaisedRef: &r.questionSources[0].ref,
		Checks: []question.Check{
			{Kind: question.CheckReproduce},
			{Kind: question.CheckExclude},
		},
	}); err != nil {
		t.Fatalf("raise: %v", err)
	}
	return r
}

func report(t *testing.T, check, outcome, basis string) json.RawMessage {
	t.Helper()
	fields := map[string]any{
		"schema_version": 1,
		"question_key":   "q-1",
		"check":          check,
		"evidence":       "obs:11",
		"outcome":        outcome,
	}
	if basis != "" {
		fields["basis"] = basis
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

// The model supplies verdicts; the platform decides the conclusion.
func TestCheckReportsAnswerTheQuestionWhenAllSupport(t *testing.T) {
	r := ledgerWithQuestion(t)
	if _, _, err := recordQuestionCheck(r, report(t, "reproduce", "supports", "two runs agree")); err != nil {
		t.Fatalf("first check: %v", err)
	}
	if got, _ := r.ledger.Get("q-1"); got.State != question.Open {
		t.Fatalf("one check is not enough to conclude: %s", got.State)
	}
	settled, _, err := recordQuestionCheck(r, report(t, "exclude", "supports", "anonymous is refused"))
	if err != nil {
		t.Fatalf("second check: %v", err)
	}
	if settled.State != question.Answered {
		t.Fatalf("all checks support, so the question must be answered: %s", settled.State)
	}
}

func TestCheckContradictionRefutesTheQuestion(t *testing.T) {
	r := ledgerWithQuestion(t)
	settled, _, err := recordQuestionCheck(r, report(t, "exclude", "contradicts", "the material is public"))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if settled.State != question.Refuted {
		t.Fatalf("a contradiction must refute the question: %s", settled.State)
	}
	if settled.Reason == "" {
		t.Fatalf("a refutation must record why")
	}
}

func TestInconclusiveCheckLeavesTheQuestionOpen(t *testing.T) {
	r := ledgerWithQuestion(t)
	settled, _, err := recordQuestionCheck(r, report(t, "reproduce", "inconclusive", ""))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if settled.State != question.Open {
		t.Fatalf("an inconclusive verdict settles nothing: %s", settled.State)
	}
}

func TestCheckRequiresALedgerAndAKnownQuestion(t *testing.T) {
	bare := runWithObservations()
	if _, _, err := recordQuestionCheck(bare, report(t, "reproduce", "supports", "x")); err == nil {
		t.Fatalf("a run without a ledger must refuse the report")
	}
	r := ledgerWithQuestion(t)
	unknown := map[string]any{
		"schema_version": 1, "question_key": "q-missing", "check": "reproduce",
		"evidence": "obs:11", "outcome": "supports", "basis": "x",
	}
	raw, _ := json.Marshal(unknown)
	if _, _, err := recordQuestionCheck(r, raw); err == nil {
		t.Fatalf("a report for an unknown question must be refused")
	}
}

// A refutation is only as good as the observation behind it. A check may not cite
// an observation this run never made, or the ledger would record a reversal that
// nothing supports.
func TestCheckCitesOnlyObservationsThisRunMade(t *testing.T) {
	r := ledgerWithQuestion(t)
	fields := map[string]any{
		"schema_version": 1, "question_key": "q-1", "check": "exclude",
		"evidence": "obs:999", "outcome": "contradicts", "basis": "the material is public",
	}
	raw, _ := json.Marshal(fields)
	if _, _, err := recordQuestionCheck(r, raw); err == nil {
		t.Fatalf("a check citing an unmade observation must be refused")
	}
	if got, _ := r.ledger.Get("q-1"); got.State != question.Open {
		t.Fatalf("a refused check must not move the question: %s", got.State)
	}
}

// A declined proposal records nothing and leaves the ledger untouched.
func TestDeclinedProposalAdmitsNothing(t *testing.T) {
	r := ledgerWithQuestion(t)
	raw, _ := json.Marshal(map[string]any{"schema_version": 1, "decline": true})
	admitted, ledger, err := admitQuestion(r, raw)
	if err != nil {
		t.Fatalf("a decline is not an error: %v", err)
	}
	if admitted.Key != "" {
		t.Fatalf("a decline must not admit a question")
	}
	if len(ledger.All()) != 1 {
		t.Fatalf("the ledger must keep its existing content: %+v", ledger.All())
	}
}

// A save writes the whole ledger. A caller holding an older snapshot must not be
// able to blank a check that was already answered.
func TestStaleSaveCannotBlankRecordedEvidence(t *testing.T) {
	stored, err := question.EncodeChecks([]question.Check{
		{Kind: question.CheckReproduce, Evidence: "obs:11", Outcome: question.Supports, Basis: "two runs agree"},
		{Kind: question.CheckExclude},
	})
	if err != nil {
		t.Fatalf("encode stored: %v", err)
	}
	stale, err := question.EncodeChecks([]question.Check{
		{Kind: question.CheckReproduce},
		{Kind: question.CheckExclude},
	})
	if err != nil {
		t.Fatalf("encode stale: %v", err)
	}
	merged, err := mergeChecks(stored, stale)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	checks, err := question.DecodeChecks(merged)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if checks[0].Evidence != "obs:11" || checks[0].Outcome != question.Supports {
		t.Fatalf("recorded evidence was lost: %+v", checks[0])
	}
	if checks[1].Evidence != "" {
		t.Fatalf("a pending check acquired evidence from nowhere: %+v", checks[1])
	}
}

// New evidence still lands: the merge only protects what was already recorded.
func TestMergeAcceptsNewEvidence(t *testing.T) {
	stored, _ := question.EncodeChecks([]question.Check{{Kind: question.CheckExclude}})
	ref := question.EvidenceRef{Kind: "observation", ID: 12, Version: 1, Length: 1,
		ProjectID: 1, RunID: 1, SnapshotID: 1, InvocationID: 1,
		SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64)}
	fresh, _ := question.EncodeChecks([]question.Check{
		{Kind: question.CheckExclude, Evidence: "obs:12", Outcome: question.Contradicts, Basis: "public", Ref: &ref},
	})
	event := question.Event{Kind: question.EventChecked, Check: question.CheckExclude, CausedBy: "obs:12",
		Outcome: question.Contradicts, Reason: "public", EvidenceRef: &ref}
	merged, err := mergeChecks(stored, fresh, event)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	checks, _ := question.DecodeChecks(merged)
	if checks[0].Evidence != "obs:12" || checks[0].Outcome != question.Contradicts {
		t.Fatalf("new evidence was dropped: %+v", checks[0])
	}
}
