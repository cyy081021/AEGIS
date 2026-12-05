//go:build integration

package exportcheck

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	_ "github.com/lib/pq"

	"github.com/cyy081021/AEGIS/internal/platform"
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

	partial := build(t, false)
	first := ref(1)
	if _, err := partial.Record("q-answered", question.Check{Kind: question.CheckReproduce,
		Evidence: "obs:1", Outcome: question.Supports, Basis: "two runs agree", Ref: &first}, observed...); err != nil {
		t.Fatalf("record partial check: %v", err)
	}
	save(partial)
	// A restarted run rebinds the same bytes to the current model invocation.
	// Reject that duplicate without replacing the first receipt in PostgreSQL.
	restarted := load()
	redelivered := first
	redelivered.InvocationID, redelivered.SnapshotID = 5, 3
	if _, err := restarted.Record("q-answered", question.Check{Kind: question.CheckReproduce,
		Evidence: "obs:1", Outcome: question.Supports, Basis: "two runs agree", Ref: &redelivered}, redelivered); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("duplicate after restart accepted: %v", err)
	}
	save(restarted)
	unchanged := load()
	if !reflect.DeepEqual(unchanged.All(), partial.All()) || !reflect.DeepEqual(unchanged.Events(), partial.Events()) {
		t.Fatal("re-delivery changed stored evidence or audit events")
	}
	stalePartial, err := question.Restore(partial.All(), partial.Events())
	if err != nil {
		t.Fatalf("copy partial snapshot: %v", err)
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

	// A newly delivered observation reopens the question, preserves all history,
	// and clears old checks in the authoritative row. The observation is from a
	// later snapshot/invocation but remains in the same project/run lineage.
	open := load()
	newObservation := ref(3)
	newObservation.SnapshotID, newObservation.InvocationID = 2, 2
	if err = open.ReopenWithEvidence("q-answered", "new observation challenges the prior result", newObservation, newObservation); err != nil {
		t.Fatalf("reopen with fixed observation: %v", err)
	}
	reopenEvent := open.Events()[len(open.Events())-1]
	if reopenEvent.EvidenceRef == nil || *reopenEvent.EvidenceRef != newObservation || reopenEvent.Reason == "" {
		t.Fatalf("reopen evidence was not captured: %+v", reopenEvent)
	}
	staleReopened, err := question.Restore(open.All(), open.Events())
	if err != nil {
		t.Fatalf("copy historical reopened snapshot: %v", err)
	}
	save(open)
	opened := load()
	openedQuestion, _ := opened.Get("q-answered")
	if openedQuestion.State != question.Open || len(opened.Events()) != len(final.Events())+1 {
		t.Fatalf("reopen state/history did not persist: state=%s events=%d", openedQuestion.State, len(opened.Events()))
	}
	for _, check := range openedQuestion.Checks {
		if check.Evidence != "" || check.Ref != nil || check.Outcome != "" || check.Basis != "" {
			t.Fatalf("old check remained current after persisted reopen: %+v", check)
		}
	}
	save(original)
	save(stalePartial)
	opened = load()
	openedQuestion, _ = opened.Get("q-answered")
	if openedQuestion.State != question.Open {
		t.Fatalf("stale pre-reopen conclusion closed the question again: %s", openedQuestion.State)
	}
	for _, check := range openedQuestion.Checks {
		if check.Evidence != "" || check.Ref != nil || check.Outcome != "" || check.Basis != "" {
			t.Fatalf("stale pre-reopen conclusion restored an old check: %+v", check)
		}
	}

	// The question is checked and concluded again. Re-saving the older reopened
	// snapshot must not use its already-persisted reopen event to clear this new
	// conclusion or its checks.
	ref4, ref5 := ref(4), ref(5)
	ref4.SnapshotID, ref4.InvocationID = 2, 2
	ref5.SnapshotID, ref5.InvocationID = 2, 2
	newBatch := []question.EvidenceRef{ref4, ref5}
	if _, err := opened.Record("q-answered", question.Check{Kind: question.CheckReproduce, Evidence: "obs:4", Outcome: question.Supports, Basis: "reproduced after reopen", Ref: &ref4}, newBatch...); err != nil {
		t.Fatalf("record reopened reproduce check: %v", err)
	}
	if _, err := opened.Record("q-answered", question.Check{Kind: question.CheckExclude, Evidence: "obs:5", Outcome: question.Supports, Basis: "excluded after reopen", Ref: &ref5}, newBatch...); err != nil {
		t.Fatalf("record reopened exclude check: %v", err)
	}
	if _, err := opened.Close("q-answered", question.Answered, ""); err != nil {
		t.Fatalf("close reopened question: %v", err)
	}
	save(opened)
	save(staleReopened)
	latest := load()
	latestQuestion, _ := latest.Get("q-answered")
	if latestQuestion.State != question.Answered {
		t.Fatalf("historical reopen incorrectly undid the later conclusion: %s", latestQuestion.State)
	}
	for _, check := range latestQuestion.Checks {
		if check.Evidence == "" || check.Ref == nil || check.Ref.SnapshotID != 2 || check.Ref.InvocationID != 2 {
			t.Fatalf("stale reopen altered later check evidence: %+v", check)
		}
	}
}

