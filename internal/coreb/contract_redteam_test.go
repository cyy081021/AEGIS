package coreb

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// A declared run needs a real task prompt: without one, the model receives the
// generic chat wording and the action space is never described.
func TestRedTeamActionProfileCarriesItsTask(t *testing.T) {
	snap := agentconfig.Snapshot{Profile: "redteam-action", Version: 1, System: "local system", Provider: "local"}
	contracts, task, err := v2ProfileAtVersion(snap, agentruntime.RedTeamAction, strictProtocol(), 4, 0)
	if err != nil {
		t.Fatalf("declared contract was rejected: %v", err)
	}
	if contracts.Result.Key != agentruntime.RedTeamAction {
		t.Fatalf("result pin does not name the declared contract: %+v", contracts.Result)
	}
	for _, want := range []string{"redteam-action", "available_controls", "arguments"} {
		if !strings.Contains(task, want) {
			t.Fatalf("task text is missing %q: %s", want, task)
		}
	}
	if strings.Contains(task, "one short factual sentence") {
		t.Fatalf("declared run fell back to the generic chat task: %s", task)
	}
}

// The proposal step must describe the contract it expects, not fall back to the
// generic chat wording: a model that is never told about raised_by cannot use it.
func TestQuestionProposalProfileCarriesItsTask(t *testing.T) {
	snap := agentconfig.Snapshot{Profile: "question-proposal", Version: 1, System: "local system", Provider: "local"}
	contracts, task, err := v2ProfileAtVersion(snap, agentruntime.QuestionProposal, strictProtocol(), 4, 0)
	if err != nil {
		t.Fatalf("the proposal contract was rejected: %v", err)
	}
	if contracts.Result.Key != agentruntime.QuestionProposal {
		t.Fatalf("result pin does not name the proposal contract: %+v", contracts.Result)
	}
	for _, want := range []string{"question-proposal", "raised_by", "checks", "capability gap"} {
		if !strings.Contains(task, want) {
			t.Fatalf("task text is missing %q: %s", want, task)
		}
	}
	if strings.Contains(task, "one short factual sentence") {
		t.Fatalf("the proposal profile fell back to the generic chat task: %s", task)
	}
}

// The fixed profiles must keep their own wording.
func TestFixedProfilesKeepTheirTask(t *testing.T) {
	snap := agentconfig.Snapshot{Profile: "counter-comparison", Version: 1, System: "local system", Provider: "local"}
	_, task, err := v2ProfileAtVersion(snap, agentruntime.CounterComparison, strictProtocol(), 4, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(task, "counter-comparison draft") {
		t.Fatalf("counter task changed: %s", task)
	}
}

// A document-review run with no usable source must answer with one of exactly two
// sentences the validator accepts. The prompt has to name them verbatim: a model
// that copies a garbled sentence is rejected, and that failure looks like a bad
// model rather than a broken prompt.
func TestDocumentReviewPromptNamesAcceptedSummaries(t *testing.T) {
	snap := agentconfig.Snapshot{Profile: "document-review", Version: 1, System: "local system", Provider: "local"}
	_, task, err := v2ProfileAtVersion(snap, agentruntime.DocumentReview, strictProtocol(), 4, 0)
	if err != nil {
		t.Fatalf("document-review was rejected: %v", err)
	}
	for _, want := range []string{"The supplied sources do not establish an answer.", "现有资料不足以回答。"} {
		if !strings.Contains(task, want) {
			t.Fatalf("prompt does not name the accepted summary %q", want)
		}
	}
	for _, unwanted := range []string{"\ufffd", "闁", "锛"} {
		if strings.Contains(task, unwanted) {
			t.Fatalf("prompt contains a corrupted character %q", unwanted)
		}
	}
}
