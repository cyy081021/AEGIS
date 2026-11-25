// Package workflow implements a durable, single-host simulated job queue.
package workflow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// Schema is the PostgreSQL schema required by Store. The composite foreign key
// keeps every job attached to a material in the same project.
const Schema = `
CREATE TABLE IF NOT EXISTS jobs (
    id BIGSERIAL PRIMARY KEY,
    project_id BIGINT NOT NULL,
    material_id BIGINT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('queued', 'running', 'succeeded')),
    attempt BIGINT NOT NULL DEFAULT 0 CHECK (attempt >= 0),
    lease_until TIMESTAMPTZ,
    result TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (project_id, id),
    FOREIGN KEY (project_id, material_id) REFERENCES materials(project_id, id),
    CHECK ((state = 'running' AND lease_until IS NOT NULL) OR
           (state <> 'running' AND lease_until IS NULL)),
    CHECK ((state = 'succeeded' AND result IS NOT NULL) OR
           (state <> 'succeeded' AND result IS NULL))
);
CREATE INDEX IF NOT EXISTS jobs_claim_idx ON jobs(project_id, state, lease_until, id);
`

const leaseDuration = 60 * time.Second

var (
	ErrNotFound     = errors.New("workflow: job not found")
	ErrNotClaimable = errors.New("workflow: job is not claimable")
	ErrStaleLease   = errors.New("workflow: lease is stale or expired")
)

// Store persists jobs in PostgreSQL. DB must use the same database as platform.
type Store struct{ DB *sql.DB }

// Job is the public, durable state of a simulated workflow job.
type Job struct {
	ID         int64  `json:"id"`
	ProjectID  int64  `json:"project_id"`
	MaterialID int64  `json:"material_id"`
	State      string `json:"state"`
	Attempt    int64  `json:"attempt"`
	Result     string `json:"result"`
}

// Lease is a fencing token returned by Claim. Attempt changes on every claim.
type Lease struct {
	JobID     int64     `json:"job_id"`
	ProjectID int64     `json:"project_id"`
	Attempt   int64     `json:"attempt"`
	Until     time.Time `json:"lease_until"`
}

// Executor deterministically transforms the immutable body of a registered
// material into a result. Production use here is limited to simulated work.
type Executor interface {
	Execute(context.Context, string) (string, error)
}

// Mock returns a stable SHA-256 summary of the material body. It never invokes
// commands, uses the network, or mutates the input.
type Mock struct{}

func (Mock) Execute(ctx context.Context, body string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func (s Store) ready() error {
	if s.DB == nil {
		return errors.New("workflow: nil database")
	}
	return nil
}

// Enqueue creates a queued job bound to an existing material in project.
func (s Store) Enqueue(ctx context.Context, project, material int64) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if project <= 0 || material <= 0 {
		return 0, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO jobs(project_id, material_id, state) VALUES ($1,$2,'queued') RETURNING id`, project, material).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("workflow: enqueue: %w", err)
	}
	if err = platform.Audit(ctx, tx, project, "workflow.enqueue", id); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// Claim acquires a queued job or reclaims an expired lease. The incremented
// attempt number fences off any worker holding an older lease.
func (s Store) Claim(ctx context.Context, project, job int64) (Lease, error) {
	if err := s.ready(); err != nil {
		return Lease{}, err
	}
	if project <= 0 || job <= 0 {
		return Lease{}, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Lease{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return Lease{}, err
	}
	var lease Lease
	lease.ProjectID = project
	err = tx.QueryRowContext(ctx, `UPDATE jobs SET state='running', attempt=attempt+1,
		lease_until=clock_timestamp() + ($3 * INTERVAL '1 second'), updated_at=clock_timestamp()
		WHERE project_id=$1 AND id=$2 AND (state='queued' OR (state='running' AND lease_until <= clock_timestamp()))
		RETURNING id, attempt, lease_until`, project, job, int64(leaseDuration/time.Second)).Scan(&lease.JobID, &lease.Attempt, &lease.Until)
	if errors.Is(err, sql.ErrNoRows) {
		return Lease{}, fmt.Errorf("%w: %v", platform.ErrConflict, ErrNotClaimable)
	}
	if err != nil {
		return Lease{}, fmt.Errorf("workflow: claim: %w", err)
	}
	if err = platform.Audit(ctx, tx, project, "workflow.claim", job); err != nil {
		return Lease{}, err
	}
	if err = tx.Commit(); err != nil {
		return Lease{}, err
	}
	return lease, nil
}

// Complete executes and commits the result only while the supplied fencing
// token is current and unexpired. Replaying the same completed attempt is safe.
func (s Store) Complete(ctx context.Context, project, job, attempt int64, executor Executor) error {
	if err := s.ready(); err != nil {
		return err
	}
	if project <= 0 || job <= 0 || attempt <= 0 {
		return platform.ErrInvalid
	}
	if executor == nil {
		return errors.New("workflow: nil executor")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return err
	}
	var state string
	var currentAttempt int64
	var leaseUntil sql.NullTime
	var material int64
	err = tx.QueryRowContext(ctx, `SELECT state, attempt, lease_until, material_id FROM jobs WHERE project_id=$1 AND id=$2 FOR UPDATE`, project, job).Scan(&state, &currentAttempt, &leaseUntil, &material)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if state == "succeeded" && currentAttempt == attempt {
		return tx.Commit()
	}
	if state != "running" || currentAttempt != attempt || !leaseUntil.Valid {
		return fmt.Errorf("%w: %v", platform.ErrConflict, ErrStaleLease)
	}
	var valid bool
	if err = tx.QueryRowContext(ctx, `SELECT lease_until > clock_timestamp() FROM jobs WHERE project_id=$1 AND id=$2`, project, job).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("%w: %v", platform.ErrConflict, ErrStaleLease)
	}
	var body string
	if err = tx.QueryRowContext(ctx, `SELECT body FROM materials WHERE project_id=$1 AND id=$2`, project, material).Scan(&body); err != nil {
		return fmt.Errorf("workflow: load material: %w", err)
	}
	result, err := executor.Execute(ctx, body)
	if err != nil {
		return fmt.Errorf("workflow: execute: %w", err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE jobs SET state='succeeded', result=$4, lease_until=NULL, updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND attempt=$3 AND state='running' AND lease_until > clock_timestamp()`, project, job, attempt, result)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("%w: %v", platform.ErrConflict, ErrStaleLease)
	}
	if err = platform.Audit(ctx, tx, project, "workflow.complete", job); err != nil {
		return err
	}
	return tx.Commit()
}

// Get returns one job after checking viewer access to the project.
func (s Store) Get(ctx context.Context, project, job int64) (Job, error) {
	if err := s.ready(); err != nil {
		return Job{}, err
	}
	if project <= 0 || job <= 0 {
		return Job{}, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return Job{}, err
	}
	var out Job
	err = tx.QueryRowContext(ctx, `SELECT id, project_id, material_id, state, attempt, COALESCE(result,'') FROM jobs WHERE project_id=$1 AND id=$2`, project, job).Scan(&out.ID, &out.ProjectID, &out.MaterialID, &out.State, &out.Attempt, &out.Result)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return out, nil
}
