package agentruntime

import (
	"encoding/json"
	"strings"
	"testing"
)

func proposalJSON(t *testing.T, fields map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func validProposal(t *testing.T) map[string]any {
	return map[string]any{
		"schema_version": 1,
		"statement":      "the second identity reads a document that belongs to the first",
		"lenses":         []string{"coverage", "structure"},
		"raised_by":      "obs:matrix-run-1",
		"checks":         []string{"reproduce", "exclude"},
		"rationale":      "byte-identical responses under different credentials",
	}
}

func TestQuestionProposalIsARegisteredContract(t *testing.T) {
	pin, schema, ok := ResultContract(QuestionProposal)
	if !ok {
		t.Fatalf("the proposal contract is not registered")
	}
	if pin.Key != QuestionProposal || pin.Version != 1 || len(schema) == 0 {
		t.Fatalf("unexpected pin: %+v", pin)
	}
	if !strings.Contains(QuestionProposal, "question") {
		t.Fatalf("unexpected contract key: %s", QuestionProposal)
	}
}

func TestQuestionProposalAcceptsAWellFormedStep(t *testing.T) {
	raw := proposalJSON(t, validProposal(t))
	step, err := ValidateQuestionProposalRaw(raw)
	if err != nil {
		t.Fatalf("a well-formed proposal must be accepted: %v", err)
	}
	if step.RaisedBy != "obs:matrix-run-1" || len(step.Checks) != 2 {
		t.Fatalf("fields were lost: %+v", step)
	}
}

func TestQuestionProposalRejectsMalformedSteps(t *testing.T) {
	cases := map[string]func(map[string]any){
		"wrong version":     func(m map[string]any) { m["schema_version"] = 2 },
		"blank statement":   func(m map[string]any) { m["statement"] = "   " },
		"missing raised_by": func(m map[string]any) { delete(m, "raised_by") },
		"no checks":         func(m map[string]any) { m["checks"] = []string{} },
		"unknown check":     func(m map[string]any) { m["checks"] = []string{"vibes"} },
		"repeated check":    func(m map[string]any) { m["checks"] = []string{"reproduce", "reproduce"} },
		"too many checks": func(m map[string]any) {
			m["checks"] = []string{"reproduce", "attribute", "exclude", "mechanism", "replay", "reproduce"}
		},
		"too many lenses":    func(m map[string]any) { m["lenses"] = []string{"a", "b", "c", "d"} },
		"unknown field":      func(m map[string]any) { m["confidence"] = 0.9 },
		"statement too long": func(m map[string]any) { m["statement"] = strings.Repeat("长", proposalStatementLimit+1) },
		"rationale too long": func(m map[string]any) { m["rationale"] = strings.Repeat("x", proposalRationaleLimit+1) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			fields := validProposal(t)
			mutate(fields)
			if _, err := ValidateQuestionProposalRaw(proposalJSON(t, fields)); err == nil {
				t.Fatalf("the step must be rejected")
			}
		})
	}
}

// The contract fixes shape only: a proposal may name an observation the platform
// has never seen, and this layer must not pretend to know better. The ledger is
// what refuses invented provenance.
func TestQuestionProposalDoesNotJudgeProvenance(t *testing.T) {
	fields := validProposal(t)
	fields["raised_by"] = "obs:no-such-observation"
	if _, err := ValidateQuestionProposalRaw(proposalJSON(t, fields)); err != nil {
		t.Fatalf("shape validation must not judge provenance: %v", err)
	}
}

func TestQuestionProposalRejectsOversizedPayload(t *testing.T) {
	fields := validProposal(t)
	fields["rationale"] = strings.Repeat("x", proposalPayloadBytes)
	if _, err := DecodeQuestionProposal(proposalJSON(t, fields)); err == nil {
		t.Fatalf("an oversized payload must be refused")
	}
}

// "Nothing here is worth asking" must be expressible, or the only way to say it is
// a malformed reply that looks like a model error.
func TestQuestionProposalAcceptsAnExplicitDecline(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"schema_version": 1, "decline": true})
	step, err := ValidateQuestionProposalRaw(raw)
	if err != nil {
		t.Fatalf("a decline must be accepted: %v", err)
	}
	if !step.Decline {
		t.Fatalf("the decline flag was lost")
	}
	mixed, _ := json.Marshal(map[string]any{
		"schema_version": 1, "decline": true, "statement": "something",
	})
	if _, err := ValidateQuestionProposalRaw(mixed); err == nil {
		t.Fatalf("a decline that also asks something must be refused")
	}
}
