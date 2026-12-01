package agentruntime

import (
	"encoding/json"
	"strings"
	"testing"
)

func checkStep(t *testing.T, fields map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func validCheck(t *testing.T) map[string]any {
	return map[string]any{
		"schema_version": 1,
		"question_key":   "q-1",
		"check":          "exclude",
		"evidence":       "obs:12",
		"outcome":        "supports",
		"basis":          "anonymous access is refused",
	}
}

func TestQuestionCheckIsARegisteredContract(t *testing.T) {
	pin, schema, ok := ResultContract(QuestionCheck)
	if !ok || pin.Key != QuestionCheck || pin.Version != 1 || len(schema) == 0 {
		t.Fatalf("the check contract is not registered: %+v", pin)
	}
}

func TestQuestionCheckAcceptsAWellFormedReport(t *testing.T) {
	step, err := ValidateQuestionCheckRaw(checkStep(t, validCheck(t)))
	if err != nil {
		t.Fatalf("a well-formed report must be accepted: %v", err)
	}
	if step.Outcome != "supports" || step.Check != "exclude" {
		t.Fatalf("fields were lost: %+v", step)
	}
}

// An inconclusive verdict asserts nothing, so it needs no premise.
func TestQuestionCheckAcceptsInconclusiveWithoutBasis(t *testing.T) {
	fields := validCheck(t)
	fields["outcome"] = "inconclusive"
	delete(fields, "basis")
	if _, err := ValidateQuestionCheckRaw(checkStep(t, fields)); err != nil {
		t.Fatalf("an inconclusive verdict needs no basis: %v", err)
	}
}

func TestQuestionCheckRejectsMalformedReports(t *testing.T) {
	cases := map[string]func(map[string]any){
		"wrong version":          func(m map[string]any) { m["schema_version"] = 2 },
		"missing question":       func(m map[string]any) { delete(m, "question_key") },
		"unknown check":          func(m map[string]any) { m["check"] = "vibes" },
		"unknown outcome":        func(m map[string]any) { m["outcome"] = "probably" },
		"decisive without basis": func(m map[string]any) { delete(m, "basis") },
		"blank basis":            func(m map[string]any) { m["basis"] = "   " },
		"unknown field":          func(m map[string]any) { m["conclusion"] = "answered" },
		"key too long":           func(m map[string]any) { m["question_key"] = strings.Repeat("k", checkKeyLimit+1) },
		"basis too long":         func(m map[string]any) { m["basis"] = strings.Repeat("b", checkBasisLimit+1) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			fields := validCheck(t)
			mutate(fields)
			if _, err := ValidateQuestionCheckRaw(checkStep(t, fields)); err == nil {
				t.Fatalf("the report must be refused")
			}
		})
	}
}

// The model reports a verdict; it cannot name a conclusion of its own.
func TestQuestionCheckCannotDeclareAConclusion(t *testing.T) {
	fields := validCheck(t)
	fields["outcome"] = "answered"
	if _, err := ValidateQuestionCheckRaw(checkStep(t, fields)); err == nil {
		t.Fatalf("a model-declared conclusion must be refused")
	}
}
