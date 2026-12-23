package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const maxHistoryBytes = 2 << 20
const retainedHistorySnapshots = 8

// MaxHistoryTurns bounds the total summary work one transaction may do. It is a
// sum, not a single summary's depth: buildHistory adds through/2 each time it
// runs, and one dispatch runs it more than once, so a conversation of about
// thirty-five rounds reached the old ceiling of 128 and the next dispatch was
// refused with history_dependency_limit before it could ask the model anything.
const MaxHistoryTurns = 4096

// MaxHistoryThroughSeq is the largest sequence a summary may cover, in messages.
// It must stay even because summaries are stored per user/assistant pair.
const MaxHistoryThroughSeq = 2 * MaxHistoryTurns

type SummaryRequest struct {
	RequestKey string `json:"request_key"`
	ThroughSeq int64  `json:"through_seq"`
}

type historyMessageRef struct {
	Seq   int64  `json:"seq"`
	Role  string `json:"role"`
	Entry int    `json:"entry"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	SHA   string `json:"sha256"`
}

type historyParent struct {
	PriorImport *contextmanager.PriorHistorySource `json:"prior_import,omitempty"`
	Invocation  int64                              `json:"invocation_id"`
	InputSHA    string                             `json:"input_sha256"`
	Snapshot    int64                              `json:"context_snapshot_id"`
	SnapshotSHA string                             `json:"context_snapshot_sha256"`
	Messages    []historyMessageRef                `json:"messages"`
	Sources     []sourceChoice                     `json:"source_plan"`
}

type HistorySummary struct {
	Conversation     int64           `json:"conversation_id"`
	Version          int64           `json:"version"`
	ThroughSeq       int64           `json:"through_seq"`
	Method           string          `json:"method"`
	Content          string          `json:"content"`
	Digest           string          `json:"sha256"`
	Parents          []historyParent `json:"parents"`
	OriginalBytes    int             `json:"original_bytes"`
	OriginalSHA      string          `json:"original_sha256"`
	SummaryBytes     int             `json:"summary_bytes"`
	ExactRepetitions int             `json:"exact_repetitions"`
}

func historyOwner(ctx context.Context, tx *sql.Tx, p, c int64, role string) (int64, error) {
	if err := platform.Authorize(ctx, tx, p, role); err != nil {
		return 0, err
	}
	var generation, current int64
	var contract int
	err := tx.QueryRowContext(ctx, `SELECT c.actor_generation,e.generation,m.contract_version FROM coreb_conversations c
        JOIN project_member_epochs e ON (e.project_id,e.actor)=(c.project_id,c.actor) AND e.present
        JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
        WHERE c.project_id=$1 AND c.id=$2 AND c.actor=$3 FOR SHARE OF e`, p, c, platform.Actor(ctx)).Scan(&generation, &current, &contract)
	if err != nil {
		return 0, err
	}
	if generation != current {
		return 0, platform.ErrForbidden
	}
	if contract != 2 {
		return 0, platform.ErrInvalid
	}
	return current, nil
}

// All rows in a supported prefix are original, immutable, completed pairs.
// The original ledger and retained fixed-source subset are checked separately.
type originalTurn struct {
	grantID                                     int64
	grantWire                                   string
	grantWireSHA                                string
	grantWireBytes                              int
	selected                                    historySourceImport
	seq, invocation, snapshot                   int64
	user, assistant, data, inputSHA, contextSHA string
	plan                                        []byte
	tail                                        []agentruntime.Message
	allMessages                                 []agentruntime.Message
	document                                    bool
	recordedAt                                  time.Time
	research                                    string
	citations                                   []citation
}

func readHistoryTurns(ctx context.Context, tx *sql.Tx, p, c, through int64) ([]originalTurn, error) {
	if through < 2 || through > MaxHistoryThroughSeq || through%2 != 0 {
		return nil, platform.ErrInvalid
	}
	walk, _ := ctx.Value(historyWalkKey{}).(*historyWalk)
	rows, err := tx.QueryContext(ctx, `SELECT u.seq,u.content,a.content,i.id,b.snapshot_id,i.user_data,i.input_sha256,i.context_digest,i.budget_plan,
        coalesce(g.grant_id,0),coalesce(encode(sha256(convert_to(imported.body,'UTF8')),'hex'),''),coalesce(octet_length(imported.body),0),
        CASE WHEN imported.body LIKE '{"contract":"history-source-selection@1"%' THEN imported.body ELSE '' END,
        i.input_sha256=encode(sha256(convert_to(i.effective_messages,'UTF8')),'hex'),
        jsonb_path_query_array(i.effective_messages::jsonb,'$[last - $count to last]',jsonb_build_object('count',i.source_count)), i.effective_messages, m.result_profile IN ('document-review','document-feedback'),
        i.created_at, CASE WHEN $4 AND m.result_profile IN ('export-field-check','counter-comparison') AND
             (i.effective_messages::jsonb->(-i.source_count-2))->>'role'='user'
             THEN coalesce((i.effective_messages::jsonb->(-i.source_count-2))->>'content','') ELSE '' END
        FROM coreb_messages u JOIN coreb_invocations i ON (i.project_id,i.conversation_id,i.user_seq)=(u.project_id,u.conversation_id,u.seq)
        JOIN coreb_messages a ON (a.project_id,a.conversation_id,a.seq)=(u.project_id,u.conversation_id,u.seq+1) AND a.role='assistant'
        JOIN coreb_conversations c ON (c.project_id,c.id)=(u.project_id,u.conversation_id)
        JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
        JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
        LEFT JOIN coreb_history_dependencies g ON (g.project_id,g.invocation_id)=(i.project_id,i.id) AND g.direct_use
        LEFT JOIN LATERAL (SELECT CASE WHEN (i.effective_messages::jsonb->(-i.source_count-2))->>'role'='user'
               THEN (i.effective_messages::jsonb->(-i.source_count-2))->>'content' END AS body) imported ON g.grant_id IS NOT NULL
        WHERE u.project_id=$1 AND u.conversation_id=$2 AND u.seq<$3 AND u.role='user' AND i.state='succeeded' AND i.capacity_status='verified'
        ORDER BY u.seq`, p, c, through, walk != nil && walk.catalog)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []originalTurn
	size := 0
	for rows.Next() {
		var t originalTurn
		var hashOK bool
		var raw, allRaw []byte
		if err := rows.Scan(&t.seq, &t.user, &t.assistant, &t.invocation, &t.snapshot, &t.data, &t.inputSHA, &t.contextSHA, &t.plan, &t.grantID, &t.grantWireSHA, &t.grantWireBytes, &t.grantWire, &hashOK, &raw, &allRaw, &t.document, &t.recordedAt, &t.research); err != nil {
			return nil, err
		}
		if !hashOK || t.seq != int64(2*len(out)+1) || json.Unmarshal(raw, &t.tail) != nil || json.Unmarshal(allRaw, &t.allMessages) != nil {
			return nil, platform.ErrConflict
		}
		size += len(t.user) + len(t.assistant) + len(t.data) + len(t.grantWire)
		if size > maxHistoryBytes {
			return nil, platform.ErrInvalid
		}
		if walk != nil && walk.catalog {
			walk.catalogBytes += len(t.research)
			if walk.catalogBytes > maxHistoryBytes {
				return nil, platform.Reason(platform.ErrInvalid, "history_catalog_metadata_limit")
			}
		}
		out = append(out, t)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if int64(2*len(out)) != through {
		return nil, platform.ErrConflict
	}
	return out, nil
}

func checkHistorySources(t *originalTurn, fixed contextmanager.FixedSnapshot) ([]string, []sourceChoice, error) {
	sources := t.selected.withSources(fixed.TypedSources)
	var plan []sourceChoice
	if fixed.ContractVersion != 2 || t.contextSHA != fixed.Digest || json.Unmarshal(t.plan, &plan) != nil || len(plan) != len(sources) {
		return nil, nil, platform.ErrConflict
	}
	limits := map[int]int{}
	for i, choice := range plan {
		if choice.Status == "omitted_optional_budget" || choice.Status == "shortened_optional_budget" {
			limits[i] = choice.RetainedBytes
		}
	}
	want, expectedPlan := selectFixed(sources, limits)
	t.selected.annotate(want, len(fixed.TypedSources))
	var actual []citation
	if json.Unmarshal([]byte(t.data), &actual) != nil || !reflect.DeepEqual(want, actual) || !reflect.DeepEqual(plan, expectedPlan) {
		return nil, nil, platform.ErrConflict
	}
	msgs, err := appendTurnSources(nil, t.data, true, t.document, "current")
	if err != nil {
		return nil, nil, err
	}
	msgs = append(msgs, agentruntime.Message{Role: "user", Content: t.user})
	if !reflect.DeepEqual(msgs, t.tail) {
		matchedAlt := false
		if t.document {
			if legacyMsgs, lerr := appendLegacyDocumentTurnSources(t.data); lerr == nil {
				legacyMsgs = append(legacyMsgs, agentruntime.Message{Role: "user", Content: t.user})
				if reflect.DeepEqual(legacyMsgs, t.tail) {
					msgs = legacyMsgs
					matchedAlt = true
				}
			}
		} else if len(t.allMessages) > 0 && verifyAppendOnlyResearchMessages(t.allMessages, msgs[:len(msgs)-1], t.user) {
			matchedAlt = true
		}
		if !matchedAlt {
			return nil, nil, platform.ErrConflict
		}
	}
	t.citations = want
	values := make([]string, 0, len(want))
	for i, source := range want {
		if source.Historical == nil {
			values = append(values, msgs[i].Content)
		}
	}
	return values, plan, nil
}

func messageRef(seq int64, role string, entry int, text string) historyMessageRef {
	return historyMessageRef{seq, role, entry, 0, len(text), requestHash([]byte(text))}
}

type historyWalkKey struct{}
type summaryKey struct{ project, conversation, version int64 }
type historyWalk struct {
	verified     map[summaryKey]HistorySummary
	sources      map[summaryKey]map[int64]verifiedHistoryTurn
	turns, bytes int
	catalog      bool
	catalogBytes int
}

type verifiedHistoryTurn struct {
	citations []citation
	created   time.Time
	research  *contextmanager.HistoricalResearch
}

// Transaction-scoped memoisation. Bound the total work of transitive grant chains
// by the same prefix limits as a single summary; cyclic damage fails closed.
func historyWalkFor(ctx context.Context) (context.Context, *historyWalk) {
	if walk, ok := ctx.Value(historyWalkKey{}).(*historyWalk); ok {
		return ctx, walk
	}
	walk := &historyWalk{
		verified: make(map[summaryKey]HistorySummary),
		sources:  make(map[summaryKey]map[int64]verifiedHistoryTurn),
	}
	return context.WithValue(ctx, historyWalkKey{}, walk), walk
}

func (s Store) priorImport(ctx context.Context, tx *sql.Tx, p, c int64, t *originalTurn) (*contextmanager.PriorHistorySource, error) {
	if t.grantID == 0 {
		return nil, nil
	}
	msg, selected, err := s.rebuildHistoryImport(ctx, tx, p, c, t.grantID, t.grantWire)
	if err != nil {
		return nil, err
	}
	sha := requestHash([]byte(msg.Content))
	if msg.Role != "user" || sha != t.grantWireSHA || len(msg.Content) != t.grantWireBytes {
		return nil, platform.ErrConflict
	}
	t.selected = selected
	var ref contextmanager.PriorHistorySource
	if selected.grant.ID != 0 {
		g := selected.grant
		ref.Grant, ref.Conversation, ref.Version, ref.SHA = g.ID, g.Source, g.Version, g.Digest
	} else if err = json.Unmarshal([]byte(msg.Content), &ref); err != nil {
		return nil, err
	}
	ref.WireSHA = sha
	ref.WireBytes = t.grantWireBytes
	ref.Representation = "metadata"
	ref.Omission = "prior invocation only; select the grant explicitly to supply these bytes again"
	return &ref, nil
}

func (s Store) buildHistory(ctx context.Context, tx *sql.Tx, p, c, version, through int64) (HistorySummary, error) {
	v := HistorySummary{Conversation: c, Version: version, ThroughSeq: through, Method: "exact-dictionary/v1"}
	if err := CheckConversationHistoryAccess(ctx, tx, p, c, through); err != nil {
		return v, err
	}
	ctx, walk := historyWalkFor(ctx)
	walk.turns += int(through / 2)
	if walk.turns > MaxHistoryTurns {
		return v, platform.Reason(platform.ErrInvalid, "history_dependency_limit")
	}
	turns, err := readHistoryTurns(ctx, tx, p, c, through)
	if err != nil {
		return v, err
	}
	var dictionary contextmanager.HistoryDictionary
	// Retain a bounded set inside this prefix verification. A new transaction
	// still loads and verifies originals, including before every dispatch.
	fixed := make(map[int64]contextmanager.FixedSnapshot)
	var last contextmanager.FixedSnapshot
	var original []agentruntime.Message
	verified := make(map[int64]verifiedHistoryTurn, len(turns))
	for _, t := range turns {
		if t.snapshot != last.ID {
			var cached bool
			last, cached = fixed[t.snapshot]
			if !cached {
				last, err = contextmanager.LoadFixed(ctx, tx, p, t.snapshot, s.Blobs)
				if err != nil {
					return v, err
				}
				if len(fixed) < retainedHistorySnapshots {
					fixed[t.snapshot] = last
				}
			}
		}
		if contextmanager.HasSignedReferences(last.TypedSources) {
			return v, platform.Reason(platform.ErrConflict, "signed_reference_history_unsupported")
		}
		prior, err := s.priorImport(ctx, tx, p, c, &t)
		if err != nil {
			return v, err
		}
		sources, plan, err := checkHistorySources(&t, last)
		if err != nil {
			return v, err
		}
		state, err := contextmanager.ReadHistoricalResearch(p, t.research, len(t.citations))
		if err != nil {
			return v, err
		}
		verified[t.invocation] = verifiedHistoryTurn{t.citations, t.recordedAt, state}
		entry := dictionary.Add(t.seq, sources, t.user, t.assistant, prior)
		v.Parents = append(v.Parents, historyParent{prior, t.invocation, t.inputSHA, t.snapshot, t.contextSHA, []historyMessageRef{
			messageRef(t.seq, "user", entry.User, t.user), messageRef(t.seq+1, "assistant_draft", entry.AssistantDraft, t.assistant)}, plan})
		original = append(original, t.tail...)
		original = append(original, agentruntime.Message{Role: "assistant", Content: t.assistant})
	}
	raw, err := json.Marshal(original)
	if err != nil {
		return v, err
	}
	walk.bytes += len(raw)
	if walk.bytes > maxHistoryBytes {
		return v, platform.ErrInvalid
	}
	v.OriginalBytes = len(raw)
	v.OriginalSHA = requestHash(raw)
	v.Content, v.Digest, v.ExactRepetitions, err = dictionary.Render()
	if err != nil {
		return v, err
	}
	compressed, err := json.Marshal([]agentruntime.Message{{Role: "user", Content: v.Content}})
	v.SummaryBytes = len(compressed)
	if v.SummaryBytes > maxHistoryBytes {
		return v, platform.ErrInvalid
	}
	walk.sources[summaryKey{p, c, version}] = verified
	return v, err
}

func (s Store) CreateSummary(ctx context.Context, p, c int64, q SummaryRequest) (HistorySummary, error) {
	var v HistorySummary
	if !validKey(q.RequestKey) || c <= 0 || q.ThroughSeq < 2 || q.ThroughSeq > 256 || q.ThroughSeq%2 != 0 {
		return v, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	gen, err := historyOwner(ctx, tx, p, c, "editor")
	if err != nil {
		return v, err
	}
	// Separate summary revisions share a short creation lock, not the conversation
	// FOR UPDATE lock (which can be held by an active model call).
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('c2-summary:'||$1::text||':'||$2::text,0))`, p, c); err != nil {
		return v, err
	}
	var previous, through int64
	err = tx.QueryRowContext(ctx, `SELECT version,through_seq FROM coreb_history_summaries WHERE project_id=$1 AND conversation_id=$2 AND request_key=$3`, p, c, q.RequestKey).Scan(&previous, &through)
	if err == nil {
		if through != q.ThroughSeq {
			return v, platform.ErrConflict
		}
		v, err = s.verifyHistorySummaryTx(ctx, tx, p, c, previous)
		if err != nil {
			return v, err
		}
		return v, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return v, err
	}
	var version int64
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(max(version),0)+1 FROM coreb_history_summaries WHERE project_id=$1 AND conversation_id=$2`, p, c).Scan(&version); err != nil {
		return v, err
	}
	v, err = s.buildHistory(ctx, tx, p, c, version, q.ThroughSeq)
	if err != nil {
		return v, err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return v, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO coreb_history_summaries(project_id,conversation_id,version,request_key,actor_generation,through_seq,sha256,document)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb)`, p, c, version, q.RequestKey, gen, v.ThroughSeq, v.Digest, string(raw))
	if err != nil {
		return v, err
	}
	if err = platform.Audit(ctx, tx, p, "coreb.history.summary", c); err != nil {
		return v, err
	}
	return v, tx.Commit()
}

