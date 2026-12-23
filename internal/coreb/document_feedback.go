package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	feedbackModels = 3
	feedbackTools  = 4
	feedbackTokens = 12096
)

type FeedbackStart struct {
	CatalogSnapshotID int64  `json:"catalog_snapshot_id"`
	WorkUnitID        int64  `json:"work_unit_id,omitempty"`
	Mode              string `json:"mode"`
}

type FeedbackAdvance struct {
	RequestKey            string                    `json:"request_key"`
	Revision              int64                     `json:"revision"`
	HistorySummaryVersion int64                     `json:"history_summary_version,omitempty"`
	ConfirmRead           *FeedbackReadConfirmation `json:"confirm_read,omitempty"`
}

type feedbackConfig struct {
	catalog        int64
	job            int64
	mode           string
	task           string
	expires        time.Time
	profileVersion int
}

type feedbackCandidate struct {
	Handle        string                        `json:"handle"`
	Title         string                        `json:"title"`
	Version       int64                         `json:"version"`
	Kind          string                        `json:"kind"`
	Read          bool                          `json:"read"`
	Source        *contextmanager.FixedSourceV2 `json:"source,omitempty"`
	OriginalBytes *int64                        `json:"original_bytes,omitempty"`
	Availability  string                        `json:"body_availability,omitempty"`
	Delivery      string                        `json:"delivery,omitempty"`
	Covered       []contextmanager.ByteRange    `json:"covered_ranges,omitempty"`
}

type feedbackTool struct {
	ID        string                    `json:"call_id"`
	Request   agentruntime.DocumentStep `json:"request"`
	Status    string                    `json:"status"`
	Matches   []feedbackCandidate       `json:"matches,omitempty"`
	Reads     []string                  `json:"read_handles,omitempty"`
	Cost      int                       `json:"tool_calls"`
	Confirmed []confirmedFeedbackRange  `json:"confirmed_ranges,omitempty"`
}

type feedbackProjection struct {
	Task       string              `json:"goal"`
	Conditions string              `json:"answer_conditions"`
	Mode       string              `json:"mode"`
	WorkUnit   any                 `json:"work_unit,omitempty"`
	Candidates []feedbackCandidate `json:"candidates"`
	Available  []string            `json:"available_actions"`
	Turns      int                 `json:"remaining_model_calls_after_this_turn"`
	Tools      int                 `json:"remaining_tool_calls"`
	Tokens     int                 `json:"remaining_token_budget_before_this_turn"`
	Expires    time.Time           `json:"expires_at"`
	Result     *feedbackTool       `json:"tool_result,omitempty"`
	Hint       string              `json:"possible_gap,omitempty"`
	ReadLimits *feedbackReadLimits `json:"read_limits,omitempty"`
}

type feedbackReadLimits struct {
	MaxHandlesThisRead  int `json:"max_handles_this_read"`
	RemainingReadRounds int `json:"remaining_read_rounds"`
}

func (s Store) AdvanceFeedback(ctx context.Context, p, id int64, q FeedbackAdvance) (AppendResult, error) {
	return s.Append(ctx, p, id, AppendRequest{RequestKey: q.RequestKey, Revision: q.Revision,
		HistorySummaryVersion: q.HistorySummaryVersion, AdvanceFeedback: true, ConfirmRead: q.ConfirmRead})
}

func feedbackRun(ctx context.Context, tx *sql.Tx, p, c int64) (feedbackConfig, error) {
	var f feedbackConfig
	err := tx.QueryRowContext(ctx, `SELECT f.catalog_snapshot_id,coalesce(f.work_unit_id,0),
		CASE WHEN f.mode='single' AND (u.content::jsonb->>'mode')=$3 THEN $3 ELSE f.mode END,f.task,f.expires_at
		FROM coreb_document_feedback f JOIN coreb_messages u
		ON (u.project_id,u.conversation_id,u.seq,u.role)=(f.project_id,f.conversation_id,1,'user')
		WHERE (f.project_id,f.conversation_id)=($1,$2)`, p, c, confirmedRangesMode).
		Scan(&f.catalog, &f.job, &f.mode, &f.task, &f.expires)
	return f, err
}

