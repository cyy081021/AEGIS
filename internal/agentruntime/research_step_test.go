package agentruntime

import (
	"encoding/json"
	"strings"
	"testing"
)

func stepBody(t *testing.T, fields map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func TestResearchStepIsARegisteredContract(t *testing.T) {
	pin, schema, ok := ResultContract(ResearchStep)
	if !ok || pin.Key != ResearchStep || pin.Version != 1 || len(schema) == 0 {
		t.Fatalf("the research step contract is not registered: %+v", pin)
	}
}

func TestFinishCitationDiagnosticDoesNotChangeAdmission(t *testing.T) {
	pin, _, _ := ResultContract(ResearchStep)
	raw := stepBody(t, map[string]any{
		"schema_version": 1, "kind": StepFinish, "thought": "done",
		"summary": "Reply", "citations": []int{3, 4, 5, 7},
	})
	step, err := ValidateResearchStepRaw(raw)
	if err != nil {
		t.Fatal(err)
	}
	for count, want := range map[int]int{1: 3, 4: 5, 5: 7, 7: 0} {
		if got := step.FirstExcessCitation(count); got != want {
			t.Errorf("%d sources, first excess %d, want %d", count, got, want)
		}
		_, err := validateContractResult(pin, string(raw), count)
		if (err == nil) != (want == 0) {
			t.Errorf("%d sources, unexpected validation result %v", count, err)
		}
		if _, ok := DiagnoseResearchStepCorrection(raw, count); ok {
			t.Fatal("the range diagnostic must not enable automatic correction")
		}
	}
}

// Each kind carries exactly the payload it needs. A round that sends two payloads
// is ambiguous about what it wants and must be refused.
func TestResearchStepAcceptsEachKind(t *testing.T) {
	cases := map[string]map[string]any{
		"propose": {
			"kind": "propose",
			"proposal": map[string]any{
				"statement": "the second identity reads the first document",
				"raised_by": "obs:11",
				"checks":    []string{"reproduce", "exclude"},
			},
		},
		"check": {
			"kind": "check",
			"check": map[string]any{
				"question_key": "q-1", "check": "exclude",
				"evidence": "obs:12", "outcome": "supports", "basis": "anonymous is refused",
			},
		},
		"act": {
			"kind":   "act",
			"action": map[string]any{"tool": "read_idp_audit", "arguments": map[string]any{}},
		},
		"finish": {"kind": "finish", "summary": "supported: x; unknown: y"},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			body["schema_version"] = 1
			body["thought"] = "a short reason"
			if _, err := ValidateResearchStepRaw(stepBody(t, body)); err != nil {
				t.Fatalf("kind %q must be accepted: %v", name, err)
			}
		})
	}
}

func TestResearchStepRejectsMixedPayloads(t *testing.T) {
	body := map[string]any{
		"schema_version": 1,
		"kind":           "propose",
		"thought":        "reason",
		"proposal": map[string]any{
			"statement": "s", "raised_by": "obs:1", "checks": []string{"reproduce"},
		},
		"action": map[string]any{"tool": "read_vpn_log"},
	}
	if _, err := ValidateResearchStepRaw(stepBody(t, body)); err == nil {
		t.Fatalf("a round with two payloads must be refused")
	}
	empty := map[string]any{"schema_version": 1, "kind": "propose", "thought": "reason"}
	if _, err := ValidateResearchStepRaw(stepBody(t, empty)); err == nil {
		t.Fatalf("a propose round without a proposal must be refused")
	}
}

func TestResearchStepRejectsMalformedBlocks(t *testing.T) {
	cases := map[string]func(map[string]any){
		"unknown kind":    func(m map[string]any) { m["kind"] = "think" },
		"blank thought":   func(m map[string]any) { m["thought"] = "  " },
		"no checks":       func(m map[string]any) { m["proposal"].(map[string]any)["checks"] = []string{} },
		"unknown check":   func(m map[string]any) { m["proposal"].(map[string]any)["checks"] = []string{"vibes"} },
		"no basis":        func(m map[string]any) { delete(m["check"].(map[string]any), "basis") },
		"unknown outcome": func(m map[string]any) { m["check"].(map[string]any)["outcome"] = "answered" },
		"bad tool name":   func(m map[string]any) { m["action"].(map[string]any)["tool"] = "Read Material" },
		"summary overrun": func(m map[string]any) { m["summary"] = strings.Repeat("x", stepSummaryLimit+1) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{
				"schema_version": 1,
				"kind":           "propose",
				"thought":        "reason",
				"proposal": map[string]any{
					"statement": "s", "raised_by": "obs:1", "checks": []string{"reproduce"},
				},
			}
			switch name {
			case "unknown outcome", "no basis":
				body["kind"] = "check"
				body["check"] = map[string]any{
					"question_key": "q-1", "check": "exclude", "evidence": "obs:1",
					"outcome": "supports", "basis": "because",
				}
				delete(body, "proposal")
			case "bad tool name":
				body["kind"] = "act"
				body["action"] = map[string]any{"tool": "read_vpn_log"}
				delete(body, "proposal")
			}
			body["summary"] = "ok"
			mutate(body)
			if _, err := ValidateResearchStepRaw(stepBody(t, body)); err == nil {
				t.Fatalf("the round must be refused")
			}
		})
	}
}

// The contract never judges provenance or the menu; the run does that.
func TestResearchStepDoesNotJudgeProvenanceOrMenu(t *testing.T) {
	body := map[string]any{
		"schema_version": 1,
		"kind":           "act",
		"thought":        "reason",
		"action":         map[string]any{"tool": "read_material_nobody_declared"},
	}
	if _, err := ValidateResearchStepRaw(stepBody(t, body)); err != nil {
		t.Fatalf("an undeclared tool is a run-level refusal, not a shape refusal: %v", err)
	}
}
