// Package execution manages explicit local verification requests independently of jobs and findings.
package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/checktool"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

var ErrUnavailable = errors.New("local environment unavailable")
var ErrBusy = errors.New("local execution capacity exhausted")

const Slots = 2

type Executor interface {
	Healthy() error
	Run(context.Context, *os.File, string, int) checktool.Result
}
type Manager struct {
	db            *sql.DB
	runner        Executor
	inputs        artifact.ArtifactStore
	stageDir      string
	env           int64
	initialHealth string
	fixtures      r1fixture.Registry
	fixtureEnvs   map[string]int64
	slots         chan struct{}
	ctx           context.Context
	stop          context.CancelFunc
	wg            sync.WaitGroup
	// Coordinate shutdown with admissions still inside their database transaction.
	gate sync.RWMutex
}
type Request struct {
	ArtifactID int64  `json:"artifact_id"`
	Version    int64  `json:"artifact_version"`
	Expected   string `json:"expected_sha256"`
	Pace       int    `json:"pace_ms"`
	Timeout    int    `json:"timeout_ms"`
	Key        string `json:"request_key"`
}
type attempt struct {
	Request
	project, id, material, generation   int64
	actor                               string
	fixture                             *FixtureRequest
	bindings                            []workflow.ArtifactBinding
	memberEpoch, toolEpoch, environment int64
	adapterVersion, outputMode          string
	declarationDigest                   string
}

