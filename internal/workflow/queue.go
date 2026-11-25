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
	err := tx.QueryRowContext(ctx, `UPDATE jobs SET state='running',attempt=attempt+1,revision=revision+1,
 lease_until=clock_timestamp()+($3*interval '1 second'),updated_at=clock_timestamp()
 WHERE project_id=$1 AND id=$2 AND `+eligible+` RETURNING attempt,lease_until`, project, job, int64(leaseDuration.Seconds())).Scan(&lease.Attempt, &lease.Until)
	if errors.Is(err, sql.ErrNoRows) {
		return Lease{}, fmt.Errorf("%w: %w", platform.ErrConflict, ErrNotClaimable)
	}
	if err != nil {
		return Lease{}, err
	}
	if err = platform.Audit(ctx, tx, project, "workflow.claim", job); err != nil {
		return Lease{}, err
	}
	return lease, tx.Commit()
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
 ORDER BY j.id LIMIT 1 FOR SHARE OF m SKIP LOCKED FOR UPDATE OF j SKIP LOCKED`, platform.Actor(ctx)).Scan(&project, &job)
	if err != nil {
		return Lease{}, err
	}
	return claim(ctx, tx, project, job)
}
