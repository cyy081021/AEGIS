package exportcheck

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func bind(role string, id int64) workflow.ArtifactBinding {
	return workflow.ArtifactBinding{Kind: "artifact", Role: role, ID: id, Version: 1, SHA256: strings.Repeat("a", 64)}
}

func TestCounterRoundOffersOnlyUnusedBudgetedChoices(t *testing.T) {
	r := run{plan: Plan{
		Tool: r1fixture.ToolBCounter, Program: bind("program", 1), Protocol: bind("protocol", 2),
		Counter:  &CounterInputs{Reference: bind("fixture-input", 3), Boundary: bind("fixture-input", 4)},
		MaxCalls: 3, MaxExecutions: 2,
	}}
	check := func(want string) {
		t.Helper()
		msg, err := roundMessage(r)
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Controls []ControlBrief `json:"available_controls"`
		}
		_, raw, ok := strings.Cut(msg, "State and constraints: ")
		if !ok || json.Unmarshal([]byte(raw), &state) != nil || strings.Contains(raw, "verified_integrity_skill") {
			t.Fatalf("invalid counter decision context %s", msg)
		}
		var names []string
		for _, c := range state.Controls {
			if strings.HasPrefix(c.Control, "compare_") && (c.Tool != r1fixture.ToolBCounter || strings.Join(c.Roles, ",") != "program,protocol,fixture-input") {
				t.Fatalf("incorrect counter binding: %+v", c)
			}
			names = append(names, c.Control)
		}
		if strings.Join(names, ",") != want {
			t.Fatalf("available controls %v, want %q", names, want)
		}
	}
	check("inspect_structure,compare_reference,compare_boundary")
	r.Invocations = []Round{{ID: 1}}
	r.Actions = []Action{{Control: "compare_boundary", State: "observed"}}
	check("inspect_structure,compare_reference")
	r.plan.MaxCalls = 2
	check("")
	r.plan.MaxCalls, r.plan.MaxExecutions = 3, 1
	check("")
	r.plan.MaxExecutions = 2
	r.Actions[0].State = "admitted"
	check("inspect_structure,compare_reference")
}

// The two historic profiles must keep producing exactly the actions the
// recorded runs used, otherwise historical results stop being reproducible.
func TestLegacyControlsAreUnchanged(t *testing.T) {
	counter := Plan{
		Tool:     r1fixture.ToolBCounter,
		Program:  bind("program", 1),
		Protocol: bind("protocol", 2),
		Counter:  &CounterInputs{Reference: bind("fixture-input", 3), Boundary: bind("fixture-input", 4)},
	}
	names := []string{}
	for _, control := range counter.controls() {
		names = append(names, control.name)
	}
	if strings.Join(names, ",") != "inspect_structure,compare_reference,compare_boundary" {
		t.Fatalf("counter actions changed: %v", names)
	}
	if counter.resultProfile() != agentruntime.CounterComparison {
		t.Fatalf("counter profile changed: %s", counter.resultProfile())
	}

	export := Plan{
		Tool:     r1fixture.ToolAExportV2,
		Program:  bind("program", 1),
		Protocol: bind("protocol", 2),
		Normal:   bind("test-input", 3),
		Missing:  bind("test-input", 4),
	}
	names = nil
	for _, control := range export.controls() {
		names = append(names, control.name)
	}
	if strings.Join(names, ",") != "normal_input,missing_public_id_input" {
		t.Fatalf("export actions changed: %v", names)
	}
	if export.resultProfile() != agentruntime.ExportFieldCheck {
		t.Fatalf("export profile changed: %s", export.resultProfile())
	}
}

// A run may now declare its own action space and result contract, so a new
// domain does not need a new branch in this package.
func TestDeclaredToolsetDrivesTheActionSpace(t *testing.T) {
	plan := Plan{
		Tools: []ToolPlan{
			{Control: "probe_root", Tool: "http-probe", Inputs: []workflow.ArtifactBinding{bind("program", 1), bind("protocol", 2), bind("target", 3)}},
			{Control: "compare_roles", Tool: "authz-matrix", Inputs: []workflow.ArtifactBinding{bind("program", 4), bind("protocol", 5), bind("target", 3)}},
		},
		ResultProfile: agentruntime.RedTeamAction,
	}
	if err := plan.validateControls(); err != nil {
		t.Fatalf("a declared toolset must validate: %v", err)
	}
	controls := plan.controls()
	if len(controls) != 2 || controls[0].name != "probe_root" || controls[0].capability != "http-probe" {
		t.Fatalf("declared actions were not used: %+v", controls)
	}
	if plan.resultProfile() != agentruntime.RedTeamAction {
		t.Fatalf("declared result contract was ignored: %s", plan.resultProfile())
	}
}

