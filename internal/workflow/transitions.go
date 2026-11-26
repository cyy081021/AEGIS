package workflow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/cyy081021/AEGIS/internal/platform"
)

type edge struct{ from, to string }

var operatorEdges = map[string][]edge{
	"block":  {{"queued", "blocked"}, {"running", "blocked"}},
	"resume": {{"blocked", "queued"}},
	"retry":  {{"failed", "queued"}},
	"cancel": {{"queued", "cancelled"}, {"blocked", "cancelled"}, {"running", "cancelled"}, {"failed", "cancelled"}},
}

// Operator transitions require the revision read by the client. A delayed
// command cannot modify a newly requeued or reclaimed job.
func (s Store) Transition(ctx context.Context, project, job, revision int64, action string) error {
	edges := operatorEdges[action]
	if len(edges) == 0 || revision < 0 || project <= 0 || job <= 0 {
		return platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return err
	}
	managed, err := checkManagedJob(ctx, tx, project, job)
	if err != nil {
		return err
	}
	if managed {
		return platform.ErrConflict
	}
	var state string
	var actual int64
	err = tx.QueryRowContext(ctx, "SELECT state,revision FROM jobs WHERE project_id=$1 AND id=$2 FOR UPDATE", project, job).Scan(&state, &actual)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if actual != revision {
		return platform.ErrConflict
	}
	for _, e := range edges {
		if state == e.from {
			_, err = tx.ExecContext(ctx, "UPDATE jobs SET state=$3,lease_until=NULL,revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2", project, job, e.to)
			if err != nil {
				return err
			}
			if err = platform.Audit(ctx, tx, project, "workflow."+action, job); err != nil {
				return err
			}
			return tx.Commit()
		}
	}
	return platform.ErrConflict
}

func stale() error { return fmt.Errorf("%w: %w", platform.ErrConflict, ErrStaleLease) }

// finish rechecks the lease and membership after executing outside a transaction.
// Only the first valid terminal write emits an audit event.
func (s Store) finish(ctx context.Context, project, job, attempt int64, failed bool, result string) error {
	if project <= 0 || job <= 0 || attempt <= 0 {
		return platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return err
	}
	if _, err = checkManagedJob(ctx, tx, project, job); err != nil {
		return err
	}
	state, action := "succeeded", "workflow.complete"
	var value any = result
	if failed {
		state, action, value = "failed", "workflow.fail", nil
	}
	var actual string
	var current int64
	err = tx.QueryRowContext(ctx, "SELECT state,attempt FROM jobs WHERE project_id=$1 AND id=$2 FOR UPDATE", project, job).Scan(&actual, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if current == attempt && actual == state {
		return tx.Commit()
	}
	if actual != "running" || current != attempt {
		return stale()
	}
	res, err := tx.ExecContext(ctx, `UPDATE jobs SET state=$3,result=$4,lease_until=NULL,revision=revision+1,updated_at=clock_timestamp()
 WHERE project_id=$1 AND id=$2 AND lease_until>clock_timestamp()`, project, job, state, value)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return stale()
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_step_attempts a SET state=$3,finished_at=clock_timestamp(),error_code=CASE WHEN $3='failed' THEN 'job_failed' ELSE NULL END
	 FROM jobs j WHERE j.project_id=$1 AND j.id=$2 AND a.project_id=j.project_id AND a.run_id=j.managed_run_id AND a.step_key=j.managed_step_key AND a.job_id=j.id AND a.job_attempt=$4 AND a.state='running'`, project, job, state, attempt); err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, project, action, job); err != nil {
		return err
	}
	return tx.Commit()
}
func (s Store) Fail(ctx context.Context, project, job, attempt int64) error {
	return s.finish(ctx, project, job, attempt, true, "")
}

func (s Store) Complete(ctx context.Context, project, job, attempt int64, executor Executor) error {
	if project <= 0 || job <= 0 || attempt <= 0 || executor == nil {
		return platform.ErrInvalid
	}
	body, done, err := s.loadInput(ctx, project, job, attempt)
	if err != nil || done {
		return err
	}
	result, err := executor.Execute(ctx, body)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if saveErr := s.Fail(ctx, project, job, attempt); saveErr != nil {
			return saveErr
		}
		return fmt.Errorf("worker failed: %w", err)
	}
	return s.finish(ctx, project, job, attempt, false, result)
}

func (s Store) loadInput(ctx context.Context, project, job, attempt int64) (string, bool, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return "", false, err
	}
	if _, err = checkManagedJob(ctx, tx, project, job); err != nil {
		return "", false, err
	}
	var state, body string
	var current int64
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT j.state,j.attempt,COALESCE(j.lease_until>clock_timestamp(),false),m.body
 FROM jobs j JOIN materials m ON (j.project_id,j.material_id)=(m.project_id,m.id)
 WHERE j.project_id=$1 AND j.id=$2`, project, job).Scan(&state, &current, &active, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, err
	}
	if current != attempt {
		return "", false, stale()
	}
	if state == "succeeded" {
		return "", true, tx.Commit()
	}
	if state != "running" || !active {
		return "", false, stale()
	}
	return body, false, tx.Commit()
}
