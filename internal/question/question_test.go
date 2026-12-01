package question

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func testEvidence() EvidenceRef {
	return EvidenceRef{Kind: "observation", ID: 1, Version: 1, Offset: 0, Length: 1, ProjectID: 1, RunID: 1, SnapshotID: 1, InvocationID: 1, SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64)}
}
func testObserved() []EvidenceRef { return []EvidenceRef{testEvidence()} }
func record(l *Ledger, key string, check Check) (Event, error) {
	ref := testEvidence()
	check.Ref = &ref
	return l.Record(key, check, testObserved()...)
}

func base() Question {
	return Question{
		Key:       "q1",
		Statement: "a second identity reads a protected document",
		Origin:    OriginAgent,
		RaisedBy:  "obs-1",
		RaisedRef: func() *EvidenceRef { r := testEvidence(); return &r }(),
		Checks:    []Check{{Kind: CheckReproduce}, {Kind: CheckExclude}},
	}
}

func TestRaiseRequiresAnObservation(t *testing.T) {
	ledger := NewLedger()
	q := base()
	q.RaisedBy = " "
	if _, err := ledger.Raise(q); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a question without a source observation must be refused: %v", err)
	}
}

// Without an origin, the ledger cannot later show that the agent, and not a
// script or a person, put the question on the table.
func TestRaiseRequiresAnOrigin(t *testing.T) {
	ledger := NewLedger()
	q := base()
	q.Origin = ""
	if _, err := ledger.Raise(q); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a question without an origin must be refused: %v", err)
	}
	q.Origin = OriginHuman
	if _, err := ledger.Raise(q); err != nil {
		t.Fatalf("a human question must be admitted and recorded as such: %v", err)
	}
	got, _ := ledger.Get("q1")
	if got.Origin != OriginHuman {
		t.Fatalf("origin was not preserved: %s", got.Origin)
	}
}

// A question nothing can settle is a capability gap, not a research question.
func TestRaiseRequiresAMechanicalCheck(t *testing.T) {
	ledger := NewLedger()
	q := base()
	q.Checks = nil
	if _, err := ledger.Raise(q); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a question without a check must be refused: %v", err)
	}
}

func TestRaiseRejectsUnknownCheckAndPrematureEvidence(t *testing.T) {
	ledger := NewLedger()
	unknown := base()
	unknown.Checks = []Check{{Kind: "vibes"}}
	if _, err := ledger.Raise(unknown); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("an unknown check kind must be refused: %v", err)
	}
	premature := base()
	premature.Checks = []Check{{Kind: CheckReplay, Evidence: "already done"}}
	if _, err := ledger.Raise(premature); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a question cannot arrive with its checks already satisfied: %v", err)
	}
}

func TestRaiseIsIdempotentByKey(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := ledger.Raise(base()); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a duplicate key must conflict: %v", err)
	}
}

func TestRecordRequiresDeclaredCheckEvidenceOutcomeAndBasis(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckMechanism, Evidence: "trace"}); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a check that was never declared must be refused: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckReproduce}); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a check without evidence must be refused: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1"}); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a check without an outcome must be refused: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports}); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a decisive outcome without a basis must be refused: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Inconclusive}); err != nil {
		t.Fatalf("an inconclusive outcome needs no basis: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "same digests"}); err != nil {
		t.Fatalf("a supported check must be accepted: %v", err)
	}
}

func TestAnsweredRequiresEveryCheckToSupport(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "identical digests"}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if _, err := ledger.Close("q1", Answered, ""); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a conclusion with pending checks must be refused: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckExclude, Evidence: "control-1", Outcome: Supports, Basis: "anonymous is refused"}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if _, err := ledger.Close("q1", Answered, ""); err != nil {
		t.Fatalf("every check supports, so the answer must be accepted: %v", err)
	}
	got, _ := ledger.Get("q1")
	if got.State != Answered {
		t.Fatalf("state is %s", got.State)
	}
}

