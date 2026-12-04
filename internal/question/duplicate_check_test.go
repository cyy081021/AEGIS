package question

import (
	"errors"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// transfer-split-001 filed the same check nine times. The ledger replaced the
// finished check each round and reported success, so the model had no signal
// that it was repeating itself and spent eight of twelve calls on nothing.
// Overwriting a recorded check also rewrites an old conclusion, which the
// project rules forbid.
func TestRecordingAFinishedCheckIsRefused(t *testing.T) {
	ledger := NewLedger()
	raised := testEvidence()
	if _, err := ledger.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent,
		RaisedBy: "label", RaisedRef: &raised,
		Checks: []Check{{Kind: CheckAttribute}, {Kind: CheckExclude}}}); err != nil {
		t.Fatal(err)
	}
	first := testEvidence()
	first.ID = 3
	if _, err := ledger.Record("q", Check{Kind: CheckAttribute, Evidence: "obs:3", Ref: &first,
		Outcome: Supports, Basis: "the difference follows the identity"}, first); err != nil {
		t.Fatal(err)
	}
	before := len(ledger.Events())

	// The same check again, with the same evidence: this is the loop.
	_, err := ledger.Record("q", Check{Kind: CheckAttribute, Evidence: "obs:3", Ref: &first,
		Outcome: Supports, Basis: "the difference follows the identity"}, first)
	if !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a finished check was accepted again: %v", err)
	}
	if len(ledger.Events()) != before {
		t.Fatalf("a refused check still appended an event: %d -> %d", before, len(ledger.Events()))
	}

	// A different kind is still allowed, so the run can make progress.
	second := testEvidence()
	second.ID = 4
	if _, err := ledger.Record("q", Check{Kind: CheckExclude, Evidence: "obs:4", Ref: &second,
		Outcome: Supports, Basis: "the competing explanation is ruled out"}, second); err != nil {
		t.Fatalf("an unfinished check was refused: %v", err)
	}
}

// A genuine update must stay available: new evidence for the same kind, or a
// different outcome for the same evidence.
func TestUpdatingAFinishedCheckWithNewEvidenceOrOutcomeIsAllowed(t *testing.T) {
	ledger := NewLedger()
	raised := testEvidence()
	if _, err := ledger.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent,
		RaisedBy: "label", RaisedRef: &raised,
		Checks: []Check{{Kind: CheckAttribute}}}); err != nil {
		t.Fatal(err)
	}
	first := testEvidence()
	first.ID = 3
	if _, err := ledger.Record("q", Check{Kind: CheckAttribute, Evidence: "obs:3", Ref: &first,
		Outcome: Inconclusive}, first); err != nil {
		t.Fatal(err)
	}
	// Same evidence, different outcome: an upgrade, not a repeat.
	if _, err := ledger.Record("q", Check{Kind: CheckAttribute, Evidence: "obs:3", Ref: &first,
		Outcome: Supports, Basis: "the difference follows the identity"}, first); err != nil {
		t.Fatalf("changing the outcome of a recorded check was refused: %v", err)
	}
	// New evidence for the same kind: a re-check, not a repeat.
	second := testEvidence()
	second.ID = 4
	if _, err := ledger.Record("q", Check{Kind: CheckAttribute, Evidence: "obs:4", Ref: &second,
		Outcome: Supports, Basis: "measured again"}, second); err != nil {
		t.Fatalf("re-checking with new evidence was refused: %v", err)
	}
}

// After a reopen the slots are cleared, so answering the same kind again is the
// intended path and must stay available.
func TestReopenedQuestionCanRecordTheSameKindAgain(t *testing.T) {
	ledger := NewLedger()
	raised := testEvidence()
	if _, err := ledger.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent,
		RaisedBy: "label", RaisedRef: &raised, Checks: []Check{{Kind: CheckAttribute}}}); err != nil {
		t.Fatal(err)
	}
	first := testEvidence()
	first.ID = 3
	if _, err := ledger.Record("q", Check{Kind: CheckAttribute, Evidence: "obs:3", Ref: &first,
		Outcome: Supports, Basis: "measured"}, first); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Close("q", Answered, ""); err != nil {
		t.Fatal(err)
	}
	fresh := testEvidence()
	fresh.ID, fresh.SnapshotID, fresh.InvocationID = 9, raised.SnapshotID+1, raised.InvocationID+1
	if err := ledger.ReopenWithEvidence("q", "new observation contradicts an assumption", fresh, fresh); err != nil {
		t.Fatal(err)
	}
	again := testEvidence()
	again.ID, again.SnapshotID, again.InvocationID = 10, fresh.SnapshotID, fresh.InvocationID
	if _, err := ledger.Record("q", Check{Kind: CheckAttribute, Evidence: "obs:10", Ref: &again,
		Outcome: Supports, Basis: "measured again after reopening"}, again); err != nil {
		t.Fatalf("a reopened question could not answer the same kind again: %v", err)
	}
}
