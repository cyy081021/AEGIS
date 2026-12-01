package question

import (
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestEvidenceRefRejectsMalformedIdentityRangeAndDigests(t *testing.T) {
	valid := testEvidence()
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*EvidenceRef){
		"kind":          func(r *EvidenceRef) { r.Kind = "unregistered" },
		"id":            func(r *EvidenceRef) { r.ID = 0 },
		"offset":        func(r *EvidenceRef) { r.Offset = -1 },
		"length":        func(r *EvidenceRef) { r.Length = 0 },
		"original hash": func(r *EvidenceRef) { r.SHA256 = strings.ToUpper(r.SHA256) },
		"excerpt hash":  func(r *EvidenceRef) { r.ExcerptSHA256 = "bad" },
	} {
		ref := valid
		change(&ref)
		if err := ref.Validate(); !errors.Is(err, platform.ErrInvalid) {
			t.Errorf("invalid %s accepted: %v", name, err)
		}
	}
}

func TestAdmitRequiresExactObservedReferenceIndependentOfOrder(t *testing.T) {
	a, b := testEvidence(), testEvidence()
	b.ID = 2
	ledger := NewLedger()
	p := proposal()
	p.RaisedRef = &b
	if _, err := Admit(ledger, p, []EvidenceRef{a, b}); err != nil {
		t.Fatalf("reordered observed refs rejected: %v", err)
	}
	p.Key = "q-absent"
	absent := testEvidence()
	absent.ID = 9
	p.RaisedRef = &absent
	if _, err := Admit(NewLedger(), p, []EvidenceRef{a, b}); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("unobserved reference accepted: %v", err)
	}
}

func TestRecordRequiresSameSnapshotAndObservedReference(t *testing.T) {
	ledger := NewLedger()
	raised := testEvidence()
	_, err := ledger.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent, RaisedBy: "readable label", RaisedRef: &raised, Checks: []Check{{Kind: CheckReproduce}}})
	if err != nil {
		t.Fatal(err)
	}
	ref := raised
	ref.InvocationID++ // a later invocation may use the same pinned snapshot.
	check := Check{Kind: CheckReproduce, Evidence: "check label", Ref: &ref, Outcome: Supports, Basis: "same batch"}
	if _, err := ledger.Record("q", check, ref); err != nil {
		t.Fatalf("same snapshot later invocation rejected: %v", err)
	}
	ledger2 := NewLedger()
	_, _ = ledger2.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent, RaisedBy: "label", RaisedRef: &raised, Checks: []Check{{Kind: CheckReproduce}}})
	other := ref
	other.SnapshotID++
	check.Ref = &other
	if _, err := ledger2.Record("q", check, other); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("different snapshot accepted: %v", err)
	}
}

func TestLegacyLabelsRemainReadableButCannotCloseAsEvidence(t *testing.T) {
	legacy := Question{Key: "legacy", Statement: "old claim", Origin: OriginAgent, RaisedBy: "obs:17", Checks: []Check{{Kind: CheckReproduce, Evidence: "old label", Outcome: Supports, Basis: "legacy"}}, State: Open}
	l, err := Restore([]Question{legacy}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Close("legacy", Answered, ""); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("legacy label closed question: %v", err)
	}
	got, ok := l.Get("legacy")
	if !ok || got.Checks[0].Evidence != "old label" {
		t.Fatalf("legacy display value lost: %+v", got)
	}
}

func TestBoundQuestionRejectsAnIncompleteStoredReference(t *testing.T) {
	ref := testEvidence()
	ledger := NewLedger()
	q := Question{Key: "q", Statement: "What was the recorded byte count?", RaisedBy: "obs:1", RaisedRef: &ref,
		Origin: OriginAgent, Checks: []Check{{Kind: CheckReproduce, Ref: &ref}}}
	if _, err := ledger.Raise(q); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a pending check was allowed to carry a supplied source: %v", err)
	}
	q.Checks[0].Ref = nil
	if _, err := ledger.Raise(q); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Record(q.Key, Check{Kind: CheckReproduce, Evidence: "obs:1", Ref: &ref, Outcome: Supports, Basis: "measured"}, ref); err != nil {
		t.Fatal(err)
	}
	rows := ledger.All()
	rows[0].Checks[0].Ref = nil
	if _, err := Restore(rows, ledger.Events()); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a recorded check lost its provenance without an error: %v", err)
	}
	for i := range ledger.Events() {
		events := ledger.Events()
		events[i].EvidenceRef = nil
		if _, err := Restore(ledger.All(), events); !errors.Is(err, platform.ErrConflict) {
			t.Fatalf("event %d lost its provenance without an error: %v", i, err)
		}
	}
}

func TestStoredAndReturnedRefsAreImmutableCopies(t *testing.T) {
	l := NewLedger()
	ref := testEvidence()
	event, err := l.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent, RaisedBy: "label", RaisedRef: &ref, Checks: []Check{{Kind: CheckReproduce}}})
	if err != nil {
		t.Fatal(err)
	}
	ref.ID = 99
	event.EvidenceRef.ID = 88
	got, _ := l.Get("q")
	if got.RaisedRef.ID != 1 {
		t.Fatalf("input/event alias changed stored question: %+v", got.RaisedRef)
	}
	got.RaisedRef.ID = 77
	if l.Events()[0].EvidenceRef.ID != 1 {
		t.Fatal("Get aliased event history")
	}
	events := l.Events()
	events[0].EvidenceRef.ID = 66
	if l.Events()[0].EvidenceRef.ID != 1 {
		t.Fatal("Events exposed mutable stored reference")
	}
}