func TestAnsweredRejectsContradictionAndInconclusive(t *testing.T) {
	for _, outcome := range []Outcome{Contradicts, Inconclusive} {
		ledger := NewLedger()
		if _, err := ledger.Raise(base()); err != nil {
			t.Fatalf("raise: %v", err)
		}
		_, _ = record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "identical digests"})
		_, _ = record(ledger, "q1", Check{Kind: CheckExclude, Evidence: "control-1", Outcome: outcome, Basis: "public material"})
		if _, err := ledger.Close("q1", Answered, ""); !errors.Is(err, platform.ErrConflict) {
			t.Fatalf("outcome %s must block an answered conclusion: %v", outcome, err)
		}
	}
}

func TestRefutedRequiresAContradictingCheckWithBasis(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	_, _ = record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "identical digests"})
	if _, err := ledger.Close("q1", Refuted, "public"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("refutation without a contradiction must be refused: %v", err)
	}
	_, _ = record(ledger, "q1", Check{
		Kind:     CheckExclude,
		Evidence: "anonymous request returns the same body",
		Outcome:  Contradicts,
		Basis:    "the material is classified public",
	})
	if _, err := ledger.Close("q1", Refuted, "the resource is public"); err != nil {
		t.Fatalf("a contradiction with a basis is a refutation: %v", err)
	}
}

// The same observation must be able to point the other way. "Anonymous sees the
// same body" contradicts over-permission when the material is public, and is
// evidence for a worse exposure when the material is supposed to be private.
func TestTheSameObservationCanSupportOrContradict(t *testing.T) {
	observation := "anonymous request returns the same body"

	asPublic := NewLedger()
	if _, err := asPublic.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	_, _ = record(asPublic, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "identical digests"})
	_, _ = record(asPublic, "q1", Check{Kind: CheckExclude, Evidence: observation, Outcome: Contradicts, Basis: "the material is classified public"})
	if _, err := asPublic.Close("q1", Refuted, "public material"); err != nil {
		t.Fatalf("public material should refute over-permission: %v", err)
	}

	asPrivate := NewLedger()
	if _, err := asPrivate.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	_, _ = record(asPrivate, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "identical digests"})
	_, _ = record(asPrivate, "q1", Check{Kind: CheckExclude, Evidence: observation, Outcome: Supports, Basis: "the material is classified private to its owner"})
	if _, err := asPrivate.Close("q1", Refuted, "public material"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("private material must not be closed as refuted: %v", err)
	}
	if _, err := asPrivate.Close("q1", Answered, ""); err != nil {
		t.Fatalf("private material plus anonymous exposure is an answer, not a refutation: %v", err)
	}
}

func TestInconclusiveConclusionsNeedAReason(t *testing.T) {
	for _, state := range []State{Unanswerable, Unresolved} {
		ledger := NewLedger()
		if _, err := ledger.Raise(base()); err != nil {
			t.Fatalf("raise: %v", err)
		}
		if _, err := ledger.Close("q1", state, " "); !errors.Is(err, platform.ErrInvalid) {
			t.Fatalf("%s without a reason must be refused: %v", state, err)
		}
		if _, err := ledger.Close("q1", state, "no probe covers this"); err != nil {
			t.Fatalf("%s with a reason must be accepted: %v", state, err)
		}
	}
}

func TestClosedQuestionRejectsFurtherWork(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := ledger.Close("q1", Unresolved, "budget ended"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-2", Outcome: Supports, Basis: "x"}); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a closed question must not accept checks: %v", err)
	}
	if _, err := ledger.Close("q1", Answered, ""); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a closed question must not be closed twice: %v", err)
	}
}

func TestReopenRequiresANewObservation(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	_, _ = record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "identical digests"})
	_, _ = record(ledger, "q1", Check{Kind: CheckExclude, Evidence: "control-1", Outcome: Supports, Basis: "anonymous refused"})
	if _, err := ledger.Close("q1", Answered, ""); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := ledger.Reopen("q1", "run-1"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("reopening on evidence already cited must be refused: %v", err)
	}
	if _, err := ledger.Reopen("q1", "obs-9"); err != nil {
		t.Fatalf("a new observation must reopen the question: %v", err)
	}
	got, _ := ledger.Get("q1")
	if got.State != Open {
		t.Fatalf("state is %s", got.State)
	}
}

