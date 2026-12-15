package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
)

type RunSummary struct {
	ID                 int64     `json:"id"`
	ContractVersion    int       `json:"contract_version"`
	Revision           int64     `json:"revision"`
	State              string    `json:"state"`
	GoalID             int64     `json:"goal_id"`
	GoalVersion        int64     `json:"goal_version"`
	GoalLabel          string    `json:"goal_label,omitempty"`
	Reason             string    `json:"reason,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
	MaterialCommission bool      `json:"material_commission"`
	Progress           string    `json:"progress,omitempty"`
	ReadingSummary     string    `json:"reading_summary,omitempty"`
}

type RunPage struct {
	ContractVersion int          `json:"contract_version"`
	Items           []RunSummary `json:"items"`
	NextAfter       *int64       `json:"next_after"`
}

func (r run) summary() RunSummary {
	summary := RunSummary{
		ID: r.id, ContractVersion: r.contractVersion(), Revision: r.revision, State: r.state,
		GoalID: r.plan.GoalID, GoalVersion: r.plan.GoalVersion, GoalLabel: r.GoalLabel, Reason: r.Reason,
		UpdatedAt: r.updatedAt.UTC(), MaterialCommission: r.plan.isMaterialCommission(),
	}
	if summary.MaterialCommission {
		summary.Progress = commissionProgress(r.state, r.Reason)
	}
	return summary
}

// List restricts discovery to the same actor and membership generation as Read.
func (s *Service) List(ctx context.Context, project int64, after *int64, limit int, descending bool) (RunPage, error) {
	if (after != nil && *after < 0) || limit < 1 || limit > 100 {
		return RunPage{}, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return RunPage{}, err
	}
	defer tx.Rollback()
	actor := platform.Actor(ctx)
	epoch, err := platform.MemberEpoch(ctx, tx, project, actor, "editor")
	if err != nil {
		return RunPage{}, err
	}
	// An intervening status change must not move an item across the cursor.
	// Sort by identity, not updated_at. No request text becomes part of SQL.
	order := " AND ($4::bigint IS NULL OR id>$4) ORDER BY id LIMIT $5"
	if descending {
		order = " AND ($4::bigint IS NULL OR id<$4) ORDER BY id DESC LIMIT $5"
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+fields+` FROM export_check_runs
		WHERE project_id=$1 AND actor=$2 AND member_generation=$3`+order,
		project, actor, epoch, after, limit+1)
	if err != nil {
		return RunPage{}, err
	}
	defer rows.Close()
	page := RunPage{ContractVersion: 1, Items: []RunSummary{}}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return RunPage{}, err
		}
		if len(page.Items) == limit {
			next := page.Items[limit-1].ID
			page.NextAfter = &next
			break
		}
		page.Items = append(page.Items, r.historySummary())
	}
	if err = rows.Err(); err != nil {
		return RunPage{}, err
	}
	if err = rows.Close(); err != nil {
		return RunPage{}, err
	}
	return page, tx.Commit()
}

type ReviewBrief struct {
	Delivery        *CommissionDelivery    `json:"delivery,omitempty"`
	EvidenceRequest *ReviewEvidenceRequest `json:"evidence_request,omitempty"`
	// Events have a ledger sequence, not an order relative to the last reply.
	LedgerCorrections []string       `json:"ledger_corrections,omitempty"`
	ModelFindings     []ModelFinding `json:"model_findings,omitempty"`
	RecordedActions   []ReviewAction `json:"recorded_actions,omitempty"`
	ContractVersion   int            `json:"contract_version"`
	Run               RunSummary     `json:"run"`
	Draft             *ReviewDraft   `json:"draft"`
	ReportMarkdown    string         `json:"report_markdown,omitempty"`
}

// Only the accepted decision that ended this run can explain the stop.
// A request is the model's account of a gap, not proof that material is missing.
type ReviewEvidenceRequest struct {
	InvocationID int64    `json:"invocation_id,string"`
	Rationale    string   `json:"rationale"`
	Unresolved   []string `json:"unresolved,omitempty"`
}

func (r run) evidenceRequest() *ReviewEvidenceRequest {
	if r.state != "needs_evidence" || r.Reason != "model_requested_evidence" ||
		!agentruntime.IsFixedResearchResult(r.plan.resultProfile()) || r.ConversationID <= 0 || len(r.Invocations) == 0 {
		return nil
	}
	last := r.Invocations[len(r.Invocations)-1]
	if last.State != "succeeded" || last.Action != "request_evidence" || last.Rationale == "" ||
		last.ID <= 0 || last.Snapshot <= 0 || last.Delegation != 0 || last.conversation(r.ConversationID) != r.ConversationID {
		return nil
	}
	return &ReviewEvidenceRequest{InvocationID: last.ID, Rationale: last.Rationale, Unresolved: last.Unresolved}
}

// ReviewAction keeps actual execution separate from both the recommendation
// that preceded it and the evidence explicitly cited at the end of a run.
type ReviewAction struct {
	Measurement     *CommissionMeasurement          `json:"measurement,omitempty"`
	Ordinal         int                             `json:"ordinal"`
	InvocationID    int64                           `json:"invocation_id,string,omitempty"`
	Input           *contextmanager.ArtifactBinding `json:"input,omitempty"`
	Followup        *ReviewFollowup                 `json:"followup,omitempty"`
	Control         string                          `json:"control"`
	State           string                          `json:"state"`
	ExecutionID     int64                           `json:"execution_id,string,omitempty"`
	ObservationID   int64                           `json:"observation_id,string,omitempty"`
	ArtifactID      int64                           `json:"artifact_id,string,omitempty"`
	ArtifactVersion int64                           `json:"artifact_version,omitempty"`
	SHA256          string                          `json:"sha256,omitempty"`
}

func recordedActions(actions []Action) []ReviewAction {
	var records []ReviewAction
	for _, a := range actions {
		record := ReviewAction{Ordinal: a.Ordinal, InvocationID: a.InvocationID, Control: a.Control, State: a.State, ExecutionID: a.ExecutionID}
		if o := a.Observation; o != nil {
			record.ObservationID = o.ObservationID
			record.ArtifactID, record.ArtifactVersion, record.SHA256 = o.ArtifactID, o.ArtifactVersion, o.SHA256
		}
		records = append(records, record)
	}
	return records
}

type ReviewDraft struct {
	InvocationID      int64                            `json:"invocation_id"`
	SnapshotID        int64                            `json:"snapshot_id"`
	ResultSchema      agentruntime.ContractPin         `json:"result_schema_ref"`
	Judgment          string                           `json:"model_judgment"`
	Hypothesis        string                           `json:"hypothesis"`
	Statements        []agentruntime.ResearchStatement `json:"model_statements"`
	Conditions        []string                         `json:"conditions"`
	Unresolved        []string                         `json:"unresolved"`
	StopRationale     string                           `json:"stop_rationale"`
	StopSourceIndices []int                            `json:"stop_source_indices"`
	Sources           []ReviewSource                   `json:"sources"`
	// Summary is the model's closing statement for a ledger-based run. The
	// conclusion itself is in Questions: a summary is context, not evidence.
	Summary     string           `json:"summary,omitempty"`
	Questions   []ReviewQuestion `json:"questions,omitempty"`
	Delegations []Delegation     `json:"delegations,omitempty"`
}

type ReviewSource struct {
	Citation       int                            `json:"citation_index"`
	Kind           string                         `json:"kind"`
	ID             int64                          `json:"id,string"`
	Version        int64                          `json:"version"`
	Role           string                         `json:"role"`
	Representation string                         `json:"representation"`
	Range          *contextmanager.ByteRange      `json:"range,omitempty"`
	ExcerptSHA256  string                         `json:"excerpt_sha256,omitempty"`
	Output         *contextmanager.FixedOutputRef `json:"output,omitempty"`
}

// ReadReviewBrief exports the saved checkpoint or the verified final draft
// for human review. Reading it does not advance the run.
func (s *Service) ReadReviewBrief(ctx context.Context, project, id int64) (ReviewBrief, error) {
	// An active run can advance while its questions and actions are being read.
	// Take one snapshot so these records describe the same checkpoint.
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ReviewBrief{}, err
	}
	defer tx.Rollback()
	r, err := readOwnedRun(ctx, tx, project, id)
	if err != nil {
		return ReviewBrief{}, err
	}
	brief := ReviewBrief{ContractVersion: 1, Run: r.summary(), ModelFindings: r.ModelFindings}
	if request := r.evidenceRequest(); request != nil {
		if err := coreb.CheckConversationHistoryAccess(ctx, tx, project, r.ConversationID, 0); err != nil {
			return ReviewBrief{}, err
		}
		brief.EvidenceRequest = request
	}
	// Parse the ledger once. A failed read must not look like an empty record.
	if r.plan.resultProfile() == agentruntime.ResearchStep {
		r.ledger, err = loadLedger(ctx, tx, r.project, r.id)
		if err != nil {
			return ReviewBrief{}, err
		}
		brief.LedgerCorrections = correctionNotes(r.ledger)
	}
	if r.state == "finished" {
		brief.Draft, err = loadReviewDraft(ctx, tx, r)
		if err != nil {
			return ReviewBrief{}, err
		}
	}
	if brief.Draft == nil || !r.plan.isMaterialCommission() || r.plan.hasCommissionCheck() {
		brief.RecordedActions = recordedActions(r.Actions)
		if agentruntime.IsFixedResearchResult(r.plan.resultProfile()) {
			if err := s.linkReviewFollowups(ctx, tx, r, brief.RecordedActions); err != nil {
				return ReviewBrief{}, err
			}
		}
	}
	if r.ledger != nil && r.plan.isMaterialCommission() {
		// A partial question can quote an earlier reply. Apply the history
		// grant checks even when there is no concluding invocation to verify.
		if brief.Draft == nil && r.ConversationID > 0 {
			if err := coreb.CheckConversationHistoryAccess(ctx, tx, project, r.ConversationID, 0); err != nil {
				return ReviewBrief{}, err
			}
		}
		brief.Delivery = describeCommission(r, brief.Draft)
		if check := brief.Delivery.LocalCheck; check != nil {
			check.PairedSamples = r.linkMeasurements(brief.RecordedActions, brief.Draft)
		}
		if err = s.checkDeliveryQuotes(ctx, tx, r, &brief); err != nil {
			return ReviewBrief{}, err
		}
		view, readErr := r.meteredView(ctx, tx)
		if readErr != nil {
			return ReviewBrief{}, readErr
		}
		brief.Delivery.BudgetView = view.BudgetView
		last, sent := brief.Delivery.explainStoppedCall(view)
		if last.ID > 0 && r.activeDelegation() == nil && (sent || last.State == "invalid_output") {
			pins, excess, lookupErr := s.Conversation.InterruptedRequest(ctx, tx, project, r.ConversationID, last.ID, last.Snapshot, last.State)
			if lookupErr != nil && !unavailableReviewSource(lookupErr) {
				return ReviewBrief{}, lookupErr
			}
			if lookupErr == nil {
				if excess > 0 {
					brief.Delivery.Answer = fmt.Sprintf("本轮清单有 %d 个来源，模型收尾时引用了范围外的 #%d。", len(pins), excess)
					brief.Delivery.Next = "未接纳该答复。来源可能包括委托说明或操作记录，不能按文件顺序替换编号。"
				}
				// The local provider has no cloud dispatch receipt. A specific
				// excess index also requires a complete verified local reply.
				// This establishes the request contents, never billable usage.
				if sent || (excess > 0 && last.Provider == "local" && len(last.Receipt) == 0) {
					brief.Delivery.matchInterruptedInputs(r, len(view.Invocations), pins)
				}
			}
		}
		// The current snapshot can include later actions. The initial one
		// binds the submitted scope to this owner, generation and goal.
		// Unavailable historic sources must not erase an existing partial
		// report. Permission and infrastructure failures still propagate.
		initial, lookupErr := s.loadInitial(ctx, tx, project, r.plan)
		if lookupErr == nil {
			brief.Delivery.AuthorizationScope = r.commissionScope(initial.TypedSources)
		} else if !unavailableReviewSource(lookupErr) {
			return ReviewBrief{}, lookupErr
		}
	}
	brief.ReportMarkdown, err = RenderReviewReport(brief)
	if err != nil {
		return ReviewBrief{}, err
	}
	return brief, tx.Commit()
}

// Optional historical details must not hide a partial report. Access-control
// and infrastructure errors still propagate.
func unavailableReviewSource(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || errors.Is(err, platform.ErrConflict) || errors.Is(err, platform.ErrInvalid)
}

// correctionNotes lists the corrections recorded against a question, in the order
// they happened, so a reader can see what changed and why.
func correctionNotes(ledger *question.Ledger) []string {
	var notes []string
	for _, event := range ledger.Events() {
		if event.Kind != question.EventCorrected {
			continue
		}
		note := fmt.Sprintf("事件 %d · 问题 %s · %s → %s", event.Seq, event.QuestionKey, event.Check, event.Outcome)
		if event.Reason != "" {
			note += " · " + event.Reason
		}
		notes = append(notes, note)
	}
	return notes
}

func loadReviewDraft(ctx context.Context, tx *sql.Tx, r run) (*ReviewDraft, error) {
	// A declared run concludes through the question ledger, not through a fixed
	// result, so its draft is read from the record. The fixed-profile path below
	// requires bounded_model_stop and a fixed context invocation; neither exists
	// here.
	if r.plan.resultProfile() == agentruntime.ResearchStep {
		return loadLedgerReviewDraft(ctx, tx, r)
	}
	mismatch := platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	if len(r.Invocations) == 0 || r.Reason != "bounded_model_stop" {
		return nil, mismatch
	}
	last := r.Invocations[len(r.Invocations)-1]
	if last.State != "succeeded" || last.Snapshot != r.CurrentSnapshot {
		return nil, mismatch
	}
	var raw, refs, pinRaw []byte
	var count int
	err := tx.QueryRowContext(ctx, `SELECT m.content,i.source_count,i.source_refs,b.contracts->'result_schema_ref'
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests b ON (b.project_id,b.id,b.profile_version)=(c.project_id,c.manifest_id,c.manifest_version)
		JOIN fixed_context_invocations f ON (f.project_id,f.invocation_id)=(i.project_id,i.id)
		JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant')
		WHERE i.project_id=$1 AND i.conversation_id=$2 AND i.id=$3 AND i.actor_generation=$4
			AND i.state='succeeded' AND i.result_use_contract IS NULL AND f.snapshot_id=$5
			AND c.actor=$6 AND c.actor_generation=$4 AND c.revision=$7 AND c.next_seq=i.user_seq+2
			AND c.manifest_id=$8 AND c.manifest_version=$9 FOR SHARE OF c`,
		r.project, r.ConversationID, last.ID, r.epoch, last.Snapshot, r.actor, r.ConversationRevision,
		r.plan.ManifestID, r.plan.ManifestVersion).Scan(&raw, &count, &refs, &pinRaw)
	if err == sql.ErrNoRows {
		return nil, mismatch
	}
	if err != nil {
		return nil, err
	}
	if err := coreb.CheckInvocationHistoryAccess(ctx, tx, r.project, last.ID); err != nil {
		return nil, err
	}
	var pin agentruntime.ContractPin
	expected, _, ok := agentruntime.ResultContract(r.plan.resultProfile())
	if !ok || json.Unmarshal(pinRaw, &pin) != nil || pin != expected {
		return nil, mismatch
	}
	decision, ok := agentruntime.DecodeFixedResearchDecision(raw, count, pin.Key)
	if !ok || decision.Action != "finish" || decision.Action != last.Action || decision.Judgment != last.Judgment ||
		decision.Hypothesis != last.Hypothesis || decision.Rationale != last.Rationale ||
		!slices.Equal(decision.References, last.References) || !slices.Equal(decision.Conditions, last.Conditions) ||
		!slices.Equal(decision.Unresolved, last.Unresolved) {
		return nil, mismatch
	}
	sources, ok := citedReviewSources(refs, decision, count)
	if !ok {
		return nil, mismatch
	}
	// A fixed-profile draft has no question ledger: the conclusion is the model's
	// bounded judgment over pinned sources, and the new fields stay empty.
	return &ReviewDraft{
		InvocationID: last.ID, SnapshotID: last.Snapshot, ResultSchema: pin,
		Judgment: decision.Judgment, Hypothesis: decision.Hypothesis,
		Statements: decision.Statements, Conditions: decision.Conditions,
		Unresolved: decision.Unresolved, StopRationale: decision.Rationale,
		StopSourceIndices: decision.References, Sources: sources,
	}, nil
}

func citedReviewSources(ledger []byte, draft agentruntime.ExportDecision, count int) ([]ReviewSource, bool) {
	var refs []ReviewSource
	if count < 1 || count > 16 || json.Unmarshal(ledger, &refs) != nil || len(refs) != count {
		return nil, false
	}
	used := make(map[int]bool)
	for _, index := range draft.References {
		used[index] = true
	}
	for _, item := range draft.Statements {
		for _, index := range item.Refs {
			used[index] = true
		}
	}
	cited := []ReviewSource{}
	for i, source := range refs {
		if source.Citation != i+1 || source.ID <= 0 || source.Version <= 0 || source.Kind == "" {
			return nil, false
		}
		if used[source.Citation] {
			cited = append(cited, source)
		}
	}
	return cited, true
}

// loadLedgerReviewDraft renders the conclusions a research-step run actually
// reached. It refuses to invent a draft: a run whose ledger cannot be read is an
// error, not an empty review.
func loadLedgerReviewDraft(ctx context.Context, tx *sql.Tx, r run) (*ReviewDraft, error) {
	if r.ledger == nil || len(r.Invocations) == 0 {
		return nil, platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	}
	last := r.Invocations[len(r.Invocations)-1]
	if last.Snapshot != r.CurrentSnapshot || last.conversation(r.ConversationID) != r.ConversationID || r.activeDelegation() != nil {
		return nil, platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	}
	var raw, refs, pinRaw []byte
	err := tx.QueryRowContext(ctx, `SELECT m.content,i.source_refs,b.contracts->'result_schema_ref'
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests b ON (b.project_id,b.id,b.profile_version)=(c.project_id,c.manifest_id,c.manifest_version)
		JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant')
		JOIN fixed_context_invocations f ON (f.project_id,f.invocation_id)=(i.project_id,i.id)
		WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND i.state='succeeded'
		AND c.actor=$4 AND c.actor_generation=$5 AND i.actor_generation=$5
		AND f.snapshot_id=$6 AND i.result_use_contract IS NULL
		AND c.revision=$7 AND c.next_seq=i.user_seq+2 AND c.manifest_id=$8 AND c.manifest_version=$9 FOR SHARE OF c`,
		r.project, last.ID, last.conversation(r.ConversationID), r.actor, r.epoch, last.Snapshot,
		r.ConversationRevision, r.plan.ManifestID, r.plan.ManifestVersion).Scan(&raw, &refs, &pinRaw)
	if err == sql.ErrNoRows {
		return nil, platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	}
	if err != nil {
		return nil, err
	}
	if err := coreb.CheckInvocationHistoryAccess(ctx, tx, r.project, last.ID); err != nil {
		return nil, err
	}
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil || (r.Reason == "model_finished" && step.Kind != agentruntime.StepFinish) {
		return nil, platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	}
	var pin agentruntime.ContractPin
	expected, _, ok := agentruntime.ResultContract(agentruntime.ResearchStep)
	if !ok || json.Unmarshal(pinRaw, &pin) != nil || pin != expected {
		return nil, platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	}
	draft := r.draftFromLedger(step.Summary)
	draft.ResultSchema = pin
	draft.InvocationID, draft.SnapshotID = last.ID, last.Snapshot
	draft.Delegations = append([]Delegation(nil), r.Delegations...)
	if err := json.Unmarshal(refs, &draft.Sources); err != nil {
		return nil, err
	}
	if step.Kind == agentruntime.StepFinish {
		// nil means no finish citation record. An empty list means the
		// recorded finish explicitly cited no sources.
		draft.StopSourceIndices = append([]int{}, step.Citations...)
	}
	return draft, nil
}