func TestQuestionCorrectionSurvivesStorage(t *testing.T) {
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
	const runID = 9002
	ref := question.EvidenceRef{
		Kind: "observation", ID: 3, Version: 1, Length: 145,
		ProjectID: project, RunID: runID, SnapshotID: 1, InvocationID: 7,
		SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64),
	}
	ledger := question.NewLedger()
	if _, err := ledger.Raise(question.Question{
		Key: "q-persist", Statement: "第二份报告会向跨租户返回 tenant_details",
		Origin: question.OriginAgent, RaisedBy: "obs:3", RaisedRef: &ref,
		Checks: []question.Check{{Kind: question.CheckAttribute}},
	}); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := ledger.Record("q-persist", question.Check{
		Kind: question.CheckAttribute, Evidence: "obs:3", Ref: &ref, Outcome: question.Supports,
		Basis: "误读：把 mira 的字段当成 oren 的",
	}, ref); err != nil {
		t.Fatalf("record: %v", err)
	}
	if _, err := ledger.Close("q-persist", question.Answered, ""); err != nil {
		t.Fatalf("close: %v", err)
	}
	save := func(l *question.Ledger) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		// applyResearchRevision and the run checkpoint save both persist the
		// ledger in one transaction. The second save must be idempotent.
		for i := 0; i < 2; i++ {
			if err := saveLedger(ctx, tx, project, runID, l); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	load := func() *question.Ledger {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		l, err := loadLedger(ctx, tx, project, runID)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	// Persist the incorrect conclusion first. Correcting before the first save
	// never exercises the settled-row update guard that failed in production.
	if err := save(ledger); err != nil {
		t.Fatalf("save initial: %v", err)
	}
	stale := load()
	ledger = load()
	if _, err := ledger.Correct("q-persist", "oren 的响应 145 字节且不含该字段", question.Check{
		Kind: question.CheckAttribute, Outcome: question.Contradicts, Basis: "跨租户响应不含该字段",
	}); err != nil {
		t.Fatalf("correct: %v", err)
	}
	if err := save(ledger); err != nil {
		t.Fatalf("save: %v", err)
	}
	stored := load()
	got, ok := stored.Get("q-persist")
	if !ok || got.State != question.Refuted || got.Checks[0].Outcome != question.Contradicts ||
		got.Checks[0].Basis != "跨租户响应不含该字段" || !reflect.DeepEqual(got.Checks[0].Ref, &ref) {
		t.Fatalf("stored question %v in state %s, want refuted", ok, got.State)
	}
	if err := save(stored); err != nil {
		t.Fatalf("idempotent correction save: %v", err)
	}
	if err := save(stale); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("stale conclusion replaced corrected check: %v", err)
	}
	if !reflect.DeepEqual(stored.All(), load().All()) || !reflect.DeepEqual(stored.Events(), load().Events()) {
		t.Fatal("replay or stale save changed the stored correction/history")
	}
	notes := correctionNotes(stored)
	if len(notes) != 1 || !strings.Contains(notes[0], "contradicts") {
		t.Fatalf("the correction did not survive storage: %v", notes)
	}
	report, err := RenderReviewReport(ReviewBrief{
		ContractVersion: 1, Run: RunSummary{ID: runID}, LedgerCorrections: notes,
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(report, "## Corrections") || !strings.Contains(report, "oren 的响应") {
		t.Fatalf("the report does not carry the correction")
	}
	// A correction can also remove the basis for either final direction. Keep
	// it open, and do not let an older concluded snapshot close it again.
	stale = load()
	if _, err := stored.Correct("q-persist", "The same observation is insufficient", question.Check{
		Kind: question.CheckAttribute, Outcome: question.Inconclusive, Basis: "Identity attribution remains unknown",
	}); err != nil {
		t.Fatal(err)
	}
	if err := save(stored); err != nil {
		t.Fatal(err)
	}
	if err := save(stale); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("historical correction authorized a stale snapshot: %v", err)
	}
	open, _ := load().Get("q-persist")
	if open.State != question.Open || open.Checks[0].Outcome != question.Inconclusive ||
		!reflect.DeepEqual(open.Checks[0].Ref, &ref) {
		t.Fatalf("inconclusive correction did not survive storage: %+v", open)
	}
}
