package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

func refFor(id int64) question.EvidenceRef {
	return question.EvidenceRef{
		Kind: "observation", ID: id, Version: 1, Offset: 0, Length: 16,
		ProjectID: 1, RunID: 1, SnapshotID: 1, InvocationID: 1,
		SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64),
	}
}

func draftLedger(t *testing.T) *question.Ledger {
	t.Helper()
	ledger := question.NewLedger()
	raised := refFor(1)
	for _, key := range []string{"q-answered", "q-refuted", "q-open"} {
		if _, err := ledger.Raise(question.Question{
			Key: key, Statement: "statement of " + key, Origin: question.OriginAgent,
			RaisedBy: "obs:1", RaisedRef: &raised,
			Checks: []question.Check{{Kind: question.CheckReproduce}, {Kind: question.CheckExclude}},
		}); err != nil {
			t.Fatalf("raise: %v", err)
		}
	}
	observed := []question.EvidenceRef{refFor(1), refFor(2)}
	first, second := refFor(1), refFor(2)
	for _, check := range []question.Check{
		{Kind: question.CheckReproduce, Evidence: "obs:1", Outcome: question.Supports, Basis: "two runs agree", Ref: &first},
		{Kind: question.CheckExclude, Evidence: "obs:2", Outcome: question.Supports, Basis: "anonymous refused", Ref: &second},
	} {
		if _, err := ledger.Record("q-answered", check, observed...); err != nil {
			t.Fatalf("record: %v", err)
		}
	}
	if _, err := ledger.Close("q-answered", question.Answered, ""); err != nil {
		t.Fatalf("close: %v", err)
	}
	contradicting := refFor(2)
	if _, err := ledger.Record("q-refuted", question.Check{Kind: question.CheckExclude,
		Evidence: "obs:2", Outcome: question.Contradicts, Basis: "the material is public", Ref: &contradicting}, observed...); err != nil {
		t.Fatalf("record: %v", err)
	}
	if _, err := ledger.Close("q-refuted", question.Refuted, "the resource is public"); err != nil {
		t.Fatalf("close: %v", err)
	}
	return ledger
}

// The draft must carry every question with its verdict and bound evidence, and it
// must not promote an open question into a conclusion.
func TestDraftFromLedgerCarriesConclusionsAndOpenQuestions(t *testing.T) {
	draft := run{ledger: draftLedger(t)}.draftFromLedger("supported: x; unknown: y")
	if draft.Judgment != "" || draft.ResultSchema.Key != "research-step" {
		t.Fatalf("unexpected header: %+v", draft)
	}
	states := map[string]string{}
	for _, q := range draft.Questions {
		states[q.Key] = q.State
	}
	if states["q-answered"] != string(question.Answered) || states["q-refuted"] != string(question.Refuted) {
		t.Fatalf("conclusions were not carried: %+v", states)
	}
	if states["q-open"] != string(question.Open) {
		t.Fatalf("the open question was promoted: %+v", states)
	}
	if len(draft.Unresolved) != 1 || !strings.Contains(draft.Unresolved[0], "q-open") {
		t.Fatalf("the open question must be listed as unresolved: %+v", draft.Unresolved)
	}
	if draft.Summary == "" {
		t.Fatalf("the closing summary was dropped")
	}
}

func TestDraftFromLedgerBindsEvidence(t *testing.T) {
	draft := run{ledger: draftLedger(t)}.draftFromLedger("")
	for _, q := range draft.Questions {
		for _, check := range q.Checks {
			if check.Outcome == "" {
				continue
			}
			if check.Evidence == nil || check.Evidence.SHA256 == "" {
				t.Fatalf("a decisive check lost its evidence: %+v", check)
			}
			if check.Basis == "" {
				t.Fatalf("a decisive check lost its basis: %+v", check)
			}
		}
	}
	encoded, err := json.Marshal(draft)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{"q-answered", "evidence", "excerpt_sha256", "research-step"} {
		if !strings.Contains(string(encoded), want) {
			t.Fatalf("the draft is missing %q: %s", want, encoded)
		}
	}
}

// A run that asked nothing must say so instead of looking like a clean result.
func TestDraftFromLedgerRecordsAnEmptyRun(t *testing.T) {
	draft := run{ledger: question.NewLedger()}.draftFromLedger("nothing to report")
	if len(draft.Unresolved) != 1 || !strings.Contains(draft.Unresolved[0], "no question") {
		t.Fatalf("an empty run must be marked: %+v", draft.Unresolved)
	}
	if draft.Judgment != "" {
		t.Fatalf("an empty ledger must not manufacture a model judgment: %s", draft.Judgment)
	}
}

// A reviewer must be able to tell a conclusion supported by bytes from one that
// only carries a label, and must see which checks are still owed.
func TestDraftMarksLegacyAndPendingChecks(t *testing.T) {
	ledger := question.NewLedger()
	// A historic record: no bound reference at all.
	if _, err := ledger.Raise(question.Question{
		Key: "q-legacy", Statement: "recorded before binding existed", Origin: question.OriginAgent,
		RaisedBy: "obs:9",
		Checks:   []question.Check{{Kind: question.CheckReproduce}, {Kind: question.CheckExclude}},
	}); err != nil {
		t.Fatalf("raise: %v", err)
	}
	draft := run{ledger: ledger}.draftFromLedger("")
	if len(draft.Questions) != 1 {
		t.Fatalf("the historic question is missing: %+v", draft.Questions)
	}
	item := draft.Questions[0]
	if !item.LegacyLabelOnly {
		t.Fatalf("a question without a bound reference must be marked legacy: %+v", item)
	}
	if len(item.PendingChecks) != 2 {
		t.Fatalf("unanswered checks must be listed as pending: %+v", item.PendingChecks)
	}
	if len(item.LabelOnlyChecks) != 0 {
		t.Fatalf("a pending check is not a label-only verdict: %+v", item.LabelOnlyChecks)
	}
	encoded, err := json.Marshal(draft)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{"legacy_label_only", "pending_checks"} {
		if !strings.Contains(string(encoded), want) {
			t.Fatalf("the draft does not expose %q: %s", want, encoded)
		}
	}
}
