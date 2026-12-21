package exportcheck

import (
	"context"
	"database/sql"
	"sort"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/question"
)

// ResearchBlackboard is a read-only projection of the task's shared working
// memory. It derives goals, Worker assignments, questions, checks, evidence
// and disagreements from the existing research run; it never writes a second
// copy of those facts.
type ResearchBlackboard struct {
	ContractVersion int                      `json:"contract_version"`
	Run             RunSummary               `json:"run"`
	Workers         []BlackboardWorker       `json:"workers"`
	Questions       []BlackboardQuestion     `json:"questions"`
	Evidence        []BlackboardEvidence     `json:"evidence,omitempty"`
	Disagreements   []BlackboardDisagreement `json:"disagreements,omitempty"`
	Unresolved      []BlackboardUnresolved   `json:"unresolved,omitempty"`
}

type BlackboardWorker struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	State       string                 `json:"state"`
	Assignments []BlackboardAssignment `json:"assignments,omitempty"`
}

type BlackboardAssignment struct {
	State              string `json:"state"`
	QuestionKey        string `json:"question_key,omitempty"`
	Scope              string `json:"scope,omitempty"`
	Purpose            string `json:"purpose,omitempty"`
	Summary            string `json:"summary,omitempty"`
	Citations          []int  `json:"citations,omitempty"`
	ConversationID     int64  `json:"conversation_id,omitempty"`
	ResultInvocationID int64  `json:"result_invocation_id,omitempty"`
}

type BlackboardQuestion struct {
	Key       string            `json:"key"`
	Statement string            `json:"statement"`
	State     string            `json:"state"`
	RaisedBy  string            `json:"raised_by,omitempty"`
	Reason    string            `json:"reason,omitempty"`
	Checks    []BlackboardCheck `json:"checks"`
}

