package question

import (
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func observed() []EvidenceRef { return testObserved() }

func proposal() Proposal {
	return Proposal{
		Key:       "q-bob-reads-alice",
		Statement: "the second identity reads a document that belongs to the first",
		Lenses:    []string{"coverage", "structure"},
		RaisedBy:  "obs:matrix-run-1",
		RaisedRef: func() *EvidenceRef { r := testEvidence(); return &r }(),
		Checks:    []CheckKind{CheckReproduce, CheckExclude},
		Rationale: "the two responses were byte-identical while the credentials differ",
	}
}

func TestAdmitRecordsAMachineProposalAsAgentWork(t *testing.T) {
	ledger := NewLedger()
	if _, err := Admit(ledger, proposal(), observed()); err != nil {
		t.Fatalf("a well-formed proposal must be admitted: %v", err)
	}
	got, ok := ledger.Get("q-bob-reads-alice")
	if !ok {
		t.Fatalf("the question was not recorded")
	}
	if got.Origin != OriginAgent {
		t.Fatalf("origin is %s, want agent", got.Origin)
	}
	if got.State != Open || len(got.Checks) != 2 {
		t.Fatalf("unexpected question: %+v", got)
	}
	events := ledger.Events()
	if len(events) != 1 || events[0].Kind != EventRaised || events[0].CausedBy != "obs:matrix-run-1" {
		t.Fatalf("the raising event is wrong: %+v", events)
	}
}

// Provenance the platform cannot resolve is invention, not evidence.
func TestAdmitRejectsAnUnmadeObservation(t *testing.T) {
	ledger := NewLedger()
	p := proposal()
	ref := testEvidence()
	ref.ID = 999
	p.RaisedRef = &ref
	_, err := Admit(ledger, p, observed())
	if !errors.Is(err, platform.ErrInvalid) || !strings.Contains(err.Error(), "evidence_reference_not_observed") {
		t.Fatalf("an invented observation must be refused: %v", err)
	}
	if keys := ledger.OpenKeys(); len(keys) != 0 {
		t.Fatalf("a refused proposal must leave the ledger empty: %v", keys)
	}
}

func TestAdmitRequiresChecks(t *testing.T) {
	ledger := NewLedger()
	p := proposal()
	p.Checks = nil
	if _, err := Admit(ledger, p, observed()); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a proposal with nothing to check must be refused: %v", err)
	}
}

func TestAdmitRejectsUnknownAndRepeatedChecks(t *testing.T) {
	ledger := NewLedger()
	unknown := proposal()
	unknown.Checks = []CheckKind{CheckReproduce, "vibes"}
	if _, err := Admit(ledger, unknown, observed()); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("an unknown check must be refused: %v", err)
	}
	repeated := proposal()
	repeated.Checks = []CheckKind{CheckReproduce, CheckReproduce}
	if _, err := Admit(ledger, repeated, observed()); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a repeated check must be refused: %v", err)
	}
	tooMany := proposal()
	tooMany.Checks = []CheckKind{CheckReproduce, CheckAttribute, CheckExclude, CheckMechanism, CheckReplay, CheckReproduce}
	if _, err := Admit(ledger, tooMany, observed()); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("too many checks must be refused: %v", err)
	}
}

func TestAdmitBoundsTheStatement(t *testing.T) {
	ledger := NewLedger()
	long := proposal()
	long.Statement = strings.Repeat("长", maxStatementRunes+1)
	if _, err := Admit(ledger, long, observed()); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("an over-long statement must be refused: %v", err)
	}
	blank := proposal()
	blank.Statement = "   "
	if _, err := Admit(ledger, blank, observed()); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a blank statement must be refused: %v", err)
	}
}

// A proposal cannot promote itself to human or script work.
func TestAdmitForcesTheAgentOrigin(t *testing.T) {
	ledger := NewLedger()
	p := proposal()
	if _, err := Admit(ledger, p, observed()); err != nil {
		t.Fatalf("admit: %v", err)
	}
	got, _ := ledger.Get(p.Key)
	if got.Origin != OriginAgent {
		t.Fatalf("origin must be agent, got %s", got.Origin)
	}
}

func TestAdmitRejectsADuplicateKey(t *testing.T) {
	ledger := NewLedger()
	if _, err := Admit(ledger, proposal(), observed()); err != nil {
		t.Fatalf("admit: %v", err)
	}
	if _, err := Admit(ledger, proposal(), observed()); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a duplicate key must conflict: %v", err)
	}
}

// An admitted proposal still has to earn its conclusion through the checks.
func TestAdmittedProposalCannotJumpToAConclusion(t *testing.T) {
	ledger := NewLedger()
	if _, err := Admit(ledger, proposal(), observed()); err != nil {
		t.Fatalf("admit: %v", err)
	}
	if _, err := ledger.Close("q-bob-reads-alice", Answered, ""); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a fresh proposal must not be answered immediately: %v", err)
	}
	if _, err := ledger.Close("q-bob-reads-alice", Refuted, "looks fine"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a fresh proposal must not be refuted immediately: %v", err)
	}
}
