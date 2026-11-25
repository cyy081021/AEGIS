package agentruntime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Guard and terminal transitions use the same lock order, so revocation and cancellation
// cannot race a successful publication. Permissions belong to the submitting actor.
func check(ctx context.Context, tx *sql.Tx, a run) error {
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM agent_sessions WHERE id=$1 FOR UPDATE", a.id).Scan(&state); err != nil {
		return err
	}
	switch state {
	case "cancel_requested":
		return errCancelled
	case "running":
	default:
		return errInterrupted
	}
	ctx = platform.WithActor(ctx, a.actor)
	for _, g := range []struct {
		key   string
		epoch int64
	}{{invokeKey, a.modelEpoch}, {a.snap.Capability, a.toolEpoch}} {
		epoch, err := agentcap.GrantEpoch(ctx, tx, a.project, g.key)
		if errors.Is(err, platform.ErrForbidden) || errors.Is(err, sql.ErrNoRows) {
			return errRevoked
		}
		if err != nil {
			return err
		}
		if epoch != g.epoch {
			return errRevoked
		}
	}
	return nil
}
func (m *Manager) transition(ctx context.Context, a run, action string, fn func(*sql.Tx) error) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = check(ctx, tx, a); err != nil {
		return err
	}
	if fn != nil {
		if err = fn(tx); err != nil {
			return err
		}
	}
	if action != "" {
		if err = platform.Audit(ctx, tx, a.project, action, a.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (m *Manager) execute(conn *sql.Conn, a run, provider Provider) {
	timed, stop := context.WithTimeout(platform.WithActor(m.life, "@aegis.archive"), time.Duration(a.req.TimeoutMS)*time.Millisecond)
	defer stop()
	ctx, cancel := context.WithCancelCause(timed)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(70 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				probe, finish := context.WithTimeout(ctx, time.Second)
				err := conn.PingContext(probe)
				if err == nil {
					err = m.transition(probe, a, "", nil)
				}
				finish()
				if err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	draft, state, reason := m.invoke(ctx, a, provider)
	cause := context.Cause(ctx)
	cancel(nil)
	<-done
	if cause != nil {
		state, reason = causeState(cause)
	}
	final, finish := context.WithTimeout(platform.WithActor(context.Background(), "@aegis.archive"), 5*time.Second)
	defer finish()
	if err := conn.PingContext(final); err != nil {
		state, reason = "interrupted", "session ownership ended"
	}
	if err := m.complete(final, a, draft, state, reason); err != nil {
		log.Printf("archive session %d terminal transaction: %v", a.id, err)
	}
}
func causeState(err error) (string, string) {
	switch {
	case errors.Is(err, errRevoked):
		return "revoked", "permission changed"
	case errors.Is(err, errCancelled):
		return "cancelled", "explicit cancellation"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed_out", "session deadline elapsed"
	default:
		return "interrupted", "session interrupted"
	}
}
func (m *Manager) invoke(ctx context.Context, a run, provider Provider) (Draft, string, string) {
	err := m.transition(ctx, a, "agent.tool.start", func(tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, "UPDATE agent_tool_executions SET state='running',input_digest=$2,started_at=clock_timestamp() WHERE session_id=$1 AND state='pending'", a.id, hash([]byte(a.snap.Data)))
		return e
	})
	if err != nil {
		s, r := causeState(err)
		return Draft{}, s, r
	}
	data, err := agentcap.Run(ctx, a.snap.Capability, a.snap.Data)
	if err != nil || !json.Valid(data) || len(data) > 8192 {
		return Draft{}, "tool_error", "material processor failed"
	}
	// Only measurements and bounded archive data enter the model. A completion is parsed as a draft.
	body, _ := json.Marshal(struct {
		Archive json.RawMessage `json:"archive"`
		Metrics json.RawMessage `json:"read_only_measurements"`
	}{json.RawMessage(a.snap.Data), data})
	msgs := []Message{{"system", a.snap.System}, {"user", string(body)}}
	wire, err := json.Marshal(msgs)
	if err != nil {
		return Draft{}, "interrupted", "could not encode messages"
	}
	err = m.transition(ctx, a, "agent.tool.succeeded", func(tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, "UPDATE agent_tool_executions SET state='succeeded',output=$2,finished_at=clock_timestamp() WHERE session_id=$1", a.id, string(data))
		return e
	})
	if err != nil {
		s, r := causeState(err)
		return Draft{}, s, r
	}
	err = m.transition(ctx, a, "agent.model.start", func(tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, "UPDATE agent_model_invocations SET state='running',effective_messages=$2,prompt_sha256=$3,started_at=clock_timestamp() WHERE session_id=$1", a.id, string(wire), hash(wire))
		return e
	})
	if err != nil {
		s, r := causeState(err)
		return Draft{}, s, r
	}
	draft, err := provider.Invoke(ctx, msgs, len(a.req.Refs))
	switch {
	case err == nil:
		return draft, "succeeded", ""
	case errors.Is(err, errRefused):
		return Draft{}, "refused", "provider refused"
	case errors.Is(err, errOutput):
		return Draft{}, "invalid_output", "invalid structured draft"
	case errors.Is(err, context.DeadlineExceeded):
		return Draft{}, "timed_out", "provider deadline elapsed"
	default:
		return Draft{}, "model_error", "provider call failed"
	}
}

