package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

func blackboardObservation(id, invocation int64) question.EvidenceRef {
	digest := strings.Repeat("a", 64)
	return question.EvidenceRef{Kind: "observation", ID: id, Version: 1, Offset: 0, Length: 1,
		ProjectID: 1, RunID: 2, SnapshotID: 1, InvocationID: invocation, SHA256: digest, ExcerptSHA256: digest}
}

func TestBlackboardShowsWorkersChecksDisagreementAndEvidence(t *testing.T) {
	ledger := question.NewLedger()
	raised := blackboardObservation(20, 10)
	if _, err := ledger.Raise(question.Question{
		Key: "q-team", Statement: "file is absent", Origin: question.OriginAgent,
		RaisedBy: "obs:20", RaisedRef: &raised,
		Checks: []question.Check{{Kind: question.CheckMechanism}, {Kind: question.CheckReproduce}},
	}); err != nil {
		t.Fatal(err)
	}
	static := blackboardObservation(21, 12)
	if _, err := ledger.Record("q-team", question.Check{Kind: question.CheckMechanism,
		Evidence: "obs:21", Ref: &static, Outcome: question.Supports, Basis: "source guard exists"}, static); err != nil {
		t.Fatal(err)
	}
	dynamic := blackboardObservation(22, 13)
	if _, err := ledger.Record("q-team", question.Check{Kind: question.CheckReproduce,
		Evidence: "obs:22", Ref: &dynamic, Outcome: question.Contradicts, Basis: "unauthorized call served the body"}, dynamic); err != nil {
		t.Fatal(err)
	}
	r := run{
		plan: Plan{Specialists: []SpecialistPlan{
			{Name: "source_static", Description: "source worker"},
			{Name: "dynamic_http", Description: "dynamic worker"},
		}},
		checkpoint: checkpoint{
			Delegations: []Delegation{
				{Ordinal: 1, Specialist: "source_static", State: "returned", Summary: "guard present"},
				{Ordinal: 2, Specialist: "dynamic_http", State: "returned", Summary: "access observed"},
			},
			Actions: []Action{
				{Control: "read_source", Delegation: 1, Observation: &research.ExecutionObservation{ObservationID: 21, Label: "source read"}},
				{Control: "probe", Delegation: 2, Observation: &research.ExecutionObservation{ObservationID: 22, Label: "probe result"}},
			},
			Invocations: []Round{{ID: 10}, {ID: 12, Delegation: 1}, {ID: 13, Delegation: 2}},
		},
		ledger: ledger,
	}
	board := buildBlackboard(r)
	if len(board.Workers) != 2 || board.Workers[0].State != "returned" || len(board.Workers[1].Assignments) != 1 {
		t.Fatalf("worker roster or assignments were not projected: %+v", board.Workers)
	}
	if len(board.Questions) != 1 || board.Questions[0].State != "open" {
		t.Fatalf("question was not projected: %+v", board.Questions)
	}
	checks := board.Questions[0].Checks
	if len(checks) != 2 || checks[0].Worker != "source_static" || checks[0].Outcome != "supports" ||
		checks[1].Worker != "dynamic_http" || checks[1].Outcome != "contradicts" {
		t.Fatalf("worker check outcomes or attribution were lost: %+v", checks)
	}
	if len(board.Disagreements) != 1 || board.Disagreements[0].QuestionKey != "q-team" ||
		len(board.Disagreements[0].Checks) != 2 {
		t.Fatalf("conflicting worker checks were not surfaced: %+v", board.Disagreements)
	}
	if len(board.Evidence) != 2 || board.Evidence[0].Worker != "source_static" || board.Evidence[1].Control != "probe" {
		t.Fatalf("worker evidence projection is incomplete: %+v", board.Evidence)
	}
	if len(board.Unresolved) != 1 || board.Unresolved[0].QuestionKey != "q-team" {
		t.Fatalf("open question was not listed as unresolved: %+v", board.Unresolved)
	}
}
