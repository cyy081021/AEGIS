package agentruntime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExportFieldCheckRequiresScopedEvidence(t *testing.T) {
	pin, _, ok := ResultContract(ExportFieldCheck)
	if !ok {
		t.Fatal("export field check missing from registry")
	}
	empty := `{"schema_version":1,"judgment":"insufficient","hypothesis":"The requested output is unknown.","observations":[],"conditions":["r4 only"],"unresolved":["Need the r4 record for sample 08."],"recommendation":{"action":"request_evidence","rationale":"Find the requested record.","source_indices":[]}}`
	normal := `{"schema_version":1,"judgment":"observed_conformance","hypothesis":"The normal input meets the field constraint.","observations":[{"text":"The normal observation retains the ID and count.","source_indices":[2]}],"conditions":["fixed normal input"],"unresolved":["The negative control is pending."],"recommendation":{"action":"missing_public_id_input","rationale":"Check whether missing input is rejected.","source_indices":[2]}}`
	cases := []struct {
		body string
		n    int
		pass bool
	}{
		{empty, 0, true},
		{normal, 2, true},
		{normal, 1, false},
		{normal, 0, false},
		{normal[:len(normal)-1] + `,"command":"run arbitrary command"}`, 2, false},
	}
	for i, tc := range cases {
		draft, err := validateContractResult(pin, tc.body, tc.n)
		if (err == nil) != tc.pass || (tc.pass && string(draft) != tc.body) {
			t.Errorf("case %d: draft=%s, err=%v", i, draft, err)
		}
	}
	if _, err := (&localModel{model: "fixture"}).PrepareContract(json.RawMessage(`[]`), pin, 700, 1, 0); err != nil {
		t.Fatalf("empty source grammar: %v", err)
	}
}

func TestCounterComparisonActionProfile(t *testing.T) {
	const result = `{"schema_version":1,"judgment":"pending","hypothesis":"Counting preserves frequency.","observations":[],"conditions":[],"unresolved":[],"recommendation":{"action":"inspect_structure","rationale":"Verify the declared format.","source_indices":[1]}}`
	counter, _, ok := ResultContract(CounterComparison)
	if !ok || !CloudResult(CounterComparison) {
		t.Fatal("counter result missing from Provider contract")
	}
	exporter, _, _ := ResultContract(ExportFieldCheck)
	if _, err := validateContractResult(counter, result, 1); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pin ContractPin
		raw string
	}{
		{exporter, result},
		{counter, strings.Replace(result, "inspect_structure", "normal_input", 1)},
		{counter, strings.Replace(result, `"source_indices":[1]`, `"source_indices":[2]`, 1)},
		{counter, strings.Replace(result, `"action":"inspect_structure"`, `"action":"inspect_structure","path":"/tmp/other"`, 1)},
	} {
		if _, err := validateContractResult(tc.pin, tc.raw, 1); err == nil {
			t.Errorf("accepted out-of-scope action: %s", tc.raw)
		}
	}
}
