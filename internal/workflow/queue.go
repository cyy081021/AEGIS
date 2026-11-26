package workflow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const SchedulerActor = "@aegis.scheduler"
const eligible = "(state='queued' OR (state='running' AND lease_until <= clock_timestamp()))"

func (s Store) Enqueue(ctx context.Context, project, material int64) (int64, error) {
	return s.EnqueueKey(ctx, project, material, "")
}

// A key identifies one submission within an actor's project. Legacy unkeyed
// calls keep their append semantics.
func (s Store) EnqueueKey(ctx context.Context, project, material int64, key string) (int64, error) {
	if project <= 0 || material <= 0 || len(key) > 128 {
		return 0, platform.ErrInvalid
	}
	for _, c := range key {
		if c < 33 || c > 126 {
			return 0, platform.ErrInvalid
		}
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return 0, err
	}
	var id int64
	actor := platform.Actor(ctx)
	err = tx.QueryRowContext(ctx, `INSERT INTO jobs(project_id,material_id,state,request_key,request_actor)
 VALUES ($1,$2,'queued',NULLIF($3,''),CASE WHEN $3='' THEN NULL ELSE $4 END)
 ON CONFLICT(project_id,request_actor,request_key) DO NOTHING RETURNING id`, project, material, key, actor).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) && key != "" {
		var existing int64
		err = tx.QueryRowContext(ctx, "SELECT id,material_id FROM jobs WHERE project_id=$1 AND request_actor=$2 AND request_key=$3", project, actor, key).Scan(&id, &existing)
		if err != nil {
			return 0, err
		}
		if existing != material {
			return 0, platform.ErrConflict
		}
	} else {
		if err != nil {
			return 0, err
		}
		if err = platform.Audit(ctx, tx, project, "workflow.enqueue", id); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func claim(ctx context.Context, tx *sql.Tx, project, job int64) (Lease, error) {
	lease := Lease{JobID: job, ProjectID: project}
	var managedActor sql.NullString
	var managedGeneration sql.NullInt64
	var boundGeneration sql.NullInt64
	var stepGeneration sql.NullInt64
	var stepState, runState sql.NullString
	var managedRun sql.NullInt64
	var managedStep, jobState sql.NullString
	var stepAttempt int64
	err := tx.QueryRowContext(ctx, `SELECT j.managed_actor,j.managed_actor_generation,j.managed_generation,s.generation,s.state,r.state,j.managed_run_id,j.managed_step_key,j.state,coalesce(s.current_attempt,0)
	 FROM jobs j LEFT JOIN workflow_steps s ON (s.project_id,s.run_id,s.step_key)=(j.project_id,j.managed_run_id,j.managed_step_key)
	 LEFT JOIN workflow_runs r ON (r.project_id,r.id)=(j.project_id,j.managed_run_id)
	 WHERE j.project_id=$1 AND j.id=$2`, project, job).Scan(&managedActor, &managedGeneration, &boundGeneration, &stepGeneration, &stepState, &runState, &managedRun, &managedStep, &jobState, &stepAttempt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Lease{}, ErrNotFound
		}
		return Lease{}, err
	}
	if managedActor.Valid {
		actor := platform.Actor(ctx)
		if actor != SchedulerActor && actor != managedActor.String {
			return Lease{}, platform.ErrForbidden
		}
		generation, e := platform.MemberEpoch(ctx, tx, project, managedActor.String, "editor")
		if e != nil {
			return Lease{}, e
		}
		if generation != managedGeneration.Int64 || !boundGeneration.Valid || !stepGeneration.Valid || stepGeneration.Int64 != boundGeneration.Int64 || stepState.String != "running" || (runState.String != "queued" && runState.String != "running") {
			return Lease{}, platform.ErrConflict
		}
		var lockedState string
		if e = tx.QueryRowContext(ctx, "SELECT state FROM workflow_runs WHERE project_id=$1 AND id=$2 FOR UPDATE", project, managedRun.Int64).Scan(&lockedState); e != nil {
			return Lease{}, e
		}
		if lockedState != "queued" && lockedState != "running" {
			return Lease{}, platform.ErrConflict
		}
		if e = tx.QueryRowContext(ctx, "SELECT state,generation,current_attempt FROM workflow_steps WHERE project_id=$1 AND run_id=$2 AND step_key=$3 FOR UPDATE", project, managedRun.Int64, managedStep.String).Scan(&stepState, &stepGeneration, &stepAttempt); e != nil {
			return Lease{}, e
		}
		if stepState.String != "running" || stepGeneration.Int64 != boundGeneration.Int64 {
			return Lease{}, platform.ErrConflict
		}
	}
	err = tx.QueryRowContext(ctx, `UPDATE jobs SET state='running',attempt=attempt+1,revision=revision+1,
 lease_until=clock_timestamp()+($3*interval '1 second'),updated_at=clock_timestamp()
 WHERE project_id=$1 AND id=$2 AND `+eligible+` RETURNING attempt,lease_until`, project, job, int64(leaseDuration.Seconds())).Scan(&lease.Attempt, &lease.Until)
	if errors.Is(err, sql.ErrNoRows) {
		return Lease{}, fmt.Errorf("%w: %w", platform.ErrConflict, ErrNotClaimable)
	}
	if err != nil {
		return Lease{}, err
	}
	if managedActor.Valid {
		if jobState.String == "running" {
			if _, err = tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET state='failed',error_code='lease_expired',finished_at=clock_timestamp() WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$4 AND state='running'`, project, managedRun.Int64, managedStep.String, stepAttempt); err != nil {
				return Lease{}, err
			}
			stepAttempt++
			if _, err = tx.ExecContext(ctx, `UPDATE workflow_steps SET current_attempt=$4,revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, project, managedRun.Int64, managedStep.String, stepAttempt); err != nil {
				return Lease{}, err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO workflow_step_attempts(project_id,run_id,step_key,attempt,state,actor,actor_generation,step_generation,job_id,job_attempt) VALUES($1,$2,$3,$4,'running',$5,$6,$7,$8,$9)`, project, managedRun.Int64, managedStep.String, stepAttempt, SchedulerActor, managedGeneration.Int64, boundGeneration.Int64, job, lease.Attempt); err != nil {
				return Lease{}, err
			}
		} else {
			if _, err = tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET job_attempt=$4 WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$5 AND job_id=$6 AND state='running' AND job_attempt IS NULL`, project, managedRun.Int64, managedStep.String, lease.Attempt, stepAttempt, job); err != nil {
				return Lease{}, err
			}
		}
	}
	if err = platform.Audit(ctx, tx, project, "workflow.claim", job); err != nil {
		return Lease{}, err
	}
	return lease, tx.Commit()
}

