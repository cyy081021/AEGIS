//go:build integration

package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	_ "github.com/lib/pq"
)

// This exercise consumes a real inline T1 fixture after the isolated service
// exits. It cannot generate HTTP, change a finished result, or seed an Invoke.
func TestAUD017SignedReceiptReplayFence(t *testing.T) {
	dsn := os.Getenv("AEGIS_AUD017_FIXTURE_DSN")
	if dsn == "" {
		t.Skip("requires an isolated, fenced T1 fixture")
	}
	inv, err := strconv.ParseInt(os.Getenv("AEGIS_AUD017_FIXTURE_INVOCATION"), 10, 64)
	if err != nil || inv <= 0 {
		t.Fatal("invalid isolated Invocation fixture")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var p pending
	var state string
	err = db.QueryRowContext(ctx, `SELECT i.project_id,i.conversation_id,i.id,c.actor,i.state
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		WHERE i.id=$1 AND i.result_use_contract=$2`, inv, signedResultUse).
		Scan(&p.project, &p.conversation, &p.invocation, &p.actor, &state)
	if err != nil {
		t.Fatal(err)
	}
	store := Store{DB: db}
	ctx = platform.WithActor(ctx, p.actor)
	conn, finish := store.invocationOwner(ctx, p.invocation)
	if conn == nil {
		t.Fatal("isolated Invocation owner unavailable")
	}
	defer finish()
	if state != "running" {
		if _, err = store.settleSignedResultTx(ctx, conn, p); err != nil {
			t.Fatal(err)
		}
		return
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := loadSignedResponse(ctx, tx, p)
	_ = tx.Rollback()
	if err != nil || r.storage != "inline" {
		t.Fatalf("fixture inline receipt unavailable: %v", err)
	}
	if err = json.Unmarshal(r.raw, &r.meta); err != nil {
		t.Fatal(err)
	}
	r.meta.Body = r.inline
	if err = store.captureSignedResponse(ctx, conn, p, r.request, agentruntime.ContractReply{SignedHTTP: &r.meta}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("AEGIS_AUD017_FIXTURE_CONFLICT") == "1" {
		// An independently checked, conflicting duplicate with the original
		// Invocation identity must leave the original receipt immutable.
		r.meta.Body = []byte("different isolated fixture receipt")
		r.meta.BodyBytes = int64(len(r.meta.Body))
		r.meta.BytesSeen = r.meta.BodyBytes
		r.meta.SHA256 = requestHash(r.meta.Body)
		if err = store.captureSignedResponse(ctx, conn, p, r.request, agentruntime.ContractReply{SignedHTTP: &r.meta}); err != nil {
			t.Fatal(err)
		}
	}
}
