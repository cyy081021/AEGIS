package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"syscall"
	"time"

	"github.com/cyy081021/AEGIS/internal/checktool"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

var errRevoked = errors.New("execution permission revoked")
var errCancelled = errors.New("execution cancellation requested")
var errFenced = errors.New("execution owner disconnected")

const checksumMismatch = "expected digest differs from verified input"

func (m *Manager) guard(ctx context.Context, conn *sql.Conn, a attempt) error {
	var state string
	var authorized bool
	err := conn.QueryRowContext(ctx, `SELECT x.state,EXISTS(SELECT FROM execution_grants g JOIN members b USING(project_id,actor)
 WHERE g.project_id=x.project_id AND g.actor=x.actor AND b.role IN ('editor','owner') AND g.enabled AND g.generation=x.grant_generation)
 FROM executions x WHERE x.id=$1`, a.id).Scan(&state, &authorized)
	if err != nil {
		return errFenced
	}
	if state == "cancel_requested" {
		return errCancelled
	}
	if state != "running" {
		return errFenced
	}
	if authorized && a.fixture != nil {
		err = conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM r1_fixture_grants g JOIN project_member_epochs e USING(project_id,actor) WHERE g.project_id=$1 AND g.actor=$2 AND g.tool=$3 AND g.enabled AND g.generation=$4 AND g.member_generation=e.generation AND e.present AND e.generation=$5 AND g.deployment_digest=$6)`, a.project, a.actor, a.fixture.Tool, a.toolEpoch, a.memberEpoch, m.fixtures[a.fixture.Tool].SHA256).Scan(&authorized)
		if err != nil {
			return errFenced
		}
		if authorized {
			authorized, err = checkFixtureScope(ctx, conn, a.project, a.actor, a.fixture.Scope)
			if err != nil {
				return errFenced
			}
		}
	}
	if !authorized {
		return errRevoked
	}
	return nil
}

func (m *Manager) execute(conn *sql.Conn, a attempt) {
	parent := platform.WithActor(m.ctx, a.actor)
	timed, stop := context.WithTimeout(parent, time.Duration(a.Timeout)*time.Millisecond)
	defer stop()
	ctx, kill := context.WithCancelCause(timed)
	defer kill(nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				probe, stop := context.WithTimeout(context.Background(), time.Second)
				err := m.guard(probe, conn, a)
				stop()
				if err != nil {
					kill(err)
					return
				}
			}
		}
	}()
	var res checktool.Result
	var reason string
	var experiment *r1fixture.Result
	if a.fixture != nil {
		res, experiment, reason = m.runFixture(ctx, conn, a)
	} else {
		res, reason = m.run(ctx, conn, a)
	}
	cause := context.Cause(ctx)
	kill(nil)
	<-done
	state := "failed"
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		state, reason = "timed_out", "deadline elapsed"
	case errors.Is(cause, errCancelled):
		state, reason = "cancelled", "cancellation requested"
	case errors.Is(cause, errRevoked):
		state, reason = "revoked", "permission changed"
	case errors.Is(cause, errFenced) || m.ctx.Err() != nil:
		state, reason = "interrupted", "execution ownership ended"
	case reason == "" && res.ExitCode == 0 && res.Err == nil:
		state = "succeeded"
	case reason == "fixture deadline elapsed":
		state = "timed_out"
	case reason == "":
		reason = "tool returned nonzero exit"
	}
	finalCtx, finish := context.WithTimeout(platform.WithActor(context.Background(), "@aegis.runtime"), 5*time.Second)
	defer finish()
	if err := m.finish(finalCtx, conn, a, state, reason, res, experiment); err != nil {
		// The process has already stopped. Roll back any partial products and preserve uncertainty.
		if err = m.interrupt(finalCtx, a); err != nil {
			log.Printf("execution %d: could not persist terminal state: %v", a.id, err)
		}
	}
}
func (m *Manager) run(ctx context.Context, conn *sql.Conn, a attempt) (checktool.Result, string) {
	empty := checktool.Result{ExitCode: -1}
	file, err := stageFile(m.stageDir)
	if err != nil {
		return empty, stageReason(err)
	}
	defer file.Close()
	meta, err := m.inputs.StreamTo(ctx, a.project, a.ArtifactID, a.Version, file)
	if err != nil {
		return empty, stageReason(err)
	}
	if _, err = file.Seek(0, 0); err != nil {
		return empty, "staging seek failed"
	}
	if err = m.guard(ctx, conn, a); err != nil {
		return empty, err.Error()
	}
	if m.runner.Healthy() != nil {
		return empty, "tool registration unavailable"
	}
	res := m.runner.Run(ctx, file, a.Expected, a.Pace)
	if res.ExitCode < 0 {
		return res, "could not finish trusted tool"
	}
	if res.Err != nil {
		return res, "trusted tool execution failed"
	}
	if res.ExitCode != 0 && res.ExitCode != 1 {
		return res, "tool returned nonzero exit"
	}
	if res.Stdout != meta.SHA256+"\n" {
		return res, "output digest disagrees with registered input"
	}
	if res.ExitCode == 1 && a.Expected != "" && a.Expected != meta.SHA256 {
		return res, checksumMismatch
	}
	if (res.ExitCode == 0) != (a.Expected == "" || a.Expected == meta.SHA256) {
		return res, "tool exit disagrees with digest comparison"
	}
	return res, ""
}
func stageReason(err error) string {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return "staging capacity exhausted"
	}
	return "input verification or staging failed"
}
func (m *Manager) finish(ctx context.Context, conn *sql.Conn, a attempt, state, reason string, res checktool.Result, experiment *r1fixture.Result) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cur string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM executions WHERE id=$1 FOR UPDATE", a.id).Scan(&cur); err != nil {
		return err
	}
	if cur != "running" && cur != "cancel_requested" {
		return nil
	}
	epoch, accessErr := allowed(platform.WithActor(ctx, a.actor), tx, a.project)
	if accessErr != nil && !errors.Is(accessErr, platform.ErrForbidden) {
		return accessErr
	}
	if accessErr != nil || epoch != a.generation {
		state, reason = "revoked", "permission changed"
	}
	if a.fixture != nil && state != "revoked" {
		gen, member, e := m.fixtureEpoch(platform.WithActor(ctx, a.actor), tx, a.project, a.fixture.Tool)
		if e != nil && !errors.Is(e, platform.ErrForbidden) {
			return e
		}
		if e != nil || gen != a.toolEpoch || member != a.memberEpoch {
			state, reason = "revoked", "fixture permission changed"
		}
		if state != "revoked" {
			present, e := checkFixtureScope(ctx, tx, a.project, a.actor, a.fixture.Scope)
			if e != nil {
				return e
			}
			if !present {
				state, reason = "revoked", "fixed property check scope changed"
			}
		}
	}
	if cur == "cancel_requested" {
		state, reason = "cancelled", "cancellation requested"
	}
	var output, version, evidence *int64
	if a.fixture != nil {
		if (state == "succeeded" || state == "failed") && experiment != nil {
			id, eid, err := saveFixtureOutputs(ctx, tx, a, *experiment)
			if err != nil {
				return err
			}
			v := int64(1)
			output, version, evidence = &id, &v, &eid
		} else {
			res.Stdout = ""
			res.Stderr = ""
		}
	} else if state == "succeeded" || (state == "failed" && reason == checksumMismatch) {
		outputID, evidenceID, err := saveOutput(ctx, tx, a, res.Stdout)
		if err != nil {
			return err
		}
		v := int64(1)
		output, version, evidence = &outputID, &v, &evidenceID
	} else if state != "failed" {
		res.Stdout = ""
		res.Stderr = ""
	}
	_, err = tx.ExecContext(ctx, `UPDATE executions SET state=$2,reason=$3,stdout=$4,stderr=$5,exit_code=$6,wall_us=$7,
 cpu_us=$8,max_rss_kib=$9,output_artifact_id=$10,output_version=$11,evidence_id=$12,startup_us=$13,finished_at=clock_timestamp() WHERE id=$1`,
		a.id, state, reason, res.Stdout, res.Stderr, res.ExitCode, res.WallMicros, res.CPUMicros, res.MaxRSSKiB, output, version, evidence, res.StartupMicros)
	if err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, a.project, "execution."+state, a.id); err != nil {
		return err
	}
	return tx.Commit()
}
func saveOutput(ctx context.Context, tx *sql.Tx, a attempt, out string) (int64, int64, error) {
	var artifactID, evidenceID int64
	// Reserve a separate identity even when an editor has already chosen the display name for this run.
	err := tx.QueryRowContext(ctx, `INSERT INTO artifacts(project_id,material_id,name,latest_version)
 VALUES($1,$2,'checksum-'||$3::text||'-'||gen_random_uuid()::text,1) RETURNING id`, a.project, a.material, a.id).Scan(&artifactID)
	if err != nil {
		return 0, 0, err
	}
	digest := sha256.Sum256([]byte(out))
	_, err = tx.ExecContext(ctx, `INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256)
 VALUES($1,$2,1,'stdout.txt',$3,$4)`, a.project, artifactID, []byte(out), digest[:])
	if err != nil {
		return 0, 0, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO evidence(project_id,material_id,note) VALUES($1,$2,$3) RETURNING id`,
		a.project, a.material, fmt.Sprintf("Raw checksum output from execution %d, artifact %d version 1.", a.id, artifactID)).Scan(&evidenceID)
	return artifactID, evidenceID, err
}
func (m *Manager) interrupt(ctx context.Context, a attempt) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, `UPDATE executions SET state='interrupted',reason='terminal transaction unavailable',finished_at=clock_timestamp()
 WHERE id=$1 AND finished_at IS NULL`, a.id)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if err = platform.Audit(ctx, tx, a.project, "execution.interrupted", a.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