func keySource(s contextmanager.ResolvedFixedSource) string {
	key := fmt.Sprintf("%s:%d:%d:%s", s.Kind, s.ID, s.Version, s.ExcerptSHA256)
	if s.Range != nil {
		key += fmt.Sprintf(":%d:%d", s.Range.Start, s.Range.End)
	}
	return key
}

func (s Store) loadFeedbackCatalog(ctx context.Context, tx *sql.Tx, p, id int64, progressive bool) (contextmanager.FixedSnapshot, error) {
	catalog, e := contextmanager.LoadFixed(ctx, tx, p, id, s.Blobs)
	if e != nil {
		if progressive {
			e = feedbackReadSourceError(e)
		}
		return catalog, e
	}
	if catalog.ContractVersion != 2 || len(catalog.TypedSources) == 0 {
		return catalog, platform.ErrInvalid
	}
	if contextmanager.HasSignedReferences(catalog.TypedSources) {
		return catalog, platform.Reason(platform.ErrConflict, "feedback_signed_reference_unsupported")
	}
	unique := map[string]bool{}
	for _, item := range catalog.TypedSources {
		switch item.Kind {
		case "material", "artifact", "observation", "execution_output":
		default:
			return catalog, platform.ErrInvalid
		}
		text := item.Representation != "metadata" && strings.TrimSpace(item.Content) != "" && len(item.Content) <= 8192
		locator := progressive && item.Representation == "metadata"
		if item.Optional || (!text && !locator) || unique[keySource(item)] {
			return catalog, platform.ErrInvalid
		}
		unique[keySource(item)] = true
	}
	return catalog, nil
}

func feedbackCandidates(catalog, read []contextmanager.ResolvedFixedSource) ([]feedbackCandidate, error) {
	known := map[string]bool{}
	for _, item := range catalog {
		known[keySource(item)] = true
	}
	present := map[string]bool{}
	for _, item := range read {
		k := keySource(item)
		if !known[k] || item.Optional || present[k] {
			return nil, platform.ErrInvalid
		}
		present[k] = true
	}
	result := make([]feedbackCandidate, 0, len(catalog))
	for i, item := range catalog {
		result = append(result, feedbackCandidate{Handle: fmt.Sprintf("h%d", i+1), Title: item.Name, Version: item.Version,
			Kind: item.Kind, Read: present[keySource(item)]})
	}
	return result, nil
}

func feedbackProjectionJSON(ctx context.Context, tx *sql.Tx, p int64, f feedbackConfig, items []feedbackCandidate,
	tokens, turns, tools int, result *feedbackTool) (string, error) {
	v := feedbackProjection{Task: f.task, Conditions: "Report only facts supported by current cited passages and preserve unresolved conditions and conflicting statements.",
		Mode: f.mode, Candidates: items, Available: []string{"finish"}, Turns: turns, Tools: tools, Tokens: tokens, Expires: f.expires, Result: result}
	if f.job > 0 {
		var state string
		var revision int
		if err := tx.QueryRowContext(ctx, `SELECT state,revision FROM jobs WHERE (project_id,id)=($1,$2)`, p, f.job).
			Scan(&state, &revision); err != nil {
			return "", err
		}
		v.WorkUnit = map[string]any{"state": state, "revision": revision}
	}
	eligibleUnread := 0
	for _, item := range items {
		if !item.Read && (f.mode != confirmedRangesMode || item.Availability == "bounded_range") {
			eligibleUnread++
		}
	}
	canAct := f.mode != "single" && turns > 0 && tools > 0 && (result == nil || result.Status == "ok")
	if f.profileVersion == 2 && f.mode != confirmedRangesMode {
		limits := feedbackReadLimits{}
		if canAct && eligibleUnread > 0 {
			limits.MaxHandlesThisRead = min(eligibleUnread, tools, agentruntime.DocumentReadHandlesLimit)
			limits.RemainingReadRounds = min(eligibleUnread, turns, tools)
		}
		v.ReadLimits = &limits
	}
	if canAct {
		v.Available = append(v.Available, "search")
		legacyRead := f.mode != confirmedRangesMode && f.profileVersion != 2
		if legacyRead || eligibleUnread > 0 {
			v.Available = append(v.Available, "read")
		}
	}
	if f.mode == "feedback-hints" {
		v.Hint = "Compare the task with the current passages. If a requested part or version is missing, consider an unread relevant handle. Preserve unverified alternatives and prior tool outcomes."
	}
	if f.mode == confirmedRangesMode {
		v.Hint = "Catalog entries describe authorized bounds. A locator contains no text. Propose a read handle only when its text would help. A human must confirm exact bytes. Partial coverage applies to the pinned bound; request another unread span when needed. Report insufficiency or conflict when the supplied text cannot answer."
	}
	raw, e := json.Marshal(v)
	return string(raw), e
}

