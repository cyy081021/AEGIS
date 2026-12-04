package exportcheck

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

func supplementalRun(t *testing.T) run {
	t.Helper()
	r := runWithObservations()
	r.plan.RevisionContract = ResearchRevisionContract
	q, l, err := admitQuestion(r, proposalStep(t, "2"))
	if err != nil {
		t.Fatal(err)
	}
	r.ledger = l
	if _, _, err = recordQuestionCheck(r, supplementalRaw(q.Key, "reproduce", "2", "contradicts")); err != nil {
		t.Fatal(err)
	}
	return r
}

func supplementalRaw(key, check, evidence, outcome string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"schema_version": 1, "question_key": key, "check": check, "evidence": evidence, "outcome": outcome, "basis": "Actual observation for this object"})
	return raw
}

func TestRefutedQuestionSupplement(t *testing.T) {
	for _, outcome := range []string{"supports", "contradicts", "inconclusive"} {
		t.Run(outcome, func(t *testing.T) {
			r := supplementalRun(t)
			before := r.ledger.All()[0]
			events := r.ledger.Events()
			q, _, err := recordQuestionCheck(r, supplementalRaw(before.Key, "exclude", "4", outcome))
			if err != nil {
				t.Fatal(err)
			}
			if q.State != question.Refuted || q.Reason != before.Reason || !reflect.DeepEqual(q.Checks[0], before.Checks[0]) || string(q.Checks[1].Outcome) != outcome {
				t.Fatalf("lost original refutation: %+v", q)
			}
			after := r.ledger.Events()
			if len(after) != len(events)+1 || !reflect.DeepEqual(after[:len(events)], events) || after[len(events)].Kind != question.EventChecked {
				t.Fatal("history changed")
			}
			if _, _, err = recordQuestionCheck(r, supplementalRaw(before.Key, "exclude", "4", outcome)); err == nil {
				t.Fatal("duplicate accepted")
			}
		})
	}
}

func TestRefutedQuestionSupplementRejectsInvalidChanges(t *testing.T) {
	for _, tc := range []struct {
		name, check, evidence string
		legacy                bool
	}{
		{"completed check", "reproduce", "4", false},
		{"undeclared check", "attribute", "4", false},
		{"undelivered evidence", "exclude", "99", false},
		{"legacy contract", "exclude", "4", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := supplementalRun(t)
			before := r.ledger.All()
			events := r.ledger.Events()
			if tc.legacy {
				r.plan.RevisionContract = ""
			}
			if _, _, err := recordQuestionCheck(r, supplementalRaw(before[0].Key, tc.check, tc.evidence, "supports")); err == nil {
				t.Fatal("invalid supplement accepted")
			}
			if !reflect.DeepEqual(before, r.ledger.All()) || !reflect.DeepEqual(events, r.ledger.Events()) {
				t.Fatal("rejection mutated ledger")
			}
		})
	}
	r := supplementalRun(t)
	r.plan.ResearchStateVersion = 3
	if !strings.Contains(questionStateGuidance(r), "unperformed_check") {
		t.Fatal("missing model-facing supplement rule")
	}
}

func TestSupplementRejectsOtherStatesAndForeignEvidence(t *testing.T) {
	for _, state := range []question.State{question.Open, question.Answered, question.Unresolved, question.Unanswerable} {
		r := supplementalRun(t)
		qs := r.ledger.All()
		qs[0].State = state
		l, err := question.Restore(qs, nil)
		if err != nil {
			t.Fatal(err)
		}
		ref := r.questionSources[1].ref
		if _, err = l.Supplement(qs[0].Key, question.Check{Kind: question.CheckExclude, Evidence: "obs:22", Ref: &ref, Outcome: question.Supports, Basis: "observed"}, ref); err == nil {
			t.Fatalf("accepted state %s", state)
		}
	}
	r := supplementalRun(t)
	r.questionSources[1].ref.ProjectID++
	if _, _, err := recordQuestionCheck(r, supplementalRaw(r.ledger.All()[0].Key, "exclude", "4", "supports")); err == nil {
		t.Fatal("cross-project observation accepted")
	}
}