func TestDeclaredToolsetRejections(t *testing.T) {
	inputs := []workflow.ArtifactBinding{bind("program", 1), bind("protocol", 2)}
	cases := map[string]Plan{
		"mixing legacy and declared": {
			Tool:  r1fixture.ToolAExportV2,
			Tools: []ToolPlan{{Control: "probe_root", Tool: "http-probe", Inputs: inputs}},
		},
		"mixing counter and declared": {
			Counter: &CounterInputs{},
			Tools:   []ToolPlan{{Control: "probe_root", Tool: "http-probe", Inputs: inputs}},
		},
		"duplicate control": {
			Tools: []ToolPlan{
				{Control: "probe_root", Tool: "http-probe", Inputs: inputs},
				{Control: "probe_root", Tool: "authz-matrix", Inputs: inputs},
			},
		},
		"invalid control name": {
			Tools: []ToolPlan{{Control: "Probe Root", Tool: "http-probe", Inputs: inputs}},
		},
		"missing tool": {
			Tools: []ToolPlan{{Control: "probe_root", Inputs: inputs}},
		},
		"no inputs": {
			Tools: []ToolPlan{{Control: "probe_root", Tool: "http-probe"}},
		},
		"unknown result contract": {
			Tools:         []ToolPlan{{Control: "probe_root", Tool: "http-probe", Inputs: inputs}},
			ResultProfile: "not-a-contract",
		},
	}
	for name, plan := range cases {
		t.Run(name, func(t *testing.T) {
			if err := plan.validateControls(); err == nil {
				t.Fatalf("expected rejection")
			}
		})
	}
}

func TestControlNameShape(t *testing.T) {
	valid := []string{"probe_root", "compare-roles", "http.probe", "p1"}
	invalid := []string{"", "Probe", "_probe", "1probe", "probe root", strings.Repeat("a", 65)}
	for _, name := range valid {
		if !validControlName(name) {
			t.Fatalf("%q should be a valid control name", name)
		}
	}
	for _, name := range invalid {
		if validControlName(name) {
			t.Fatalf("%q should be rejected", name)
		}
	}
}

func TestValidateControlsKeepsThePlanGate(t *testing.T) {
	plan := Plan{
		RequestKey: "k", Purpose: "p", GoalID: 1, GoalVersion: 1,
		ManifestID: 1, ManifestVersion: 1, DefinitionID: 1, DefinitionVersion: 1,
		InitialSnapshotID: 1, MaxCalls: 1, MaxExecutions: 1, WallSeconds: 20,
		Tools: []ToolPlan{{Control: "probe_root", Tool: "http-probe",
			Inputs: []workflow.ArtifactBinding{bind("program", 1), bind("protocol", 2)}}},
	}
	if err := validatePlan(plan); err != nil {
		t.Fatalf("a bounded declared plan must validate: %v", err)
	}
	plan.MaxCalls = 5
	// validatePlan names the crossed ceiling, so the rejection is a reason-wrapped
	// platform.ErrInvalid. The gate is the classification, not the wrapper.
	if err := validatePlan(plan); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("the budget gate must still apply, got %v", err)
	}
}

