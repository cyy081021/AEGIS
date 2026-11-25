//go:build integration

package integration

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/lib/pq"
)

// The black-box runner supplies a private initialized cluster.
func TestCursorCommitOrder(t *testing.T) {
	dsn := os.Getenv("AEGIS_FIXTURE_DSN")
	if dsn == "" {
		t.Fatal("run via integration/acceptance.py")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(platform.WithActor(context.Background(), "cursor-fixture"), 8*time.Second)
	defer cancel()
	p, err := (catalog.Store{DB: db}).CreateProject(ctx, "cursor fixture")
	if err != nil {
		t.Fatal(err)
	}
	earlier, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer earlier.Rollback()
	if err = platform.Audit(ctx, earlier, p, "first", p); err != nil {
		t.Fatal(err)
	}
	later, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer later.Rollback()
	if _, err = later.ExecContext(ctx, "SET LOCAL lock_timeout='250ms'"); err != nil {
		t.Fatal(err)
	}
	err = platform.Audit(ctx, later, p, "second", p)
	var pg *pq.Error
	if !errors.As(err, &pg) || pg.Code != "55P03" {
		t.Fatalf("overlapping writer must wait for first commit: %v", err)
	}
	if err = later.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err = earlier.Commit(); err != nil {
		t.Fatal(err)
	}
	page, err := platform.Events(ctx, db, p, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[1].Action != "first" {
		t.Fatalf("unexpected first page: %v", page)
	}
	retry, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer retry.Rollback()
	if err = platform.Audit(ctx, retry, p, "second", p); err != nil {
		t.Fatal(err)
	}
	if err = retry.Commit(); err != nil {
		t.Fatal(err)
	}
	next, err := platform.Events(ctx, db, p, page[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 1 || next[0].Action != "second" {
		t.Fatalf("unexpected second page: %v", next)
	}
}
