package workflow

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const contextBindKind = "context.bind_snapshot@1"
const contextGateKind = "human.confirm_inputs@1"
const contextBindingPort = "context_binding"
const workflowSignedReferenceUnsupported = "workflow_signed_reference_unsupported"

func isReviewGate(kind string) bool {
	return kind == "human.review_gate@1" || kind == contextGateKind || kind == "human.confirm@1"
}

func validateContextSteps(steps []StepSpec) ([]StepSpec, error) {
	if len(steps) != 2 {
		return nil, platform.ErrInvalid
	}
	bind, gate := steps[0], steps[1]
	if bind.Kind == contextGateKind {
		bind, gate = gate, bind
	}
	if bind.Kind != contextBindKind || gate.Kind != contextGateKind || !keyOK(bind.Key) || !keyOK(gate.Key) || bind.Key == gate.Key ||
		len(bind.Needs) != 0 || len(bind.Outputs) != 1 || bind.Outputs[0] != contextBindingPort ||
		len(gate.Needs) != 1 || gate.Needs[0] != (InputPort{Step: bind.Key, Port: contextBindingPort}) ||
		len(gate.Outputs) != 1 || gate.Outputs[0] != "gate_decision" {
		return nil, platform.ErrInvalid
	}
	bind.Needs = []InputPort{}
	return []StepSpec{bind, gate}, nil
}

func (c *Core) StartContextRun(ctx context.Context, p, definition, version, snapshotID int64, key string) (any, error) {
	return c.start(ctx, p, 3, definition, version, 0, key, nil, snapshotID, nil)
}

func (c *Core) loadWorkflowSnapshot(ctx context.Context, tx *sql.Tx, p, id int64) (contextmanager.FixedSnapshot, error) {
	blobs, ok := c.Artifacts.(artifact.Store)
	if !ok {
		return contextmanager.FixedSnapshot{}, platform.ErrInvalid
	}
	snap, err := contextmanager.LoadFixed(ctx, tx, p, id, blobs)
	if err != nil {
		return snap, err
	}
	if contextmanager.HasSignedReferences(snap.TypedSources) {
		return contextmanager.FixedSnapshot{}, platform.Reason(platform.ErrInvalid, workflowSignedReferenceUnsupported)
	}
	return snap, nil
}

func (c *Core) loadContext(ctx context.Context, tx *sql.Tx, p, id int64) (contextmanager.FixedSnapshot, error) {
	snap, err := c.loadWorkflowSnapshot(ctx, tx, p, id)
	if err != nil {
		return snap, err
	}
	if snap.ContractVersion != 2 || snap.NoSources || len(snap.TypedSources) == 0 {
		return snap, platform.Reason(platform.ErrInvalid, "workflow_requires_typed_sources")
	}
	for _, source := range snap.TypedSources {
		if (source.Kind != "material" && source.Kind != "artifact") || source.Content == "" || source.Representation == "metadata" {
			return snap, platform.Reason(platform.ErrInvalid, "workflow_requires_document_content")
		}
	}
	return snap, nil
}

func (c *Core) contextCheckpoint(ctx context.Context, tx *sql.Tx, p, run int64) (map[string]any, error) {
	var id int64
	var digest string
	err := tx.QueryRowContext(ctx, "SELECT snapshot_id,snapshot_digest FROM workflow_context_runs WHERE project_id=$1 AND run_id=$2", p, run).Scan(&id, &digest)
	if err != nil {
		return nil, err
	}
	snapshot, err := c.loadContext(ctx, tx, p, id)
	if err != nil {
		return nil, err
	}
	if snapshot.Digest != digest {
		return nil, platform.ErrConflict
	}
	return map[string]any{"sha256": digest, "source_count": len(snapshot.TypedSources)}, nil
}
