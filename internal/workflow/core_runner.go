package workflow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Dispatch advances durable Core-A runs. It contains no autonomous tool or
// provider calls; document checks are delegated to the existing fenced Job
// worker, and context extraction is delegated to ContextManager.
func (c *Core) Dispatch(ctx context.Context, slots int, reconcile ...func(context.Context) error) error {
	if c == nil || c.DB == nil || slots < 1 || slots > MaxWorkers {
		return platform.ErrInvalid
	}
	ctx = platform.WithActor(ctx, SchedulerActor)
	var wg sync.WaitGroup
	for i := 0; i < slots; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for ctx.Err() == nil {
				if err := c.RunOnce(ctx); err != nil && !errors.Is(err, platform.ErrConflict) && !errors.Is(err, sql.ErrNoRows) {
					log.Printf("workflow coordinator: %v", err)
				}
				if slot == 0 {
					for _, update := range reconcile {
						if err := update(ctx); err != nil && ctx.Err() == nil {
							log.Printf("workflow reconciliation: %v", err)
						}
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}(i)
	}
	wg.Wait()
	return nil
}

// RunOnce processes at most one automatic step or one completed bound Job.
func (c *Core) RunOnce(ctx context.Context) error {
	if c == nil || c.DB == nil {
		return platform.ErrInvalid
	}
	const pageSize = 100
	type runRef struct {
		project, id int64
		updated     time.Time
	}
	var cursor runRef
	for {
		rows, err := c.DB.QueryContext(ctx, `SELECT r.project_id,r.id,r.updated_at FROM workflow_runs r
			JOIN members m ON m.project_id=r.project_id AND m.actor=$1 AND m.role IN ('owner','editor')
			WHERE (r.state IN ('queued','running','cancelling') OR (r.state='waiting_review'
				AND EXISTS (SELECT 1 FROM workflow_context_runs b WHERE (b.project_id,b.run_id)=(r.project_id,r.id))
				AND NOT EXISTS (SELECT 1 FROM project_member_epochs e WHERE (e.project_id,e.actor,e.generation)=(r.project_id,r.actor,r.actor_generation) AND e.present)))
				AND (r.updated_at,r.id)>($2,$3)
			ORDER BY r.updated_at,r.id LIMIT $4`, platform.Actor(ctx), cursor.updated, cursor.id, pageSize)
		if err != nil {
			return err
		}
		var refs []runRef
		for rows.Next() {
			var ref runRef
			if err = rows.Scan(&ref.project, &ref.id, &ref.updated); err != nil {
				rows.Close()
				return err
			}
			refs = append(refs, ref)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, ref := range refs {
			progressed, e := c.advanceRun(ctx, ref.project, ref.id)
			if errors.Is(e, platform.ErrForbidden) || errors.Is(e, platform.ErrConflict) || errors.Is(e, sql.ErrNoRows) {
				continue
			}
			if e != nil {
				return e
			}
			if progressed {
				return nil
			}
		}
		if len(refs) < pageSize {
			return nil
		}
		cursor = refs[len(refs)-1]
	}
}

type coreRun struct {
	actor                                               string
	generation, definition, version, material, revision int64
	state                                               string
	materialSHA                                         string
}
type coreStep struct {
	key, kind, state              string
	generation, attempt, revision int64
	needsJSON                     []byte
}

func (c *Core) advanceRun(ctx context.Context, p, runID int64) (bool, error) {
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return false, err
	}
	var r coreRun
	var typed bool
	err = tx.QueryRowContext(ctx, `SELECT r.actor,r.actor_generation,r.definition_id,r.definition_version,coalesce(r.material_id,0),coalesce(r.material_sha256,''),r.state,r.revision,v.contract_version=4
		FROM workflow_runs r JOIN workflow_definition_versions v ON (v.project_id,v.definition_id,v.version)=(r.project_id,r.definition_id,r.definition_version)
		WHERE r.project_id=$1 AND r.id=$2`, p, runID).Scan(&r.actor, &r.generation, &r.definition, &r.version, &r.material, &r.materialSHA, &r.state, &r.revision, &typed)
	if err != nil {
		return false, err
	}
	if r.state == "cancelled" || r.state == "succeeded" || r.state == "failed" || r.state == "blocked" {
		return false, tx.Commit()
	}
	if r.state == "cancelling" {
		if err = tx.QueryRowContext(ctx, "SELECT state FROM workflow_runs WHERE project_id=$1 AND id=$2 FOR UPDATE", p, runID).Scan(&r.state); err != nil {
			return false, err
		}
		if r.state != "cancelling" {
			return false, tx.Commit()
		}
		if _, err = tx.ExecContext(ctx, "UPDATE workflow_runs SET state='cancelled',revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='cancelling'", p, runID); err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE jobs SET state='cancelled',lease_until=NULL,revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND managed_run_id=$2 AND state IN ('queued','running')", p, runID); err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE workflow_step_attempts SET state='cancelled',finished_at=clock_timestamp() WHERE project_id=$1 AND run_id=$2 AND state='running'", p, runID); err != nil {
			return false, err
		}
		if err = platform.Audit(ctx, tx, p, "workflow.run.cancelled", runID); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	gen, err := platform.MemberEpoch(ctx, tx, p, r.actor, "editor")
	if errors.Is(err, platform.ErrForbidden) {
		var locked int
		if lockErr := tx.QueryRowContext(ctx, "SELECT 1 FROM workflow_runs WHERE project_id=$1 AND id=$2 FOR UPDATE", p, runID).Scan(&locked); lockErr != nil {
			return false, lockErr
		}
		return c.blockRun(ctx, tx, p, runID, "membership_changed")
	}
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT actor,actor_generation,definition_id,definition_version,coalesce(material_id,0),coalesce(material_sha256,''),state,revision FROM workflow_runs WHERE project_id=$1 AND id=$2 FOR UPDATE`, p, runID).Scan(&r.actor, &r.generation, &r.definition, &r.version, &r.material, &r.materialSHA, &r.state, &r.revision)
	if err != nil {
		return false, err
	}
	if r.state != "queued" && r.state != "running" && r.state != "waiting_review" {
		return false, tx.Commit()
	}
	if gen != r.generation {
		return c.blockRun(ctx, tx, p, runID, "membership_changed")
	}
	if r.state == "waiting_review" {
		return false, tx.Commit()
	}
	if typed {
		return c.advanceTyped(ctx, tx, p, runID, r)
	}
	// Select a running checksum step first so a terminal Job can be reconciled.
	var s coreStep
	err = tx.QueryRowContext(ctx, `SELECT step_key,kind,state,generation,current_attempt,revision,needs FROM workflow_steps WHERE project_id=$1 AND run_id=$2 AND state='running' AND kind='document.checksum@1' ORDER BY step_key LIMIT 1 FOR UPDATE`, p, runID).Scan(&s.key, &s.kind, &s.state, &s.generation, &s.attempt, &s.revision, &s.needsJSON)
	if err == nil && s.kind == "document.checksum@1" {
		progressed, e := c.reconcileJob(ctx, tx, p, runID, r, s)
		if e != nil {
			return false, e
		}
		if progressed {
			return true, tx.Commit()
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	// Pure read steps can be retried with the same fixed inputs after their
	// short database lease expires. They never call an external provider.
	err = tx.QueryRowContext(ctx, `SELECT step_key,kind,state,generation,current_attempt,revision,needs FROM workflow_steps WHERE project_id=$1 AND run_id=$2 AND state='running' AND kind<>'document.checksum@1' AND (lease_until<=clock_timestamp() OR kind IN ('human.review_gate@1',$3)) ORDER BY step_key LIMIT 1 FOR UPDATE`, p, runID, contextGateKind).Scan(&s.key, &s.kind, &s.state, &s.generation, &s.attempt, &s.revision, &s.needsJSON)
	if err == nil {
		if isReviewGate(s.kind) {
			return openDocumentGate(ctx, tx, p, runID, s)
		}
		// Fence the expired executor before starting a new attempt. Reusing its
		// attempt and generation lets a slow pre-expiry worker win the checkpoint
		// CAS after this worker has taken over.
		if _, err = tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET state='failed',error_code='lease_expired',finished_at=clock_timestamp() WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$4 AND state='running'`, p, runID, s.key, s.attempt); err != nil {
			return false, err
		}
		s.generation++
		s.attempt++
		if _, err = tx.ExecContext(ctx, `UPDATE workflow_steps SET generation=$4,current_attempt=$5,lease_until=clock_timestamp()+interval '120 seconds',revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, runID, s.key, s.generation, s.attempt); err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO workflow_step_attempts(project_id,run_id,step_key,attempt,state,actor,actor_generation,step_generation) VALUES($1,$2,$3,$4,'running',$5,$6,$7)`, p, runID, s.key, s.attempt, SchedulerActor, r.generation, s.generation); err != nil {
			return false, err
		}
		if err = tx.Commit(); err != nil {
			return false, err
		}
		return true, c.executeDirect(ctx, p, runID, r, s, s.attempt)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	// Make newly unblocked nodes ready by named dependency, independent of
	// completion order across parallel branches.
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_steps s SET state='ready',revision=revision+1 WHERE s.project_id=$1 AND s.run_id=$2 AND s.state='pending' AND NOT EXISTS (
	 SELECT 1 FROM jsonb_array_elements(s.needs) n WHERE NOT EXISTS (SELECT 1 FROM workflow_checkpoints c WHERE c.project_id=s.project_id AND c.run_id=s.run_id AND c.step_key=n->>'step' AND c.outputs ? (n->>'port'))
	)`, p, runID); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET state='running',revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='queued'`, p, runID); err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT step_key,kind,state,generation,current_attempt,revision,needs FROM workflow_steps WHERE project_id=$1 AND run_id=$2 AND state='ready' ORDER BY step_key LIMIT 1 FOR UPDATE`, p, runID).Scan(&s.key, &s.kind, &s.state, &s.generation, &s.attempt, &s.revision, &s.needsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return c.reconcileRun(ctx, tx, p, runID)
	}
	if err != nil {
		return false, err
	}
	nextAttempt := s.attempt + 1
	s.attempt = nextAttempt
	leaseSQL := "NULL"
	if s.kind != "document.checksum@1" && !isReviewGate(s.kind) {
		leaseSQL = "clock_timestamp()+interval '120 seconds'"
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_steps SET state='running',current_attempt=$4,lease_until=`+leaseSQL+`,revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, runID, s.key, nextAttempt); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO workflow_step_attempts(project_id,run_id,step_key,attempt,state,actor,actor_generation,step_generation) VALUES($1,$2,$3,$4,'running',$5,$6,$7)`, p, runID, s.key, nextAttempt, SchedulerActor, r.generation, s.generation); err != nil {
		return false, err
	}
	if isReviewGate(s.kind) {
		return openDocumentGate(ctx, tx, p, runID, s)
	}
	if s.kind == "document.checksum@1" {
		var jobID int64
		requestKey := fmt.Sprintf("@core/%d/%s/%d/%d", runID, s.key, s.generation, nextAttempt)
		err = tx.QueryRowContext(ctx, `INSERT INTO jobs(project_id,material_id,state,request_key,request_actor,managed_run_id,managed_step_key,managed_actor,managed_actor_generation,managed_generation)
		 VALUES($1,$2,'queued',$3,$4,$5,$6,$7,$8,$9) RETURNING id`, p, r.material, requestKey, SchedulerActor, runID, s.key, r.actor, r.generation, s.generation).Scan(&jobID)
		if err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE workflow_step_attempts SET job_id=$4 WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$5", p, runID, s.key, jobID, nextAttempt); err != nil {
			return false, err
		}
		if err = platform.Audit(ctx, tx, p, "workflow.job.bind", runID); err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE workflow_runs SET updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2", p, runID); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, c.executeDirect(ctx, p, runID, r, s, nextAttempt)
}

