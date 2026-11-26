package coreb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type Store struct {
	DB        *sql.DB
	Providers agentruntime.Providers
	cancels   *sync.Map
}

func (s *Store) Init() {
	if s.cancels == nil {
		s.cancels = &sync.Map{}
	}
}

type ManifestRequest struct {
	RequestKey string `json:"request_key"`
	Profile    string `json:"profile"`
	Version    int64  `json:"version"`
}
type Manifest struct {
	ContractVersion int                  `json:"contract_version"`
	ID              int64                `json:"id"`
	Version         int64                `json:"version"`
	Profile         string               `json:"profile"`
	Snapshot        agentconfig.Snapshot `json:"effective"`
	Digest          string               `json:"digest"`
}
type CreateRequest struct {
	RequestKey string `json:"request_key"`
	Manifest   struct {
		ID      int64 `json:"id"`
		Version int64 `json:"version"`
	} `json:"manifest"`
	Message           string            `json:"message"`
	Refs              []agentconfig.Ref `json:"refs"`
	ContextSnapshotID int64             `json:"context_snapshot_id,omitempty"`
}
type CreateResult struct {
	ContractVersion int    `json:"contract_version"`
	ID              int64  `json:"id"`
	Revision        int64  `json:"revision"`
	State           string `json:"state"`
	MessageID       int64  `json:"message_id"`
	InvocationID    int64  `json:"invocation_id"`
}
type AppendRequest struct {
	RequestKey        string            `json:"request_key"`
	Revision          int64             `json:"revision"`
	Content           string            `json:"content"`
	Refs              []agentconfig.Ref `json:"refs"`
	ContextSnapshotID int64             `json:"context_snapshot_id,omitempty"`
}
type AppendResult struct {
	ContractVersion int    `json:"contract_version"`
	MessageID       int64  `json:"message_id"`
	InvocationID    int64  `json:"invocation_id"`
	State           string `json:"state"`
	Revision        int64  `json:"revision"`
}
type Message struct {
	Seq       int64     `json:"seq"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}
type Invocation struct {
	ID            int64      `json:"id"`
	State         string     `json:"state"`
	Provider      string     `json:"provider"`
	Model         string     `json:"model"`
	ContextDigest string     `json:"context_digest"`
	CreatedAt     time.Time  `json:"created_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
}
type Conversation struct {
	ContractVersion int          `json:"contract_version"`
	ID              int64        `json:"id"`
	Revision        int64        `json:"revision"`
	State           string       `json:"state"`
	ManifestID      int64        `json:"manifest_id"`
	ManifestVersion int64        `json:"manifest_version"`
	Messages        []Message    `json:"messages"`
	Invocations     []Invocation `json:"invocations"`
}

func digest(v any) (string, []byte, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", nil, e
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), b, nil
}
func sameConfig(a, b agentconfig.Config) bool {
	da, _, ea := digest(a)
	db, _, eb := digest(b)
	return ea == nil && eb == nil && da == db
}
func validKey(s string) bool {
	if len(s) < 1 || len(s) > 100 {
		return false
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}

func currentEpochs(ctx context.Context, tx *sql.Tx, p int64, actor, capability string) (int64, int64, int64, error) {
	model, e := agentcap.GrantEpoch(ctx, tx, p, agentcap.ModelInvokeKey)
	if e != nil {
		return 0, 0, 0, e
	}
	cap, e := agentcap.GrantEpoch(ctx, tx, p, capability)
	if e != nil {
		return 0, 0, 0, e
	}
	var member int64
	e = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, p, actor).Scan(&member)
	return member, model, cap, e
}

// Keep model calls from leasing every DB connection. A transaction-bound reservation
// counts durable work across callers; cancelled, revoked and terminal calls free a slot.
func reserveCall(ctx context.Context, tx *sql.Tx, project int64) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('aegis:coreb:admission',0))`); err != nil {
		return err
	}
	var total, perProject int
	if err := tx.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER (WHERE project_id=$1)
	FROM coreb_invocations WHERE state IN ('accepted','running')`, project).Scan(&total, &perProject); err != nil {
		return err
	}
	if total >= 4 || perProject >= 2 {
		return agentruntime.ErrBusy
	}
	return nil
}

