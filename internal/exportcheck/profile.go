package exportcheck

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

type CounterInputs struct {
	Reference workflow.ArtifactBinding `json:"reference"`
	Boundary  workflow.ArtifactBinding `json:"boundary"`
}

type fixedControl struct {
	name, capability, version, operation string
	inputs                               []workflow.ArtifactBinding
}

func (p Plan) resultProfile() string {
	if p.ResultProfile != "" {
		return p.ResultProfile
	}
	if p.Counter != nil {
		return agentruntime.CounterComparison
	}
	return agentruntime.ExportFieldCheck
}

// Only the built-in profiles can map labels to operations. Neither a model
// draft nor text from the inspected object can supply an executable or args.
func (p Plan) controls() []fixedControl {
	if len(p.Tools) > 0 {
		out := make([]fixedControl, 0, len(p.Tools)+len(p.Corpus))
		for _, tool := range p.Tools {
			// The reader without a material cannot run: only the derived
			// per-material controls are offered, so the model never picks a
			// control that is guaranteed to fail.
			if tool.Tool == MaterialReadTool && tool.MaterialQuery == nil && tool.BinaryReplay == nil {
				continue
			}
			out = append(out, fixedControl{name: tool.Control, capability: tool.Tool, version: tool.Version, inputs: tool.Inputs})
		}
		// The corpus is authorised material, not a schedule. Every entry becomes a
		// control the model may pick at action time, so a doubt that points at
		// material nobody planned for is still actionable.
		for _, tool := range p.Tools {
			if tool.Tool != MaterialReadTool || tool.MaterialQuery != nil || tool.BinaryReplay != nil {
				continue
			}
			common := make([]workflow.ArtifactBinding, 0, 2)
			for _, input := range tool.Inputs {
				if input.Role == "program" || input.Role == "protocol" {
					common = append(common, input)
				}
			}
			for _, entry := range p.Corpus {
				inputs := append(append([]workflow.ArtifactBinding(nil), common...), entry.Artifact)
				out = append(out, fixedControl{
					name: "read_" + entry.Name, capability: tool.Tool, version: tool.Version, inputs: inputs,
				})
			}
			break
		}
		return out
	}
	common := []workflow.ArtifactBinding{p.Program, p.Protocol}
	with := func(input workflow.ArtifactBinding) []workflow.ArtifactBinding {
		return []workflow.ArtifactBinding{p.Program, p.Protocol, input}
	}
	if p.Counter != nil {
		return []fixedControl{
			{"inspect_structure", r1fixture.ToolBStructure, "r1@2", "inspect_counter_format", common},
			{"compare_reference", r1fixture.ToolBCounter, "r1@1", "count_fixed_colors", with(p.Counter.Reference)},
			{"compare_boundary", r1fixture.ToolBCounter, "r1@1", "count_fixed_colors", with(p.Counter.Boundary)},
		}
	}
	return []fixedControl{
		{"normal_input", p.Tool, "r1@1", "run_fixed_export_check", with(p.Normal)},
		{"missing_public_id_input", p.Tool, "r1@1", "run_fixed_export_check", with(p.Missing)},
	}
}

// actionCatalogue is the run's action space as the model-connection layer
// understands it: a set of named tools with declared arguments. Declared runs
// currently accept no free parameters, so each entry takes an empty argument
// map; the bound inputs stay fixed artifacts recorded in the plan.
func (p Plan) actionCatalogue() agentruntime.RedTeamTools {
	tools := agentruntime.RedTeamTools{}
	// The catalogue must match what the model was shown, including the controls
	// derived from the authorised corpus. A menu entry the platform later refuses
	// is worse than no entry at all.
	for _, control := range p.controls() {
		_ = tools.Add(agentruntime.RedTeamTool{Name: control.name, Arguments: map[string]agentruntime.RedTeamArg{}})
	}
	return tools
}

// ControlBrief is the model-visible description of one allowed action.
type ControlBrief struct {
	MaterialQuery  string                     `json:"material_query,omitempty"`
	HTTPExperiment string                     `json:"http_experiment,omitempty"`
	BinaryReplay   string                     `json:"binary_replay,omitempty"`
	ResponseInput  *HTTPResponseInputBrief    `json:"response_input,omitempty"`
	Control       string                     `json:"control"`
	Tool          string                     `json:"tool"`
	Roles         []string                   `json:"input_roles"`
	Inputs        []workflow.ArtifactBinding `json:"inputs,omitempty"`
}

