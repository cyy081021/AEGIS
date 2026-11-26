package coreb

import (
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestRecoveryNeverReplaysDispatchedInvocation(t *testing.T) {
	if next, again := RecoverState("accepted"); next != "accepted" || !again {
		t.Fatalf("accepted: %q %v", next, again)
	}
	if next, again := RecoverState("running"); next != "unknown" || again {
		t.Fatalf("running: %q %v", next, again)
	}
	if next, again := RecoverState("succeeded"); next != "succeeded" || again {
		t.Fatalf("terminal: %q %v", next, again)
	}
}

func TestStructuredDraftCitationsAreUniqueAndBounded(t *testing.T) {
	valid := agentruntime.Draft{Summary: "grounded", Citations: []int{1, 2}}
	if !ValidDraft(valid, 2) {
		t.Fatal("valid citations rejected")
	}
	for _, d := range []agentruntime.Draft{{Summary: "x", Citations: []int{0}}, {Summary: "x", Citations: []int{1, 3}}, {Summary: "x", Citations: []int{1, 1}}, {Summary: "x"}} {
		if ValidDraft(d, 2) {
			t.Fatalf("invalid draft accepted: %#v", d)
		}
	}
}