func (c *Core) reconcileJob(ctx context.Context, tx *sql.Tx, p, runID int64, r coreRun, s coreStep) (bool, error) {
	var jobID, jobAttempt int64
	var state, result sql.NullString
	var attemptState string
	var jobRun sql.NullInt64
	var jobStep sql.NullString
	var jobActorGen, jobStepGen sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT coalesce(a.job_id,0),coalesce(a.job_attempt,0),j.state,j.result,a.state,j.managed_run_id,j.managed_step_key,j.managed_actor_generation,j.managed_generation FROM workflow_step_attempts a LEFT JOIN jobs j ON (j.project_id,j.id)=(a.project_id,a.job_id) WHERE a.project_id=$1 AND a.run_id=$2 AND a.step_key=$3 AND a.attempt=$4`, p, runID, s.key, s.attempt).Scan(&jobID, &jobAttempt, &state, &result, &attemptState, &jobRun, &jobStep, &jobActorGen, &jobStepGen)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return c.markOutcomeUnknown(ctx, tx, p, runID, s, "outcome_unknown")
		}
		return false, err
	}
	if !jobIDValid(jobID) || !state.Valid || !jobRun.Valid || !jobStep.Valid || !jobActorGen.Valid || !jobStepGen.Valid || jobRun.Int64 != runID || jobStep.String != s.key || jobActorGen.Int64 != r.generation || jobStepGen.Int64 != s.generation {
		return c.markOutcomeUnknown(ctx, tx, p, runID, s, "outcome_unknown")
	}
	if state.String == "succeeded" && !result.Valid {
		return c.markOutcomeUnknown(ctx, tx, p, runID, s, "outcome_unknown")
	}
	classification := classifyJobResult(state.String, attemptState, result.String, jobAttempt, r.materialSHA)
	if classification == "outcome_unknown" {
		return c.markOutcomeUnknown(ctx, tx, p, runID, s, classification)
	}
	if classification == "job_failed" {
		_, err = tx.ExecContext(ctx, `UPDATE workflow_steps SET state='failed',block_reason='job_failed',revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, runID, s.key)
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET state='failed',revision=revision+1,block_reason='job_failed',updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, runID)
		}
		return err == nil, err
	}
	if classification == "integrity_mismatch" {
		if _, err = tx.ExecContext(ctx, `UPDATE workflow_steps SET state='failed',lease_until=NULL,block_reason='integrity_mismatch',revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, runID, s.key); err != nil {
			return false, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET state='failed',block_reason='integrity_mismatch',revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, runID); err != nil {
			return false, err
		}
		if err = platform.Audit(ctx, tx, p, "workflow.integrity.failure", runID); err != nil {
			return false, err
		}
		return true, nil
	}
	if state.String != "succeeded" {
		return false, nil
	}
	if !result.Valid {
		return c.markOutcomeUnknown(ctx, tx, p, runID, s, "outcome_unknown")
	}
	out := map[string]any{"verified_material": map[string]any{"material_id": r.material, "sha256": r.materialSHA, "job_id": jobID, "job_attempt": jobAttempt, "algorithm": "sha256@1"}}
	return c.saveCheckpoint(ctx, tx, p, runID, r, s, out)
}

func classifyJobResult(state, attemptState, result string, jobAttempt int64, expectedDigest string) string {
	if state == "failed" {
		return "job_failed"
	}
	if state != "succeeded" {
		return ""
	}
	if jobAttempt <= 0 || attemptState != "succeeded" {
		return "outcome_unknown"
	}
	if result != "sha256:"+expectedDigest {
		return "integrity_mismatch"
	}
	return ""
}

func jobIDValid(id int64) bool { return id > 0 }

func (c *Core) markOutcomeUnknown(ctx context.Context, tx *sql.Tx, p, runID int64, s coreStep, reason string) (bool, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_steps SET state='blocked',lease_until=NULL,block_reason=$4,generation=generation+1,revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3`, p, runID, s.key, reason); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET state='outcome_unknown',error_code=$4,finished_at=clock_timestamp() WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$5 AND state='running'`, p, runID, s.key, reason, s.attempt); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_runs SET state='blocked',block_reason=$3,revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, runID, reason); err != nil {
		return false, err
	}
	if err := platform.Audit(ctx, tx, p, "workflow.outcome.unknown", runID); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Core) executeDirect(ctx context.Context, p, runID int64, r coreRun, s coreStep, attempt int64) error {
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return err
	}
	gen, err := platform.MemberEpoch(ctx, tx, p, r.actor, "editor")
	if err != nil {
		return err
	}
	if gen != r.generation {
		return platform.ErrForbidden
	}
	inputs, err := readStepInputs(ctx, tx, p, runID, s.needsJSON)
	if err != nil {
		return err
	}
	var pinned []ArtifactBinding
	var fixed map[string]any
	var contextBlocked bool
	if s.kind == contextBindKind {
		fixed, err = c.contextCheckpoint(platform.WithActor(ctx, r.actor), tx, p, runID)
		contextBlocked = errors.Is(err, sql.ErrNoRows) || errors.Is(err, platform.ErrConflict) ||
			errors.Is(err, platform.ErrInvalid) || errors.Is(err, artifact.ErrIntegrity)
		if err != nil && !contextBlocked {
			return err
		}
		inputs[contextBindingPort] = fixed
	}
	if s.kind == bindKind {
		pinned, err = LoadBindings(ctx, tx, p, runID)
		if err != nil {
			return err
		}
		if err = contextmanager.VerifyArtifactBindings(ctx, tx, p, pinned); err != nil {
			return err
		}
		inputs["input_bindings"] = pinned
	}
	var evidenceSources json.RawMessage
	if s.kind == "evidence.propose_link@1" {
		evidenceSources, err = documentEvidence(ctx, tx, p, r.material)
		if err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	var out map[string]any
	switch s.kind {
	case contextBindKind:
		out = map[string]any{contextBindingPort: fixed}
	case bindKind:
		out = map[string]any{"fixed_sources": pinned}
	case "material.import_ref@1":
		out = map[string]any{"material_ref": map[string]any{"kind": "material", "id": r.material, "sha256": r.materialSHA}}
	case "context.extract@1":
		if _, ok := inputs["material_ref"].(map[string]any); !ok {
			return platform.ErrConflict
		}
		ref := contextmanager.SourceRef{Kind: "material", ID: r.material, SHA256: r.materialSHA}
		cm := contextmanager.Store{DB: c.DB, Artifacts: c.Artifacts}
		contextCtx := platform.WithActor(ctx, r.actor)
		receipt, items, e := cm.Prepare(contextCtx, p, contextmanager.PrepareRequest{ContractVersion: 1, RequestKey: fmt.Sprintf("core-%d-%s", runID, s.key), Query: "Extract a short factual excerpt for document review.", SourceRefs: []contextmanager.SourceRef{ref}, Purpose: "document_check", RetrievalPolicyVersion: 1, ModelProfileRef: contextmanager.ModelProfileRef{Key: contextmanager.ProfileKey, Version: contextmanager.ProfileVersion}})
		if e != nil {
			return e
		}
		refs := make([]map[string]any, 0, len(items))
		for _, item := range items {
			refs = append(refs, map[string]any{"source_ref": item.SourceRef, "original_sha256": item.OriginalSHA256, "representation": item.Representation, "byte_range": item.ByteRange, "derived_sha256": item.DerivedSHA256, "omission_reason": item.OmissionReason})
		}
		out = map[string]any{"cited_excerpt": map[string]any{"context_snapshot_id": receipt.ID, "items": refs, "extractor": "contextmanager@1"}}
	case "evidence.propose_link@1":
		out = map[string]any{"evidence_proposal": map[string]any{"status": "draft", "material_id": r.material, "sources": evidenceSources, "verified_material": inputs["verified_material"], "cited_excerpt": inputs["cited_excerpt"], "note": "proposed association; no evidence link was created"}}
	default:
		return platform.ErrInvalid
	}
	tx, err = c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return err
	}
	gen, err = platform.MemberEpoch(ctx, tx, p, r.actor, "editor")
	if err != nil || gen != r.generation {
		if err != nil {
			return err
		}
		return platform.ErrForbidden
	}
	var runState, stepState string
	var stepGen, stepAttempt int64
	if err = tx.QueryRowContext(ctx, "SELECT state FROM workflow_runs WHERE project_id=$1 AND id=$2 FOR UPDATE", p, runID).Scan(&runState); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, "SELECT state,generation,current_attempt FROM workflow_steps WHERE project_id=$1 AND run_id=$2 AND step_key=$3 FOR UPDATE", p, runID, s.key).Scan(&stepState, &stepGen, &stepAttempt); err != nil {
		return err
	}
	if (runState != "running" && runState != "queued") || stepState != "running" || stepGen != s.generation || stepAttempt != attempt {
		return platform.ErrConflict
	}
	if contextBlocked {
		_, err = c.blockRun(ctx, tx, p, runID, "fixed_context_unavailable")
		return err
	}
	inputJSON, _ := json.Marshal(inputs)
	inHash := sha256.Sum256(inputJSON)
	_, err = c.saveCheckpoint(ctx, tx, p, runID, r, s, out, inHash)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Open the human gate in the transaction that recorded its attempt. A crash
// can leave the step ready or the gate visible, never half-published.
func openDocumentGate(ctx context.Context, tx *sql.Tx, project, run int64, step coreStep) (bool, error) {
	result, err := tx.ExecContext(ctx, `UPDATE workflow_steps SET state='waiting_review',lease_until=NULL,revision=revision+1
		WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND current_attempt=$4 AND generation=$5 AND state='running'`,
		project, run, step.key, step.attempt, step.generation)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if n != 1 {
		return false, platform.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET state='succeeded',finished_at=clock_timestamp()
		WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$4 AND state='running'`, project, run, step.key, step.attempt); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET state='waiting_review',revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, project, run); err != nil {
		return false, err
	}
	if err = platform.Audit(ctx, tx, project, "workflow.gate.ready", run); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func readStepInputs(ctx context.Context, tx *sql.Tx, p, runID int64, needsJSON []byte) (map[string]any, error) {
	var needs []InputPort
	if err := json.Unmarshal(needsJSON, &needs); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, n := range needs {
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT outputs->($4) FROM workflow_checkpoints WHERE project_id=$1 AND run_id=$2 AND step_key=$3 ORDER BY attempt DESC LIMIT 1`, p, runID, n.Step, n.Port).Scan(&raw)
		if err != nil {
			return nil, err
		}
		var v any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err = decoder.Decode(&v); err != nil {
			return nil, err
		}
		out[n.Port] = v
	}
	return out, nil
}

func (c *Core) saveCheckpoint(ctx context.Context, tx *sql.Tx, p, runID int64, r coreRun, s coreStep, out map[string]any, inputHash ...[32]byte) (bool, error) {
	body, err := json.Marshal(out)
	if err != nil {
		return false, err
	}
	oh := sha256.Sum256(body)
	ih := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%d", runID, s.key, s.attempt)))
	if len(inputHash) > 0 {
		ih = inputHash[0]
	}
	gen, err := platform.MemberEpoch(ctx, tx, p, r.actor, "editor")
	if err != nil {
		return false, err
	}
	if gen != r.generation {
		return false, platform.ErrForbidden
	}
	result, err := tx.ExecContext(ctx, `UPDATE workflow_steps SET state='succeeded',lease_until=NULL,revision=revision+1,block_reason=NULL WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND state='running' AND current_attempt=$4 AND generation=$5`, p, runID, s.key, s.attempt, s.generation)
	if err != nil {
		return false, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return false, err
	} else if n != 1 {
		return false, platform.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO workflow_checkpoints(project_id,run_id,step_key,attempt,schema_version,input_digest,output_digest,outputs) VALUES($1,$2,$3,$4,1,$5,$6,$7) ON CONFLICT(project_id,run_id,step_key,attempt) DO NOTHING`, p, runID, s.key, s.attempt, hex.EncodeToString(ih[:]), hex.EncodeToString(oh[:]), body); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET state='succeeded',finished_at=clock_timestamp() WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND attempt=$4 AND state='running'`, p, runID, s.key, s.attempt); err != nil {
		return false, err
	}
	if err = platform.Audit(ctx, tx, p, "workflow.checkpoint", runID); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE workflow_runs SET updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2", p, runID); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Core) reconcileRun(ctx context.Context, tx *sql.Tx, p, runID int64) (bool, error) {
	var total, done, blocked, failed, review int
	err := tx.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE state='succeeded'),count(*) FILTER(WHERE state='blocked'),count(*) FILTER(WHERE state='failed'),count(*) FILTER(WHERE state='waiting_review') FROM workflow_steps WHERE project_id=$1 AND run_id=$2`, p, runID).Scan(&total, &done, &blocked, &failed, &review)
	if err != nil {
		return false, err
	}
	next := "running"
	if failed > 0 {
		next = "failed"
	} else if blocked > 0 {
		next = "blocked"
	} else if review > 0 {
		next = "waiting_review"
	} else if total > 0 && done == total {
		next = "succeeded"
	} else {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET state=$3,revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state<>$3`, p, runID, next)
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (c *Core) blockRun(ctx context.Context, tx *sql.Tx, p, runID int64, reason string) (bool, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_steps SET state='blocked',lease_until=NULL,generation=generation+1,revision=revision+1,block_reason=$3 WHERE project_id=$1 AND run_id=$2 AND state IN ('ready','running','waiting_review')`, p, runID, reason); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_step_attempts SET state='blocked',error_code=$3,finished_at=clock_timestamp() WHERE project_id=$1 AND run_id=$2 AND state='running'`, p, runID, reason); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET state='cancelled',lease_until=NULL,revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND managed_run_id=$2 AND state IN ('queued','running')`, p, runID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_runs SET state='blocked',revision=revision+1,block_reason=$3,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, runID, reason); err != nil {
		return false, err
	}
	if err := platform.Audit(ctx, tx, p, "workflow.run.blocked", runID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
