//go:build integration

package integration

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/research"
)

func TestR1ResearchLineageConstraints(t *testing.T) {
	db, err := sql.Open("postgres", os.Getenv("AEGIS_FIXTURE_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	owner := platform.WithActor(ctx, "r1-owner")
	editor := platform.WithActor(ctx, "r1-editor")
	c := catalog.Store{DB: db}
	a := artifact.Store{DB: db}
	r := research.Store{DB: db}
	p, err := c.CreateProject(owner, "R1 provenance fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Grant(owner, p, "r1-editor", "editor"); err != nil {
		t.Fatal(err)
	}
	m, err := c.AddMaterial(owner, p, "fixture material", "synthetic local fixture")
	if err != nil {
		t.Fatal(err)
	}
	program, err := a.Create(editor, p, m, "program", "program.bin", []byte("program"))
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := a.Create(editor, p, m, "protocol", "protocol.txt", []byte("protocol v1"))
	if err != nil {
		t.Fatal(err)
	}
	output, err := a.Create(editor, p, m, "output", "output.txt", []byte("abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := c.AddEvidence(editor, p, m, "synthetic output evidence")
	if err != nil {
		t.Fatal(err)
	}
	envID, err := createR1Execution(ctx, db, p, "r1-editor", m, program.ID, program.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	_ = envID
	obs, err := insertR1Node(ctx, db, p, "observation", "output observation", output.ID, output.Version)
	if err != nil {
		t.Fatal(err)
	}
	goal, err := insertR1Node(ctx, db, p, "goal", "test goal", protocol.ID, protocol.Version)
	if err != nil {
		t.Fatal(err)
	}
	conclusion, err := insertR1Node(ctx, db, p, "conclusion", "bounded conclusion", output.ID, output.Version)
	if err != nil {
		t.Fatal(err)
	}
	link, err := r.NewLink(editor, p, research.Link{EvidenceID: evidence, ObservationID: obs, ObservationVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	finding, err := r.NewFinding(editor, p, research.Finding{GoalID: goal, GoalVersion: 1, ConclusionID: conclusion, ConclusionVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	original, err := insertR1Execution(ctx, db, p, "r1-editor", m, program.ID, program.Version)
	if err != nil {
		t.Fatal(err)
	}
	if err = recordR1Request(ctx, db, p, original, "r1-editor", m); err != nil {
		t.Fatal(err)
	}
	retest, err := insertR1Execution(ctx, db, p, "r1-editor", m, program.ID, program.Version)
	if err != nil {
		t.Fatal(err)
	}
	if err = recordR1Request(ctx, db, p, retest, "r1-editor", m); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, original, "fixture", 0, protocol.ID, protocol.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, original, "program", 1, program.ID, program.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, original, "protocol", 0, protocol.ID, protocol.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, retest, "fixture", 0, protocol.ID, protocol.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, retest, "program", 1, program.ID, program.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, retest, "protocol", 0, protocol.ID, protocol.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, original, "stdout", 0, output.ID, output.Version, true, 6); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, retest, "stdout", 0, output.ID, output.Version, true, 6); err != nil {
		t.Fatal(err)
	}
	start, end := int64(1), int64(4)
	boundID, err := r.BindOutputEvidence(editor, p, original, "stdout", 0, evidence, obs, 1, link, &start, &end)
	if err != nil {
		t.Fatalf("valid output-bound evidence: %v", err)
	}
	replayedID, err := r.BindOutputEvidence(editor, p, original, "stdout", 0, evidence, obs, 1, link, &start, &end)
	if err != nil || replayedID != boundID {
		t.Fatalf("output evidence retry id=%d err=%v; want same id %d", replayedID, err, boundID)
	}
	badEnd := int64(7)
	if _, err = r.BindOutputEvidence(editor, p, original, "stdout", 0, evidence, obs, 1, link, &start, &badEnd); err == nil {
		t.Fatal("accepted range beyond output byte length")
	}
	if _, err = r.BindOutputEvidence(editor, p, original, "stdout", 0, evidence, obs, 1, link, &end, &start); err == nil {
		t.Fatal("accepted reversed byte range")
	}
	if _, err = r.BindOutputEvidence(editor, p, original, "stdout", 0, evidence+999, obs, 1, link, nil, nil); err == nil {
		t.Fatal("accepted mismatched evidence/link tuple")
	}
	otherProject, err := c.CreateProject(owner, "R1 foreign project fixture")
	if err != nil {
		t.Fatal(err)
	}
	otherMaterial, err := c.AddMaterial(owner, otherProject, "foreign", "synthetic foreign fixture")
	if err != nil {
		t.Fatal(err)
	}
	foreignEvidence, err := c.AddEvidence(owner, otherProject, otherMaterial, "foreign source")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.BindOutputEvidence(editor, p, original, "stdout", 0, foreignEvidence, obs, 1, link, nil, nil); err == nil {
		t.Fatal("accepted cross-project evidence")
	}
	_, err = db.ExecContext(ctx, `INSERT INTO research_execution_retests(project_id,finding_id,affected_execution_id,retest_execution_id,affected_artifact_id,affected_artifact_version,retested_artifact_id,retested_artifact_version,protocol_artifact_id,protocol_artifact_version,condition,verdict,rationale,actor)
VALUES($1,$2,$3,$4,$5,$6,$5,$6,$7,$8,'same fixed fixture','undetermined','bounded check','r1-owner')`, p, finding, original, retest, program.ID, program.Version, protocol.ID, protocol.Version)
	if err != nil {
		t.Fatalf("valid exact-version retest record: %v", err)
	}
	req := research.ExecutionRetestRequest{AffectedExecutionID: original, RetestExecutionID: retest,
		AffectedArtifactID: program.ID, AffectedArtifactVersion: program.Version,
		RetestedArtifactID: program.ID, RetestedArtifactVersion: program.Version,
		ProtocolArtifactID: protocol.ID, ProtocolArtifactVersion: protocol.Version,
		Condition: "same fixed fixture", Verdict: "conforms", Rationale: "engineering observation only"}
	if _, err = r.CreateExecutionRetest(editor, p, finding, req); err != nil {
		t.Fatalf("store retest write: %v", err)
	}
	// A failed old program run with preserved raw output is a valid negative observation;
	// only the revised run is required to succeed for a conforms assessment.
	oldFailure, err := insertR1ExecutionState(ctx, db, p, "r1-editor", m, program.ID, program.Version, "failed")
	if err != nil {
		t.Fatal(err)
	}
	if err = recordR1Request(ctx, db, p, oldFailure, "r1-editor", m); err != nil {
		t.Fatal(err)
	}
	for _, member := range []struct {
		role        string
		id, version int64
	}{{"fixture", protocol.ID, protocol.Version}, {"protocol", protocol.ID, protocol.Version}, {"program", program.ID, program.Version}} {
		ordinal := 0
		if member.role == "program" {
			ordinal = 1
		}
		if err = addR1Member(ctx, db, p, oldFailure, member.role, ordinal, member.id, member.version, false, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err = addR1Member(ctx, db, p, oldFailure, "stdout", 0, output.ID, output.Version, true, 6); err != nil {
		t.Fatal(err)
	}
	req.AffectedExecutionID = oldFailure
	if _, err = r.CreateExecutionRetest(editor, p, finding, req); err != nil {
		t.Fatalf("failed old run with raw output should be usable as a negative observation: %v", err)
	}
	req.AffectedExecutionID = original
	history, err := r.ListExecutionRetests(editor, p, finding, 0, 1)
	if err != nil || len(history.Items) != 1 || history.Next == nil {
		t.Fatalf("retest history paging: %+v err=%v", history, err)
	}
	// A distinct execution without the protocol member cannot create a retest claim.
	noProtocol, err := insertR1Execution(ctx, db, p, "r1-editor", m, program.ID, program.Version)
	if err != nil {
		t.Fatal(err)
	}
	if err = recordR1Request(ctx, db, p, noProtocol, "r1-editor", m); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, noProtocol, "fixture", 0, protocol.ID, protocol.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, noProtocol, "program", 1, program.ID, program.Version, false, 0); err != nil {
		t.Fatal(err)
	}
	if err = addR1Member(ctx, db, p, noProtocol, "stdout", 0, output.ID, output.Version, true, 6); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE executions SET state='failed' WHERE project_id=$1 AND id=$2", p, noProtocol); err != nil {
		t.Fatal(err)
	}
	req.RetestExecutionID = noProtocol
	if _, err = r.CreateExecutionRetest(editor, p, finding, req); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("conforms verdict with failed revised run = %v, want conflict", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO research_execution_retests(project_id,finding_id,affected_execution_id,retest_execution_id,affected_artifact_id,affected_artifact_version,retested_artifact_id,retested_artifact_version,protocol_artifact_id,protocol_artifact_version,condition,verdict,rationale,actor)
VALUES($1,$2,$3,$4,$5,$6,$5,$6,$7,$8,'same fixed fixture','undetermined','bounded check','r1-owner')`, p, finding, original, noProtocol, program.ID, program.Version, protocol.ID, protocol.Version)
	if err == nil {
		t.Fatal("accepted retest without protocol input member")
	}
	failedRetest, err := insertR1ExecutionState(ctx, db, p, "r1-editor", m, program.ID, program.Version, "failed")
	if err != nil {
		t.Fatal(err)
	}
	if err = recordR1Request(ctx, db, p, failedRetest, "r1-editor", m); err != nil {
		t.Fatal(err)
	}
	for _, member := range []struct {
		role        string
		id, version int64
	}{{"fixture", protocol.ID, protocol.Version}, {"protocol", protocol.ID, protocol.Version}, {"program", program.ID, program.Version}} {
		ordinal := 0
		if member.role == "program" {
			ordinal = 1
		}
		if err = addR1Member(ctx, db, p, failedRetest, member.role, ordinal, member.id, member.version, false, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err = addR1Member(ctx, db, p, failedRetest, "stdout", 0, output.ID, output.Version, true, 6); err != nil {
		t.Fatal(err)
	}
	req.RetestExecutionID = failedRetest
	if _, err = r.CreateExecutionRetest(editor, p, finding, req); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("failed revised run with output can conform: %v", err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO research_execution_retests(project_id,finding_id,affected_execution_id,retest_execution_id,affected_artifact_id,affected_artifact_version,retested_artifact_id,retested_artifact_version,protocol_artifact_id,protocol_artifact_version,condition,verdict,rationale,actor) VALUES($1,$2,$3,$4,$5,$6,$5,$6,$7,$8,'same fixture','conforms','negative revised status control','r1-owner')`, p, finding, oldFailure, failedRetest, program.ID, program.Version, protocol.ID, protocol.Version); err == nil {
		t.Fatal("database accepted failed revised run as conforms")
	}
	req.RetestExecutionID = retest
	for _, state := range []string{"running", "cancelled", "interrupted"} {
		bad, createErr := insertR1ExecutionState(ctx, db, p, "r1-editor", m, program.ID, program.Version, state)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if createErr = recordR1Request(ctx, db, p, bad, "r1-editor", m); createErr != nil {
			t.Fatal(createErr)
		}
		for _, member := range []struct {
			role        string
			id, version int64
		}{{"fixture", protocol.ID, protocol.Version}, {"protocol", protocol.ID, protocol.Version}, {"program", program.ID, program.Version}} {
			ordinal := 0
			if member.role == "program" {
				ordinal = 1
			}
			if createErr = addR1Member(ctx, db, p, bad, member.role, ordinal, member.id, member.version, false, 0); createErr != nil {
				t.Fatal(createErr)
			}
		}
		if createErr = addR1Member(ctx, db, p, bad, "stdout", 0, output.ID, output.Version, true, 6); createErr != nil {
			t.Fatal(createErr)
		}
		if _, createErr = db.ExecContext(ctx, `INSERT INTO research_execution_retests(project_id,finding_id,affected_execution_id,retest_execution_id,affected_artifact_id,affected_artifact_version,retested_artifact_id,retested_artifact_version,protocol_artifact_id,protocol_artifact_version,condition,verdict,rationale,actor) VALUES($1,$2,$3,$4,$5,$6,$5,$6,$7,$8,'same fixture','undetermined','negative terminal-state control','r1-owner')`, p, finding, original, bad, program.ID, program.Version, protocol.ID, protocol.Version); createErr == nil {
			t.Fatalf("accepted retest for %s execution", state)
		}
	}
	noOutput, err := insertR1Execution(ctx, db, p, "r1-editor", m, program.ID, program.Version)
	if err != nil {
		t.Fatal(err)
	}
	if err = recordR1Request(ctx, db, p, noOutput, "r1-editor", m); err != nil {
		t.Fatal(err)
	}
	for _, member := range []struct {
		role        string
		id, version int64
	}{{"fixture", protocol.ID, protocol.Version}, {"protocol", protocol.ID, protocol.Version}, {"program", program.ID, program.Version}} {
		ordinal := 0
		if member.role == "program" {
			ordinal = 1
		}
		if err = addR1Member(ctx, db, p, noOutput, member.role, ordinal, member.id, member.version, false, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO research_execution_retests(project_id,finding_id,affected_execution_id,retest_execution_id,affected_artifact_id,affected_artifact_version,retested_artifact_id,retested_artifact_version,protocol_artifact_id,protocol_artifact_version,condition,verdict,rationale,actor) VALUES($1,$2,$3,$4,$5,$6,$5,$6,$7,$8,'same fixture','conforms','negative output control','r1-owner')`, p, finding, original, noOutput, program.ID, program.Version, protocol.ID, protocol.Version); err == nil {
		t.Fatal("accepted retest execution without actual output")
	}
	var differentEnv int64
	if err = db.QueryRowContext(ctx, `INSERT INTO execution_environments(adapter,tool,tool_version,digest,runtime_os,arch,cpu_count,slots,conditions,health) VALUES('fixture','other-arch','2','fixture','linux','arm64',1,1,'{}','ready') RETURNING id`).Scan(&differentEnv); err != nil {
		t.Fatal(err)
	}
	var programSHA string
	if err = db.QueryRowContext(ctx, "SELECT encode(sha256,'hex') FROM artifact_versions WHERE project_id=$1 AND artifact_id=$2 AND version=$3", p, program.ID, program.Version).Scan(&programSHA); err != nil {
		t.Fatal(err)
	}
	different, err := insertR1ExecutionWithEnv(ctx, db, p, "r1-editor", m, program.ID, program.Version, programSHA, differentEnv, "succeeded", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = recordR1Request(ctx, db, p, different, "r1-editor", m); err != nil {
		t.Fatal(err)
	}
	for _, member := range []struct {
		role        string
		id, version int64
	}{{"fixture", protocol.ID, protocol.Version}, {"protocol", protocol.ID, protocol.Version}, {"program", program.ID, program.Version}} {
		ordinal := 0
		if member.role == "program" {
			ordinal = 1
		}
		if err = addR1Member(ctx, db, p, different, member.role, ordinal, member.id, member.version, false, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err = addR1Member(ctx, db, p, different, "stdout", 0, output.ID, output.Version, true, 6); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO research_execution_retests(project_id,finding_id,affected_execution_id,retest_execution_id,affected_artifact_id,affected_artifact_version,retested_artifact_id,retested_artifact_version,protocol_artifact_id,protocol_artifact_version,condition,verdict,rationale,actor) VALUES($1,$2,$3,$4,$5,$6,$5,$6,$7,$8,'same fixture','undetermined','environment mismatch control','r1-owner')`, p, finding, original, different, program.ID, program.Version, protocol.ID, protocol.Version); err == nil {
		t.Fatal("accepted retest with different runtime architecture")
	}
	var count int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM research_output_evidence WHERE project_id=$1 AND execution_id=$2", p, original).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate/error path changed evidence rows: count=%d err=%v", count, err)
	}
	if _, err = db.ExecContext(ctx, "DELETE FROM members WHERE project_id=$1 AND actor='r1-editor'", p); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ListExecutionRetests(editor, p, finding, 0, 10); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("removed author could still read project history: %v", err)
	}
	if err = c.Grant(owner, p, "r1-editor", "viewer"); err != nil {
		t.Fatal(err)
	}
	if _, err = r.CreateExecutionRetest(editor, p, finding, req); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("re-added viewer inherited editor write access: %v", err)
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM research_execution_retests WHERE project_id=$1 AND finding_id=$2", p, finding).Scan(&count); err != nil || count != 3 {
		t.Fatalf("member removal lost immutable history: %d err=%v", count, err)
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM research_output_evidence WHERE project_id=$1 AND execution_id=$2 AND created_by='r1-editor'", p, original).Scan(&count); err != nil || count != 1 {
		t.Fatalf("member removal lost output provenance: %d err=%v", count, err)
	}
}

func createR1Execution(ctx context.Context, db *sql.DB, p int64, actor string, m, program int64, sha string) (int64, error) {
	var env int64
	if err := db.QueryRowContext(ctx, `INSERT INTO execution_environments(adapter,tool,tool_version,digest,runtime_os,arch,cpu_count,slots,conditions,health) VALUES('fixture','r1','1','fixture','linux','amd64',1,1,'{}','ready') RETURNING id`).Scan(&env); err != nil {
		return 0, err
	}
	return insertR1ExecutionWithEnv(ctx, db, p, actor, m, program, 1, sha, env, "succeeded", true)
}
func insertR1Execution(ctx context.Context, db *sql.DB, p int64, actor string, m, program, version int64) (int64, error) {
	var sha string
	if err := db.QueryRowContext(ctx, "SELECT encode(sha256,'hex') FROM artifact_versions WHERE project_id=$1 AND artifact_id=$2 AND version=$3", p, program, version).Scan(&sha); err != nil {
		return 0, err
	}
	var env int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM execution_environments WHERE adapter='fixture' ORDER BY id LIMIT 1").Scan(&env); err != nil {
		return 0, err
	}
	return insertR1ExecutionWithEnv(ctx, db, p, actor, m, program, version, sha, env, "succeeded", true)
}
func insertR1ExecutionState(ctx context.Context, db *sql.DB, p int64, actor string, m, program, version int64, state string) (int64, error) {
	var sha string
	if err := db.QueryRowContext(ctx, "SELECT encode(sha256,'hex') FROM artifact_versions WHERE project_id=$1 AND artifact_id=$2 AND version=$3", p, program, version).Scan(&sha); err != nil {
		return 0, err
	}
	var env int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM execution_environments WHERE adapter='fixture' ORDER BY id LIMIT 1").Scan(&env); err != nil {
		return 0, err
	}
	return insertR1ExecutionWithEnv(ctx, db, p, actor, m, program, version, sha, env, state, state != "running")
}
func insertR1ExecutionWithEnv(ctx context.Context, db *sql.DB, p int64, actor string, m, program, version int64, sha string, env int64, state string, finished bool) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `INSERT INTO executions(project_id,actor,request_key,grant_generation,environment_id,artifact_id,artifact_version,material_id,expected_sha256,pace_ms,timeout_ms,state,finished_at)
	VALUES($1,$2,md5(random()::text),1,$3,$4,$5,$6,$7,0,1000,$8,CASE WHEN $9 THEN clock_timestamp() END) RETURNING id`, p, actor, env, program, version, m, sha, state, finished).Scan(&id)
	return id, err
}