func (s Store) verifyHistorySummaryTx(ctx context.Context, tx *sql.Tx, p, c, version int64) (HistorySummary, error) {
	var stored HistorySummary
	ctx, walk := historyWalkFor(ctx)
	key := summaryKey{p, c, version}
	if cached, ok := walk.verified[key]; ok {
		return cached, nil
	}
	gen, err := historyOwner(ctx, tx, p, c, "viewer")
	if err != nil {
		return stored, err
	}
	var raw []byte
	var sum string
	var through int64
	err = tx.QueryRowContext(ctx, `SELECT document,sha256,through_seq FROM coreb_history_summaries WHERE project_id=$1 AND conversation_id=$2 AND version=$3 AND actor_generation=$4`, p, c, version, gen).Scan(&raw, &sum, &through)
	if err != nil {
		return stored, err
	}
	if err = json.Unmarshal(raw, &stored); err != nil {
		return stored, err
	}
	current, err := s.buildHistory(ctx, tx, p, c, version, through)
	if err != nil {
		return current, err
	}
	if !reflect.DeepEqual(current, stored) || sum != current.Digest {
		return HistorySummary{}, platform.ErrConflict
	}
	walk.verified[key] = current
	return current, nil
}

func (s Store) ReadSummary(ctx context.Context, p, c, version int64) (HistorySummary, error) {
	var v HistorySummary
	if version <= 0 || c <= 0 {
		return v, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	v, err = s.verifyHistorySummaryTx(ctx, tx, p, c, version)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}
