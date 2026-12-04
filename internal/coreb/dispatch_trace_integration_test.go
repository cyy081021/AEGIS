//go:build integration

package coreb

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	_ "github.com/lib/pq"
)

type dispatchCountProvider struct{ calls atomic.Int32 }

func (p *dispatchCountProvider) Identity() string { return "fixture-model" }
func (p *dispatchCountProvider) Invoke(context.Context, []agentruntime.Message, int) (agentruntime.Draft, error) {
	p.calls.Add(1)
	return agentruntime.Draft{Summary: "fixture", Citations: []int{1}}, nil
}

func TestDispatchDiagnosticsIntegration(t *testing.T) {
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
	db.SetMaxOpenConns(8)
	base := platform.WithActor(context.Background(), "editor")
	var generation int64
	if err = db.QueryRowContext(base, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor='editor' AND present`, project).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	const zero = "0000000000000000000000000000000000000000000000000000000000000000"
	seed := func(label string, badAssembly bool) pending {
		t.Helper()
		tx, e := db.BeginTx(base, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		snapshot := `{"config":{"capability":"model.invoke"},"assembly":{}}`
		if badAssembly {
			snapshot = `{"config":{"capability":"model.invoke"},"assembly":"not-an-object"}`
		}
		var manifest, conv, inv int64
		if e = tx.QueryRowContext(base, `INSERT INTO coreb_manifests(project_id,profile,profile_version,snapshot,digest,created_by) VALUES($1,$2,1,$3::jsonb,$4,'editor') RETURNING id`, project, "dispatch-test-"+label, snapshot, zero).Scan(&manifest); e != nil {
			t.Fatal(e)
		}
		if e = tx.QueryRowContext(base, `INSERT INTO coreb_conversations(project_id,actor,actor_generation,request_key,fingerprint,manifest_id,manifest_version,state) VALUES($1,'editor',$2,$3,$4,$5,1,'open') RETURNING id`, project, generation, "dispatch-"+label, zero, manifest).Scan(&conv); e != nil {
			t.Fatal(e)
		}
		if _, e = tx.ExecContext(base, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content) VALUES($1,$2,1,'user','fixture')`, project, conv); e != nil {
			t.Fatal(e)
		}
		if e = tx.QueryRowContext(base, `INSERT INTO coreb_invocations(project_id,conversation_id,request_key,fingerprint,user_seq,source_count,state,context_digest,provider,model,prompt,user_data,effective_messages,input_sha256,actor_generation,model_generation,grant_generation) VALUES($1,$2,$3,$4,1,1,'accepted',$4,'local','fixture-model','fixture-system','','[]',$4,$5,1,1) RETURNING id`, project, conv, "dispatch-inv-"+label, zero, generation).Scan(&inv); e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(); e != nil {
			t.Fatal(e)
		}
		return pending{project: project, conversation: conv, invocation: inv, actor: "editor"}
	}
	provider := &dispatchCountProvider{}
	store := Store{DB: db, Providers: agentruntime.Providers{"local": provider}}
	invokeLogged := func(p pending, timeout time.Duration) string {
		t.Helper()
		var b bytes.Buffer
		prior := log.Writer()
		log.SetOutput(&b)
		ctx, cancel := context.WithTimeout(base, timeout)
		defer cancel()
		store.invoke(ctx, p)
		log.SetOutput(prior)
		var final string
		for _, line := range strings.Split(b.String(), "\n") {
			if strings.Contains(line, "coreb_dispatch ") && strings.Contains(line, "invocation="+strconv.FormatInt(p.invocation, 10)) && !strings.Contains(line, "outcome=enter") {
				final = line
			}
		}
		if final != "" {
			return final
		}
		t.Fatalf("no final diagnostic for invocation %d: %s", p.invocation, b.String())
		return ""
	}
	assertDiagnostic := func(line string, stage, outcome, class string) {
		t.Helper()
		for _, part := range []string{"stage=" + stage, "outcome=" + outcome, "error_class=" + class} {
			if !strings.Contains(line, part) {
				t.Fatalf("diagnostic missing %q: %s", part, line)
			}
		}
	}

	pool := seed("pool", false)
	db.SetMaxOpenConns(1)
	held, e := db.Conn(base)
	if e != nil {
		t.Fatal(e)
	}
	line := invokeLogged(pool, 150*time.Millisecond)
	held.Close()
	db.SetMaxOpenConns(8)
	assertDiagnostic(line, "db_connection", "error", "deadline_exceeded")

	owner := seed("owner", false)
	ownerConn, e := db.Conn(base)
	if e != nil {
		t.Fatal(e)
	}
	var locked bool
	if e = ownerConn.QueryRowContext(base, `SELECT pg_try_advisory_lock(hashtextextended('coreb:invocation:'||$1::text,0))`, owner.invocation).Scan(&locked); e != nil || !locked {
		ownerConn.Close()
		t.Fatalf("owner lock %v %v", locked, e)
	}
	line = invokeLogged(owner, time.Second)
	var unlocked bool
	_ = ownerConn.QueryRowContext(base, `SELECT pg_advisory_unlock(hashtextextended('coreb:invocation:'||$1::text,0))`, owner.invocation).Scan(&unlocked)
	ownerConn.Close()
	assertDiagnostic(line, "owner_lock", "owner_busy", "none")

	rowLocked := seed("row-lock", false)
	lockTx, e := db.BeginTx(base, nil)
	if e != nil {
		t.Fatal(e)
	}
	var lockedConversation int64
	if e = lockTx.QueryRowContext(base, `SELECT id FROM coreb_conversations WHERE project_id=$1 AND id=$2 FOR UPDATE`, rowLocked.project, rowLocked.conversation).Scan(&lockedConversation); e != nil {
		lockTx.Rollback()
		t.Fatal(e)
	}
	line = invokeLogged(rowLocked, 200*time.Millisecond)
	if e = lockTx.Rollback(); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(line, "stage=conversation_lock") || !strings.Contains(line, "outcome=error") ||
		!(strings.Contains(line, "error_class=deadline_exceeded") || strings.Contains(line, "error_class=*pq.Error sqlstate=57014")) {
		t.Fatalf("row-lock deadline diagnostic did not identify the lock wait: %s", line)
	}

	assembly := seed("assembly", true)
	line = invokeLogged(assembly, 2*time.Second)
	assertDiagnostic(line, "assembly_decode", "error", "*json.UnmarshalTypeError")
	if got := provider.calls.Load(); got != 0 {
		t.Fatalf("provider called %d times in pre-dispatch fault tests", got)
	}
	for _, p := range []pending{pool, owner, rowLocked, assembly} {
		var state string
		if e = db.QueryRowContext(base, `SELECT state FROM coreb_invocations WHERE project_id=$1 AND id=$2`, p.project, p.invocation).Scan(&state); e != nil {
			t.Fatal(e)
		}
		if state != "accepted" {
			t.Fatalf("diagnostic case %d changed invocation to %s", p.invocation, state)
		}
	}
}