func recordR1Request(ctx context.Context, db *sql.DB, p, execution int64, actor string, material int64) error {
	var definition int64
	if err := db.QueryRowContext(ctx, `INSERT INTO workflow_definitions(project_id,key,created_by) VALUES($1,'r1-lineage-fixture',$2) ON CONFLICT(project_id,key) DO UPDATE SET revision=workflow_definitions.revision RETURNING id`, p, actor).Scan(&definition); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO workflow_definition_versions(project_id,definition_id,version,contract_version,key,steps,digest,created_by) VALUES($1,$2,1,1,'r1-lineage-fixture','[]',repeat('a',64),$3) ON CONFLICT(project_id,definition_id,version) DO NOTHING`, p, definition, actor); err != nil {
		return err
	}
	var run int64
	err := db.QueryRowContext(ctx, `INSERT INTO workflow_runs(project_id,definition_id,definition_version,actor,actor_generation,request_key,fingerprint,material_id,material_sha256,state) VALUES($1,$2,1,$3,1,$4,repeat('b',64),$5,repeat('c',64),'succeeded') RETURNING id`, p, definition, actor, "r1-run-"+strconv.FormatInt(execution, 10), material).Scan(&run)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO r1_execution_requests(project_id,execution_id,run_id,tool,deployment_digest,tool_generation,member_generation) VALUES($1,$2,$3,'fixture-test',repeat('d',64),1,1)`, p, execution, run)
	return err
}
func insertR1Node(ctx context.Context, db *sql.DB, p int64, kind, label string, artifactID, version int64) (int64, error) {
	var id int64
	if err := db.QueryRowContext(ctx, `INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES($1,'exploration',$2,$3) RETURNING id`, p, kind, label).Scan(&id); err != nil {
		return 0, err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES($1,$2,1,'exploration',$3,$4,$5)`, p, id, label, artifactID, version)
	return id, err
}
func addR1Member(ctx context.Context, db *sql.DB, p, execution int64, role string, ordinal int, artifactID, version int64, isOutput bool, length int64) error {
	if isOutput {
		_, err := db.ExecContext(ctx, `INSERT INTO execution_output_members(project_id,execution_id,role,ordinal,artifact_id,artifact_version,byte_length) VALUES($1,$2,$3,$4,$5,$6,$7)`, p, execution, role, ordinal, artifactID, version, length)
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO execution_input_members(project_id,execution_id,role,ordinal,artifact_id,artifact_version) VALUES($1,$2,$3,$4,$5,$6)`, p, execution, role, ordinal, artifactID, version)
	return err
}
