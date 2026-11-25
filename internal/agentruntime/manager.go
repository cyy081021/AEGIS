package agentruntime

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const invokeKey = "model.invoke@1"
const lockExpr = "hashtextextended('aegis:archive-session:' || $1::bigint::text, 0)"

var ErrUnavailable = errors.New("requested archive model unavailable")
var errRevoked = errors.New("archive permission changed")
var errCancelled = errors.New("archive session cancelled")
var errInterrupted = errors.New("archive session ownership lost")

type Request struct {
	Key       string               `json:"request_key"`
	WorkUnit  int64                `json:"work_unit_id"`
	Profile   agentconfig.Selector `json:"profile"`
	Refs      []agentconfig.Ref    `json:"refs"`
	TimeoutMS int                  `json:"timeout_ms"`
}
type run struct {
	id, project, modelEpoch, toolEpoch int64
	actor                              string
	req                                Request
	snap                               agentconfig.Snapshot
}
type Manager struct {
	db        *sql.DB
	providers Providers
	slots     chan struct{}
	life      context.Context
	stop      context.CancelFunc
	gate      sync.RWMutex
	wg        sync.WaitGroup
}

func New(db *sql.DB, ps Providers) (*Manager, error) {
	life, stop := context.WithCancel(context.Background())
	m := &Manager{db: db, providers: ps, slots: make(chan struct{}, 2), life: life, stop: stop}
	ctx, cancel := context.WithTimeout(life, 5*time.Second)
	defer cancel()
	if err := m.recover(ctx); err != nil {
		stop()
		return nil, err
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-life.Done():
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(life, 2*time.Second)
				err := m.recover(ctx)
				cancel()
				if err != nil && life.Err() == nil {
					log.Printf("archive reconciliation: %v", err)
				}
			}
		}
	}()
	return m, nil
}
func (m *Manager) Close() { m.gate.Lock(); m.stop(); m.gate.Unlock(); m.wg.Wait() }

func (m *Manager) Start(ctx context.Context, p int64, q Request) (int64, error) {
	if p <= 0 || q.WorkUnit <= 0 || q.TimeoutMS < 1 || q.TimeoutMS > 120000 || len(q.Key) < 1 || len(q.Key) > 100 || len(q.Refs) < 1 || len(q.Refs) > 16 {
		return 0, platform.ErrInvalid
	}
	for _, ch := range q.Key {
		if ch < 33 || ch > 126 {
			return 0, platform.ErrInvalid
		}
	}
	payload, err := json.Marshal(q)
	if err != nil {
		return 0, err
	}
	fingerprint := hash(payload)
	a := run{project: p, actor: platform.Actor(ctx), req: q}
	m.gate.RLock()
	defer m.gate.RUnlock()
	if m.life.Err() != nil {
		return 0, ErrUnavailable
	}
	conn, err := m.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	var handed, slot, locked bool
	defer func() {
		if !handed {
			if slot {
				<-m.slots
			}
			release(conn, a.id, locked)
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if a.modelEpoch, err = agentcap.GrantEpoch(ctx, tx, p, invokeKey); err != nil {
		return 0, err
	}
	// Serialize request keys before reading them. Committed replays return the original ID.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", strings.Join([]string{"archive-key", strconv.FormatInt(p, 10), a.actor, q.Key}, "/")); err != nil {
		return 0, err
	}
	var prior, capKey string
	err = tx.QueryRowContext(ctx, "SELECT id,fingerprint,capability FROM agent_sessions WHERE project_id=$1 AND actor=$2 AND request_key=$3", p, a.actor, q.Key).Scan(&a.id, &prior, &capKey)
	if err == nil {
		if prior != fingerprint {
			return 0, platform.ErrConflict
		}
		if _, err = agentcap.GrantEpoch(ctx, tx, p, capKey); err != nil {
			return 0, err
		}
		return a.id, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var found bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM jobs WHERE project_id=$1 AND id=$2)", p, q.WorkUnit).Scan(&found); err != nil {
		return 0, err
	}
	if !found {
		return 0, platform.ErrInvalid
	}
	a.snap, err = agentconfig.Build(ctx, tx, p, q.Profile, q.Refs)
	if err != nil {
		return 0, err
	}
	if len(a.snap.Data) > agentcap.MaxInputBytes {
		return 0, platform.ErrInvalid
	}
	if a.toolEpoch, err = agentcap.GrantEpoch(ctx, tx, p, a.snap.Capability); err != nil {
		return 0, err
	}
	provider := m.providers[a.snap.Provider]
	if provider == nil {
		return 0, ErrUnavailable
	}
	if a.snap.Model != provider.Identity() && !(a.snap.Provider == "local" && a.snap.Model == "local") {
		return 0, platform.ErrInvalid
	}
	select {
	case m.slots <- struct{}{}:
		slot = true
	default:
		return 0, ErrBusy
	}
	snap, err := json.Marshal(a.snap)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_sessions(project_id,actor,request_key,fingerprint,work_unit_id,timeout_ms,
 snapshot,provider,capability,model_epoch,tool_epoch) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, p, a.actor, q.Key, fingerprint, q.WorkUnit, q.TimeoutMS, string(snap), a.snap.Provider, a.snap.Capability, a.modelEpoch, a.toolEpoch).Scan(&a.id)
	if err != nil {
		return 0, err
	}
	locked = true // Also attempt release if the lock reply is lost.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_lock("+lockExpr+")", a.id); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO agent_tool_executions(session_id,capability) VALUES($1,$2)", a.id, a.snap.Capability); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO agent_model_invocations(session_id,provider,model_identity) VALUES($1,$2,$3)", a.id, a.snap.Provider, provider.Identity()); err != nil {
		return 0, err
	}
	if err = platform.Audit(ctx, tx, p, "agent.session.start", a.id); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	handed = true
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() { <-m.slots }()
		defer release(conn, a.id, true)
		m.execute(conn, a, provider)
	}()
	return a.id, nil
}

