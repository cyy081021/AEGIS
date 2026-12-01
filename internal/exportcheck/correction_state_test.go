package exportcheck

import (
	"encoding/json"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func reservedCorrectionRun() run {
	r := run{id: 17, revision: 4, plan: Plan{MaxCalls: 5}}
	r.ConversationID, r.ConversationRevision, r.CurrentSnapshot = 12, 2, 6
	r.Invocations = []Round{{ID: 22, ConversationID: 12, Snapshot: 6, State: "invalid_output"}}
	r.Correction = &CorrectionRecord{SourceInvocation: 22, ConversationID: 12, SourceSnapshot: 6,
		SourceSHA256: workflow.SHA256("original"), Reserved: true, Outcome: "reserved",
		Request:       &coreb.AppendRequest{RequestKey: r.key("round", 2), Revision: 2, Content: "frozen feedback", ContextSnapshotID: 6},
		RequestSHA256: workflow.SHA256("frozen feedback")}
	return r
}

func TestCorrectionRequestSurvivesCheckpointRoundTrip(t *testing.T) {
	r := reservedCorrectionRun()
	original, _ := json.Marshal(r.Correction.Request)
	raw, err := json.Marshal(r.checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	var restored checkpoint
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	r.checkpoint = restored
	q, err := r.correctionRequest()
	if err != nil {
		t.Fatal(err)
	}
	replayed, _ := json.Marshal(q)
	if string(replayed) != string(original) {
		t.Fatal("restart changed Append arguments")
	}
	r.ConversationID++
	if _, err := r.correctionRequest(); err == nil {
		t.Fatal("request was accepted in another conversation")
	}
}

func TestCorrectionRejectsChangedRequestAndUnboundReservation(t *testing.T) {
	for _, mutate := range []func(*run){
		func(r *run) { r.Correction.Request.Content += "changed" },
		func(r *run) { r.CurrentSnapshot++ },
		func(r *run) { r.Correction.Delegation = 1 },
		func(r *run) { r.Correction.Request = nil },
	} {
		r := reservedCorrectionRun()
		mutate(&r)
		if _, err := r.correctionRequest(); err == nil {
			t.Fatal("changed or unbound request was accepted")
		}
	}
}

func TestCorrectionOutcomeWaitsForApplicationDecision(t *testing.T) {
	for _, tc := range []struct{ state, want string }{
		{"awaiting_model", "sent"}, {"pending_work", "accepted"},
		{"blocked", "rejected"}, {"budget_exhausted", "rejected"}, {"unknown", "unknown"},
	} {
		r := reservedCorrectionRun()
		r.Correction.NewInvocation, r.Correction.InvocationState, r.Correction.Outcome = 23, "succeeded", "sent"
		r.Invocations = append(r.Invocations, Round{ID: 23, State: "decided"})
		r.settleCorrection(tc.state, "test")
		if r.Correction.Outcome != tc.want {
			t.Fatalf("%s outcome=%s want %s", tc.state, r.Correction.Outcome, tc.want)
		}
	}
}

func TestWorkerReturnDoesNotCarryPendingCorrectionToParent(t *testing.T) {
	r := reservedCorrectionRun()
	r.Correction.Delegation = 1
	r.CorrectionNotice = "worker-only"
	r.Delegations = []Delegation{{Ordinal: 1, State: "active", ParentConversationID: 3, ParentRevision: 7}}
	if err := r.returnDelegation("budget_exhausted", "", 0, nil); err != nil {
		t.Fatal(err)
	}
	if r.pendingCorrection() || r.CorrectionNotice != "" || r.Correction.Outcome != "not_sent" || r.ConversationID != 3 {
		t.Fatal("worker correction escaped to parent")
	}
}

func TestCorrectionUsesOriginalCallBudget(t *testing.T) {
	r := reservedCorrectionRun()
	r.plan.MaxCalls = 1
	if r.correctionBudgetAvailable() {
		t.Fatal("an exhausted call budget allowed correction")
	}
}

func TestCorrectionAdmissionProbeRejectsSubstantiveFailures(t *testing.T) {
	for _, mode := range []string{"open", "closed", "unknown-evidence", "undeclared-check", "duplicate-proposal"} {
		t.Run(mode, func(t *testing.T) {
			r := runWithObservations()
			q, ledger, err := admitQuestion(r, proposalStep(t, "obs:11"))
			if err != nil {
				t.Fatal(err)
			}
			r.ledger = ledger
			probe := agentruntime.ResearchStepValue{Kind: agentruntime.StepCheck,
				Check: &agentruntime.ResearchCheckBlock{QuestionKey: q.Key, Check: "reproduce", Evidence: "obs:11", Outcome: "inconclusive"}}
			switch mode {
			case "closed":
				if _, err := ledger.Close(q.Key, question.Unresolved, "fixture"); err != nil {
					t.Fatal(err)
				}
			case "unknown-evidence":
				probe.Check.Evidence = "obs:999"
			case "undeclared-check":
				probe.Check.Check = "scope"
			case "duplicate-proposal":
				probe.Kind = agentruntime.StepPropose
				probe.Proposal = &agentruntime.ResearchProposalBlock{Statement: q.Statement, RaisedBy: "obs:11", Checks: []string{"reproduce"}}
			}
			if got := correctionAdmissionProbe(r, probe); got != (mode == "open") {
				t.Fatalf("admission probe eligible=%v for %s", got, mode)
			}
		})
	}
}