// A question suspended for a missing capability may only return once a capability
// exists; otherwise it would be reopened on every unrelated observation.
func TestUnanswerableReopensOnlyOnACapability(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := ledger.Close("q1", Unanswerable, "no decompiler registered"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := ledger.Reopen("q1", "obs-7"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a plain observation must not reopen a capability gap: %v", err)
	}
	if _, err := ledger.Reopen("q1", "capability:decompiler@1"); err != nil {
		t.Fatalf("a capability notice must reopen it: %v", err)
	}
}

func TestReopenWithEvidenceRequiresNewObservedSameRunObservationAndResetsChecks(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Raise(base()); err != nil {
		t.Fatal(err)
	}
	_, _ = record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "obs:1", Outcome: Supports, Basis: "reproduced"})
	second := testEvidence()
	second.ID, second.Offset, second.InvocationID, second.SnapshotID = 2, 2, 1, 1
	if _, err := ledger.Record("q1", Check{Kind: CheckExclude, Evidence: "obs:2", Outcome: Supports, Basis: "excluded", Ref: &second}, second); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Close("q1", Answered, ""); err != nil {
		t.Fatal(err)
	}
	before := ledger.Events()
	newObservation := testEvidence()
	newObservation.ID, newObservation.SnapshotID, newObservation.InvocationID = 3, 2, 2
	if err := ledger.ReopenWithEvidence("q1", "new observation contradicts an assumption", newObservation, newObservation); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	events := ledger.Events()
	event := events[len(events)-1]
	got, _ := ledger.Get("q1")
	if got.State != Open || got.Reason != "" || got.RaisedRef == nil || *got.RaisedRef != *base().RaisedRef {
		t.Fatalf("question identity/state changed unexpectedly: %+v", got)
	}
	if len(got.Checks) != 2 {
		t.Fatalf("declared checks were lost: %+v", got.Checks)
	}
	for _, check := range got.Checks {
		if check.Evidence != "" || check.Ref != nil || check.Outcome != "" || check.Basis != "" {
			t.Fatalf("old conclusion evidence remained current after reopen: %+v", check)
		}
	}
	if len(ledger.Events()) != len(before)+1 || event.Kind != EventReopened || event.Reason != "new observation contradicts an assumption" ||
		event.EvidenceRef == nil || *event.EvidenceRef != newObservation || event.CausedBy != "obs:3" {
		t.Fatalf("reopen event did not retain its fixed evidence and reason: %+v", event)
	}
	for i := range before {
		if !reflect.DeepEqual(ledger.Events()[i], before[i]) {
			t.Fatalf("prior event %d changed", i)
		}
	}
	if err := ledger.ReopenWithEvidence("q1", "duplicate same source", newObservation, newObservation); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("same source/range must not reopen twice: %v", err)
	}
	ref4, ref5 := testEvidence(), testEvidence()
	ref4.ID, ref4.SnapshotID, ref4.InvocationID = 4, 3, 3
	ref5.ID, ref5.SnapshotID, ref5.InvocationID = 5, 3, 3
	batch := []EvidenceRef{ref4, ref5}
	if _, err := ledger.Record("q1", Check{Kind: CheckReproduce, Evidence: "obs:4", Outcome: Supports, Basis: "rechecked", Ref: &ref4}, batch...); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Record("q1", Check{Kind: CheckExclude, Evidence: "obs:5", Outcome: Supports, Basis: "rechecked", Ref: &ref5}, batch...); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Close("q1", Answered, ""); err != nil {
		t.Fatal(err)
	}
	oldCheckWithNewDeliveryIdentity := second
	oldCheckWithNewDeliveryIdentity.SnapshotID, oldCheckWithNewDeliveryIdentity.InvocationID = 3, 3
	if err := ledger.ReopenWithEvidence("q1", "reuse an old check", oldCheckWithNewDeliveryIdentity, oldCheckWithNewDeliveryIdentity); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("historically used source range was accepted under another invocation: %v", err)
	}
}

