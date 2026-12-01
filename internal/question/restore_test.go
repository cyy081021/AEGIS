package question

import (
	"errors"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func settled() (*Ledger, []Question, []Event) {
	ledger := NewLedger()
	_, _ = ledger.Raise(Question{
		Key: "q1", Statement: "second identity reads the first's document",
		Origin: OriginAgent, RaisedBy: "obs:11",
		RaisedRef: func() *EvidenceRef { r := testEvidence(); return &r }(),
		Checks:    []Check{{Kind: CheckReproduce}, {Kind: CheckExclude}},
	})
	_, _ = record(ledger, "q1", Check{Kind: CheckReproduce, Evidence: "obs:11",
		Outcome: Supports, Basis: "two runs agree"})
	_, _ = record(ledger, "q1", Check{Kind: CheckExclude, Evidence: "obs:12",
		Outcome: Supports, Basis: "anonymous is refused"})
	_, _ = ledger.Close("q1", Answered, "")
	raised, _ := ledger.Get("q1")
	return ledger, []Question{raised}, ledger.Events()
}

func TestRestoreRebuildsStateAndHistory(t *testing.T) {
	_, questions, events := settled()
	restored, err := Restore(questions, events)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, ok := restored.Get("q1")
	if !ok || got.State != Answered || len(got.Checks) != 2 {
		t.Fatalf("state did not survive the round trip: %+v", got)
	}
	if len(restored.Events()) != len(events) {
		t.Fatalf("history length changed: %d vs %d", len(restored.Events()), len(events))
	}
	// A restored ledger must continue numbering where the stored history stopped.
	_, err = restored.Raise(Question{
		Key: "q2", Statement: "something new", Origin: OriginAgent, RaisedBy: "obs:20",
		Checks: []Check{{Kind: CheckReplay}},
	})
	if err != nil {
		t.Fatalf("raise after restore: %v", err)
	}
	last := restored.Events()[len(restored.Events())-1]
	if last.Seq != events[len(events)-1].Seq+1 {
		t.Fatalf("sequence did not continue: %d", last.Seq)
	}
}

func TestRestoreRejectsAnEventWithoutItsQuestion(t *testing.T) {
	orphan := []Event{{Seq: 1, Kind: EventRaised, QuestionKey: "missing"}}
	if _, err := Restore(nil, orphan); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("an orphan event must be refused: %v", err)
	}
}

func TestRestoreRejectsDuplicatedQuestions(t *testing.T) {
	one := Question{Key: "q1", Statement: "s", Origin: OriginAgent, RaisedBy: "obs:1"}
	if _, err := Restore([]Question{one, one}, nil); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a duplicated question must be refused: %v", err)
	}
}

func TestRestoreRejectsOutOfOrderEvents(t *testing.T) {
	questions := []Question{{Key: "q1", Statement: "s", Origin: OriginAgent, RaisedBy: "obs:1"}}
	events := []Event{
		{Seq: 2, Kind: EventChecked, QuestionKey: "q1"},
		{Seq: 1, Kind: EventRaised, QuestionKey: "q1"},
	}
	// Sorted by seq, this is fine; two events with the same seq are not.
	if _, err := Restore(questions, events); err != nil {
		t.Fatalf("restore should order events by seq: %v", err)
	}
	duplicated := []Event{
		{Seq: 1, Kind: EventRaised, QuestionKey: "q1"},
		{Seq: 1, Kind: EventChecked, QuestionKey: "q1"},
	}
	if _, err := Restore(questions, duplicated); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("a repeated sequence must be refused: %v", err)
	}
}

func TestChecksSurviveStorage(t *testing.T) {
	original := []Check{
		{Kind: CheckReproduce, Evidence: "obs:11", Outcome: Supports, Basis: "two runs agree"},
		{Kind: CheckExclude},
	}
	encoded, err := EncodeChecks(original)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := DecodeChecks(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(decoded) != 2 || decoded[0].Outcome != Supports || decoded[0].Basis != "two runs agree" {
		t.Fatalf("checks did not survive: %+v", decoded)
	}
	if decoded[1].Outcome != "" || decoded[1].Evidence != "" {
		t.Fatalf("pending check acquired state: %+v", decoded[1])
	}
	if _, err := DecodeChecks([]byte("not json")); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("malformed storage must be refused: %v", err)
	}
}
