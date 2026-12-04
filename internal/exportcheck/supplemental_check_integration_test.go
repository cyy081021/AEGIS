//go:build integration

package exportcheck

import (
	"context"
	"database/sql"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

func TestQuestionSupplementSurvivesStorage(t *testing.T) {
	dsn := os.Getenv("AEGIS_FIXTURE_DSN")
	project, err := strconv.ParseInt(os.Getenv("AEGIS_FIXTURE_PROJECT"), 10, 64)
	if dsn == "" || err != nil {
		t.Skip("fixture database required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	r := runWithObservations()
	r.id = 9003
	r.project = project
	r.plan.RevisionContract = ResearchRevisionContract
	for i := range r.questionSources {
		r.questionSources[i].ref.ProjectID = project
		r.questionSources[i].ref.RunID = r.id
	}
	q, l, err := admitQuestion(r, proposalStep(t, "2"))
	if err != nil {
		t.Fatal(err)
	}
	r.ledger = l
	if _, _, err = recordQuestionCheck(r, supplementalRaw(q.Key, "reproduce", "2", "contradicts")); err != nil {
		t.Fatal(err)
	}
	save := func() {
		t.Helper()
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		if e = saveLedger(ctx, tx, project, r.id, r.ledger); e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(); e != nil {
			t.Fatal(e)
		}
	}
	load := func() *question.Ledger {
		t.Helper()
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		v, e := loadLedger(ctx, tx, project, r.id)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	save()
	r.ledger = load()
	before := r.ledger.All()[0]
	if _, _, err = recordQuestionCheck(r, supplementalRaw(q.Key, "exclude", "4", "supports")); err != nil {
		t.Fatal(err)
	}
	save()
	save()
	r.ledger = load()
	after := r.ledger.All()[0]
	if after.State != question.Refuted || after.Reason != before.Reason || !reflect.DeepEqual(before.Checks[0], after.Checks[0]) || after.Checks[1].Outcome != question.Supports || len(r.ledger.Events()) != 4 {
		t.Fatalf("supplement lost on readback: %+v", after)
	}
	if _, _, err = recordQuestionCheck(r, supplementalRaw(q.Key, "exclude", "4", "contradicts")); err == nil {
		t.Fatal("restart allowed overwriting a completed check")
	}
}
