package workflow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func (c *Core) advanceTyped(ctx context.Context, tx *sql.Tx, p, run int64, r coreRun) (bool, error) {
	plan, err := loadTypedState(ctx, tx, p, run)
	if err != nil {
		if errors.Is(err, platform.ErrConflict) || errors.Is(err, platform.ErrInvalid) || errors.Is(err, sql.ErrNoRows) {
			return c.blockRun(ctx, tx, p, run, typedReason(err, "typed_state_unavailable"))
		}
		return false, err
	}
	if r.state == "queued" {
		if _, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET state='running',revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, run); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	for key, choice := range plan.def.Choices {
		if _, ok := plan.selected[key]; ok {
			continue
		}
		value, ready, e := plan.value(choice.From)
		if e != nil {
			return c.blockRun(ctx, tx, p, run, "predicate_invalid")
		}
		if !ready {
			continue
		}
		selected := ""
		for name, match := range choice.Cases {
			if bytes.Equal(match, value) {
				selected = name
			}
		}
		if selected == "" {
			return c.blockRun(ctx, tx, p, run, "predicate_invalid")
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO workflow_choice_decisions
			(project_id,run_id,choice_key,case_key,predicate_step,predicate_attempt,predicate_port,predicate_value)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, p, run, key, selected, choice.From.Step, plan.steps[choice.From.Step].attempt, choice.From.Port, value); err != nil {
			return false, err
		}
		if err = platform.Audit(ctx, tx, p, "workflow.choice.select", run); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}

	done := true
	for _, key := range plan.order {
		record := plan.steps[key]
		step := plan.def.Steps[key]
		switch record.state {
		case "succeeded", "skipped":
			continue
		case "running":
			done = false
			if typedHandlers[step.Handler].model {
				moved, e := c.reconcileTypedAnalysis(ctx, tx, p, run, r, record.coreStep, step, plan)
				if e != nil || moved {
					return moved, e
				}
			}
			continue
		case "pending", "ready":
			done = false
		default:
			return false, nil
		}
		if when := step.When; when != nil {
			chosen, ok := plan.selected[when.Choice]
			if !ok {
				continue
			}
			if chosen != when.Case {
				if _, err = tx.ExecContext(ctx, `UPDATE workflow_steps SET state='skipped',block_reason='branch_not_selected',revision=revision+1
					WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND current_attempt=0`, p, run, key); err != nil {
					return false, err
				}
				if err = platform.Audit(ctx, tx, p, "workflow.step.skipped", run); err != nil {
					return false, err
				}
				return true, tx.Commit()
			}
		}
		values, ready, e := plan.inputs(step)
		if e != nil {
			return c.blockRun(ctx, tx, p, run, typedReason(e, "typed_input_unavailable"))
		}
		if !ready {
			continue
		}
		if typedHandlers[step.Handler].model && record.state == "ready" {
			continue
		}
		if record.state == "pending" {
			if _, err = tx.ExecContext(ctx, `UPDATE workflow_steps SET state='ready',revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, run, key); err != nil {
				return false, err
			}
			return true, tx.Commit()
		}
		record.attempt++
		if err = startTypedAttempt(ctx, tx, p, run, record.coreStep, SchedulerActor, r.generation); err != nil {
			return false, err
		}
		if step.Handler == "human.confirm@1" {
			return openDocumentGate(ctx, tx, p, run, record.coreStep)
		}
		out, err := c.runTypedHandler(ctx, tx, p, run, r, step, plan, values)
		if err == nil {
			err = checkTypedOutput(step, out)
		}
		if err != nil {
			if !errors.Is(err, platform.ErrConflict) && !errors.Is(err, platform.ErrInvalid) && !errors.Is(err, platform.ErrForbidden) &&
				!errors.Is(err, sql.ErrNoRows) && !errors.Is(err, artifact.ErrIntegrity) {
				return false, err
			}
			return failTyped(ctx, tx, p, run, record.coreStep, "failed", typedReason(err, "typed_handler_failed"))
		}
		inputHash, err := plan.inputDigest(step, values)
		if err != nil {
			return false, err
		}
		return c.commitTypedCheckpoint(ctx, tx, p, run, r, record.coreStep, out, inputHash)
	}
	if done {
		for _, ref := range plan.def.Exports {
			if _, ready, err := plan.value(ref); err != nil || !ready {
				return c.blockRun(ctx, tx, p, run, "export_checkpoint_unavailable")
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET state='succeeded',revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, run); err != nil {
			return false, err
		}
		if err = platform.Audit(ctx, tx, p, "workflow.run.succeeded", run); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	return false, tx.Commit()
}

func typedReason(e error, fallback string) string {
	var coded interface{ SafeReason() string }
	if errors.As(e, &coded) {
		return coded.SafeReason()
	}
	return fallback
}

func startTypedAttempt(ctx context.Context, tx *sql.Tx, p, run int64, s coreStep, actor string, gen int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_steps SET state='running',current_attempt=$4,revision=revision+1
		WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, run, s.key, s.attempt); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO workflow_step_attempts(project_id,run_id,step_key,attempt,state,actor,actor_generation,step_generation)
		VALUES($1,$2,$3,$4,'running',$5,$6,$7)`, p, run, s.key, s.attempt, actor, gen, s.generation)
	return err
}

func (c *Core) runTypedHandler(ctx context.Context, tx *sql.Tx, p, run int64, r coreRun, step TypedStep, plan typedState, values map[string]json.RawMessage) (map[string]any, error) {
	if step.Handler == "analysis.archive@1" {
		return archiveTypedResult(ctx, tx, p, run, r, step, values)
	}
	handler := typedPureHandlers()[step.Handler]
	if handler == nil {
		return nil, platform.ErrInvalid
	}
	snap, err := c.loadTypedSnapshot(platform.WithActor(ctx, r.actor), tx, p, plan.snapshotID)
	if err != nil {
		return nil, err
	}
	if snap.Digest != plan.snapshotDigest {
		return nil, platform.Reason(platform.ErrConflict, "typed_snapshot_changed")
	}
	return handler(snap, values)
}

func (c *Core) commitTypedCheckpoint(ctx context.Context, tx *sql.Tx, p, run int64, r coreRun, s coreStep, out map[string]any, digest string) (bool, error) {
	var hash [32]byte
	if _, err := hex.Decode(hash[:], []byte(digest)); err != nil {
		return false, err
	}
	ok, err := c.saveCheckpoint(ctx, tx, p, run, r, s, out, hash)
	if err != nil || !ok {
		return false, err
	}
	return true, tx.Commit()
}

func failTyped(ctx context.Context, tx *sql.Tx, p, run int64, s coreStep, state, reason string) (bool, error) {
	stepState := state
	if state == "outcome_unknown" {
		stepState = "blocked"
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET state=$5,error_code=$6,finished_at=clock_timestamp()
		WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$4 AND state='running'`, p, run, s.key, s.attempt, state, reason); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_steps SET state=$4,block_reason=$5,revision=revision+1
		WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, run, s.key, stepState, reason); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_runs SET state=$3,block_reason=$4,revision=revision+1,updated_at=clock_timestamp()
		WHERE project_id=$1 AND id=$2`, p, run, stepState, reason); err != nil {
		return false, err
	}
	if err := platform.Audit(ctx, tx, p, "workflow.step."+stepState, run); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