func verifyReplayEpochs(ctx context.Context, tx *sql.Tx, p, inv int64, actor, capability string) error {
	var storedActor, storedModel, storedCap int64
	e := tx.QueryRowContext(ctx, `SELECT actor_generation,model_generation,grant_generation FROM coreb_invocations WHERE project_id=$1 AND id=$2`, p, inv).Scan(&storedActor, &storedModel, &storedCap)
	if e != nil {
		return e
	}
	member, model, cap, e := currentEpochs(ctx, tx, p, actor, capability)
	if e != nil {
		return e
	}
	if member != storedActor || model != storedModel || cap != storedCap {
		return platform.ErrForbidden
	}
	return nil
}

func (s Store) CreateManifest(ctx context.Context, p int64, q ManifestRequest) (Manifest, error) {
	if p <= 0 || !validKey(q.RequestKey) || strings.TrimSpace(q.Profile) == "" || q.Version <= 0 {
		return Manifest{}, platform.ErrInvalid
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Manifest{}, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
		return Manifest{}, e
	}
	snap, e := agentconfig.Build(ctx, tx, p, agentconfig.Selector{Profile: q.Profile, Version: q.Version}, nil)
	if e != nil {
		return Manifest{}, e
	}
	// Fixed-source conversations accept only ordinary project materials.
	if snap.Provider != "local" && !strings.HasPrefix(snap.Provider, "mock-") {
		return Manifest{}, platform.ErrInvalid
	}
	fp, _, e := digest(struct {
		Profile string
		Version int64
	}{q.Profile, q.Version})
	if e != nil {
		return Manifest{}, e
	}
	requestFP := fp
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, fmt.Sprintf("coreb-manifest:%d:%s:%s", p, platform.Actor(ctx), q.RequestKey)); e != nil {
		return Manifest{}, e
	}
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, fmt.Sprintf("coreb-manifest-version:%d:%s:%d", p, q.Profile, q.Version)); e != nil {
		return Manifest{}, e
	}
	var priorFP string
	var priorID int64
	e = tx.QueryRowContext(ctx, `SELECT fingerprint,manifest_id FROM coreb_manifest_requests WHERE project_id=$1 AND actor=$2 AND request_key=$3`, p, platform.Actor(ctx), q.RequestKey).Scan(&priorFP, &priorID)
	if e == nil {
		if priorFP != requestFP {
			return Manifest{}, platform.ErrConflict
		}
		var m Manifest
		var raw []byte
		if e = tx.QueryRowContext(ctx, `SELECT id,profile,profile_version,snapshot,digest FROM coreb_manifests WHERE project_id=$1 AND id=$2`, p, priorID).Scan(&m.ID, &m.Profile, &m.Version, &raw, &m.Digest); e != nil {
			return m, e
		}
		if e = json.Unmarshal(raw, &m.Snapshot); e != nil {
			return m, e
		}
		m.ContractVersion = 1
		return m, tx.Commit()
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return Manifest{}, e
	}
	var id, ver int64
	var raw []byte
	e = tx.QueryRowContext(ctx, `SELECT id,profile_version FROM coreb_manifests WHERE project_id=$1 AND profile=$2 AND profile_version=$3`, p, q.Profile, q.Version).Scan(&id, &ver)
	created := false
	if e == nil {
		if e = tx.QueryRowContext(ctx, `SELECT snapshot,digest FROM coreb_manifests WHERE project_id=$1 AND id=$2`, p, id).Scan(&raw, &fp); e != nil {
			return Manifest{}, e
		}
		var got agentconfig.Snapshot
		if e = json.Unmarshal(raw, &got); e != nil {
			return Manifest{}, e
		}
		snap = got
	}
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return Manifest{}, e
	}
	if id == 0 {
		fp, raw, e = digest(snap)
		if e != nil {
			return Manifest{}, e
		}
		if e = tx.QueryRowContext(ctx, `INSERT INTO coreb_manifests(project_id,profile,profile_version,snapshot,digest,created_by) VALUES($1,$2,$3,$4,$5,$6) RETURNING id,profile_version`, p, q.Profile, q.Version, raw, fp, platform.Actor(ctx)).Scan(&id, &ver); e != nil {
			return Manifest{}, e
		}
		created = true
	}
	manifestDigest := fp
	if _, e = tx.ExecContext(ctx, `INSERT INTO coreb_manifest_requests(project_id,actor,request_key,fingerprint,manifest_id) VALUES($1,$2,$3,$4,$5)`, p, platform.Actor(ctx), q.RequestKey, requestFP, id); e != nil {
		return Manifest{}, e
	}
	if created {
		if e = platform.Audit(ctx, tx, p, "coreb.manifest.publish", id); e != nil {
			return Manifest{}, e
		}
	}
	return Manifest{1, id, ver, q.Profile, snap, manifestDigest}, tx.Commit()
}

