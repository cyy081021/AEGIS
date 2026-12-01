package research

import (
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestValidateAgentFindingInput(t *testing.T) {
	links := []AgentFindingEvidence{{ObservationID: 4, ObservationVersion: 2, LinkID: 9}}
	got, err := validateAgentFindingInput([]byte(`{"severity":"high","severity_basis":"reproducible","impact":"unauthorized read","conditions":["authenticated"],"reproduction":["request A"],"remediation":"check authorization","evidence":[{"kind":"observation","id":4,"version":2}]}`), "Authorization bypass", links)
	if err != nil {
		t.Fatalf("valid assessment rejected: %v", err)
	}
	if len(got) != 64 {
		t.Fatalf("assessment hash length = %d, want 64", len(got))
	}
	key := agentFindingNodeKey(3, "alice", 7, 11)
	if !strings.HasPrefix(key, "agent-finding/") || len(strings.TrimPrefix(key, "agent-finding/")) != 64 || strings.Contains(key, "/7/") || strings.Contains(key, "/11/") || strings.Contains(key, "alice") {
		t.Fatal("node key must not reveal run, invocation or actor identifiers")
	}
}

func TestValidateAgentFindingRejectsInvalidInputs(t *testing.T) {
	validJSON := []byte(`{"severity":"medium","impact":"limited","remediation":"patch"}`)
	validLinks := []AgentFindingEvidence{{ObservationID: 4, ObservationVersion: 1, LinkID: 9}}
	tests := []struct {
		name  string
		body  []byte
		title string
		links []AgentFindingEvidence
	}{
		{name: "malformed JSON", body: []byte(`{"severity":`), title: "Finding", links: validLinks},
		{name: "non-object JSON", body: []byte(`[1]`), title: "Finding", links: validLinks},
		{name: "private invocation field", body: []byte(`{"severity":"medium","invocation_id":12}`), title: "Finding", links: validLinks},
		{name: "nested private conversation field", body: []byte(`{"evidence":[{"conversationId":8}]}`), title: "Finding", links: validLinks},
		{name: "empty links", body: validJSON, title: "Finding", links: nil},
		{name: "duplicate link relation", body: validJSON, title: "Finding", links: []AgentFindingEvidence{{ObservationID: 4, ObservationVersion: 1, LinkID: 9}, {ObservationID: 4, ObservationVersion: 1, LinkID: 9}}},
		{name: "link has no observation", body: validJSON, title: "Finding", links: []AgentFindingEvidence{{ObservationVersion: 1, LinkID: 9}}},
		{name: "empty title", body: validJSON, title: " ", links: validLinks},
		{name: "title exceeds graph label limit", body: validJSON, title: strings.Repeat("x", 1001), links: validLinks},
		{name: "oversized assessment", body: []byte(`{"x":"` + strings.Repeat("x", agentFindingAssessmentMaxBytes) + `"}`), title: "Finding", links: validLinks},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := validateAgentFindingInput(tt.body, tt.title, tt.links); !errors.Is(err, platform.ErrInvalid) {
				t.Fatalf("error = %v, want platform.ErrInvalid", err)
			}
		})
	}
}