// MaterialReadTool is the capability that turns an authorised artifact into an
// observation. One declaration plus a corpus gives the model one control per
// authorised material.
const MaterialReadTool = "material-read"

func (p Plan) controlBriefs() []ControlBrief {
	if p.ControlInputsContract == FixedControlInputsContract {
		controls := p.controls()
		briefs := make([]ControlBrief, 0, len(controls))
		for _, control := range controls {
			roles := make([]string, 0, len(control.inputs))
			for _, input := range control.inputs {
				roles = append(roles, input.Role)
			}
			inputs := append([]workflow.ArtifactBinding(nil), control.inputs...)
			briefs = append(briefs, ControlBrief{
				MaterialQuery: p.materialQueryBrief(control.name), HTTPExperiment: p.httpExperimentBrief(control.name),
				BinaryReplay: p.binaryReplayBrief(control.name), ResponseInput: p.responseInputBrief(control.name),
				Control: control.name, Tool: control.capability, Roles: roles, Inputs: inputs,
			})
		}
		return briefs
	}
	// Both the material reader and the bundled counter derive their selectors
	// from the frozen inputs. Plan.Tools alone misses those operations.
	if len(p.Corpus) > 0 || p.Counter != nil {
		briefs := make([]ControlBrief, 0, len(p.Tools)+len(p.Corpus))
		for _, control := range p.controls() {
			roles := make([]string, 0, len(control.inputs))
			for _, input := range control.inputs {
				roles = append(roles, input.Role)
			}
			briefs = append(briefs, ControlBrief{Control: control.name, Tool: control.capability, Roles: roles})
		}
		return briefs
	}
	briefs := make([]ControlBrief, 0, len(p.Tools))
	for _, tool := range p.Tools {
		roles := make([]string, 0, len(tool.Inputs))
		for _, input := range tool.Inputs {
			roles = append(roles, input.Role)
		}
		briefs = append(briefs, ControlBrief{Control: tool.Control, Tool: tool.Tool, Roles: roles})
	}
	return briefs
}

// PlanDecision is the run-level view of one model reply, independent of which
// result contract produced it.
type PlanDecision struct {
	Action     string
	Judgment   string
	Hypothesis string
	Rationale  string
	References []int
	Conditions []string
	Unresolved []string
}

// DecodeDecision normalises a reply for this plan. The fixed research profiles
// keep their pinned decoder; a declared run decodes the generic action contract
// and then checks it against this run's own catalogue.
func (p Plan) DecodeDecision(raw []byte, sourceCount int) (PlanDecision, bool) {
	if p.resultProfile() != agentruntime.RedTeamAction {
		draft, ok := agentruntime.DecodeFixedResearchDecision(raw, sourceCount, p.resultProfile())
		if !ok {
			return PlanDecision{}, false
		}
		return PlanDecision{draft.Action, draft.Judgment, draft.Hypothesis, draft.Rationale,
			draft.References, draft.Conditions, draft.Unresolved}, true
	}
	step, err := agentruntime.DecodeRedTeamStep(raw, sourceCount)
	if err != nil {
		return PlanDecision{}, false
	}
	if _, err = agentruntime.ValidateRedTeamStep(step, p.actionCatalogue()); err != nil {
		return PlanDecision{}, false
	}
	return PlanDecision{Action: step.Tool, Hypothesis: step.Summary, Rationale: step.Thought,
		References: step.Citations}, true
}