func TestReopenWithEvidenceRejectsUnobservedOrReidentifiedEvidence(t *testing.T) {
	makeClosed := func(t *testing.T) *Ledger {
		t.Helper()
		ledger := NewLedger()
		if _, err := ledger.Raise(base()); err != nil {
			t.Fatal(err)
		}
		if _, err := ledger.Close("q1", Unresolved, "time limit"); err != nil {
			t.Fatal(err)
		}
		return ledger
	}
	newRef := testEvidence()
	newRef.ID, newRef.SnapshotID, newRef.InvocationID = 9, 2, 2
	wrongRun := newRef
	wrongRun.RunID++
	wrongProject := newRef
	wrongProject.ProjectID++
	notObserved := newRef
	notObserved.ExcerptSHA256 = strings.Repeat("c", 64)
	changedInvocationSameSource := testEvidence()
	changedInvocationSameSource.SnapshotID, changedInvocationSameSource.InvocationID = 2, 2
	cases := []struct {
		name     string
		ref      EvidenceRef
		observed []EvidenceRef
		reason   string
	}{
		{name: "missing reason", ref: newRef, observed: []EvidenceRef{newRef}},
		{name: "not fully observed", ref: notObserved, observed: []EvidenceRef{newRef}, reason: "new"},
		{name: "cross run", ref: wrongRun, observed: []EvidenceRef{wrongRun}, reason: "new"},
		{name: "cross project", ref: wrongProject, observed: []EvidenceRef{wrongProject}, reason: "new"},
		{name: "same source range under another invocation", ref: changedInvocationSameSource, observed: []EvidenceRef{changedInvocationSameSource}, reason: "new"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ledger := makeClosed(t)
			err := ledger.ReopenWithEvidence("q1", tc.reason, tc.ref, tc.observed...)
			if err == nil {
				t.Fatal("invalid reopen was accepted")
			}
		})
	}
	ledger := makeClosed(t)
	nonObservation := newRef
	nonObservation.Kind = "artifact"
	if err := ledger.ReopenWithEvidence("q1", "new", nonObservation, nonObservation); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("non-observation source was accepted: %v", err)
	}
	if err := ledger.ReopenWithEvidence("missing", "new", newRef, newRef); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("unknown question was accepted: %v", err)
	}
	open := NewLedger()
	if _, err := open.Raise(base()); err != nil {
		t.Fatal(err)
	}
	if err := open.ReopenWithEvidence("q1", "new", newRef, newRef); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("open question was reopened again: %v", err)
	}
}

func TestEventsAreAppendOnly(t *testing.T) {
	ledger := NewLedger()
	_, _ = ledger.Raise(base())
	_, _ = record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "run-1", Outcome: Supports, Basis: "identical digests"})
	_, _ = record(ledger, "q1", Check{Kind: CheckExclude, Evidence: "control-1", Outcome: Supports, Basis: "anonymous refused"})
	_, _ = ledger.Close("q1", Answered, "")
	events := ledger.Events()
	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d", len(events))
	}
	for i, event := range events {
		if event.Seq != i+1 {
			t.Fatalf("event %d has seq %d", i, event.Seq)
		}
	}
	if events[0].Kind != EventRaised || events[0].CausedBy != "obs-1" {
		t.Fatalf("the first event must record the source observation: %+v", events[0])
	}
	if events[1].Outcome != Supports {
		t.Fatalf("a check event must record its outcome: %+v", events[1])
	}
	if events[3].Kind != EventAnswered {
		t.Fatalf("the last event must be the conclusion: %+v", events[3])
	}
}

func TestGetReturnsACopy(t *testing.T) {
	ledger := NewLedger()
	_, _ = ledger.Raise(base())
	got, _ := ledger.Get("q1")
	got.Checks[0].Evidence = "injected"
	again, _ := ledger.Get("q1")
	if again.Checks[0].Evidence != "" {
		t.Fatalf("the ledger was mutated through a returned copy")
	}
}

func TestOpenKeysAreSorted(t *testing.T) {
	ledger := NewLedger()
	for _, key := range []string{"b", "a", "c"} {
		q := base()
		q.Key = key
		if _, err := ledger.Raise(q); err != nil {
			t.Fatalf("raise %s: %v", key, err)
		}
	}
	keys := ledger.OpenKeys()
	if len(keys) != 3 || keys[0] != "a" || keys[2] != "c" {
		t.Fatalf("open keys are not stable: %v", keys)
	}
}

func TestCapabilityGapMustBeComplete(t *testing.T) {
	if err := (CapabilityGap{Key: "g1", Statement: "s"}).Validate(); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a gap without the missing capability must be refused: %v", err)
	}
	if err := (CapabilityGap{Key: "g1", Statement: "s", Missing: "decompiler"}).Validate(); err != nil {
		t.Fatalf("a complete gap must be accepted: %v", err)
	}
}
