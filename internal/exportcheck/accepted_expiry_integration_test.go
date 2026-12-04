//go:build integration

package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
	_ "github.com/lib/pq"
)

// This uses the disposable PostgreSQL/project created by
// integration/question_ledger_roundtrip.py. Rows are deliberately seeded at
// the storage boundary so the test never dispatches a provider request.
func TestExpireAcceptedIntegration(t *testing.T) {
	dsn := os.Getenv("AEGIS_FIXTURE_DSN")
	project, err := strconv.ParseInt(os.Getenv("AEGIS_FIXTURE_PROJECT"), 10, 64)
	if dsn == "" || err != nil || project <= 0 {
		t.Skip("fixture DSN/project required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := platform.WithActor(context.Background(), "editor")
	var generation int64
	if err = db.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor='editor' AND present`, project).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	const z = "0000000000000000000000000000000000000000000000000000000000000000"
	seed := func(label, state, age string) (int64, int64) {
		t.Helper()
		var conv, inv int64
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		var manifest int64
		e = tx.QueryRowContext(ctx, `INSERT INTO coreb_manifests(project_id,profile,profile_version,snapshot,digest,created_by) VALUES($1,$2,1,'{}'::jsonb,$3,'editor') RETURNING id`, project, "expire-test-"+label, z).Scan(&manifest)
		if e != nil {
			t.Fatal(e)
		}
		e = tx.QueryRowContext(ctx, `INSERT INTO coreb_conversations(project_id,actor,actor_generation,request_key,fingerprint,manifest_id,manifest_version,state) VALUES($1,'editor',$2,$3,$4,$5,1,'open') RETURNING id`, project, generation, "expire-"+label, z, manifest).Scan(&conv)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content) VALUES($1,$2,1,'user','fixture')`, project, conv); e != nil {
			t.Fatal(e)
		}
		e = tx.QueryRowContext(ctx, `INSERT INTO coreb_invocations(project_id,conversation_id,request_key,fingerprint,user_seq,source_count,state,context_digest,provider,model,prompt,user_data,effective_messages,input_sha256,actor_generation,model_generation,grant_generation,created_at) VALUES($1,$2,$3,$4,1,1,$5,$4,'local','fixture','fixture','','[]',$4,$6,1,1,clock_timestamp()-($7 * interval '1 second')) RETURNING id`, project, conv, "expire-inv-"+label, z, state, generation, age).Scan(&inv)
		if e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(); e != nil {
			t.Fatal(e)
		}
		return conv, inv
	}
	store := coreb.Store{DB: db}
	oldConv, oldInv := seed("old", "accepted", "130")
	changed, e := store.ExpireAccepted(ctx, project, oldConv, oldInv)
	if e != nil || !changed {
		t.Fatalf("old accepted: changed=%v err=%v", changed, e)
	}
	assertState := func(id int64, want string) {
		t.Helper()
		var got string
		if e := db.QueryRowContext(ctx, "SELECT state FROM coreb_invocations WHERE project_id=$1 AND id=$2", project, id).Scan(&got); e != nil || got != want {
			t.Fatalf("state=%q want %q err=%v", got, want, e)
		}
	}
	assertState(oldInv, "timed_out")
	// Resume uses the same expiry path before provider configuration or dispatch.
	resumeConv, resumeInv := seed("resume", "accepted", "130")
	if e = store.Resume(ctx); e != nil {
		t.Fatalf("resume: %v", e)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var state string
		if e = db.QueryRowContext(ctx, `SELECT state FROM coreb_invocations WHERE project_id=$1 AND id=$2`, project, resumeInv).Scan(&state); e != nil {
			t.Fatal(e)
		}
		if state == "timed_out" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Resume did not expire stale accepted invocation; state=%s conversation=%d", state, resumeConv)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var dispatches int
	if e = db.QueryRowContext(ctx, `SELECT count(*) FROM coreb_provider_dispatches WHERE project_id=$1 AND invocation_id=$2`, project, resumeInv).Scan(&dispatches); e != nil || dispatches != 0 {
		t.Fatalf("Resume dispatch rows=%d err=%v", dispatches, e)
	}
	// The terminal transition releases the one-pending-turn index for this
	// conversation; a later accepted turn can be admitted independently.
	if _, e = db.ExecContext(ctx, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content) VALUES($1,$2,2,'user','follow up')`, project, oldConv); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, `INSERT INTO coreb_invocations(project_id,conversation_id,request_key,fingerprint,user_seq,source_count,state,context_digest,provider,model,prompt,user_data,effective_messages,input_sha256,actor_generation,model_generation,grant_generation) VALUES($1,$2,'expire-followup',$3,2,1,'accepted',$3,'local','fixture','fixture','','[]',$3,$4,1,1)`, project, oldConv, z, generation); e != nil {
		t.Fatalf("follow-up accepted insert: %v", e)
	}
	var auditCount int
	if e = db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE project_id=$1 AND object_id=$2 AND action='coreb.invocation.accepted_timeout'`, project, oldInv).Scan(&auditCount); e != nil || auditCount != 1 {
		t.Fatalf("audit count=%d err=%v", auditCount, e)
	}
	changed, e = store.ExpireAccepted(ctx, project, oldConv, oldInv)
	if e != nil || changed {
		t.Fatalf("repeat: changed=%v err=%v", changed, e)
	}
	if e = db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE project_id=$1 AND object_id=$2 AND action='coreb.invocation.accepted_timeout'`, project, oldInv).Scan(&auditCount); e != nil || auditCount != 1 {
		t.Fatalf("repeat audit count=%d err=%v", auditCount, e)
	}
	for _, tc := range []struct{ label, state, age string }{{"fresh", "accepted", "10"}, {"running", "running", "130"}} {
		c, i := seed(tc.label, tc.state, tc.age)
		changed, e = store.ExpireAccepted(ctx, project, c, i)
		if e != nil || changed {
			t.Fatalf("%s: changed=%v err=%v", tc.label, changed, e)
		}
		assertState(i, tc.state)
	}
	// Only an editor or owner may expire a stale invocation.
	forbiddenConv, forbiddenInv := seed("forbidden", "accepted", "130")
	if _, e = store.ExpireAccepted(platform.WithActor(context.Background(), "viewer"), project, forbiddenConv, forbiddenInv); e == nil {
		t.Fatal("viewer unexpectedly expired accepted invocation")
	}
	assertState(forbiddenInv, "accepted")
	// Exercise the production readDecision entry: it expires the invocation,
	// observes its terminal state and persists awaiting_model -> blocked.
	readConv, readInv := seed("read-decision", "accepted", "130")
	cp, e := json.Marshal(checkpoint{ConversationID: readConv, Invocations: []Round{{ID: readInv, Snapshot: 1, State: "accepted"}}})
	if e != nil {
		t.Fatal(e)
	}
	var runID int64
	e = db.QueryRowContext(ctx, `INSERT INTO export_check_runs(project_id,actor,member_generation,request_key,plan,checkpoint,state,deadline) VALUES($1,'editor',$2,'expire-read-decision','{}'::jsonb,$3::jsonb,'awaiting_model',$4) RETURNING id`, project, generation, string(cp), time.Now().Add(time.Hour)).Scan(&runID)
	if e != nil {
		t.Fatal(e)
	}
	r := run{id: runID, project: project, revision: 1, actor: "editor", state: "awaiting_model", checkpoint: checkpoint{ConversationID: readConv, Invocations: []Round{{ID: readInv, Snapshot: 1, State: "accepted"}}}}
	svc := Service{DB: db, Conversation: store}
	if e = svc.readDecision(ctx, &r); e != nil {
		t.Fatalf("readDecision: %v", e)
	}
	if r.state != "blocked" || r.Reason != "invocation_timed_out" {
		t.Fatalf("run state=%q reason=%q", r.state, r.Reason)
	}
	var persistedState, persistedReason string
	if e = db.QueryRowContext(ctx, `SELECT state,checkpoint->>'reason' FROM export_check_runs WHERE project_id=$1 AND id=$2`, project, runID).Scan(&persistedState, &persistedReason); e != nil || persistedState != "blocked" || persistedReason != "invocation_timed_out" {
		t.Fatalf("persisted run state=%q reason=%q err=%v", persistedState, persistedReason, e)
	}
	assertState(readInv, "timed_out")
	rollbackConv, rollbackInv := seed("rollback", "accepted", "130")
	if _, e = db.ExecContext(ctx, `ALTER TABLE audit_events ADD CONSTRAINT expire_audit_fault CHECK(action <> 'coreb.invocation.accepted_timeout') NOT VALID`); e != nil {
		t.Fatal(e)
	}
	_, e = store.ExpireAccepted(ctx, project, rollbackConv, rollbackInv)
	if _, dropErr := db.ExecContext(ctx, `ALTER TABLE audit_events DROP CONSTRAINT expire_audit_fault`); dropErr != nil {
		t.Fatal(dropErr)
	}
	if e == nil {
		t.Fatal("expected injected audit failure")
	}
	assertState(rollbackInv, "accepted")
	lockConv, lockInv := seed("lock", "accepted", "130")
	lock, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	var locked bool
	if e = lock.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('coreb:invocation:'||$1::text,0))`, lockInv).Scan(&locked); e != nil || !locked {
		lock.Rollback()
		t.Fatalf("lock acquired=%v err=%v", locked, e)
	}
	changed, e = store.ExpireAccepted(ctx, project, lockConv, lockInv)
	if e != nil || changed {
		lock.Rollback()
		t.Fatalf("competing owner: changed=%v err=%v", changed, e)
	}
	if e = lock.Rollback(); e != nil {
		t.Fatal(e)
	}
	assertState(lockInv, "accepted")
}
