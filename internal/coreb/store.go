package coreb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
	workflowcore "github.com/cyy081021/AEGIS/internal/workflow"
)

type Store struct {
	DB                 *sql.DB
	Blobs              artifact.Store
	Capacity           *modelcapacity.Counter
	Providers          agentruntime.Providers
	ResearchStateFence ResearchStateFence
	cancels            *sync.Map
}

func (s *Store) Init() {
	if s.cancels == nil {
		s.cancels = &sync.Map{}
	}
}

type ManifestRequest struct {
	ContractVersion      int    `json:"contract_version,omitempty"`
	ResultProfile        string `json:"result_profile,omitempty"`
	ProviderProtocol     string `json:"provider_protocol,omitempty"`
	PromptProfileVersion int    `json:"prompt_profile_version,omitempty"`
	RequestKey           string `json:"request_key"`
	Profile              string `json:"profile"`
	Version              int64  `json:"version"`
}
type Manifest struct {
	Contracts       *Contracts           `json:"contracts,omitempty"`
	CapacitySHA     string               `json:"capacity_sha256,omitempty"`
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
	Selection         *SelectionStart   `json:"context_selection,omitempty"`
	Feedback          *FeedbackStart    `json:"document_feedback,omitempty"`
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
	AdvanceFeedback       bool                      `json:"-"`
	ConfirmRead           *FeedbackReadConfirmation `json:"-"`
	ProgressiveFeedback   bool                      `json:"-"`
	HistoryGrantID        int64                     `json:"history_grant_id,omitempty"`
	HistorySources        *HistorySourceRequest     `json:"history_sources,omitempty"`
	RequestKey            string                    `json:"request_key"`
	Revision              int64                     `json:"revision"`
	Content               string                    `json:"content"`
	HistorySummaryVersion int64                     `json:"history_summary_version,omitempty"`
	Refs                  []agentconfig.Ref         `json:"refs"`
	ContextSnapshotID     int64                     `json:"context_snapshot_id,omitempty"`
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
type DocumentFeedbackView struct {
	Mode              string    `json:"mode"`
	CatalogSnapshotID int64     `json:"catalog_snapshot_id"`
	ExpiresAt         time.Time `json:"expires_at"`
}

type Conversation struct {
	ContractVersion  int                   `json:"contract_version"`
	ID               int64                 `json:"id"`
	Revision         int64                 `json:"revision"`
	State            string                `json:"state"`
	ManifestID       int64                 `json:"manifest_id"`
	ManifestVersion  int64                 `json:"manifest_version"`
	Messages         []Message             `json:"messages"`
	Invocations      []Invocation          `json:"invocations"`
	DocumentFeedback *DocumentFeedbackView `json:"document_feedback,omitempty"`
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

type invocationAuthorityKey struct{}

type InvocationAuthority struct {
	Project, Member, Model, CapabilityEpoch int64
	Actor, Capability                       string
	// ParallelSlots is an internal-only concurrency bound for parallel-delegation@1
	// worker pools (clamped to <= 5). Public HTTP endpoints leave it 0.
	ParallelSlots int
}

// WithInvocationAuthority carries an internal admission fence. HTTP request
// bodies never supply these values.
func WithInvocationAuthority(ctx context.Context, authority InvocationAuthority) context.Context {
	return context.WithValue(ctx, invocationAuthorityKey{}, authority)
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
	if expected, ok := ctx.Value(invocationAuthorityKey{}).(InvocationAuthority); e == nil && ok &&
		expected != (InvocationAuthority{Project: p, Member: member, Model: model, CapabilityEpoch: cap, Actor: actor, Capability: capability, ParallelSlots: expected.ParallelSlots}) {
		e = platform.ErrForbidden
	}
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
	perProjectLimit, totalLimit := 2, 4
	if auth, ok := ctx.Value(invocationAuthorityKey{}).(InvocationAuthority); ok && auth.ParallelSlots > perProjectLimit {
		slots := min(auth.ParallelSlots, 5)
		perProjectLimit = slots
		totalLimit = max(totalLimit, slots*2)
	}
	if total >= totalLimit || perProject >= perProjectLimit {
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
	return CheckInvocationHistoryAccess(ctx, tx, p, inv)
}

func (s Store) CreateManifest(ctx context.Context, p int64, q ManifestRequest) (Manifest, error) {
	return s.createManifest(ctx, p, q)
}

func (s Store) ReadManifest(ctx context.Context, p, id int64) (Manifest, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Manifest{}, e
	}
	defer tx.Rollback()
	m, e := ReadManifestTx(ctx, tx, p, id)
	if e != nil {
		return m, e
	}
	return m, tx.Commit()
}

// ReadManifestTx checks membership and verifies the frozen manifest without
// requiring another database connection during a larger operation.
func ReadManifestTx(ctx context.Context, tx *sql.Tx, p, id int64) (Manifest, error) {
	if err := platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return Manifest{}, err
	}
	return readManifest(ctx, tx, p, id)
}

func (s Store) Create(ctx context.Context, p int64, q CreateRequest) (CreateResult, error) {
	return s.create(ctx, p, q, nil, nil)
}

// MaxMessageRunes is the ceiling on one turn's message. It bounds what a single
// plan can put in front of the model, because the first message carries every
// control with its full input bindings. At 20000 a plan could offer about
// fourteen controls, which made a larger tree unofferable rather than merely
// large; the ceiling is now high enough that the call budget is the binding
// limit again, and the declared project byte cap still applies independently.
const MaxMessageRunes = 200000

func (s Store) create(ctx context.Context, p int64, q CreateRequest, workflow *WorkflowDraft, typed *workflowcore.TypedAnalysis) (CreateResult, error) {
	validSources := validSourceChoice(q.ContextSnapshotID, q.Refs)
	if q.Selection != nil {
		validSources = q.ContextSnapshotID == 0 && len(q.Refs) == 0 && q.Feedback == nil
	}
	if p <= 0 || !validKey(q.RequestKey) || q.Manifest.ID <= 0 || q.Manifest.Version <= 0 ||
		strings.TrimSpace(q.Message) == "" || utf8.RuneCountInString(q.Message) > MaxMessageRunes || !validSources {
		// Name the limit that was hit. A bare rejection left the operator unable to
		// tell an oversized first message from a bad request key or a bad source
		// choice, and the first message grows with the number of controls a plan
		// offers, so this is the likely one.
		if n := utf8.RuneCountInString(q.Message); n > MaxMessageRunes {
			log.Printf("coreb: create rejected: message is %d runes, limit %d", n, MaxMessageRunes)
		}
		return CreateResult{}, platform.ErrInvalid
	}
	var request any = q
	if workflow != nil {
		request = struct {
			Request  CreateRequest
			Workflow WorkflowDraft
		}{q, *workflow}
	}
	if typed != nil {
		request = struct {
			Request CreateRequest
			Step    workflowcore.TypedAnalysis
		}{q, *typed}
	}
	fp, _, e := digest(request)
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
	if workflow != nil {
		if e = lockWorkflowDraft(ctx, tx, p, *workflow, q.ContextSnapshotID); e != nil {
			return CreateResult{}, e
		}
	}
	var oldFP string
	var oldID int64
	replayQuery := `SELECT id,fingerprint FROM coreb_conversations WHERE project_id=$1 AND actor=$2 AND request_key=$3`
	if typed == nil {
		replayQuery += " FOR UPDATE"
	}
	e = tx.QueryRowContext(ctx, replayQuery, p, platform.Actor(ctx), q.RequestKey).Scan(&oldID, &oldFP)
	if e == nil {
		if oldFP != fp {
			return CreateResult{}, platform.ErrConflict
		}
		return s.result(ctx, tx, p, oldID)
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return CreateResult{}, e
	}
	if workflow != nil {
		var linked bool
		if e = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM workflow_invocation_links
			WHERE project_id=$1 AND run_id=$2)`, p, workflow.RunID).Scan(&linked); e != nil {
			return CreateResult{}, e
		}
		if linked {
			return CreateResult{}, platform.Reason(platform.ErrConflict, "workflow_draft_already_linked")
		}
	}
	manifest, e := readManifest(ctx, tx, p, q.Manifest.ID)
	if e != nil {
		return CreateResult{}, e
	}
	if workflow != nil && (manifest.ContractVersion != 2 || manifest.Contracts == nil || manifest.Contracts.Result.Key != "archive-draft") {
		return CreateResult{}, platform.Reason(platform.ErrInvalid, "workflow_draft_profile_required")
	}
	if typed != nil && (manifest.ContractVersion != 2 || manifest.Contracts == nil || manifest.Contracts.Result.Key != "archive-draft" || manifest.Contracts.Result.Version != 1 || manifest.Snapshot.Config.Provider != "local") {
		return CreateResult{}, platform.Reason(platform.ErrInvalid, "typed_analysis_profile_required")
	}
	isFeedback := manifest.Contracts != nil && manifest.Contracts.Result.Key == agentruntime.DocumentFeedback
	isSelection := manifest.Contracts != nil && agentruntime.IsContextSelection(manifest.Contracts.Result.Key)
	if isFeedback != (q.Feedback != nil) || isSelection != (q.Selection != nil) {
		return CreateResult{}, platform.ErrInvalid
	}
	ver := manifest.Version
	if ver != q.Manifest.Version {
		return CreateResult{}, platform.ErrConflict
	}
	content := q.Message
	if isSelection {
		q.ContextSnapshotID, content, e = s.prepareSelection(ctx, tx, p, q, manifest)
		if e != nil {
			return CreateResult{}, e
		}
	}
	bound, e := s.bindTurn(ctx, tx, p, manifest, q.Refs, q.ContextSnapshotID)
	if e != nil {
		return CreateResult{}, e
	}
	actorGen, modelGen, gen, e := currentEpochs(ctx, tx, p, platform.Actor(ctx), bound.Capability)
	if e != nil {
		return CreateResult{}, e
	}
	if e = reserveCall(ctx, tx, p); e != nil {
		return CreateResult{}, e
	}
	var typedAdmission workflowcore.TypedAdmission
	if typed != nil {
		typedAdmission, e = workflowcore.AdmitTypedAnalysis(ctx, tx, p, *typed, q.ContextSnapshotID, actorGen)
		if e != nil {
			return CreateResult{}, e
		}
	}
	var id, msg, inv int64
	e = tx.QueryRowContext(ctx, `INSERT INTO coreb_conversations(project_id,actor,actor_generation,request_key,fingerprint,manifest_id,manifest_version,state) VALUES($1,$2,$3,$4,$5,$6,$7,'open') RETURNING id`, p, platform.Actor(ctx), actorGen, q.RequestKey, fp, q.Manifest.ID, ver).Scan(&id)
	if e != nil {
		return CreateResult{}, e
	}
	if isFeedback {
		content, e = s.beginFeedback(ctx, tx, p, id, q, bound, manifest)
		if e != nil {
			return CreateResult{}, e
		}
		bound.FeedbackTokenBudget = feedbackTokens
		bound.ProgressiveFeedback = q.Feedback.Mode == confirmedRangesMode
	}
	if e = tx.QueryRowContext(ctx, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content) VALUES($1,$2,1,'user',$3) RETURNING seq`, p, id, content).Scan(&msg); e != nil {
		return CreateResult{}, e
	}
	inv, admission, e := s.admitInvocation(ctx, tx, p, id, msg, q.RequestKey, fp, manifest, bound, actorGen, modelGen, gen)
	if e != nil {
		return CreateResult{}, e
	}
	if e = recordBinding(ctx, tx, p, inv, q.ContextSnapshotID); e != nil {
		return CreateResult{}, e
	}
	if typed != nil {
		schema := manifest.Contracts.Result
		if _, e = tx.ExecContext(ctx, `INSERT INTO workflow_step_invocations(project_id,run_id,step_key,attempt,step_generation,
			snapshot_id,invocation_id,schema_key,schema_version,schema_sha256,input_digest)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, p, typed.RunID, typed.StepKey, typedAdmission.Attempt, typedAdmission.Generation, q.ContextSnapshotID,
			inv, schema.Key, schema.Version, schema.SHA256, typedAdmission.InputDigest); e != nil {
			return CreateResult{}, e
		}
	}
	if workflow != nil {
		if _, e = tx.ExecContext(ctx, `INSERT INTO workflow_invocation_links(project_id,run_id,snapshot_id,invocation_id,run_revision,evidence_id)
			VALUES($1,$2,$3,$4,$5,NULLIF($6::bigint,0))`, p, workflow.RunID, q.ContextSnapshotID, inv, workflow.Revision, workflow.EvidenceID); e != nil {
			return CreateResult{}, e
		}
		if e = platform.Audit(ctx, tx, p, "workflow.draft.link", workflow.RunID); e != nil {
			return CreateResult{}, e
		}
	}
	if _, e = tx.ExecContext(ctx, `UPDATE coreb_conversations SET next_seq=2,revision=2 WHERE project_id=$1 AND id=$2`, p, id); e != nil {
		return CreateResult{}, e
	}
	if e = platform.Audit(ctx, tx, p, "coreb.conversation.create", id); e != nil {
		return CreateResult{}, e
	}
	if bound.SignedReferenceGrant != 0 {
		if e = contextmanager.CheckSignedReferencesCurrent(ctx, tx, p, bound.Fixed); e != nil {
			return CreateResult{}, e
		}
	}
	if e = tx.Commit(); e != nil {
		return CreateResult{}, e
	}
	if admission == "accepted" {
		s.dispatch(p, id, inv, platform.Actor(ctx))
	}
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
	if e = CheckConversationHistoryAccess(ctx, tx, p, id, 0); e != nil {
		return c, e
	}
	f, e := feedbackRun(ctx, tx, p, id)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return c, e
	}
	if f.mode == confirmedRangesMode {
		c.DocumentFeedback = &DocumentFeedbackView{Mode: f.mode, CatalogSnapshotID: f.catalog, ExpiresAt: f.expires}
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
	if p <= 0 || id <= 0 || !validKey(q.RequestKey) || q.Revision <= 0 ||
		(!q.AdvanceFeedback && (strings.TrimSpace(q.Content) == "" || utf8.RuneCountInString(q.Content) > MaxMessageRunes || !validSourceChoice(q.ContextSnapshotID, q.Refs))) {
		return AppendResult{}, platform.ErrInvalid
	}
	var fp string
	var e error
	if q.AdvanceFeedback && q.ConfirmRead != nil {
		fp, _, e = digest(struct {
			Action            string
			Revision, Summary int64
			Confirm           *FeedbackReadConfirmation
		}{"document-feedback-confirm-read@1", q.Revision, q.HistorySummaryVersion, q.ConfirmRead})
	} else if q.AdvanceFeedback {
		fp, _, e = digest(struct {
			Action            string
			Revision, Summary int64
		}{"document-feedback-advance@1", q.Revision, q.HistorySummaryVersion})
	} else {
		fp, _, e = digest(q)
	}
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
	manifest, e := readManifest(ctx, tx, p, manifestID)
	if e != nil {
		return AppendResult{}, e
	}
	if manifest.Contracts != nil && manifest.Contracts.SignedReferenceGrant != "" {
		return AppendResult{}, platform.Reason(platform.ErrConflict, "signed_reference_history_unsupported")
	}
	isFeedback := manifest.Contracts != nil && manifest.Contracts.Result.Key == agentruntime.DocumentFeedback
	if isFeedback != q.AdvanceFeedback || (manifest.Contracts != nil && agentruntime.IsContextSelection(manifest.Contracts.Result.Key)) {
		return AppendResult{}, platform.ErrInvalid
	}
	var remaining int
	if isFeedback {
		remaining, e = s.applyFeedback(ctx, tx, p, id, manifest, &q)
		if e != nil {
			return AppendResult{}, e
		}
	}
	bound, e := s.bindTurn(ctx, tx, p, manifest, q.Refs, q.ContextSnapshotID)
	if e != nil {
		return AppendResult{}, e
	}
	bound.FeedbackTokenBudget = remaining
	bound.ProgressiveFeedback = q.ProgressiveFeedback
	if q.HistoryGrantID < 0 || (q.HistoryGrantID != 0 && manifest.ContractVersion != 2) {
		return AppendResult{}, platform.ErrInvalid
	}
	if q.HistorySources != nil && (q.HistoryGrantID < 1 || manifest.Contracts == nil ||
		!supportsHistorySources(manifest.Contracts.Result.Key)) {
		return AppendResult{}, platform.Reason(platform.ErrInvalid, "history_source_profile_unavailable")
	}
	bound.HistoryGrantID = q.HistoryGrantID
	bound.HistorySources = q.HistorySources
	if e = checkHistoryDependencies(ctx, tx, conversationHistoryIDs+" AND i.state='succeeded'", p, id, platform.Actor(ctx), seq-1); e != nil {
		return AppendResult{}, e
	}
	bound.HistorySummaryVersion = q.HistorySummaryVersion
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
	inv, admission, e := s.admitInvocation(ctx, tx, p, id, msg, q.RequestKey, fp, manifest, bound, actorGen, modelGen, gen)
	if e != nil {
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
	if admission == "accepted" {
		s.dispatch(p, id, inv, platform.Actor(ctx))
	}
	return AppendResult{1, msg, inv, admission, revision}, nil
}