type BlackboardCheck struct {
	Check    string `json:"check"`
	Outcome  string `json:"outcome,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Basis    string `json:"basis,omitempty"`
	Worker   string `json:"worker,omitempty"`
	Pending  bool   `json:"pending,omitempty"`
}

type BlackboardEvidence struct {
	ObservationID int64  `json:"observation_id"`
	Control       string `json:"control"`
	Worker        string `json:"worker,omitempty"`
	Label         string `json:"label,omitempty"`
	Digest        string `json:"digest,omitempty"`
}

type BlackboardDisagreement struct {
	QuestionKey string            `json:"question_key"`
	Statement   string            `json:"statement"`
	State       string            `json:"state"`
	Checks      []BlackboardCheck `json:"checks"`
}

type BlackboardUnresolved struct {
	QuestionKey string   `json:"question_key"`
	Statement   string   `json:"statement"`
	State       string   `json:"state"`
	Pending     []string `json:"pending_checks,omitempty"`
	Reason      string   `json:"reason,omitempty"`
}

// ReadBlackboard returns the task's shared memory at one readable point. The
// caller's existing run ownership rules apply, just as they do for the review
// brief and run view.
func (s *Service) ReadBlackboard(ctx context.Context, project, id int64) (ResearchBlackboard, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ResearchBlackboard{}, err
	}
	defer tx.Rollback()
	r, err := readOwnedRun(ctx, tx, project, id)
	if err != nil {
		return ResearchBlackboard{}, err
	}
	if r.plan.resultProfile() == agentruntime.ResearchStep {
		r.ledger, err = loadLedger(ctx, tx, r.project, r.id)
		if err != nil {
			return ResearchBlackboard{}, err
		}
	}
	return buildBlackboard(r), tx.Commit()
}

func (r run) workerNames() (byInvocation map[int64]string, byOrdinal map[int]string) {
	byInvocation = map[int64]string{}
	byOrdinal = map[int]string{}
	for _, delegation := range r.Delegations {
		byOrdinal[delegation.Ordinal] = delegation.Specialist
	}
	for _, round := range r.Invocations {
		if round.Delegation > 0 {
			if name, ok := byOrdinal[round.Delegation]; ok {
				byInvocation[round.ID] = name
				continue
			}
		}
		byInvocation[round.ID] = "coordinator"
	}
	return byInvocation, byOrdinal
}

func buildBlackboard(r run) ResearchBlackboard {
	byInvocation, byOrdinal := r.workerNames()
	out := ResearchBlackboard{
		ContractVersion: 1,
		Run:             r.summary(),
		Workers:         make([]BlackboardWorker, 0, len(r.plan.Specialists)),
		Questions:       make([]BlackboardQuestion, 0),
		Evidence:        make([]BlackboardEvidence, 0),
		Disagreements:   make([]BlackboardDisagreement, 0),
		Unresolved:      make([]BlackboardUnresolved, 0),
	}
	for _, specialist := range r.plan.Specialists {
		worker := BlackboardWorker{Name: specialist.Name, Description: specialist.Description, State: "idle"}
		for _, d := range r.Delegations {
			if d.Specialist != specialist.Name {
				continue
			}
			worker.Assignments = append(worker.Assignments, BlackboardAssignment{
				State: d.State, QuestionKey: d.QuestionKey, Scope: d.Scope, Purpose: d.Purpose,
				Summary: d.Summary, Citations: append([]int(nil), d.Citations...),
				ConversationID: d.ConversationID, ResultInvocationID: d.ResultInvocationID,
			})
			switch d.State {
			case "active":
				worker.State = "active"
			case "returned", "budget_exhausted", "failed", "cancelled":
				if worker.State != "active" {
					worker.State = d.State
				}
			}
		}
		out.Workers = append(out.Workers, worker)
	}
	for _, action := range r.Actions {
		if action.Observation == nil || action.Observation.ObservationID <= 0 {
			continue
		}
		worker := "coordinator"
		if action.Delegation > 0 {
			if name, ok := byOrdinal[action.Delegation]; ok {
				worker = name
			}
		}
		out.Evidence = append(out.Evidence, BlackboardEvidence{
			ObservationID: action.Observation.ObservationID, Control: action.Control, Worker: worker,
			Label: action.Observation.Label, Digest: action.Observation.SHA256,
		})
	}
	if r.ledger == nil {
		return out
	}
	for _, q := range r.ledger.All() {
		item := BlackboardQuestion{
			Key: q.Key, Statement: q.Statement, State: string(q.State),
			RaisedBy: q.RaisedBy, Reason: q.Reason, Checks: make([]BlackboardCheck, 0, len(q.Checks)),
		}
		supports, contradicts := 0, 0
		pending := make([]string, 0)
		for _, check := range q.Checks {
			view := BlackboardCheck{
				Check: string(check.Kind), Outcome: string(check.Outcome), Evidence: check.Evidence,
				Basis: check.Basis, Pending: check.Evidence == "",
			}
			if check.Ref != nil {
				view.Worker = byInvocation[check.Ref.InvocationID]
			}
			if view.Pending {
				pending = append(pending, view.Check)
			} else {
				switch check.Outcome {
				case question.Supports:
					supports++
				case question.Contradicts:
					contradicts++
				}
			}
			item.Checks = append(item.Checks, view)
		}
		out.Questions = append(out.Questions, item)
		if supports > 0 && contradicts > 0 {
			checks := make([]BlackboardCheck, 0)
			for _, check := range item.Checks {
				if !check.Pending {
					checks = append(checks, check)
				}
			}
			out.Disagreements = append(out.Disagreements, BlackboardDisagreement{
				QuestionKey: q.Key, Statement: q.Statement, State: string(q.State), Checks: checks,
			})
		}
		if q.State == question.Open || q.State == question.Unresolved || q.State == question.Unanswerable {
			sort.Strings(pending)
			out.Unresolved = append(out.Unresolved, BlackboardUnresolved{
				QuestionKey: q.Key, Statement: q.Statement, State: string(q.State), Pending: pending, Reason: q.Reason,
			})
		}
	}
	return out
}
