package agentruntime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDiagnoseResearchStepCoversCommonFailureModes(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		sources  int
		wantCode string
		wantFld  string
	}{
		{"action_at_root", `{"schema_version":1,"kind":"act","thought":"x","tool":"read_source","arguments":{}}`, 3, "action_fields_at_root", "action"},
		{"nested_finish", `{"schema_version":1,"kind":"finish","thought":"x","finish":{"summary":"done"}}`, 3, "nested_finish_object", "summary"},
		{"propose_key", `{"schema_version":1,"kind":"propose","thought":"x","propose":{"statement":"s","raised_by":"obs:1","checks":["mechanism"]}}`, 3, "propose_instead_of_proposal", "proposal"},
		{"unknown_field", `{"schema_version":1,"kind":"finish","thought":"x","summary":"ok","confidence":0.9}`, 3, "unknown_field", "confidence"},
		{"dup_citation", `{"schema_version":1,"kind":"finish","thought":"x","summary":"ok","citations":[1,1]}`, 3, "citation_duplicate", "citations"},
		{"excess_citation", `{"schema_version":1,"kind":"finish","thought":"x","summary":"ok","citations":[5]}`, 3, "citation_out_of_range", "citations"},
		{"multi_payload", `{"schema_version":1,"kind":"act","thought":"x","action":{"tool":"read_source","arguments":{}},"summary":"extra"}`, 3, "multiple_payloads", "action"},
		{"bad_kind", `{"schema_version":1,"kind":"delegate","thought":"x"}`, 3, "enum_invalid", "kind"},
		{"dup_json_key", `{"schema_version":1,"kind":"finish","kind":"finish","thought":"x","summary":"ok"}`, 3, "duplicate_json_key", "public_content"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DiagnoseResearchStep(json.RawMessage(tc.raw), tc.sources)
			if got == nil {
				t.Fatalf("expected diagnosis for %s, got nil", tc.name)
			}
			if got.Code != tc.wantCode || got.Field != tc.wantFld {
				t.Fatalf("got code=%q field=%q, want code=%q field=%q (err=%s)", got.Code, got.Field, tc.wantCode, tc.wantFld, got.Error())
			}
		})
	}
	valid := `{"schema_version":1,"kind":"finish","thought":"done","summary":"ok","citations":[1]}`
	if got := DiagnoseResearchStep(json.RawMessage(valid), 3); got != nil {
		t.Fatalf("expected nil diagnosis for valid step, got %+v", got)
	}
	fenced := "```json\n{\"schema_version\":1,\"kind\":\"finish\",\"thought\":\"done\",\"summary\":\"ok\"}\n```"
	if got := DiagnoseResearchStep(json.RawMessage(fenced), 3); got == nil || got.Code != "malformed_json" || got.Actual != "markdown_code_fence" {
		t.Fatalf("expected markdown_code_fence diagnosis, got %+v", got)
	}
}

func TestValidateContractResultAllowsResearchStepAbove20KB(t *testing.T) {
	pin, _, ok := ResultContract(ResearchStep)
	if !ok {
		t.Fatal("missing research-step contract")
	}
	// Construct a valid research-step@1 action payload > 20 KiB and < 64 KiB.
	bigArg := strings.Repeat("a", 22000)
	raw := `{"schema_version":1,"kind":"act","thought":"large args","action":{"tool":"read_source","arguments":{"note":"` + bigArg + `"}}}`
	if _, err := validateContractResult(pin, raw, 2); err != nil {
		t.Fatalf("expected >20KB research-step within 64KB limit to pass, got %v", err)
	}
}

func TestResearchStepBlackboardNoteSidecarValidationAndWireSchema(t *testing.T) {
	validAct := `{"schema_version":1,"kind":"act","thought":"fan out","action":{"tool":"delegate_parallel","arguments":{"tasks":[]}},"blackboard_note":{"active_focus":"Audit REST auth","kind":"handoff","surface_key":"endpoint:GET /wp-json/acme/v1","note":"Check case-insensitive bypass."}}`
	step, err := ValidateResearchStepRaw(json.RawMessage(validAct))
	if err != nil || step.BlackboardNote == nil || step.BlackboardNote.Kind != "handoff" || step.BlackboardNote.ActiveFocus != "Audit REST auth" {
		t.Fatalf("expected valid act with blackboard_note sidecar, got step=%+v err=%v", step, err)
	}
	if diag := DiagnoseResearchStep(json.RawMessage(validAct), 2); diag != nil {
		t.Fatalf("expected nil diag for valid sidecar, got %+v", diag)
	}

	validFinish := `{"schema_version":1,"kind":"finish","thought":"done","summary":"verified","citations":[1],"blackboard_note":{"note":"Left clue for coordinator"}}`
	if _, err := ValidateResearchStepRaw(json.RawMessage(validFinish)); err != nil {
		t.Fatalf("expected valid finish with blackboard_note sidecar, got %v", err)
	}

	badCases := []struct {
		name     string
		raw      string
		wantCode string
		wantFld  string
	}{
		{"empty_note", `{"schema_version":1,"kind":"finish","thought":"done","summary":"ok","blackboard_note":{}}`, "blackboard_note_empty", "blackboard_note"},
		{"bad_kind", `{"schema_version":1,"kind":"finish","thought":"done","summary":"ok","blackboard_note":{"kind":"idea","note":"x"}}`, "enum_invalid", "blackboard_note.kind"},
		{"note_too_long", `{"schema_version":1,"kind":"finish","thought":"done","summary":"ok","blackboard_note":{"note":"` + strings.Repeat("x", 1201) + `"}}`, "blackboard_note_too_long", "blackboard_note.note"},
		{"focus_too_long", `{"schema_version":1,"kind":"finish","thought":"done","summary":"ok","blackboard_note":{"active_focus":"` + strings.Repeat("f", 401) + `"}}`, "blackboard_focus_too_long", "blackboard_note.active_focus"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateResearchStepRaw(json.RawMessage(tc.raw)); err == nil {
				t.Fatalf("expected rejection for %s", tc.name)
			}
			diag := DiagnoseResearchStep(json.RawMessage(tc.raw), 2)
			if diag == nil || diag.Code != tc.wantCode || diag.Field != tc.wantFld {
				t.Fatalf("got diag=%+v, want code=%q field=%q", diag, tc.wantCode, tc.wantFld)
			}
		})
	}

	// Frozen research_step_v1.schema.json must remain byte-immutable while
	// validateContractResult accepts optional blackboard_note sidecars.
	pin, frozenSchema, ok := ResultContract(ResearchStep)
	if !ok {
		t.Fatal("missing research-step contract")
	}
	if strings.Contains(string(frozenSchema), "blackboard_note") {
		t.Fatal("frozen research_step_v1.schema.json must remain byte-immutable")
	}
	if _, err := validateContractResult(pin, validAct, 2); err != nil {
		t.Fatalf("validateContractResult rejected valid act with blackboard_note sidecar: %v", err)
	}
}