func release(c *sql.Conn, id int64, locked bool) {
	if locked {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := c.ExecContext(ctx, "SELECT pg_advisory_unlock("+lockExpr+")", id); err != nil {
			_ = c.Raw(func(any) error { return driver.ErrBadConn })
		}
	}
	_ = c.Close()
}
func (m *Manager) Read(ctx context.Context, p, id int64) (json.RawMessage, error) {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return nil, err
	}
	var data json.RawMessage
	err = tx.QueryRowContext(ctx, `SELECT (to_jsonb(s)-'fingerprint')||jsonb_build_object('work_unit_state',j.state,'invocation',to_jsonb(i),'tool_execution',to_jsonb(t))
 FROM agent_sessions s JOIN jobs j ON (s.project_id,s.work_unit_id)=(j.project_id,j.id)
 JOIN agent_model_invocations i ON i.session_id=s.id JOIN agent_tool_executions t ON t.session_id=s.id WHERE s.project_id=$1 AND s.id=$2`, p, id).Scan(&data)
	if err != nil {
		return nil, err
	}
	return data, tx.Commit()
}
func (m *Manager) Cancel(ctx context.Context, p, id, rev int64) error {
	if rev < 1 {
		return platform.ErrInvalid
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return err
	}
	var state, actor string
	var current int64
	if err = tx.QueryRowContext(ctx, "SELECT state,revision,actor FROM agent_sessions WHERE project_id=$1 AND id=$2 FOR UPDATE", p, id).Scan(&state, &current, &actor); err != nil {
		return err
	}
	if actor != platform.Actor(ctx) {
		if err = platform.Authorize(ctx, tx, p, "owner"); err != nil {
			return err
		}
	}
	if rev != current {
		return platform.ErrConflict
	}
	if state == "cancelled" || state == "cancel_requested" {
		return tx.Commit()
	}
	if state != "running" {
		return platform.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE agent_sessions SET state='cancel_requested',revision=revision+1 WHERE id=$1", id); err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, p, "agent.session.cancel", id); err != nil {
		return err
	}
	return tx.Commit()
}
