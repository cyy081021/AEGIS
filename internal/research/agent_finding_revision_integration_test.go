//go:build integration

package research

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
	_ "github.com/lib/pq"
)

// Called after the real-service revision fixture has produced two immutable
// assessments. Every probe is rolled back: no extra model/tool operations and
// no synthetic review is left in the service's history.
func TestAgentFindingRevisionStoredReplay(t *testing.T) {
	dsn := os.Getenv("AEGIS_FIXTURE_DSN")
	project, _ := strconv.ParseInt(os.Getenv("AEGIS_FIXTURE_PROJECT"), 10, 64)
	runID, _ := strconv.ParseInt(os.Getenv("AEGIS_FIXTURE_RUN"), 10, 64)
	if dsn == "" || project <= 0 || runID <= 0 {
		t.Skip("revision fixture required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var checkpoint, planRaw []byte
	var actor string
	if err := db.QueryRow(`SELECT actor,checkpoint,plan FROM export_check_runs WHERE project_id=$1 AND id=$2`, project, runID).Scan(&actor, &checkpoint, &planRaw); err != nil {
		t.Fatal(err)
	}
	var plan struct {
		GoalID      int64 `json:"goal_id"`
		GoalVersion int64 `json:"goal_version"`
	}
	var cp struct {
		Findings []struct {
			Record     AgentFindingRecord `json:"record"`
			Invocation int64              `json:"invocation_id"`
			Assessment struct {
				Title string `json:"title"`
			} `json:"assessment"`
		} `json:"model_findings"`
	}
	if json.Unmarshal(planRaw, &plan) != nil || json.Unmarshal(checkpoint, &cp) != nil || len(cp.Findings) != 2 {
		t.Fatal("expected two service assessments")
	}
	ctx := platform.WithActor(context.Background(), actor)
	first, last := cp.Findings[0], cp.Findings[1]
	read := func(record AgentFindingRecord) ([]byte, string, []AgentFindingEvidence) {
		var body []byte
		var title string
		if err := db.QueryRow(`SELECT av.content,v.label FROM graph_node_versions v JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(v.project_id,v.artifact_id,v.artifact_version) WHERE v.project_id=$1 AND v.node_id=$2 AND v.version=$3`, project, record.ConclusionID, record.ConclusionVersion).Scan(&body, &title); err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT l.observation_id,l.observation_version,l.id FROM finding_evidence_set_items i JOIN observation_evidence l ON (l.project_id,l.id)=(i.project_id,i.link_id) WHERE i.project_id=$1 AND i.finding_id=$2 AND i.version=$3 ORDER BY l.id`, project, record.FindingID, record.EvidenceSetVersion)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var links []AgentFindingEvidence
		for rows.Next() {
			var link AgentFindingEvidence
			if err := rows.Scan(&link.ObservationID, &link.ObservationVersion, &link.LinkID); err != nil {
				t.Fatal(err)
			}
			links = append(links, link)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return body, title, links
	}
	oldRaw, oldTitle, oldLinks := read(first.Record)
	newRaw, newTitle, newLinks := read(last.Record)
	var document map[string]json.RawMessage
	if json.Unmarshal(newRaw, &document) != nil {
		t.Fatal("invalid revision artifact")
	}
	delete(document, "agent_decision")
	newRaw, _ = json.Marshal(document)
	t.Run("original creation replay after revision", func(t *testing.T) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		got, err := RecordAgentFindingTx(ctx, tx, project, plan.GoalID, plan.GoalVersion, runID, first.Invocation, oldRaw, oldTitle, oldLinks)
		if err != nil || !reflect.DeepEqual(got, first.Record) {
			t.Fatalf("old replay: %+v %v", got, err)
		}
	})
	t.Run("revision replay and changed request", func(t *testing.T) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		got, err := ReviseAgentFindingTx(ctx, tx, project, plan.GoalID, plan.GoalVersion, runID, last.Invocation, first.Record, first.Record.FindingRevision, newRaw, newTitle, newLinks)
		if err != nil || !reflect.DeepEqual(got, last.Record) {
			t.Fatalf("revision replay: %+v %v", got, err)
		}
		if _, err := ReviseAgentFindingTx(ctx, tx, project, plan.GoalID, plan.GoalVersion, runID, last.Invocation, first.Record, first.Record.FindingRevision, newRaw, newTitle+" changed", newLinks); err == nil {
			t.Fatal("same Invocation changed content accepted")
		}
		if _, err := ReviseAgentFindingTx(ctx, tx, project, plan.GoalID, plan.GoalVersion, runID, last.Invocation, last.Record, last.Record.FindingRevision, newRaw, newTitle, newLinks); err == nil {
			t.Fatal("same Invocation accepted a second revision")
		}
	})
	t.Run("stale revision and unauthorized actor", func(t *testing.T) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := ReviseAgentFindingTx(ctx, tx, project, plan.GoalID, plan.GoalVersion, runID, last.Invocation+1000000, first.Record, first.Record.FindingRevision, newRaw, newTitle, newLinks); err == nil {
			t.Fatal("stale previous accepted")
		}
		denied := platform.WithActor(context.Background(), "revision-test-outsider")
		if _, err := ReviseAgentFindingTx(denied, tx, project, plan.GoalID, plan.GoalVersion, runID, last.Invocation, last.Record, last.Record.FindingRevision, newRaw, newTitle, newLinks); err == nil {
			t.Fatal("outsider accepted")
		}
	})
	t.Run("old acceptance becomes noncurrent without deleting review", func(t *testing.T) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		// Rollback-only historical fixture, not an Agent-created human decision.
		var revision, reviewID int64
		if err := tx.QueryRowContext(ctx, `UPDATE findings SET status='confirmed',revision=revision+1 WHERE project_id=$1 AND id=$2 RETURNING revision`, project, last.Record.FindingID).Scan(&revision); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO finding_reviews(project_id,finding_id,revision,status,rationale,actor,evidence_set_version) VALUES($1,$2,$3,'confirmed','rollback-only historical compatibility fixture',$4,$5) RETURNING id`, project, last.Record.FindingID, revision, actor, last.Record.EvidenceSetVersion).Scan(&reviewID); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO goal_acceptances(project_id,finding_id,review_id,actor,rationale) VALUES($1,$2,$3,$4,'rollback-only fixture')`, project, last.Record.FindingID, reviewID, actor); err != nil {
			t.Fatal(err)
		}
		got, err := ReviseAgentFindingTx(ctx, tx, project, plan.GoalID, plan.GoalVersion, runID, last.Invocation+1000001, last.Record, revision, newRaw, newTitle, newLinks)
		if err != nil || got.FindingRevision != revision+1 || got.ConclusionVersion != last.Record.ConclusionVersion+1 {
			t.Fatalf("CAS vs conclusion versions: %+v %v", got, err)
		}
		var current bool
		var state string
		if err := tx.QueryRowContext(ctx, `SELECT NOT f.archived AND f.revision=r.revision,f.status FROM findings f JOIN finding_reviews r ON (r.project_id,r.finding_id)=(f.project_id,f.id) WHERE f.project_id=$1 AND f.id=$2 AND r.id=$3`, project, last.Record.FindingID, reviewID).Scan(&current, &state); err != nil {
			t.Fatal(err)
		}
		if current || state != "candidate" {
			t.Fatal("old acceptance stayed current")
		}
	})
}