func (s Store) ReadManifest(ctx context.Context, p, id int64) (Manifest, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Manifest{}, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return Manifest{}, e
	}
	var m Manifest
	var raw []byte
	e = tx.QueryRowContext(ctx, `SELECT id,profile,profile_version,snapshot,digest FROM coreb_manifests WHERE project_id=$1 AND id=$2`, p, id).Scan(&m.ID, &m.Profile, &m.Version, &raw, &m.Digest)
	if e != nil {
		return m, e
	}
	if e = json.Unmarshal(raw, &m.Snapshot); e != nil {
		return m, e
	}
	m.ContractVersion = 1
	return m, tx.Commit()
}

func (s Store) Create(ctx context.Context, p int64, q CreateRequest) (CreateResult, error) {
	if p <= 0 || !validKey(q.RequestKey) || q.Manifest.ID <= 0 || q.Manifest.Version <= 0 || strings.TrimSpace(q.Message) == "" || len([]rune(q.Message)) > 20000 || !validSourceChoice(q.ContextSnapshotID, q.Refs) {
		return CreateResult{}, platform.ErrInvalid
	}
	fp, _, e := digest(q)
	if e != nil {
		return CreateResult{}, e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return CreateResult{}, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "editor"); e != nil {
		return CreateResult{}, e
	}
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, fmt.Sprintf("coreb-conversation:%d:%s:%s", p, platform.Actor(ctx), q.RequestKey)); e != nil {
		return CreateResult{}, e
	}
	var pinnedRaw []byte
	if e = tx.QueryRowContext(ctx, `SELECT snapshot FROM coreb_manifests WHERE project_id=$1 AND id=$2 AND profile_version=$3`, p, q.Manifest.ID, q.Manifest.Version).Scan(&pinnedRaw); e != nil {
		return CreateResult{}, e
	}
	var pinned agentconfig.Snapshot
	if e = json.Unmarshal(pinnedRaw, &pinned); e != nil {
		return CreateResult{}, e
	}
	if _, e = agentcap.GrantEpoch(ctx, tx, p, agentcap.ModelInvokeKey); e != nil {
		return CreateResult{}, e
	}
	if _, e = agentcap.GrantEpoch(ctx, tx, p, pinned.Capability); e != nil {
		return CreateResult{}, e
	}
	var oldFP string
	var oldID int64
	e = tx.QueryRowContext(ctx, `SELECT id,fingerprint FROM coreb_conversations WHERE project_id=$1 AND actor=$2 AND request_key=$3 FOR UPDATE`, p, platform.Actor(ctx), q.RequestKey).Scan(&oldID, &oldFP)
	if e == nil {
		if oldFP != fp {
			return CreateResult{}, platform.ErrConflict
		}
		return s.result(ctx, tx, p, oldID)
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return CreateResult{}, e
	}
	var snapRaw []byte
	var prof string
	var ver int64
	if e = tx.QueryRowContext(ctx, `SELECT snapshot,profile,profile_version FROM coreb_manifests WHERE project_id=$1 AND id=$2`, p, q.Manifest.ID).Scan(&snapRaw, &prof, &ver); e != nil {
		return CreateResult{}, e
	}
	if ver != q.Manifest.Version {
		return CreateResult{}, platform.ErrConflict
	}
	var snap agentconfig.Snapshot
	if e = json.Unmarshal(snapRaw, &snap); e != nil {
		return CreateResult{}, e
	}
	bound, e := bindTurn(ctx, tx, p, agentconfig.Selector{Profile: prof, Version: ver}, q.Refs, q.ContextSnapshotID)
	if e != nil {
		return CreateResult{}, e
	}
	if !sameConfig(bound.Config, snap.Config) {
		return CreateResult{}, platform.ErrConflict
	}
	actorGen, modelGen, gen, e := currentEpochs(ctx, tx, p, platform.Actor(ctx), bound.Capability)
	if e != nil {
		return CreateResult{}, e
	}
	if e = reserveCall(ctx, tx, p); e != nil {
		return CreateResult{}, e
	}
	var id, msg, inv int64
	e = tx.QueryRowContext(ctx, `INSERT INTO coreb_conversations(project_id,actor,actor_generation,request_key,fingerprint,manifest_id,manifest_version,state) VALUES($1,$2,$3,$4,$5,$6,$7,'open') RETURNING id`, p, platform.Actor(ctx), actorGen, q.RequestKey, fp, q.Manifest.ID, ver).Scan(&id)
	if e != nil {
		return CreateResult{}, e
	}
	if e = tx.QueryRowContext(ctx, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content) VALUES($1,$2,1,'user',$3) RETURNING seq`, p, id, q.Message).Scan(&msg); e != nil {
		return CreateResult{}, e
	}
	_, refsRaw, e := digest(bound.Sources)
	if e != nil {
		return CreateResult{}, e
	}
	effective, inputDigest, e := prepareMessages(ctx, tx, p, id, msg, bound.System, bound.Data, bound.Budget)
	if e != nil {
		return CreateResult{}, platform.ErrInvalid
	}
	if e = tx.QueryRowContext(ctx, `INSERT INTO coreb_invocations(project_id,conversation_id,request_key,fingerprint,user_seq,source_count,source_refs,state,context_digest,provider,model,prompt,user_data,effective_messages,input_sha256,actor_generation,model_generation,grant_generation) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,'accepted',$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`, p, id, q.RequestKey, fp, msg, len(bound.Sources), string(refsRaw), bound.Digest, bound.Provider, bound.Model, bound.System, bound.Data, string(effective), inputDigest, actorGen, modelGen, gen).Scan(&inv); e != nil {
		return CreateResult{}, e
	}
	if e = recordBinding(ctx, tx, p, inv, q.ContextSnapshotID); e != nil {
		return CreateResult{}, e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE coreb_conversations SET next_seq=2,revision=2 WHERE project_id=$1 AND id=$2`, p, id); e != nil {
		return CreateResult{}, e
	}
	if e = platform.Audit(ctx, tx, p, "coreb.conversation.create", id); e != nil {
		return CreateResult{}, e
	}
	if e = tx.Commit(); e != nil {
		return CreateResult{}, e
	}
	s.dispatch(p, id, inv, platform.Actor(ctx))
	return CreateResult{1, id, 2, "open", msg, inv}, nil
}

