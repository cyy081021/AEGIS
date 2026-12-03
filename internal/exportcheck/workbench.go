package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/cyy081021/AEGIS/internal/question"
	"slices"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type RunSummary struct {
	ID              int64  `json:"id"`
	ContractVersion int    `json:"contract_version"`
	Revision        int64  `json:"revision"`
	State           string `json:"state"`
	GoalID          int64  `json:"goal_id"`
	GoalVersion     int64  `json:"goal_version"`
	Reason          string `json:"reason,omitempty"`
}

type RunPage struct {
	ContractVersion int          `json:"contract_version"`
	Items           []RunSummary `json:"items"`
	NextAfter       *int64       `json:"next_after"`
}

func (r run) summary() RunSummary {
	return RunSummary{r.id, r.contractVersion(), r.revision, r.state, r.plan.GoalID, r.plan.GoalVersion, r.Reason}
}

// List restricts discovery to the same actor and membership generation as Read.
func (s *Service) List(ctx context.Context, project, after int64, limit int) (RunPage, error) {
	if after < 0 || limit < 1 || limit > 100 {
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
	rows, err := tx.QueryContext(ctx, "SELECT "+fields+` FROM export_check_runs
		WHERE project_id=$1 AND actor=$2 AND member_generation=$3 AND id>$4 ORDER BY id LIMIT $5`,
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
		page.Items = append(page.Items, r.summary())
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
	// LedgerCorrections records checks corrected after the last reply, whose
	// narration the draft quotes.
	LedgerCorrections []string       `json:"ledger_corrections,omitempty"`
	ModelFindings     []ModelFinding `json:"model_findings,omitempty"`
	RecordedActions   []ReviewAction `json:"recorded_actions,omitempty"`
	ContractVersion   int            `json:"contract_version"`
	Run               RunSummary     `json:"run"`
	Draft             *ReviewDraft   `json:"draft"`
	ReportMarkdown    string         `json:"report_markdown,omitempty"`
}

// ReviewAction contains only references already saved in this run's checkpoint.
type ReviewAction struct {
	Ordinal         int    `json:"ordinal"`
	Control         string `json:"control"`
	State           string `json:"state"`
	ExecutionID     int64  `json:"execution_id,string,omitempty"`
	ObservationID   int64  `json:"observation_id,string,omitempty"`
	ArtifactID      int64  `json:"artifact_id,string,omitempty"`
	ArtifactVersion int64  `json:"artifact_version,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
}

func recordedActions(actions []Action) []ReviewAction {
	var records []ReviewAction
	for _, a := range actions {
		record := ReviewAction{Ordinal: a.Ordinal, Control: a.Control, State: a.State, ExecutionID: a.ExecutionID}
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
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ReviewBrief{}, err
	}
	defer tx.Rollback()
	r, err := readOwnedRun(ctx, tx, project, id)
	if err != nil {
		return ReviewBrief{}, err
	}
	brief := ReviewBrief{ContractVersion: 1, Run: r.summary(), ModelFindings: r.ModelFindings}
	// A correction can land after the last reply, which is what the draft quotes.
	// The ledger is authoritative, so say so instead of letting the narrative
	// stand as the conclusion.
	if ledger, ledgerErr := loadLedger(ctx, tx, r.project, r.id); ledgerErr == nil {
		brief.LedgerCorrections = correctionNotes(ledger)
	}
	if r.state == "finished" {
		brief.Draft, err = loadReviewDraft(ctx, tx, r)
		if err != nil {
			return ReviewBrief{}, err
		}
	} else {
		brief.RecordedActions = recordedActions(r.Actions)
	}
	brief.ReportMarkdown, err = RenderReviewReport(brief)
	if err != nil {
		return ReviewBrief{}, err
	}
	return brief, tx.Commit()
}

// correctionNotes lists the corrections recorded against a question, in the order
// they happened, so a reader can see what changed and why.
func correctionNotes(ledger *question.Ledger) []string {
	var notes []string
	for _, event := range ledger.Events() {
		if event.Kind != question.EventCorrected {
			continue
		}
		note := string(event.Check) + " -> " + string(event.Outcome)
		if event.Reason != "" {
			note += ": " + event.Reason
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
	ledger, err := loadLedger(ctx, tx, r.project, r.id)
	if err != nil {
		return nil, err
	}
	if len(r.Invocations) == 0 {
		return nil, platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	}
	last := r.Invocations[len(r.Invocations)-1]
	if last.Snapshot != r.CurrentSnapshot || last.conversation(r.ConversationID) != r.ConversationID || r.activeDelegation() != nil {
		return nil, platform.Reason(platform.ErrConflict, "review_draft_mismatch")
	}
	var raw, refs, pinRaw []byte
	err = tx.QueryRowContext(ctx, `SELECT m.content,i.source_refs,b.contracts->'result_schema_ref'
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
	draft := draftFromLedger(ledger, step.Summary)
	draft.ResultSchema = pin
	draft.InvocationID, draft.SnapshotID = last.ID, last.Snapshot
	draft.Delegations = append([]Delegation(nil), r.Delegations...)
	if err := json.Unmarshal(refs, &draft.Sources); err != nil {
		return nil, err
	}
	return draft, nil
}
