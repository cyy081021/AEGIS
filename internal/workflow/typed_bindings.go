package workflow

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func (c *Core) loadTypedSnapshot(ctx context.Context, tx *sql.Tx, p, id int64) (contextmanager.FixedSnapshot, error) {
	blobs, ok := c.Artifacts.(artifact.Store)
	if !ok {
		return contextmanager.FixedSnapshot{}, platform.ErrInvalid
	}
	snap, err := contextmanager.LoadFixed(ctx, tx, p, id, blobs)
	if err != nil {
		return snap, err
	}
	if snap.ContractVersion != 2 || snap.NoSources || len(snap.TypedSources) == 0 {
		return snap, platform.Reason(platform.ErrInvalid, "typed_snapshot_required")
	}
	return snap, nil
}

func bindTypedSlots(def TypedDefinition, snap contextmanager.FixedSnapshot, supplied map[string][]int) (map[string][]typedMember, error) {
	members := make(map[string][]typedMember, len(def.InputSlots))
	seen := map[int]bool{}
	for name := range supplied {
		if _, ok := def.InputSlots[name]; !ok {
			return nil, platform.Reason(platform.ErrInvalid, "unknown_input_slot")
		}
	}
	for name, slot := range def.InputSlots {
		ordinals := supplied[name]
		if slot.TypeRef != typedSourceType || len(ordinals) < slot.Min || len(ordinals) > slot.Max {
			return nil, platform.Reason(platform.ErrInvalid, "input_slot_cardinality")
		}
		members[name] = []typedMember{}
		for _, ordinal := range ordinals {
			if ordinal <= 0 || ordinal > len(snap.TypedSources) || seen[ordinal] {
				return nil, platform.Reason(platform.ErrInvalid, "invalid_source_ordinal")
			}
			src := snap.TypedSources[ordinal-1]
			if src.Role != slot.Role {
				return nil, platform.Reason(platform.ErrInvalid, "input_role_mismatch")
			}
			if src.Optional && slot.Min == slot.Max {
				return nil, platform.Reason(platform.ErrInvalid, "required_workflow_source_marked_optional")
			}
			seen[ordinal] = true
			members[name] = append(members[name], typedMember{SnapshotID: snap.ID, Ordinal: ordinal, Identity: src.FixedSourceV2})
		}
	}
	if len(seen) != len(snap.TypedSources) {
		return nil, platform.Reason(platform.ErrInvalid, "unbound_snapshot_source")
	}
	return members, nil
}

func insertTypedSteps(ctx context.Context, tx *sql.Tx, p, run, definition, version int64, def TypedDefinition, order []string, members map[string][]typedMember) error {
	bindings, err := json.Marshal(members)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO workflow_typed_inputs(project_id,run_id,bindings) VALUES($1,$2,$3)`, p, run, bindings); err != nil {
		return err
	}
	for _, key := range order {
		s := def.Steps[key]
		needs, err := json.Marshal(s.Inputs)
		if err != nil {
			return err
		}
		out, err := json.Marshal(s.Outputs)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO workflow_steps(project_id,run_id,definition_id,definition_version,step_key,kind,needs,outputs,state)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,'pending')`, p, run, definition, version, key, s.Handler, needs, out); err != nil {
			return err
		}
	}
	return nil
}