func (s Store) result(ctx context.Context, tx *sql.Tx, p, id int64) (CreateResult, error) {
	var x CreateResult
	x.ContractVersion = 1
	x.ID = id
	x.State = "open"
	var inv sql.NullInt64
	var actor string
	var manifestID int64
	var actorGeneration int64
	e := tx.QueryRowContext(ctx, `SELECT revision,state,manifest_id,actor,actor_generation FROM coreb_conversations WHERE project_id=$1 AND id=$2`, p, id).Scan(&x.Revision, &x.State, &manifestID, &actor, &actorGeneration)
	if e != nil {
		return x, e
	}
	if e = tx.QueryRowContext(ctx, `SELECT seq FROM coreb_messages WHERE project_id=$1 AND conversation_id=$2 AND role='user' ORDER BY seq LIMIT 1`, p, id).Scan(&x.MessageID); e != nil {
		return x, e
	}
	if e = tx.QueryRowContext(ctx, `SELECT id FROM coreb_invocations WHERE project_id=$1 AND conversation_id=$2 ORDER BY id LIMIT 1`, p, id).Scan(&inv); e != nil {
		return x, e
	}
	var capability string
	if e = tx.QueryRowContext(ctx, `SELECT snapshot->'config'->>'capability' FROM coreb_manifests WHERE project_id=$1 AND id=$2`, p, manifestID).Scan(&capability); e != nil {
		return x, e
	}
	var currentActorGeneration int64
	if e = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, p, actor).Scan(&currentActorGeneration); e != nil {
		return x, e
	}
	if actor != platform.Actor(ctx) || currentActorGeneration != actorGeneration {
		return x, platform.ErrForbidden
	}
	if e = verifyReplayEpochs(ctx, tx, p, inv.Int64, actor, capability); e != nil {
		return x, e
	}
	x.InvocationID = inv.Int64
	return x, nil
}

