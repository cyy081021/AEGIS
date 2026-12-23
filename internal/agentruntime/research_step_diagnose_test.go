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
