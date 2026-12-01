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

func TestRecordAllowsLaterSnapshotButRequiresObservedReferenceInSameRun(t *testing.T) {
	ledger := NewLedger()
	raised := testEvidence()
	_, err := ledger.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent, RaisedBy: "readable label", RaisedRef: &raised, Checks: []Check{{Kind: CheckReproduce}}})
	if err != nil {
		t.Fatal(err)
	}
	ref := raised
	ref.SnapshotID++
	ref.InvocationID++ // a later round may have a newer fixed snapshot and invocation.
	check := Check{Kind: CheckReproduce, Evidence: "check label", Ref: &ref, Outcome: Supports, Basis: "same run, later snapshot"}
	if _, err := ledger.Record("q", check, ref); err != nil {
		t.Fatalf("later snapshot in the same run rejected: %v", err)
	}

	if _, err := Restore(ledger.All(), ledger.Events()); err != nil {
		t.Fatalf("restore rejected later-snapshot check history: %v", err)
	}

	for name, change := range map[string]func(*EvidenceRef){
		"unobserved source": func(r *EvidenceRef) { r.ID++ },
		"cross-run source":  func(r *EvidenceRef) { r.RunID++ },
		"cross-project source": func(r *EvidenceRef) { r.ProjectID++ },
	} {
		other := ref
		change(&other)
		check.Ref = &other
		if _, err := ledger.Record("q", check, ref); !errors.Is(err, platform.ErrInvalid) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}

	otherBatch := ref
	otherBatch.SnapshotID++
	otherInvocation := ref
	otherInvocation.InvocationID++
	check.Ref = &ref
	if _, err := ledger.Record("q", check, otherBatch, otherInvocation); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("mixed observed batches accepted: %v", err)
	}
}

func TestRestoreAllowsLaterCheckSnapshotButRejectsCrossRunAndChangedOrigin(t *testing.T) {
	ledger := NewLedger()
	raised := testEvidence()
	if _, err := ledger.Raise(Question{Key: "q", Statement: "claim", Origin: OriginAgent, RaisedBy: "label", RaisedRef: &raised, Checks: []Check{{Kind: CheckReproduce}}}); err != nil {
		t.Fatal(err)
	}
	later := raised
	later.SnapshotID++
	later.InvocationID++
	if _, err := ledger.Record("q", Check{Kind: CheckReproduce, Evidence: "later check", Ref: &later, Outcome: Contradicts, Basis: "reproduced counterexample"}, later); err != nil {
		t.Fatalf("record later-snapshot counterevidence: %v", err)
	}
	questions, events := ledger.All(), ledger.Events()
	if _, err := Restore(questions, events); err != nil {
		t.Fatalf("restore later-snapshot counterevidence: %v", err)
	}

	crossRunQuestions := ledger.All()
	crossRunQuestions[0].Checks[0].Ref.RunID++
	if _, err := Restore(crossRunQuestions, events); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("restored check from another run accepted: %v", err)
	}

	crossRunEvents := ledger.Events()
	crossRunEvents[1].EvidenceRef.RunID++
	if _, err := Restore(questions, crossRunEvents); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("restored check event from another run accepted: %v", err)
	}

	changedOrigin := ledger.Events()
	changedOrigin[0].EvidenceRef.SnapshotID++
	if _, err := Restore(questions, changedOrigin); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("restored raised event that changed the original evidence accepted: %v", err)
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