func (s Store) Read(ctx context.Context, p, id int64) (Conversation, error) {
	// Header, ordered messages and invocation outcomes must describe the same checkpoint.
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return Conversation{}, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return Conversation{}, e
	}
	var c Conversation
	var storedActorGeneration, currentActorGeneration int64
	c.ContractVersion = 1
	c.ID = id
	e = tx.QueryRowContext(ctx, `SELECT revision,state,manifest_id,manifest_version,actor_generation FROM coreb_conversations WHERE project_id=$1 AND id=$2 AND actor=$3`, p, id, platform.Actor(ctx)).Scan(&c.Revision, &c.State, &c.ManifestID, &c.ManifestVersion, &storedActorGeneration)
	if e != nil {
		return c, e
	}
	if e = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, p, platform.Actor(ctx)).Scan(&currentActorGeneration); e != nil {
		return c, e
	}
	if currentActorGeneration != storedActorGeneration {
		return c, platform.ErrForbidden
	}
	c.Messages = []Message{}
	rows, e := tx.QueryContext(ctx, `SELECT seq,role,content,created_at FROM coreb_messages WHERE project_id=$1 AND conversation_id=$2 ORDER BY seq`, p, id)
	if e != nil {
		return c, e
	}
	for rows.Next() {
		var m Message
		if e = rows.Scan(&m.Seq, &m.Role, &m.Content, &m.CreatedAt); e != nil {
			rows.Close()
			return c, e
		}
		c.Messages = append(c.Messages, m)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return c, e
	}
	rows.Close()
	c.Invocations = []Invocation{}
	rows, e = tx.QueryContext(ctx, `SELECT id,state,provider,model,context_digest,created_at,finished_at FROM coreb_invocations WHERE project_id=$1 AND conversation_id=$2 ORDER BY id`, p, id)
	if e != nil {
		return c, e
	}
	for rows.Next() {
		var v Invocation
		var f sql.NullTime
		if e = rows.Scan(&v.ID, &v.State, &v.Provider, &v.Model, &v.ContextDigest, &v.CreatedAt, &f); e != nil {
			rows.Close()
			return c, e
		}
		if f.Valid {
			v.FinishedAt = &f.Time
		}
		c.Invocations = append(c.Invocations, v)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return c, e
	}
	rows.Close()
	return c, tx.Commit()
}

