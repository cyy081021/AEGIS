package exportcheck

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func controlInputsTestPlan() Plan {
	program := bind("program", 2)
	protocol := bind("protocol", 3)
	firstInput, secondInput := bind("test-input", 4), bind("test-input", 5)
	firstInput.SHA256 = strings.Repeat("b", 64)
	secondInput.SHA256 = strings.Repeat("c", 64)
	return Plan{
		ControlInputsContract: FixedControlInputsContract,
		DelegationContract:    SpecialistDelegationContract,
		ResultProfile:         agentruntime.ResearchStep,
		Tools: []ToolPlan{
			{Control: "transform_first", Tool: "fixed-exporter", Inputs: []workflow.ArtifactBinding{program, protocol, firstInput}},
			{Control: "transform_second", Tool: "fixed-exporter", Inputs: []workflow.ArtifactBinding{program, protocol, secondInput}},
		},
	}
}

func TestFixedControlInputsContractExposesExactPinnedMembers(t *testing.T) {
	plan := controlInputsTestPlan()
	if err := plan.validateControlInputs(); err != nil {
		t.Fatalf("valid opted-in plan rejected: %v", err)
	}
	briefs := plan.controlBriefs()
	if len(briefs) != 2 || briefs[0].Control != "transform_first" || briefs[1].Control != "transform_second" {
		t.Fatalf("unexpected controls: %+v", briefs)
	}
	if !reflect.DeepEqual(briefs[0].Inputs, plan.Tools[0].Inputs) || !reflect.DeepEqual(briefs[1].Inputs, plan.Tools[1].Inputs) {
		t.Fatalf("model-visible mappings differ from fixed plan bindings: %+v", briefs)
	}
	// The ordinary source's digest can match the pinned Artifact bytes without
	// pretending the Material and Artifact are the same object.
	var wire []struct {
		Control string                     `json:"control"`
		Roles   []string                   `json:"input_roles"`
		Inputs  []workflow.ArtifactBinding `json:"inputs"`
	}
	raw, err := json.Marshal(briefs)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire[0].Inputs) != 3 || wire[0].Inputs[2].ID != 4 || wire[0].Inputs[2].Version != 1 ||
		wire[0].Inputs[2].Role != "test-input" || wire[0].Inputs[2].SHA256 != strings.Repeat("b", 64) ||
		wire[1].Inputs[2].ID != 5 || wire[1].Inputs[2].SHA256 != strings.Repeat("c", 64) {
		t.Fatalf("wire brief lost pinned identity or mapped the wrong ordinary input: %+v", wire)
	}
	// A current Material citation can carry the bytes of a pinned Artifact copy.
	// The content digest matches, while kind and object identity stay distinct.
	deliveredMaterial := struct {
		Kind           string `json:"kind"`
		ID             string `json:"id"`
		OriginalSHA256 string `json:"original_sha256"`
	}{Kind: "material", ID: "99", OriginalSHA256: wire[0].Inputs[2].SHA256}
	if deliveredMaterial.OriginalSHA256 != wire[0].Inputs[2].SHA256 || deliveredMaterial.Kind == wire[0].Inputs[2].Kind {
		t.Fatalf("test did not model a distinct Material copy of the pinned Artifact: %+v %+v", deliveredMaterial, wire[0].Inputs[2])
	}
}

func TestFixedControlInputsContractRespectsWorkerControlSubset(t *testing.T) {
	plan := controlInputsTestPlan()
	plan.Specialists = []SpecialistPlan{{Name: "worker", Controls: []string{"transform_second"}}}
	r := run{plan: plan, checkpoint: checkpoint{Delegations: []Delegation{{State: "active", Specialist: "worker"}}}}
	visible := r.visibleControls()
	if len(visible) != 1 || visible[0].Control != "transform_second" ||
		!reflect.DeepEqual(visible[0].Inputs, plan.Tools[1].Inputs) {
		t.Fatalf("worker did not receive only its bound control subset: %+v", visible)
	}
}

func TestFixedControlInputsContractIsOptInAndVersionBound(t *testing.T) {
	legacy := controlInputsTestPlan()
	legacy.ControlInputsContract = ""
	briefs := legacy.controlBriefs()
	raw, err := json.Marshal(briefs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"inputs"`) || !strings.Contains(string(raw), `"input_roles"`) {
		t.Fatalf("legacy brief shape changed: %s", raw)
	}
	if got := controlInputsGuidance(run{plan: legacy}); got != "" {
		t.Fatalf("legacy run received new guidance: %q", got)
	}

	for _, plan := range []Plan{
		func() Plan {
			p := controlInputsTestPlan()
			p.ControlInputsContract = "fixed-control-inputs@2"
			return p
		}(),
		func() Plan { p := controlInputsTestPlan(); p.DelegationContract = ""; return p }(),
		func() Plan { p := controlInputsTestPlan(); p.ResultProfile = agentruntime.RedTeamAction; return p }(),
	} {
		if err := plan.validateControlInputs(); !errors.Is(err, platform.ErrInvalid) {
			t.Fatalf("unsupported contract context accepted: %+v err=%v", plan, err)
		}
	}
	if got := controlInputsGuidance(run{plan: controlInputsTestPlan(), checkpoint: checkpoint{ConversationID: 11}}); got != "" {
		t.Fatalf("continuation repeated first-turn binding guidance: %q", got)
	}
}

func TestFixedControlInputsGuidanceUsesGenericArtifactIdentity(t *testing.T) {
	got := controlInputsGuidance(run{plan: controlInputsTestPlan()})
	for _, want := range []string{"kind", "id", "version", "inputs.sha256", "original_sha256", "not identical object identity", "additional authorization", "partial excerpt", "full artifact content", "fixed inputs", "cannot be swapped"} {
		if !strings.Contains(got, want) {
			t.Fatalf("generic binding guidance missing %q: %s", want, got)
		}
	}
	for _, forbidden := range []string{"alpha", "beta", "staff_note", "public_only"} {
		if strings.Contains(strings.ToLower(got), forbidden) {
			t.Fatalf("guidance hard-codes a sample or control meaning: %s", got)
		}
	}
}
