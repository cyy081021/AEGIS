package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// The HTTP layer decodes with DisallowUnknownFields, so the declared shape must
// survive exactly the payload a client sends.
func TestDeclaredPlanDecodesFromWire(t *testing.T) {
	body := `{
	  "request_key": "redteam-l1",
	  "purpose": "Assess the pinned synthetic counter program.",
	  "goal_id": 1, "goal_version": 1,
	  "manifest_id": 1, "manifest_version": 1,
	  "definition_id": 1, "definition_version": 1,
	  "initial_snapshot_id": 1,
	  "result_profile": "redteam-action",
	  "tools": [
	    {"control": "count_reference", "tool": "b-counter", "inputs": [
	      {"kind": "artifact", "role": "program", "id": "11", "version": 1, "sha256": "` + strings.Repeat("a", 64) + `"},
	      {"kind": "artifact", "role": "protocol", "id": "12", "version": 1, "sha256": "` + strings.Repeat("b", 64) + `"},
	      {"kind": "artifact", "role": "fixture-input", "id": "13", "version": 1, "sha256": "` + strings.Repeat("c", 64) + `"}
	    ]},
	    {"control": "inspect_structure", "tool": "b-elf-structure", "inputs": [
	      {"kind": "artifact", "role": "program", "id": "11", "version": 1, "sha256": "` + strings.Repeat("a", 64) + `"},
	      {"kind": "artifact", "role": "protocol", "id": "12", "version": 1, "sha256": "` + strings.Repeat("b", 64) + `"}
	    ]}
	  ],
	  "max_model_calls": 2, "max_executions": 2, "wall_seconds": 180
	}`
	var plan Plan
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		t.Fatalf("declared plan does not decode: %v", err)
	}
	if plan.resultProfile() != agentruntime.RedTeamAction {
		t.Fatalf("result profile was lost: %s", plan.resultProfile())
	}
	if err := validatePlan(plan); err != nil {
		t.Fatalf("declared plan is rejected by the plan gate: %v", err)
	}
}