func (s Store) Append(ctx context.Context, p, id int64, q AppendRequest) (AppendResult, error) {
	if p <= 0 || id <= 0 || !validKey(q.RequestKey) || q.Revision <= 0 || strings.TrimSpace(q.Content) == "" || len([]rune(q.Content)) > 20000 || !validSourceChoice(q.ContextSnapshotID, q.Refs) {
		return AppendResult{}, platform.ErrInvalid
	}
	fp, _, e := digest(q)
	if e != nil {
		return AppendResult{}, e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return AppendResult{}, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "editor"); e != nil {
		return AppendResult{}, e
	}
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, fmt.Sprintf("coreb-invocation:%d:%d:%s", p, id, q.RequestKey)); e != nil {
		return AppendResult{}, e
	}
	var owner, convState string
	var currentRevision, manifestID, manifestVersion, storedActorGeneration int64
	e = tx.QueryRowContext(ctx, `SELECT actor,state,revision,manifest_id,manifest_version,actor_generation FROM coreb_conversations WHERE project_id=$1 AND id=$2 FOR UPDATE`, p, id).Scan(&owner, &convState, &currentRevision, &manifestID, &manifestVersion, &storedActorGeneration)
	if e != nil {
		return AppendResult{}, e
	}
	if owner != platform.Actor(ctx) {
		return AppendResult{}, sql.ErrNoRows
	}
	var pinnedRaw []byte
	if e = tx.QueryRowContext(ctx, `SELECT snapshot FROM coreb_manifests WHERE project_id=$1 AND id=$2 AND profile_version=$3`, p, manifestID, manifestVersion).Scan(&pinnedRaw); e != nil {
		return AppendResult{}, e
	}
	var pinned agentconfig.Snapshot
	if e = json.Unmarshal(pinnedRaw, &pinned); e != nil {
		return AppendResult{}, e
	}
	actorGen, modelGen, gen, e := currentEpochs(ctx, tx, p, platform.Actor(ctx), pinned.Capability)
	if e != nil {
		return AppendResult{}, e
	}
	if actorGen != storedActorGeneration {
		return AppendResult{}, platform.ErrForbidden
	}
	var prior int64
	var old string
	e = tx.QueryRowContext(ctx, `SELECT id,fingerprint FROM coreb_invocations WHERE project_id=$1 AND conversation_id=$2 AND request_key=$3`, p, id, q.RequestKey).Scan(&prior, &old)
	if e == nil {
		if old != fp {
			return AppendResult{}, platform.ErrConflict
		}
		if e = verifyReplayEpochs(ctx, tx, p, prior, platform.Actor(ctx), pinned.Capability); e != nil {
			return AppendResult{}, e
		}
		var m int64
		var invocationState string
		if e = tx.QueryRowContext(ctx, `SELECT user_seq,state FROM coreb_invocations WHERE project_id=$1 AND id=$2`, p, prior).Scan(&m, &invocationState); e != nil {
			return AppendResult{}, e
		}
		return AppendResult{1, m, prior, invocationState, currentRevision}, tx.Commit()
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return AppendResult{}, e
	}
	state, revision := convState, currentRevision
	var seq int64
	e = tx.QueryRowContext(ctx, `SELECT next_seq FROM coreb_conversations WHERE project_id=$1 AND id=$2`, p, id).Scan(&seq)
	if e != nil {
		return AppendResult{}, e
	}
	if state != "open" || revision != q.Revision {
		return AppendResult{}, platform.ErrConflict
	}
	var prof string
	var snapRaw []byte
	e = tx.QueryRowContext(ctx, `SELECT profile,snapshot FROM coreb_manifests WHERE project_id=$1 AND id=$2 AND profile_version=$3`, p, manifestID, manifestVersion).Scan(&prof, &snapRaw)
	if e != nil {
		return AppendResult{}, e
	}
	var snap agentconfig.Snapshot
	if e = json.Unmarshal(snapRaw, &snap); e != nil {
		return AppendResult{}, e
	}
	bound, e := bindTurn(ctx, tx, p, agentconfig.Selector{Profile: prof, Version: manifestVersion}, q.Refs, q.ContextSnapshotID)
	if e != nil {
		return AppendResult{}, e
	}
	if !sameConfig(bound.Config, snap.Config) {
		return AppendResult{}, platform.ErrConflict
	}
	actorGen, modelGen, gen, e = currentEpochs(ctx, tx, p, platform.Actor(ctx), bound.Capability)
	if e != nil {
		return AppendResult{}, e
	}
	if e = reserveCall(ctx, tx, p); e != nil {
		return AppendResult{}, e
	}
	var msg, inv int64
	if e = tx.QueryRowContext(ctx, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content) VALUES($1,$2,$3,'user',$4) RETURNING seq`, p, id, seq, q.Content).Scan(&msg); e != nil {
		return AppendResult{}, e
	}
	_, refsRaw, e := digest(bound.Sources)
	if e != nil {
		return AppendResult{}, e
	}
	effective, inputDigest, e := prepareMessages(ctx, tx, p, id, msg, bound.System, bound.Data, bound.Budget)
	if e != nil {
		return AppendResult{}, platform.ErrInvalid
	}
	if e = tx.QueryRowContext(ctx, `INSERT INTO coreb_invocations(project_id,conversation_id,request_key,fingerprint,user_seq,source_count,source_refs,state,context_digest,provider,model,prompt,user_data,effective_messages,input_sha256,actor_generation,model_generation,grant_generation) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,'accepted',$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`, p, id, q.RequestKey, fp, msg, len(bound.Sources), string(refsRaw), bound.Digest, bound.Provider, bound.Model, bound.System, bound.Data, string(effective), inputDigest, actorGen, modelGen, gen).Scan(&inv); e != nil {
		return AppendResult{}, e
	}
	if e = recordBinding(ctx, tx, p, inv, q.ContextSnapshotID); e != nil {
		return AppendResult{}, e
	}
	revision++
	if _, e = tx.ExecContext(ctx, `UPDATE coreb_conversations SET revision=$3,next_seq=$4,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, id, revision, seq+1); e != nil {
		return AppendResult{}, e
	}
	if e = platform.Audit(ctx, tx, p, "coreb.conversation.append", id); e != nil {
		return AppendResult{}, e
	}
	if e = tx.Commit(); e != nil {
		return AppendResult{}, e
	}
	s.dispatch(p, id, inv, platform.Actor(ctx))
	return AppendResult{1, msg, inv, "accepted", revision}, nil
}
