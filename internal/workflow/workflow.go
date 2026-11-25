// Package workflow implements a durable, single-host simulated job queue.
package workflow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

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
	Revision   int64  `json:"revision"`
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

func (s Store) begin(ctx context.Context) (*sql.Tx, error) {
	if s.DB == nil {
		return nil, errors.New("workflow: nil database")
	}
	return s.DB.BeginTx(ctx, nil)
}

// Get returns one job after checking viewer access to the project.
func (s Store) Get(ctx context.Context, project, job int64) (Job, error) {
	if project <= 0 || job <= 0 {
		return Job{}, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return Job{}, err
	}
	var out Job
	err = tx.QueryRowContext(ctx, `SELECT id, project_id, material_id, state, attempt, revision, COALESCE(result,'') FROM jobs WHERE project_id=$1 AND id=$2`, project, job).Scan(&out.ID, &out.ProjectID, &out.MaterialID, &out.State, &out.Attempt, &out.Revision, &out.Result)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return out, nil
}