// A declared run must tell the model which controls exist, because the action
// space is no longer a fixed profile.
func TestRoundMessageListsDeclaredControls(t *testing.T) {
	plan := Plan{
		ResultProfile: agentruntime.RedTeamAction,
		Tools: []ToolPlan{
			{Control: "probe_root", Tool: "http-probe",
				Inputs: []workflow.ArtifactBinding{bind("program", 1), bind("target", 2)}},
			{Control: "compare_roles", Tool: "authz-matrix",
				Inputs: []workflow.ArtifactBinding{bind("program", 3), bind("target", 2)}},
		},
		MaxCalls: 3, MaxExecutions: 2,
	}
	message, err := roundMessage(run{plan: plan, revision: 4, checkpoint: checkpoint{GoalLabel: "assess the target"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"available_controls", "probe_root", "compare_roles", "http-probe", "authz-matrix", "input_roles"} {
		if !strings.Contains(message, want) {
			t.Fatalf("round message is missing %q: %s", want, message)
		}
	}
}

func TestActionCatalogueMatchesThePlan(t *testing.T) {
	plan := Plan{Tools: []ToolPlan{
		{Control: "probe_root", Tool: "http-probe", Inputs: []workflow.ArtifactBinding{bind("program", 1)}},
	}}
	catalogue := plan.actionCatalogue()
	if _, ok := catalogue.LookupTool("probe_root"); !ok {
		t.Fatalf("declared control is not in the catalogue")
	}
	if _, ok := catalogue.LookupTool("anything_else"); ok {
		t.Fatalf("catalogue accepted an undeclared control")
	}
}

func TestDecodeDecisionForDeclaredRun(t *testing.T) {
	plan := Plan{
		ResultProfile: agentruntime.RedTeamAction,
		Tools: []ToolPlan{
			{Control: "probe_root", Tool: "http-probe", Inputs: []workflow.ArtifactBinding{bind("program", 1)}},
		},
	}
	acting := []byte(`{"schema_version":1,"thought":"probe the root path","finished":false,` +
		`"citations":[1],"action":{"tool":"probe_root","arguments":{}}}`)
	decision, ok := plan.DecodeDecision(acting, 2)
	if !ok || decision.Action != "probe_root" || decision.Rationale != "probe the root path" {
		t.Fatalf("acting step was not decoded: %+v ok=%v", decision, ok)
	}
	finish := []byte(`{"schema_version":1,"thought":"enough","finished":true,` +
		`"summary":"one deviation confirmed","citations":[1],"action":{"tool":"finish","arguments":{}}}`)
	decision, ok = plan.DecodeDecision(finish, 2)
	if !ok || decision.Action != "finish" {
		t.Fatalf("finish was not decoded: %+v ok=%v", decision, ok)
	}
	rejects := map[string]string{
		"undeclared control": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"shell_exec","arguments":{}}}`,
		"free parameters": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"probe_root","arguments":{"url":"http://x/"}}}`,
	}
	for name, raw := range rejects {
		t.Run(name, func(t *testing.T) {
			if _, ok := plan.DecodeDecision([]byte(raw), 2); ok {
				t.Fatalf("expected rejection")
			}
		})
	}
}

// The generic action payload must not be accepted by a fixed profile, and the
// fixed payload must not be accepted by a declared run: the two contracts stay
// separate.
func TestDecodeDecisionSeparatesContracts(t *testing.T) {
	fixed := Plan{Tools: nil, Tool: r1fixture.ToolAExportV2,
		Program: bind("program", 1), Protocol: bind("protocol", 2),
		Normal: bind("test-input", 3), Missing: bind("test-input", 4)}
	generic := []byte(`{"schema_version":1,"thought":"t","finished":true,"summary":"s",` +
		`"action":{"tool":"finish","arguments":{}}}`)
	if _, ok := fixed.DecodeDecision(generic, 2); ok {
		t.Fatalf("a fixed profile accepted the generic action contract")
	}
}

// A declared budget may widen the historic envelope, but never beyond the
// absolute ceiling, and omitting it must keep the historic limits exactly.
func TestDeclaredBudgetWidensOnlyWithinCeiling(t *testing.T) {
	base := Plan{
		RequestKey: "k", Purpose: "p", GoalID: 1, GoalVersion: 1,
		ManifestID: 1, ManifestVersion: 1, DefinitionID: 1, DefinitionVersion: 1,
		InitialSnapshotID: 1, MaxCalls: 4, MaxExecutions: 2, WallSeconds: 300,
		Tools: []ToolPlan{{Control: "probe_root", Tool: "http-probe",
			Inputs: []workflow.ArtifactBinding{bind("program", 1), bind("protocol", 2)}}},
	}
	if err := validatePlan(base); err != nil {
		t.Fatalf("the historic envelope must still validate: %v", err)
	}
	over := base
	over.MaxCalls = 5
	if err := validatePlan(over); err == nil {
		t.Fatalf("an undeclared budget must keep the historic ceiling of 4")
	}

	declared := base
	declared.MaxCalls, declared.MaxExecutions, declared.WallSeconds = 20, 10, 1200
	declared.Budget = &BudgetLimits{MaxCalls: 32, MaxExecutions: 16, WallSeconds: 1800}
	if err := validatePlan(declared); err != nil {
		t.Fatalf("a declared budget within the ceiling must validate: %v", err)
	}

	tooHigh := declared
	tooHigh.MaxCalls = 40
	if err := validatePlan(tooHigh); err == nil {
		t.Fatalf("a request above the declared ceiling must be refused")
	}
	absurd := base
	absurd.Budget = &BudgetLimits{MaxCalls: MaxDeclarableCalls + 1}
	if err := validatePlan(absurd); err == nil {
		t.Fatalf("a declaration above the absolute ceiling must be refused")
	}
	negative := base
	negative.Budget = &BudgetLimits{MaxExecutions: -1}
	if err := validatePlan(negative); err == nil {
		t.Fatalf("a negative declaration must be refused")
	}
}