func checkManagedJob(ctx context.Context, tx *sql.Tx, project, job int64) (bool, error) {
	var actor sql.NullString
	var generation sql.NullInt64
	var run sql.NullInt64
	var step sql.NullString
	var boundGeneration sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT managed_actor,managed_actor_generation,managed_run_id,managed_step_key,managed_generation
	 FROM jobs WHERE project_id=$1 AND id=$2`, project, job).Scan(&actor, &generation, &run, &step, &boundGeneration)
	if err != nil {
		return false, err
	}
	if !actor.Valid {
		return false, nil
	}
	currentActor := platform.Actor(ctx)
	if currentActor != SchedulerActor && currentActor != actor.String {
		return true, platform.ErrForbidden
	}
	currentGeneration, err := platform.MemberEpoch(ctx, tx, project, actor.String, "editor")
	if err != nil {
		return true, err
	}
	if currentGeneration != generation.Int64 {
		return true, platform.ErrConflict
	}
	var stepGen int64
	var stepState, runState string
	err = tx.QueryRowContext(ctx, `SELECT s.generation,s.state,r.state FROM workflow_steps s JOIN workflow_runs r ON (r.project_id,r.id)=(s.project_id,s.run_id)
	 WHERE s.project_id=$1 AND s.run_id=$2 AND s.step_key=$3`, project, run.Int64, step.String).Scan(&stepGen, &stepState, &runState)
	if err != nil {
		return true, err
	}
	if stepGen != boundGeneration.Int64 || stepState != "running" || runState != "queued" && runState != "running" {
		return true, platform.ErrConflict
	}
	return true, nil
}

func (s Store) Claim(ctx context.Context, project, job int64) (Lease, error) {
	if project <= 0 || job <= 0 {
		return Lease{}, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Lease{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return Lease{}, err
	}
	return claim(ctx, tx, project, job)
}

// ClaimNext atomically selects and claims one eligible row in an authorized
// project. Lock both membership and job so a concurrent downgrade is ordered.
func (s Store) ClaimNext(ctx context.Context) (Lease, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return Lease{}, err
	}
	defer tx.Rollback()
	var project, job int64
	err = tx.QueryRowContext(ctx, `SELECT j.project_id,j.id FROM jobs j
 JOIN members m ON m.project_id=j.project_id
 WHERE m.actor=$1 AND m.role IN ('editor','owner') AND `+eligible+`
 ORDER BY j.id LIMIT 1 FOR SHARE OF m SKIP LOCKED`, platform.Actor(ctx)).Scan(&project, &job)
	if err != nil {
		return Lease{}, err
	}
	return claim(ctx, tx, project, job)
}