func (s Store) beginFeedback(ctx context.Context, tx *sql.Tx, p, c int64, q CreateRequest, b boundTurn, m Manifest) (string, error) {
	f := q.Feedback
	if f.CatalogSnapshotID < 1 || f.WorkUnitID < 0 || len([]rune(q.Message)) > 4000 ||
		(f.Mode != "single" && f.Mode != "feedback" && f.Mode != "feedback-hints" && f.Mode != confirmedRangesMode) {
		return "", platform.ErrInvalid
	}
	progressive := f.Mode == confirmedRangesMode
	catalog, err := s.loadFeedbackCatalog(ctx, tx, p, f.CatalogSnapshotID, progressive)
	if err != nil {
		return "", err
	}
	items, err := feedbackItems(catalog, b.Fixed, progressive)
	if err != nil {
		return "", err
	}
	var expires time.Time
	storedMode := f.Mode
	if progressive {
		// Existing writers still see a single-turn session. Only this version
		// recognizes the opt-in recorded in the application's first message.
		storedMode = "single"
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO coreb_document_feedback
		(project_id,conversation_id,catalog_snapshot_id,work_unit_id,mode,task)
		VALUES ($1,$2,$3,nullif($4::bigint,0),$5,$6) RETURNING expires_at`, p, c, f.CatalogSnapshotID, f.WorkUnitID, storedMode, q.Message).Scan(&expires)
	if err != nil {
		return "", err
	}
	profileVersion := 1
	if m.Contracts != nil && m.Contracts.Profile.Key == agentruntime.DocumentFeedback {
		profileVersion = m.Contracts.Profile.Version
	}
	return feedbackProjectionJSON(ctx, tx, p, feedbackConfig{catalog: f.CatalogSnapshotID, job: f.WorkUnitID, mode: f.Mode, task: q.Message, expires: expires, profileVersion: profileVersion}, items,
		feedbackTokens, feedbackModels-1, feedbackTools, nil)
}

func feedbackItems(catalog contextmanager.FixedSnapshot, read []contextmanager.ResolvedFixedSource, progressive bool) ([]feedbackCandidate, error) {
	if progressive {
		return progressiveCandidates(catalog.TypedSources, read)
	}
	return feedbackCandidates(catalog.TypedSources, read)
}

func chooseFeedback(step agentruntime.DocumentStep, items []feedbackCandidate, tools int, previous *feedbackTool) (feedbackTool, []int) {
	out := feedbackTool{Request: step, Status: "ok"}
	var read []int
	if previous != nil && previous.Status != "ok" {
		out.Status = "no_new_information"
		return out, nil
	}
	if step.Action == "search" {
		out.Cost = 1
		query := strings.ToLower(strings.TrimSpace(step.Query))
		if previous != nil && previous.Request.Action == "search" && strings.EqualFold(strings.TrimSpace(previous.Request.Query), query) {
			out.Status = "no_new_information"
			return out, nil
		}
		for _, item := range items {
			if strings.Contains(strings.ToLower(item.Title), query) {
				out.Matches = append(out.Matches, item)
			}
		}
		if len(out.Matches) == 0 {
			out.Status = "no_new_information"
		}
		return out, nil
	}
	out.Cost = len(step.Handles)
	if out.Cost > tools {
		out.Status = "budget_exceeded"
		out.Cost = 0
		return out, nil
	}
	for _, h := range step.Handles {
		i, _ := strconv.Atoi(h[1:])
		if i < 1 || i > len(items) {
			out.Status = "source_unavailable"
			out.Reads = nil
			return out, nil
		}
		if !items[i-1].Read {
			read = append(read, i-1)
			out.Reads = append(out.Reads, h)
		}
	}
	if len(read) == 0 {
		out.Status = "no_new_information"
	}
	return out, read
}

func (s Store) applyFeedback(ctx context.Context, tx *sql.Tx, p, c int64, m Manifest, q *AppendRequest) (int, error) {
	f, err := feedbackRun(ctx, tx, p, c)
	if err != nil {
		return 0, err
	}
	if f.mode == "single" {
		return 0, platform.Reason(platform.ErrConflict, "feedback_disabled")
	}
	f.profileVersion = 1
	if m.Contracts != nil && m.Contracts.Profile.Key == agentruntime.DocumentFeedback {
		f.profileVersion = m.Contracts.Profile.Version
	}
	progressive := f.mode == confirmedRangesMode
	if progressive {
		if q.HistorySummaryVersion != 0 {
			return 0, platform.Reason(platform.ErrInvalid, "feedback_uses_exact_history_aliases")
		}
		q.ProgressiveFeedback = true
	}
	if !time.Now().Before(f.expires) {
		return 0, platform.Reason(platform.ErrConflict, "feedback_deadline")
	}
	var state, priorRequest string
	var answer sql.NullString
	var inv, snapshotID int64
	var count, calls, spent, toolCalls int
	err = tx.QueryRowContext(ctx, `SELECT i.id,i.state,i.source_count,b.snapshot_id,a.content,u.content
		FROM coreb_invocations i JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
		JOIN coreb_messages u ON (u.project_id,u.conversation_id,u.seq)=(i.project_id,i.conversation_id,i.user_seq)
		LEFT JOIN coreb_messages a ON (a.project_id,a.conversation_id,a.seq,a.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant')
		WHERE (i.project_id,i.conversation_id)=($1,$2) ORDER BY i.user_seq DESC LIMIT 1`, p, c).
		Scan(&inv, &state, &count, &snapshotID, &answer, &priorRequest)
	if err != nil {
		return 0, err
	}
	if state != "succeeded" || !answer.Valid {
		return 0, platform.Reason(platform.ErrConflict, "feedback_"+state)
	}
	if err = verifyReplayEpochs(ctx, tx, p, inv, platform.Actor(ctx), m.Snapshot.Capability); err != nil {
		return 0, err
	}
	step, err := agentruntime.DecodeDocumentStep(json.RawMessage(answer.String), count)
	if err != nil {
		return 0, err
	}
	if step.Action == "finish" {
		return 0, platform.Reason(platform.ErrConflict, "feedback_finished")
	}
	if q.ConfirmRead != nil && (!progressive || step.Action != "read") {
		return 0, platform.Reason(platform.ErrInvalid, "feedback_confirmation_unexpected")
	}
	if progressive && step.Action == "read" && q.ConfirmRead == nil {
		return 0, platform.Reason(platform.ErrConflict, "feedback_read_confirmation_required")
	}
	err = tx.QueryRowContext(ctx, `SELECT count(*),
		coalesce(sum((capacity->>'input_tokens')::int+(capacity->>'output_reserve')::int),0),
		coalesce(sum((u.content::jsonb->'tool_result'->>'tool_calls')::int),0)
		FROM coreb_invocations i JOIN coreb_messages u
		ON (u.project_id,u.conversation_id,u.seq)=(i.project_id,i.conversation_id,i.user_seq)
		WHERE (i.project_id,i.conversation_id)=($1,$2)`, p, c).Scan(&calls, &spent, &toolCalls)
	if err != nil {
		return 0, err
	}
	remaining := feedbackTools - toolCalls
	if calls >= feedbackModels || remaining < 1 || spent >= feedbackTokens {
		return 0, platform.Reason(platform.ErrConflict, "feedback_budget_exceeded")
	}
	catalog, err := s.loadFeedbackCatalog(ctx, tx, p, f.catalog, progressive)
	if err != nil {
		return 0, err
	}
	fixed, err := contextmanager.LoadFixed(ctx, tx, p, snapshotID, s.Blobs)
	if err != nil {
		if progressive {
			err = feedbackReadSourceError(err)
		}
		return 0, err
	}
	items, err := feedbackItems(catalog, fixed.TypedSources, progressive)
	if err != nil {
		return 0, err
	}
	var prev feedbackProjection
	if err = json.Unmarshal([]byte(priorRequest), &prev); err != nil {
		return 0, err
	}
	if len(prev.Available) == 1 || progressive && !slices.Contains(prev.Available, step.Action) {
		return 0, platform.Reason(platform.ErrConflict, "feedback_stop_required")
	}
	receipt, read := chooseFeedback(step, items, remaining, prev.Result)
	q.ContextSnapshotID = snapshotID
	if progressive && step.Action == "read" {
		if prev.Result != nil && prev.Result.Status != "ok" {
			return 0, platform.Reason(platform.ErrConflict, "feedback_stop_required")
		}
		q.ContextSnapshotID, items, receipt, err = s.confirmFeedbackRanges(ctx, tx, p, inv, step, catalog, fixed, items, remaining, q.ConfirmRead)
		if err != nil {
			return 0, err
		}
	} else if len(read) > 0 {
		pins := make([]contextmanager.FixedSourceV2, 0, len(fixed.TypedSources)+len(read))
		for _, item := range fixed.TypedSources {
			pins = append(pins, item.FixedSourceV2)
		}
		for _, idx := range read {
			pins = append(pins, catalog.TypedSources[idx].FixedSourceV2)
			items[idx].Read = true
		}
		for i := range pins {
			pins[i].Role = fmt.Sprintf("feedback-%d", i+1)
			pins[i].Origin = "explicit"
		}
		frozen, e := contextmanager.FreezeV2(ctx, tx, p, contextmanager.PinRequestV2{ContractVersion: 2, Sources: pins}, s.Blobs)
		if e != nil {
			return 0, e
		}
		q.ContextSnapshotID = frozen.ID
	}
	receipt.ID = fmt.Sprintf("t%d", calls)
	q.Content, err = feedbackProjectionJSON(ctx, tx, p, f, items, feedbackTokens-spent, feedbackModels-calls-1, remaining-receipt.Cost, &receipt)
	if err != nil {
		return 0, err
	}
	if err = platform.Audit(ctx, tx, p, "coreb.feedback."+receipt.Status, inv); err != nil {
		return 0, err
	}
	return feedbackTokens - spent, nil
}

func feedbackExpiry(ctx context.Context, tx *sql.Tx, p, c int64) (time.Time, error) {
	var deadline time.Time
	err := tx.QueryRowContext(ctx, `SELECT expires_at FROM coreb_document_feedback WHERE (project_id,conversation_id)=($1,$2)`, p, c).Scan(&deadline)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return deadline, err
}

func (s Store) verifyFixedTurnSources(ctx context.Context, tx *sql.Tx, p pending, messages []agentruntime.Message, count int, document bool) (string, error) {
	return s.verifyTurnSourceSet(ctx, tx, p, messages, count, document, historySourceImport{})
}

func (s Store) verifyTurnSourceSet(ctx context.Context, tx *sql.Tx, p pending, messages []agentruntime.Message, count int, document bool, selected historySourceImport) (string, error) {
	if count < 0 || len(messages) < 2 {
		return "input_changed", nil
	}
	var tail []agentruntime.Message
	if len(messages) >= count+1 {
		tail = messages[len(messages)-count-1:]
	}
	t := originalTurn{document: document, tail: tail, allMessages: messages, selected: selected}
	var snapshot int64
	err := tx.QueryRowContext(ctx, `SELECT b.snapshot_id,i.context_digest,i.user_data,i.budget_plan,u.content
		FROM coreb_invocations i JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
		JOIN coreb_messages u ON (u.project_id,u.conversation_id,u.seq)=(i.project_id,i.conversation_id,i.user_seq)
		WHERE (i.project_id,i.id)=($1,$2)`, p.project, p.invocation).
		Scan(&snapshot, &t.contextSHA, &t.data, &t.plan, &t.user)
	if err != nil {
		return "", err
	}
	fixed, err := contextmanager.LoadFixed(ctx, tx, p.project, snapshot, s.Blobs)
	if invalidHistoryInput(err) {
		return "input_changed", nil
	}
	if err != nil {
		return "", err
	}
	if _, _, err = checkHistorySources(&t, fixed); err != nil {
		return "input_changed", nil
	}
	return "", nil
}
