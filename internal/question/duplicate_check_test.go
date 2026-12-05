package question

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestRedeliveredEvidenceDoesNotRepeatCheck(t *testing.T) {
	for _, change := range []struct {
		name string
		edit func(*EvidenceRef)
	}{
		{"next invocation", func(r *EvidenceRef) { r.InvocationID++ }},
		{"next snapshot and invocation", func(r *EvidenceRef) { r.SnapshotID++; r.InvocationID++ }},
	} {
		t.Run(change.name, func(t *testing.T) {
			l := NewLedger()
			first := testEvidence()
			if _, err := l.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent,
				RaisedBy: "obs:1", RaisedRef: &first, Checks: []Check{{Kind: CheckAttribute}, {Kind: CheckExclude}}}); err != nil {
				t.Fatal(err)
			}
			check := Check{Kind: CheckAttribute, Evidence: "obs:1", Ref: &first, Outcome: Supports, Basis: "observed"}
			if _, err := l.Record("q", check, first); err != nil {
				t.Fatal(err)
			}
			questions, events := l.All(), l.Events()
			fresh := first
			change.edit(&fresh)
			check.Ref, check.Basis = &fresh, "the same observation, restated"
			if _, err := l.Record("q", check, fresh); !errors.Is(err, platform.ErrConflict) {
				t.Fatalf("redelivery was treated as new evidence: %v", err)
			}
			if !reflect.DeepEqual(l.All(), questions) || !reflect.DeepEqual(l.Events(), events) {
				t.Fatal("refused redelivery changed the historical check or events")
			}
		})
	}
}

func TestDuplicateGuardPreservesEvidenceAndDeliveryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name        string
		edit        func(*EvidenceRef)
		wantInvalid bool
	}{
		{"another source", func(r *EvidenceRef) { r.ID++ }, false},
		{"another version", func(r *EvidenceRef) { r.Version++ }, false},
		{"another range offset", func(r *EvidenceRef) { r.Offset++ }, false},
		{"another range length", func(r *EvidenceRef) { r.Length++ }, false},
		{"another source digest", func(r *EvidenceRef) { r.SHA256 = strings.Repeat("c", 64) }, false},
		{"another excerpt digest", func(r *EvidenceRef) { r.ExcerptSHA256 = strings.Repeat("d", 64) }, false},
		{"another project", func(r *EvidenceRef) { r.ProjectID++ }, true},
		{"another run", func(r *EvidenceRef) { r.RunID++ }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := NewLedger()
			first := testEvidence()
			if _, err := l.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent,
				RaisedBy: "obs:1", RaisedRef: &first, Checks: []Check{{Kind: CheckAttribute}}}); err != nil {
				t.Fatal(err)
			}
			check := Check{Kind: CheckAttribute, Evidence: "obs:1", Ref: &first, Outcome: Supports, Basis: "observed"}
			if _, err := l.Record("q", check, first); err != nil {
				t.Fatal(err)
			}
			fresh := first
			fresh.InvocationID++
			tc.edit(&fresh)
			check.Ref = &fresh
			if _, err := l.Record("q", check, first); !errors.Is(err, platform.ErrInvalid) {
				t.Fatalf("an undelivered reference must still fail before duplicate classification: %v", err)
			}
			_, err := l.Record("q", check, fresh)
			if tc.wantInvalid {
				if !errors.Is(err, platform.ErrInvalid) || len(l.Events()) != 2 {
					t.Fatalf("cross-scope evidence was not rejected: %v", err)
				}
			} else if err != nil || len(l.Events()) != 3 {
				t.Fatalf("new delivered evidence was refused: %v", err)
			}
		})
	}
}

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
