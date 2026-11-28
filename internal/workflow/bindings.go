package workflow

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const bindKind = "source.bind@2"

// ArtifactBinding uses the same immutable identity rules as Context Manager.
type ArtifactBinding = contextmanager.ArtifactBinding

func validateProfileSteps(version int, steps []StepSpec) ([]StepSpec, error) {
	if version == 1 {
		return validateSteps(steps)
	}
	if version == 3 {
		return validateContextSteps(steps)
	}
	if len(steps) != 1 {
		return nil, platform.ErrInvalid
	}
	step := steps[0]
	if !keyOK(step.Key) || step.Kind != bindKind || len(step.Needs) != 0 || len(step.Outputs) != 1 || step.Outputs[0] != "fixed_sources" {
		return nil, platform.ErrInvalid
	}
	step.Needs = []InputPort{}
	return []StepSpec{step}, nil
}

// LoadBindings is used inside an already authorized project transaction.
func LoadBindings(ctx context.Context, tx *sql.Tx, p, run int64) ([]ArtifactBinding, error) {
	rows, e := tx.QueryContext(ctx, "SELECT role,artifact_id,artifact_version,sha256 FROM r1_workflow_inputs WHERE project_id=$1 AND run_id=$2 ORDER BY ordinal", p, run)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []ArtifactBinding{}
	for rows.Next() {
		in := ArtifactBinding{Kind: "artifact"}
		if e = rows.Scan(&in.Role, &in.ID, &in.Version, &in.SHA256); e != nil {
			return nil, e
		}
		result = append(result, in)
	}
	return result, rows.Err()
}