func New(ctx context.Context, db *sql.DB, runner Executor, inputs artifact.ArtifactStore, dir, digest, health string) (*Manager, error) {
	life, cancel := context.WithCancel(context.Background())
	m := &Manager{db: db, runner: runner, inputs: inputs, stageDir: dir, initialHealth: health, slots: make(chan struct{}, Slots), ctx: life, stop: cancel}
	if err := m.recover(ctx); err != nil {
		cancel()
		return nil, err
	}
	err := db.QueryRowContext(ctx, `INSERT INTO execution_environments(adapter,tool,tool_version,digest,runtime_os,arch,cpu_count,slots,health,conditions)
 VALUES('local','checksum',$1,$2,$3,$4,$5,$6,$7,'{"input":"verified anonymous file","staging":"Linux O_TMPFILE","max_timeout_ms":30000,"requires_project_execution_grant":true}') RETURNING id`, checktool.Version, digest, runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), Slots, m.health()).Scan(&m.env)
	if err != nil {
		cancel()
		return nil, err
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-m.ctx.Done():
				return
			case <-tick.C:
				probe, stop := context.WithTimeout(m.ctx, 2*time.Second)
				err := m.recover(probe)
				stop()
				if err != nil && m.ctx.Err() == nil {
					log.Printf("execution reconciliation: %v", err)
				}
			}
		}
	}()
	return m, nil
}
func (m *Manager) Close() { m.gate.Lock(); m.stop(); m.gate.Unlock(); m.wg.Wait() }
func (m *Manager) health() string {
	if m.runner == nil {
		return m.initialHealth
	}
	if m.runner.Healthy() != nil {
		return "unavailable"
	}
	f, err := stageFile(m.stageDir)
	if err != nil {
		return "unavailable"
	}
	f.Close()
	return "ready"
}
func valid(r Request) bool {
	if len(r.Key) < 1 || len(r.Key) > 100 || strings.TrimSpace(r.Key) != r.Key || r.ArtifactID <= 0 || r.Version <= 0 || r.Pace < 0 || r.Pace > 25 || r.Timeout < 1 || r.Timeout > 30000 {
		return false
	}
	for _, c := range r.Key {
		if c < 33 || c > 126 {
			return false
		}
	}
	if r.Expected == "" {
		return true
	}
	hash, err := hex.DecodeString(r.Expected)
	return err == nil && len(hash) == sha256.Size && r.Expected == strings.ToLower(r.Expected)
}
func (m *Manager) Grant(ctx context.Context, p int64, actor string, enabled bool) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "owner"); err != nil {
		return err
	}
	var role string
	if err = tx.QueryRowContext(ctx, "SELECT role FROM members WHERE project_id=$1 AND actor=$2 FOR UPDATE", p, actor).Scan(&role); err != nil {
		return err
	}
	if enabled && role == "viewer" {
		return platform.ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO execution_grants(project_id,actor,enabled) VALUES($1,$2,$3)
 ON CONFLICT(project_id,actor) DO UPDATE SET enabled=EXCLUDED.enabled,generation=execution_grants.generation+1
 WHERE execution_grants.enabled<>EXCLUDED.enabled`, p, actor, enabled)
	if err != nil {
		return err
	}
	var action = "execution.revoke"
	if enabled {
		action = "execution.grant"
	}
	// The event carries the target actor through the per-project grant record as well as the owner in audit_events.
	var event int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO execution_grant_events(project_id,grantee,enabled,changed_by)
 VALUES($1,$2,$3,$4) RETURNING id`, p, actor, enabled, platform.Actor(ctx)).Scan(&event); err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, p, action, event); err != nil {
		return err
	}
	return tx.Commit()
}
func allowed(ctx context.Context, tx *sql.Tx, p int64) (int64, error) {
	if err := platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return 0, err
	}
	var epoch int64
	err := tx.QueryRowContext(ctx, "SELECT generation FROM execution_grants WHERE project_id=$1 AND actor=$2 AND enabled FOR SHARE", p, platform.Actor(ctx)).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, platform.ErrForbidden
	}
	return epoch, err
}
func (m *Manager) Start(ctx context.Context, p int64, r Request) (int64, error) {
	return m.start(ctx, p, r, nil)
}
func (m *Manager) start(ctx context.Context, p int64, r Request, f *FixtureRequest) (int64, error) {
	if f == nil && !valid(r) {
		return 0, platform.ErrInvalid
	}
	m.gate.RLock()
	defer m.gate.RUnlock()
	if m.ctx.Err() != nil {
		return 0, ErrUnavailable
	}
	conn, err := m.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	handed := false
	var lockedID int64
	defer func() {
		if !handed {
			release(conn, lockedID)
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	epoch, err := allowed(ctx, tx, p)
	if err != nil {
		return 0, err
	}
	a := attempt{Request: r, actor: platform.Actor(ctx), project: p, generation: epoch, environment: m.env, fixture: f}
	if f != nil {
		if err = m.prepareFixture(ctx, tx, &a); err != nil {
			return 0, err
		}
		r = a.Request
	}
	// INSERT serializes duplicate keys. A replay checks every typed input before it can return the prior ID.
	err = tx.QueryRowContext(ctx, `INSERT INTO executions(project_id,actor,request_key,grant_generation,environment_id,
 artifact_id,artifact_version,material_id,expected_sha256,pace_ms,timeout_ms)
 SELECT $1,$2,$3,$4,$5,v.artifact_id,v.version,a.material_id,$8,$9,$10
 FROM artifact_versions v JOIN artifacts a ON (a.project_id,a.id)=(v.project_id,v.artifact_id)
 WHERE v.project_id=$1 AND v.artifact_id=$6 AND v.version=$7
 ON CONFLICT(project_id,actor,request_key) DO NOTHING RETURNING id,material_id`, p, a.actor, r.Key, epoch, a.environment, r.ArtifactID, r.Version, r.Expected, r.Pace, r.Timeout).Scan(&a.id, &a.material)
	if errors.Is(err, sql.ErrNoRows) {
		var same bool
		err = tx.QueryRowContext(ctx, `SELECT id,(artifact_id,artifact_version,expected_sha256,pace_ms,timeout_ms)=($4,$5,$6,$7,$8)
  FROM executions WHERE project_id=$1 AND actor=$2 AND request_key=$3`, p, a.actor, r.Key, r.ArtifactID, r.Version, r.Expected, r.Pace, r.Timeout).Scan(&a.id, &same)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, platform.ErrInvalid
		}
		if err != nil {
			return 0, err
		}
		if same {
			var tool, sha string
			var run, member, capGen, executionGen int64
			e := tx.QueryRowContext(ctx, `SELECT x.tool,x.run_id,x.member_generation,x.tool_generation,x.deployment_digest,e.grant_generation FROM r1_execution_requests x JOIN executions e ON (e.project_id,e.id)=(x.project_id,x.execution_id) WHERE x.project_id=$1 AND x.execution_id=$2`, p, a.id).Scan(&tool, &run, &member, &capGen, &sha, &executionGen)
			if e != nil && !errors.Is(e, sql.ErrNoRows) {
				return 0, e
			}
			if f == nil {
				same = errors.Is(e, sql.ErrNoRows)
			} else {
				same = e == nil && run == int64(f.Run) && tool == f.Tool && sha == m.fixtures[f.Tool].SHA256
				if same && (member != a.memberEpoch || capGen != a.toolEpoch || executionGen != epoch) {
					return 0, platform.ErrForbidden
				}
			}
		}
		if !same {
			return 0, platform.ErrConflict
		}
		return a.id, tx.Commit()
	}
	if err != nil {
		return 0, err
	}
	if f != nil {
		if err = m.recordFixture(ctx, tx, &a); err != nil {
			return 0, err
		}
	} else if m.health() != "ready" {
		return 0, ErrUnavailable
	}
	select {
	case m.slots <- struct{}{}:
	default:
		return 0, ErrBusy
	}
	defer func() {
		if !handed {
			<-m.slots
		}
	}()
	// Keep the session lock across admission, running, and final commit. Startup recovery skips live owners.
	lockedID = a.id
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_lock(-$1::bigint)", a.id); err != nil {
		return 0, err
	}
	if err = platform.Audit(ctx, tx, p, "execution.start", a.id); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	handed = true
	m.wg.Add(1)
	go func() { defer m.wg.Done(); defer func() { <-m.slots }(); defer release(conn, a.id); m.execute(conn, a) }()
	return a.id, nil
}
func release(c *sql.Conn, id int64) {
	if id != 0 {
		ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		if _, err := c.ExecContext(ctx, "SELECT pg_advisory_unlock(-$1::bigint)", id); err != nil {
			_ = c.Raw(func(any) error { return driver.ErrBadConn })
		}
	}
	_ = c.Close()
}
func (m *Manager) recover(ctx context.Context) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id,project_id FROM executions WHERE finished_at IS NULL ORDER BY id")
	if err != nil {
		return err
	}
	type pending struct{ id, p int64 }
	var items []pending
	for rows.Next() {
		var q pending
		if err = rows.Scan(&q.id, &q.p); err != nil {
			rows.Close()
			return err
		}
		items = append(items, q)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	ctx = platform.WithActor(ctx, "@aegis.runtime")
	for _, q := range items {
		var free bool
		if err = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(-$1::bigint)", q.id).Scan(&free); err != nil {
			return err
		}
		if !free {
			continue
		}
		changed, err := tx.ExecContext(ctx, `UPDATE executions SET state='interrupted',reason='prior outcome unknown',finished_at=clock_timestamp()
    WHERE id=$1 AND finished_at IS NULL`, q.id)
		if err != nil {
			return err
		}
		n, err := changed.RowsAffected()
		if err != nil {
			return err
		}
		if n > 0 {
			if err = platform.Audit(ctx, tx, q.p, "execution.interrupted", q.id); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
func (m *Manager) Cancel(ctx context.Context, p, id int64) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return err
	}
	var actor, state string
	if err = tx.QueryRowContext(ctx, "SELECT actor,state FROM executions WHERE project_id=$1 AND id=$2 FOR UPDATE", p, id).Scan(&actor, &state); err != nil {
		return err
	}
	if actor != platform.Actor(ctx) {
		if err = platform.Authorize(ctx, tx, p, "owner"); err != nil {
			return err
		}
	}
	if state == "cancel_requested" || state == "cancelled" {
		return tx.Commit()
	}
	if state != "running" {
		return platform.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE executions SET state='cancel_requested' WHERE id=$1", id); err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, p, "execution.cancel", id); err != nil {
		return err
	}
	return tx.Commit()
}
func (m *Manager) Read(ctx context.Context, p, id int64, env bool) (json.RawMessage, error) {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return nil, err
	}
	var obj json.RawMessage
	if env {
		err = tx.QueryRowContext(ctx, "SELECT to_jsonb(e)||jsonb_build_object('current_health',$2::text) FROM execution_environments e WHERE id=$1", m.env, m.health()).Scan(&obj)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT to_jsonb(x)||jsonb_build_object('environment',to_jsonb(e)) FROM executions x
 JOIN execution_environments e ON e.id=x.environment_id WHERE x.project_id=$1 AND x.id=$2`, p, id).Scan(&obj)
	}
	if err != nil {
		return nil, err
	}
	return obj, tx.Commit()
}
