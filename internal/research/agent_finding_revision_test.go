package research

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentFindingRevisionDecisionKeyIsOpaqueAndStable(t *testing.T) {
	previous := AgentFindingRecord{FindingID: 17, ConclusionID: 23, ConclusionVersion: 2, FindingRevision: 2}
	first := agentFindingRevisionDecisionKey(3, "editor-alice", 41, 43, 5, 1, previous, 7)
	if len(first) != 64 || strings.Contains(first, "editor-alice") || strings.Contains(first, "/") {
		t.Fatalf("decision key exposes private identity: %q", first)
	}
	if again := agentFindingRevisionDecisionKey(3, "editor-alice", 41, 43, 5, 1, previous, 7); again != first {
		t.Fatal("same revision request did not produce a stable decision key")
	}
	if changed := agentFindingRevisionDecisionKey(3, "editor-alice", 41, 44, 5, 1, previous, 7); changed == first {
		t.Fatal("different Invocation reused a revision decision key")
	}
	previous.ConclusionVersion++
	if changed := agentFindingRevisionDecisionKey(3, "editor-alice", 41, 43, 5, 1, previous, 8); changed != first {
		t.Fatal("changing arguments to the same Invocation bypassed its replay identity")
	}
}

func TestAgentFindingRevisionDocumentPinsDecisionWithoutPrivateIDs(t *testing.T) {
	decision := agentFindingDecision{
		Key: strings.Repeat("a", 64), FindingID: 17, PreviousFindingRevision: 2,
		ExpectedRevision: 7, EvidenceSetVersion: 4,
	}
	got, err := agentFindingRevisionDocument([]byte(`{"title":"updated assessment","impact":"narrowed"}`), decision)
	if err != nil {
		t.Fatalf("build revision document: %v", err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(got, &document); err != nil {
		t.Fatalf("invalid revision document: %v", err)
	}
	var stored agentFindingDecision
	if err := json.Unmarshal(document["agent_decision"], &stored); err != nil {
		t.Fatalf("missing decision metadata: %v", err)
	}
	if stored != decision {
		t.Fatalf("decision metadata = %#v, want %#v", stored, decision)
	}
	if bytes := string(got); strings.Contains(bytes, "invocation_id") || strings.Contains(bytes, "conversation_id") ||
		strings.Contains(bytes, "\"run_id\"") {
		t.Fatalf("public assessment contains a private execution identity: %s", bytes)
	}
	if _, err := agentFindingRevisionDocument([]byte(`{"agent_decision":{"decision_key":"forged"}}`), decision); err == nil {
		t.Fatal("caller-supplied reserved revision metadata was accepted")
	}
}

func TestAgentFindingRecordFindingRevisionIsAdditive(t *testing.T) {
	raw, err := json.Marshal(AgentFindingRecord{FindingID: 1, ConclusionID: 2, ConclusionVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "finding_revision") {
		t.Fatalf("zero historical field should remain omitted: %s", raw)
	}
	raw, err = json.Marshal(AgentFindingRecord{FindingID: 1, ConclusionID: 2, ConclusionVersion: 1, FindingRevision: 1})
	if err != nil {
		t.Fatal(err)
	}
	var decoded AgentFindingRecord
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.FindingRevision != 1 {
		t.Fatalf("finding_revision = %d, want 1", decoded.FindingRevision)
	}
}