func (p Plan) validateControls() error {
	if p.ResultProfile != "" {
		if _, _, ok := agentruntime.ResultContract(p.ResultProfile); !ok {
			return platform.ErrInvalid
		}
	}
	if len(p.Tools) > 0 {
		// A declared tool set replaces the profile branch entirely, so mixing it
		// with the legacy fields would leave two sources of truth.
		if p.Counter != nil || p.Tool != "" || p.Normal != (workflow.ArtifactBinding{}) || p.Missing != (workflow.ArtifactBinding{}) {
			return platform.ErrInvalid
		}
		seen := map[string]bool{}
		for _, tool := range p.Tools {
			if !validControlName(tool.Control) || tool.Tool == "" || seen[tool.Control] ||
				len(tool.Inputs) < 1 || len(tool.Inputs) > 16 {
				return platform.ErrInvalid
			}
			seen[tool.Control] = true
			if err := contextmanager.ValidateArtifactBindings(tool.Inputs); err != nil {
				return err
			}
		}
		return nil
	}
	if p.Program.Role != "program" || p.Protocol.Role != "protocol" {
		return platform.ErrInvalid
	}
	if p.Counter != nil {
		if p.Tool != r1fixture.ToolBCounter || p.Normal != (workflow.ArtifactBinding{}) || p.Missing != (workflow.ArtifactBinding{}) ||
			p.Counter.Reference.Role != "fixture-input" || p.Counter.Boundary.Role != "fixture-input" ||
			p.Counter.Reference.SHA256 == p.Counter.Boundary.SHA256 {
			return platform.ErrInvalid
		}
	} else if (p.Tool != r1fixture.ToolAExportV1 && p.Tool != r1fixture.ToolAExportV2) || p.Normal.Role != "test-input" ||
		p.Missing.Role != "test-input" || p.Normal.SHA256 == p.Missing.SHA256 {
		return platform.ErrInvalid
	}
	for _, control := range p.controls() {
		if err := contextmanager.ValidateArtifactBindings(control.inputs); err != nil {
			return err
		}
	}
	return nil
}

// validControlName is the model-visible action key, so it is held to a strict
// and stable shape.
func validControlName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9' && i > 0:
		case (c == '_' || c == '-' || c == '.') && i > 0:
		default:
			return false
		}
	}
	return true
}

func (r run) fixtureFence(tool string) execution.FixtureFence {
	if recorded, ok := r.Fences[tool]; ok {
		return recorded
	}
	// Runs created before the per-tool fence map keep their original meaning.
	if tool == r1fixture.ToolBStructure && r.StructureFence != nil {
		return *r.StructureFence
	}
	return r.Fence
}

func (s *Service) checkFixtureFences(ctx context.Context, tx *sql.Tx, r run) error {
	for _, tool := range r.plan.fixtureTools() {
		current, err := s.Execution.FixedResearchFence(ctx, tx, r.project, tool)
		if err != nil {
			return err
		}
		if current != r.fixtureFence(tool) {
			return platform.ErrForbidden
		}
	}
	return nil
}

func (p Plan) fixtureTools() []string {
	if len(p.Tools) > 0 {
		seen := map[string]bool{}
		tools := make([]string, 0, len(p.Tools))
		for _, tool := range p.Tools {
			if !seen[tool.Tool] {
				seen[tool.Tool] = true
				tools = append(tools, tool.Tool)
			}
		}
		return tools
	}
	if p.Counter != nil {
		return []string{p.Tool, r1fixture.ToolBStructure}
	}
	return []string{p.Tool}
}

type ActionEnvironment struct {
	Runtime          string `json:"runtime"`
	DeploymentSHA256 string `json:"deployment_sha256"`
	TimeoutMillis    int64  `json:"timeout_ms"`
}

type OutputMember struct {
	Role      string `json:"role"`
	Ordinal   int    `json:"ordinal"`
	ID        int64  `json:"id"`
	Version   int64  `json:"version"`
	ByteCount int64  `json:"byte_length"`
	SHA256    string `json:"sha256"`
}

func outputMembers(ctx context.Context, tx *sql.Tx, project, executionID int64) ([]OutputMember, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.role,o.ordinal,o.artifact_id,o.artifact_version,o.byte_length,encode(v.sha256,'hex')
		FROM execution_output_members o JOIN artifact_versions v
		ON (v.project_id,v.artifact_id,v.version)=(o.project_id,o.artifact_id,o.artifact_version)
		WHERE o.project_id=$1 AND o.execution_id=$2 ORDER BY o.role,o.ordinal`, project, executionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutputMember
	for rows.Next() {
		var item OutputMember
		if err := rows.Scan(&item.Role, &item.Ordinal, &item.ID, &item.Version, &item.ByteCount, &item.SHA256); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