func (m *Manager) complete(ctx context.Context, a run, draft Draft, state, reason string) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if gateErr := check(ctx, tx, a); gateErr != nil {
		if errors.Is(gateErr, errInterrupted) {
			return nil
		}
		if !errors.Is(gateErr, errRevoked) && !errors.Is(gateErr, errCancelled) {
			return gateErr
		}
		state, reason = causeState(gateErr)
	}
	var payload any
	if state == "succeeded" {
		d, err := json.Marshal(draft)
		if err != nil {
			return err
		}
		payload = string(d)
	}
	if err = terminal(ctx, tx, a.id, a.project, state, reason, payload); err != nil {
		return err
	}
	return tx.Commit()
}
func terminal(ctx context.Context, tx *sql.Tx, id, p int64, state, reason string, draft any) error {
	if _, err := tx.ExecContext(ctx, `UPDATE agent_tool_executions SET
 state=CASE WHEN state='pending' THEN 'skipped' ELSE $2 END,finished_at=clock_timestamp()
 WHERE session_id=$1 AND state IN ('pending','running')`, id, state); err != nil {
		return err
	}
	var invocationState string
	err := tx.QueryRowContext(ctx, `UPDATE agent_model_invocations SET
 state=CASE WHEN state='pending' THEN 'skipped' ELSE $2 END,finished_at=clock_timestamp()
 WHERE session_id=$1 AND state IN ('pending','running') RETURNING state`, id, state).Scan(&invocationState)
	if err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, p, "agent.model."+invocationState, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE agent_sessions SET state=$2,reason=$3,draft=$4,finished_at=clock_timestamp(),revision=revision+1 WHERE id=$1", id, state, reason, draft); err != nil {
		return err
	}
	return platform.Audit(ctx, tx, p, "agent.session."+state, id)
}

func (m *Manager) recover(ctx context.Context) error {
	ctx = platform.WithActor(ctx, "@aegis.archive")
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id,project_id FROM agent_sessions WHERE finished_at IS NULL ORDER BY id")
	if err != nil {
		return err
	}
	type orphan struct{ id, project int64 }
	var items []orphan
	for rows.Next() {
		var o orphan
		if err = rows.Scan(&o.id, &o.project); err != nil {
			rows.Close()
			return err
		}
		items = append(items, o)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, o := range items {
		var free bool
		if err = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock("+lockExpr+")", o.id).Scan(&free); err != nil {
			return err
		}
		if !free {
			continue
		}
		var active bool
		if err = tx.QueryRowContext(ctx, "SELECT finished_at IS NULL FROM agent_sessions WHERE id=$1 FOR UPDATE", o.id).Scan(&active); err != nil {
			return err
		}
		if active {
			if err = terminal(ctx, tx, o.id, o.project, "interrupted", "previous invocation outcome unknown", nil); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
