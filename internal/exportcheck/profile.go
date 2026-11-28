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
	if p.Counter != nil {
		return agentruntime.CounterComparison
	}
	return agentruntime.ExportFieldCheck
}

// Only the built-in profiles can map labels to operations. Neither a model
// draft nor text from the inspected object can supply an executable or args.
func (p Plan) controls() []fixedControl {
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

func (p Plan) validateControls() error {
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

func (r run) fixtureFence(tool string) execution.FixtureFence {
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
