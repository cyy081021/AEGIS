//go:build integration

package exportcheck

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"

	_ "github.com/lib/pq"

	"github.com/cyy081021/AEGIS/internal/question"
)

// This test talks to a real PostgreSQL instance because the storage layer's
// guarantees are in SQL: idempotent re-save, evidence that only moves forward,
// and a concluded question that a stale snapshot cannot reopen.
//
// It is driven by integration/question_ledger_roundtrip.py, which creates the
// database and the project.
func TestQuestionLedgerRoundTrip(t *testing.T) {
	dsn := os.Getenv("AEGIS_FIXTURE_DSN")
	project, err := strconv.ParseInt(os.Getenv("AEGIS_FIXTURE_PROJECT"), 10, 64)
	if dsn == "" || err != nil || project <= 0 {
		t.Skip("AEGIS_FIXTURE_DSN and AEGIS_FIXTURE_PROJECT are required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	if err = db.PingContext(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	const runID = 9001
	// A decisive check must carry a bound reference, so the test builds real ones
	// rather than labels: this is the invariant the storage layer has to preserve.
	ref := func(id int64) question.EvidenceRef {
		return question.EvidenceRef{
			Kind: "observation", ID: id, Version: 1, Offset: 0, Length: 16,
			ProjectID: project, RunID: runID, SnapshotID: 1, InvocationID: 1,
			SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64),
		}
	}
	observed := []question.EvidenceRef{ref(1), ref(2)}

	build := func(t *testing.T, closed bool) *question.Ledger {
		t.Helper()
		l := question.NewLedger()
		for _, key := range []string{"q-answered", "q-open"} {
			raised := ref(1)
			if _, err := l.Raise(question.Question{
				Key: key, Statement: "question " + key, Origin: question.OriginAgent,
				RaisedBy: "obs:1", RaisedRef: &raised,
				Checks: []question.Check{{Kind: question.CheckReproduce}, {Kind: question.CheckExclude}},
			}); err != nil {
				t.Fatalf("raise: %v", err)
			}
		}
		if !closed {
			return l
		}
		first, second := ref(1), ref(2)
		if _, err := l.Record("q-answered", question.Check{Kind: question.CheckReproduce,
			Evidence: "obs:1", Outcome: question.Supports, Basis: "two runs agree", Ref: &first}, observed...); err != nil {
			t.Fatalf("record: %v", err)
		}
		if _, err := l.Record("q-answered", question.Check{Kind: question.CheckExclude,
			Evidence: "obs:2", Outcome: question.Supports, Basis: "anonymous refused", Ref: &second}, observed...); err != nil {
			t.Fatalf("record: %v", err)
		}
		if _, err := l.Close("q-answered", question.Answered, ""); err != nil {
			t.Fatalf("close: %v", err)
		}
		return l
	}

	save := func(l *question.Ledger) {
		t.Helper()
		tx, txErr := db.BeginTx(ctx, nil)
		if txErr != nil {
			t.Fatalf("begin: %v", txErr)
		}
		if txErr = saveLedger(ctx, tx, project, runID, l); txErr != nil {
			tx.Rollback()
			t.Fatalf("save: %v", txErr)
		}
		if txErr = tx.Commit(); txErr != nil {
			t.Fatalf("commit: %v", txErr)
		}
	}
	load := func() *question.Ledger {
		t.Helper()
		tx, txErr := db.BeginTx(ctx, nil)
		if txErr != nil {
			t.Fatalf("begin: %v", txErr)
		}
		defer tx.Rollback()
		l, loadErr := loadLedger(ctx, tx, project, runID)
		if loadErr != nil {
			t.Fatalf("load: %v", loadErr)
		}
		return l
	}

	// Start from a clean run scope so a rerun of this test is repeatable.
	cleanup, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err = cleanup.ExecContext(ctx, `DELETE FROM r1_question_events WHERE project=$1 AND run_id=$2`, project, runID); err != nil {
		t.Fatalf("cleanup events: %v", err)
	}
	if _, err = cleanup.ExecContext(ctx, `DELETE FROM r1_questions WHERE project=$1 AND run_id=$2`, project, runID); err != nil {
		t.Fatalf("cleanup questions: %v", err)
	}
	if err = cleanup.Commit(); err != nil {
		t.Fatalf("cleanup commit: %v", err)
	}

	original := build(t, true)
	save(original)
	back := load()
	if got, _ := back.Get("q-answered"); got.State != question.Answered {
		t.Fatalf("the conclusion did not survive: %s", got.State)
	}
	// The question must keep the exact source version it was raised from: a label
	// alone cannot be turned back into bytes after a restart.
	if raised, _ := back.Get("q-answered"); raised.RaisedRef == nil ||
		raised.RaisedRef.SHA256 != observed[0].SHA256 || raised.RaisedRef.ID != observed[0].ID {
		t.Fatalf("the raised evidence reference did not survive: %+v", raised.RaisedRef)
	}
	if len(back.Events()) != len(original.Events()) {
		t.Fatalf("history length changed: %d vs %d", len(back.Events()), len(original.Events()))
	}

	// Saving the same ledger again is not an error and does not duplicate history.
	save(back)
	again := load()
	if len(again.Events()) != len(original.Events()) {
		t.Fatalf("re-saving duplicated history: %d vs %d", len(again.Events()), len(original.Events()))
	}

	// A stale snapshot must not blank recorded evidence or reopen a conclusion.
	save(build(t, false))
	final := load()
	answered, _ := final.Get("q-answered")
	if answered.State != question.Answered {
		t.Fatalf("a stale snapshot reopened a concluded question: %s", answered.State)
	}
	for _, check := range answered.Checks {
		if check.Evidence == "" || check.Ref == nil {
			t.Fatalf("a stale snapshot blanked recorded evidence: %+v", answered.Checks)
		}
	}
}
