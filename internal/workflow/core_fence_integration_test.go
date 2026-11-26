//go:build integration

package workflow

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strconv"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
	_ "github.com/lib/pq"
)

func TestCoreCheckpointFenceIntegration(t *testing.T) {
	dsn := os.Getenv("AEGIS_FIXTURE_DSN")
	projectID, err := strconv.ParseInt(os.Getenv("AEGIS_FIXTURE_PROJECT"), 10, 64)
	if err != nil || dsn == "" {
		t.Fatal("AEGIS_FIXTURE_DSN and AEGIS_FIXTURE_PROJECT are required")
	}
	expiredID := fixtureID(t, "AEGIS_FIXTURE_EXPIRED_RUN")
	activeID := fixtureID(t, "AEGIS_FIXTURE_ACTIVE_RUN")
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	core := NewCore(db, nil)
	ctx := platform.WithActor(context.Background(), SchedulerActor)

	// Run the production lease-recovery path against the seeded expired token.
	progressed, err := core.advanceRun(ctx, projectID, expiredID)
	if err != nil || !progressed {
		t.Fatalf("expired lease recovery: progressed=%v err=%v", progressed, err)
	}
	r, stale := fixtureRunAndStep(t, ctx, db, projectID, expiredID, "import")
	stale.attempt, stale.generation = 1, 1
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = core.saveCheckpoint(ctx, tx, projectID, expiredID, r, stale, map[string]any{"material_ref": "stale"})
	if !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("stale checkpoint token: got err=%v, want conflict", err)
	}
	if err = tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Fatal(err)
	}
	assertFixtureCount(t, db, `SELECT count(*) FROM workflow_checkpoints WHERE project_id=$1 AND run_id=$2 AND step_key='import' AND attempt=1`, projectID, expiredID, 0)
	assertFixtureCount(t, db, `SELECT count(*) FROM workflow_checkpoints WHERE project_id=$1 AND run_id=$2 AND step_key='import' AND attempt=2`, projectID, expiredID, 1)

	// A current running token still commits its one checkpoint normally.
	r, active := fixtureRunAndStep(t, ctx, db, projectID, activeID, "import")
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = core.saveCheckpoint(ctx, tx, projectID, activeID, r, active, map[string]any{"material_ref": "active"}); err != nil {
		tx.Rollback()
		t.Fatalf("active checkpoint token rejected: %v", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	assertFixtureCount(t, db, `SELECT count(*) FROM workflow_checkpoints WHERE project_id=$1 AND run_id=$2 AND step_key='import' AND attempt=1`, projectID, activeID, 1)
}

func fixtureID(t *testing.T, name string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil || id <= 0 {
		t.Fatalf("%s must be a positive integer", name)
	}
	return id
}

func fixtureRunAndStep(t *testing.T, ctx context.Context, db *sql.DB, projectID, runID int64, key string) (coreRun, coreStep) {
	t.Helper()
	var r coreRun
	err := db.QueryRowContext(ctx, `SELECT actor,actor_generation,definition_id,definition_version,material_id,material_sha256,state,revision FROM workflow_runs WHERE project_id=$1 AND id=$2`, projectID, runID).
		Scan(&r.actor, &r.generation, &r.definition, &r.version, &r.material, &r.materialSHA, &r.state, &r.revision)
	if err != nil {
		t.Fatal(err)
	}
	var s coreStep
	err = db.QueryRowContext(ctx, `SELECT step_key,kind,state,generation,current_attempt,revision,needs FROM workflow_steps WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, projectID, runID, key).
		Scan(&s.key, &s.kind, &s.state, &s.generation, &s.attempt, &s.revision, &s.needsJSON)
	if err != nil {
		t.Fatal(err)
	}
	return r, s
}

func assertFixtureCount(t *testing.T, db *sql.DB, query string, projectID, runID int64, want int64) {
	t.Helper()
	var got int64
	if err := db.QueryRow(query, projectID, runID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("query count=%d, want %d", got, want)
	}
}
