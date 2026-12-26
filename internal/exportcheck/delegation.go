package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
)

const SpecialistDelegationContract = "specialist-delegation@1"
const ParallelDelegationContract = "parallel-delegation@1"
const DelegateParallelControl = "delegate_parallel"

const (
	MaxDelegationDepth       = 2
	MaxConcurrentDelegations = 5
	DefaultMaxConcurrent     = 4
)

// exploreScopeLimit bounds what a delegation's mission brief / explore scope may ask for.
const exploreScopeLimit = 2000

type DelegationEvidence struct {
	Citation     int                          `json:"result_citation_index"`
	InvocationID int64                        `json:"invocation_id"`
	SnapshotID   int64                        `json:"snapshot_id"`
	Source       contextmanager.FixedSourceV2 `json:"fixed_source"`
}

func (v Round) conversation(fallback int64) int64 {
	if v.ConversationID != 0 {
		return v.ConversationID
	}
	return fallback
}

func (s *Service) delegationSources(ctx context.Context, r run, turn Round, citations []int) ([]DelegationEvidence, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	delivered, err := s.Conversation.DeliveredFixedCitations(ctx, tx, r.project, turn.conversation(r.ConversationID), turn.ID, turn.Snapshot)
	if err != nil {
		return nil, err
	}
	result := make([]DelegationEvidence, 0, len(citations))
	for _, citation := range citations {
		found := false
		for _, source := range delivered {
			if source.Index == citation {
				result = append(result, DelegationEvidence{citation, turn.ID, turn.Snapshot, source.Source.FixedSourceV2})
				found = true
				break
			}
		}
		if !found {
			return nil, platform.Reason(platform.ErrInvalid, "specialist_citation_not_delivered")
		}
	}
	return result, tx.Commit()
}

// SpecialistPlan selects an existing immutable Factory assembly. Its controls
// are a subset of this run's authorized controls, not additional permissions.
type SpecialistPlan struct {
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	ManifestID         int64    `json:"manifest_id"`
	ManifestVersion    int64    `json:"manifest_version"`
	Controls           []string `json:"controls"`
	MaxCalls           int      `json:"max_model_calls"`
	MaxExecutions      int      `json:"max_executions"`
	AllowSubDelegation bool     `json:"allow_sub_delegation,omitempty"`
	SubSpecialists     []string `json:"sub_specialists,omitempty"`
	MaxConcurrent      int      `json:"max_concurrent,omitempty"`
}

type SpecialistPin struct {
	ManifestID      int64  `json:"manifest_id"`
	ManifestVersion int64  `json:"manifest_version"`
	ManifestSHA256  string `json:"manifest_sha256"`
	Capability      string `json:"capability"`
	CapabilityEpoch int64  `json:"capability_epoch"`
}

// Delegation records one model-selected assignment. The authoritative request,
// response and tool receipts remain in Core-B and Execution.
type Delegation struct {
	Evidence    []DelegationEvidence `json:"result_sources,omitempty"`
	Ordinal     int                  `json:"ordinal"`
	Specialist  string               `json:"specialist"`
	QuestionKey string               `json:"question_key"`
	// Scope marks an exploratory assignment: what the specialist was asked to
	// find out, when the agent had no falsifiable question yet.
	Scope                 string        `json:"scope,omitempty"`
	Purpose               string        `json:"purpose"`
	SourceInvocationID    int64         `json:"source_invocation_id"`
	AssignedAtRevision    int64         `json:"assigned_at_revision"`
	InputSnapshotID       int64         `json:"input_snapshot_id"`
	Pin                   SpecialistPin `json:"manifest"`
	State                 string        `json:"state"`
	ConversationID        int64         `json:"conversation_id,omitempty"`
	ResultInvocationID    int64         `json:"result_invocation_id,omitempty"`
	ResultSnapshotID      int64         `json:"result_snapshot_id,omitempty"`
	Summary               string        `json:"summary,omitempty"`
	Citations             []int         `json:"citations,omitempty"`
	ParentConversationID  int64         `json:"parent_conversation_id"`
	ParentRevision        int64         `json:"parent_conversation_revision"`
	ParentCapability      string        `json:"parent_capability"`
	ParentCapabilityEpoch int64         `json:"parent_capability_epoch"`
	// Phase 3 concurrent delegation & two-tier Map-Reduce fields.
	ParentOrdinal            int    `json:"parent_ordinal,omitempty"`
	Depth                    int    `json:"depth,omitempty"`
	BatchID                  int    `json:"batch_id,omitempty"`
	SliceKey                 string `json:"slice_key,omitempty"`
	SlotState                string `json:"slot_state,omitempty"`
	SlotSnapshotID           int64  `json:"slot_snapshot_id,omitempty"`
	SlotConversationRevision int64  `json:"slot_conversation_revision,omitempty"`
	SlotInvocationID         int64  `json:"slot_invocation_id,omitempty"`
	SlotStampRevision        int64  `json:"slot_stamp_revision,omitempty"`
	SlotActionOrdinal        int    `json:"slot_action_ordinal,omitempty"`
	ReservedCalls            int          `json:"reserved_calls,omitempty"`
	ReservedExecutions       int          `json:"reserved_executions,omitempty"`
	ErrorReason              string       `json:"error_reason,omitempty"`
	SlotRetryUsed            bool         `json:"slot_retry_used,omitempty"`
	SlotRefusalRetryUsed     bool         `json:"slot_refusal_retry_used,omitempty"`
	SlotFormatRetryUsed      bool         `json:"slot_format_retry_used,omitempty"`
	SlotRefusalNotice          string       `json:"slot_refusal_notice,omitempty"`
	HistoryCompactedThroughSeq int64        `json:"history_compacted_through_seq,omitempty"`
	FoldedInputActions         map[int]bool `json:"folded_input_actions,omitempty"`
	FoldedStdoutActions        map[int]bool `json:"folded_stdout_actions,omitempty"`
}

// DelegationBrief is the model-facing handoff. Recovery revisions and grant
// generations stay in the authoritative ledger rather than repeated messages.
// Evidence references remain qualified by their originating turn and snapshot.
type DelegationBrief struct {
	Specialist         string               `json:"specialist"`
	QuestionKey        string               `json:"question_key"`
	// Scope carries the exploratory task to the worker. Without it the worker is
	// told it owns an assignment but not what to find out.
	Scope              string               `json:"scope,omitempty"`
	Purpose            string               `json:"purpose"`
	State              string               `json:"state"`
	ErrorReason        string               `json:"error_reason,omitempty"`
	ResultInvocationID int64                `json:"result_invocation_id,omitempty"`
	Summary            string               `json:"summary,omitempty"`
	Evidence           []DelegationEvidence `json:"result_sources,omitempty"`
	Ordinal            int                  `json:"ordinal,omitempty"`
	ParentOrdinal      int                  `json:"parent_ordinal,omitempty"`
	Depth              int                  `json:"depth,omitempty"`
	BatchID            int                  `json:"batch_id,omitempty"`
	SliceKey           string               `json:"slice_key,omitempty"`
}

func (d Delegation) brief() DelegationBrief {
	return DelegationBrief{
		Ordinal: d.Ordinal, ParentOrdinal: d.ParentOrdinal, Depth: d.Depth, BatchID: d.BatchID, SliceKey: d.SliceKey,
		Specialist: d.Specialist, QuestionKey: d.QuestionKey, Scope: d.Scope,
		Purpose: d.Purpose, State: d.State, ErrorReason: d.ErrorReason, ResultInvocationID: d.ResultInvocationID,
		Summary: d.Summary, Evidence: d.Evidence,
	}
}

func (d Delegation) compactIndexBrief() DelegationBrief {
	return DelegationBrief{
		Ordinal: d.Ordinal, ParentOrdinal: d.ParentOrdinal, Depth: d.Depth, BatchID: d.BatchID, SliceKey: d.SliceKey,
		Specialist: d.Specialist, QuestionKey: d.QuestionKey, Scope: d.Scope,
		Purpose: d.Purpose, State: d.State, ErrorReason: d.ErrorReason, ResultInvocationID: d.ResultInvocationID,
	}
}

func (r *run) assignmentBrief() *DelegationBrief {
	if d := r.activeDelegation(); d != nil {
		brief := d.brief()
		return &brief
	}
	return nil
}

func (r *run) completedDelegationBriefs() []DelegationBrief {
	var result []DelegationBrief
	for _, d := range r.Delegations {
		if d.State != "active" {
			result = append(result, d.brief())
		}
	}
	return result
}

func (r *run) newlyCompletedDelegationBriefs() []DelegationBrief {
	if r.activeDelegation() != nil {
		return nil
	}
	var result []DelegationBrief
	for _, d := range r.Delegations {
		if d.State != "active" && d.Ordinal > r.DeliveredDelegations {
			result = append(result, d.brief())
		}
	}
	return result
}

func (r *run) completedDelegationIndexBriefs() []DelegationBrief {
	var result []DelegationBrief
	for _, d := range r.Delegations {
		if d.State != "active" {
			result = append(result, d.compactIndexBrief())
		}
	}
	return result
}

func (r *run) maxCompletedDelegationOrdinal() int {
	maxOrd := r.DeliveredDelegations
	for _, d := range r.Delegations {
		if d.State != "active" && d.Ordinal > maxOrd {
			maxOrd = d.Ordinal
		}
	}
	return maxOrd
}

func (p Plan) validateSpecialists() error {
	if err := p.validateCoordinatorControls(); err != nil {
		return err
	}
	if p.DelegationContract == "" && len(p.Specialists) == 0 {
		return nil
	}
	if p.DelegationContract != SpecialistDelegationContract || p.resultProfile() != agentruntime.ResearchStep ||
		len(p.Specialists) == 0 || len(p.Specialists) > 16 || p.MaxCalls < 3 {
		return platform.Reason(platform.ErrInvalid, "specialist_contract_invalid")
	}
	controls := map[string]bool{}
	for _, c := range p.controls() {
		controls[c.name] = true
	}
	names := map[string]bool{}
	for _, sp := range p.Specialists {
		if !validControlName(sp.Name) || len("delegate_"+sp.Name) > 64 || names[sp.Name] || controls["delegate_"+sp.Name] ||
			strings.TrimSpace(sp.Description) == "" || utf8.RuneCountInString(sp.Description) > 500 ||
			sp.ManifestID <= 0 || sp.ManifestID == p.ManifestID || sp.ManifestVersion <= 0 ||
			sp.MaxCalls < 1 || sp.MaxCalls > p.MaxCalls-2 || sp.MaxExecutions < 0 || sp.MaxExecutions > p.MaxExecutions {
			return platform.Reason(platform.ErrInvalid, "specialist_configuration_invalid")
		}
		names[sp.Name] = true
		seen := map[string]bool{}
		for _, control := range sp.Controls {
			if !controls[control] || seen[control] {
				return platform.Reason(platform.ErrInvalid, "specialist_control_invalid")
			}
			seen[control] = true
		}
		if len(sp.Controls) > 0 && sp.MaxExecutions == 0 {
			return platform.Reason(platform.ErrInvalid, "specialist_execution_budget_missing")
		}
	}
	if p.ParallelDelegationContract != "" {
		if p.ParallelDelegationContract != ParallelDelegationContract || p.DelegationContract != SpecialistDelegationContract {
			return platform.Reason(platform.ErrInvalid, "parallel_delegation_contract_invalid")
		}
		if p.MaxConcurrentDelegations < 0 || p.MaxConcurrentDelegations > MaxConcurrentDelegations {
			return platform.Reason(platform.ErrInvalid, "parallel_delegation_concurrency_invalid")
		}
	} else if p.MaxConcurrentDelegations != 0 {
		return platform.Reason(platform.ErrInvalid, "parallel_delegation_contract_invalid")
	}
	if err := p.validateSubDelegations(); err != nil {
		return err
	}
	return nil
}

func (p Plan) validateCoordinatorControls() error {
	if p.CoordinatorControls == nil {
		return nil
	}
	if p.DelegationContract != SpecialistDelegationContract || p.resultProfile() != agentruntime.ResearchStep {
		return platform.Reason(platform.ErrInvalid, "coordinator_controls_require_specialist_contract")
	}
	controls := p.controls()
	allowed := make(map[string]bool, len(controls))
	for _, control := range controls {
		allowed[control.name] = true
	}
	seen := make(map[string]bool, len(*p.CoordinatorControls))
	for _, name := range *p.CoordinatorControls {
		if !allowed[name] || seen[name] {
			return platform.Reason(platform.ErrInvalid, "coordinator_control_invalid")
		}
		seen[name] = true
	}
	return nil
}

func readSpecialistManifests(ctx context.Context, tx *sql.Tx, project int64, p Plan) (map[string]coreb.Manifest, error) {
	manifests := make(map[string]coreb.Manifest, len(p.Specialists))
	expected, _, supported := agentruntime.ResultContract(agentruntime.ResearchStep)
	for _, sp := range p.Specialists {
		m, err := coreb.ReadManifestTx(ctx, tx, project, sp.ManifestID)
		if err != nil {
			return nil, err
		}
		if !supported || m.Version != sp.ManifestVersion || m.Contracts == nil || m.Contracts.Result != expected {
			return nil, platform.Reason(platform.ErrInvalid, "specialist_manifest_incompatible")
		}
		if err := p.checkQuestionSourceManifest(m); err != nil {
			return nil, err
		}
		manifests[sp.Name] = m
	}
	return manifests, nil
}

func (r *run) remainingRoundBudget() (calls, executions int) {
	calls = r.plan.MaxCalls - len(r.Invocations) - 1
	executions = r.plan.MaxExecutions - len(r.Actions)
	if assignment := r.activeDelegation(); assignment != nil {
		sp, ok := r.plan.specialist(assignment.Specialist)
		if !ok {
			return 0, 0
		}
		capCalls, capExecs := sp.MaxCalls, sp.MaxExecutions
		if assignment.BatchID > 0 {
			if assignment.ReservedCalls > 0 && assignment.ReservedCalls < capCalls {
				capCalls = assignment.ReservedCalls
			}
			if assignment.ReservedExecutions >= 0 && assignment.ReservedExecutions < capExecs {
				capExecs = assignment.ReservedExecutions
			}
		}
		calls = min(calls-1, capCalls-r.assignedCalls(assignment.Ordinal)-1)
		executions = min(executions, capExecs-r.assignedExecutions(assignment.Ordinal))
	}
	return max(0, calls), max(0, executions)
}

func pinSpecialists(ctx context.Context, tx *sql.Tx, project int64, manifests map[string]coreb.Manifest) (map[string]SpecialistPin, error) {
	if len(manifests) == 0 {
		return nil, nil
	}
	pins := make(map[string]SpecialistPin, len(manifests))
	for name, m := range manifests {
		epoch, err := agentcap.GrantEpoch(ctx, tx, project, m.Snapshot.Capability)
		if err != nil {
			return nil, err
		}
		pins[name] = SpecialistPin{m.ID, m.Version, m.Digest, m.Snapshot.Capability, epoch}
	}
	return pins, nil
}

func (r *run) activeDelegation() *Delegation {
	if r.slotOverride > 0 {
		if d := r.delegationByOrdinal(r.slotOverride); d != nil && d.State == "active" {
			return d
		}
		return nil
	}
	if len(r.Delegations) == 0 {
		return nil
	}
	for i := len(r.Delegations) - 1; i >= 0; i-- {
		d := &r.Delegations[i]
		if d.State == "active" && d.BatchID == 0 {
			return d
		}
	}
	return nil
}

// checkDelegationParent also runs inside Core-B's dispatch transaction, including
// direct accepted-call recovery. A child's grant cannot replace its parent's
// pinned authority when the research scheduler has not resumed yet.
func checkDelegationParent(ctx context.Context, tx *sql.Tx, r run) error {
	for _, d := range (&r).activeDelegations() {
		if d.ParentCapability == "" {
			continue
		}
		epoch, err := agentcap.GrantEpoch(ctx, tx, r.project, d.ParentCapability)
		if err != nil {
			return err
		}
		if epoch != d.ParentCapabilityEpoch {
			return platform.Reason(platform.ErrConflict, "specialist_parent_authority_changed")
		}
	}
	return nil
}

func (p Plan) specialist(name string) (SpecialistPlan, bool) {
	for _, sp := range p.Specialists {
		if sp.Name == name {
			return sp, true
		}
	}
	return SpecialistPlan{}, false
}

func (r *run) assignedCalls(ordinal int) int {
	count := 0
	for _, invocation := range r.Invocations {
		if invocation.Delegation == ordinal {
			count++
		}
	}
	return count
}

func (r *run) assignedExecutions(ordinal int) int {
	count := 0
	for _, action := range r.Actions {
		if action.Delegation == ordinal {
			count++
		}
	}
	return count
}

func questionAllowedForSpecialist(q question.Question, specialist string) bool {
	if q.State == question.Open {
		return true
	}
	return isVerifierSpecialistName(specialist) && (q.State == question.Answered || q.State == question.Refuted)
}

// beginDelegation is called only for a successful, current model response while
// the existing run lock is held. A saved active assignment resumes locally.
func (r *run) beginDelegation(name string, arguments map[string]json.RawMessage, purpose string) error {
	if r.plan.DelegationContract != SpecialistDelegationContract || r.activeDelegation() != nil {
		log.Printf("delegation refused: contract=%q specialists=%d active=%v",
			r.plan.DelegationContract, len(r.plan.Specialists), r.activeDelegation() != nil)
		return platform.Reason(platform.ErrInvalid, "delegation_not_available")
	}
	sp, ok := r.plan.specialist(name)
	if !ok {
		return platform.Reason(platform.ErrInvalid, "specialist_not_registered")
	}
	var key, scope string
	// An assignment may target an open question, explore before one exists, or
	// target an open question with a focused mission brief in explore.
	if len(arguments) == 0 {
		return platform.Reason(platform.ErrInvalid, "delegation_question_required")
	}
	for k := range arguments {
		if k != "question_key" && k != "explore" {
			return platform.Reason(platform.ErrInvalid, "delegation_question_required")
		}
	}
	if raw, ok := arguments["explore"]; ok {
		if json.Unmarshal(raw, &scope) != nil || strings.TrimSpace(scope) == "" || utf8.RuneCountInString(scope) > exploreScopeLimit {
			return platform.Reason(platform.ErrInvalid, "delegation_explore_scope_invalid")
		}
	}
	if raw, ok := arguments["question_key"]; ok {
		if json.Unmarshal(raw, &key) != nil || strings.TrimSpace(key) == "" || r.ledger == nil {
			return platform.Reason(platform.ErrInvalid, "delegation_question_required")
		}
		q, ok := r.ledger.Get(key)
		if !ok || !questionAllowedForSpecialist(q, name) {
			return platform.Reason(platform.ErrInvalid, "delegation_question_not_open")
		}
	}
	if len(r.Invocations)+2 > r.plan.MaxCalls {
		return platform.Reason(platform.ErrInvalid, "delegation_followup_budget")
	}
	for _, old := range r.Delegations {
		if old.Specialist == name && old.QuestionKey == key && old.Scope == scope && old.InputSnapshotID == r.CurrentSnapshot {
			return platform.Reason(platform.ErrConflict, "delegation_without_new_evidence")
		}
	}
	pin, ok := r.SpecialistPins[name]
	if !ok || pin.ManifestID != sp.ManifestID || pin.ManifestVersion != sp.ManifestVersion || pin.CapabilityEpoch <= 0 {
		return platform.Reason(platform.ErrConflict, "specialist_pin_missing")
	}
	r.Delegations = append(r.Delegations, Delegation{
		Ordinal: len(r.Delegations) + 1, Depth: 1, Specialist: name, QuestionKey: key, Scope: scope, Purpose: purpose,
		SourceInvocationID: r.Invocations[len(r.Invocations)-1].ID, AssignedAtRevision: r.revision,
		InputSnapshotID: r.CurrentSnapshot, Pin: pin, State: "active",
		ParentConversationID: r.ConversationID, ParentRevision: r.ConversationRevision,
		ParentCapability: r.ModelCapability, ParentCapabilityEpoch: r.CapabilityEpoch,
	})
	r.ConversationID, r.ConversationRevision = 0, 0
	r.ModelCapability, r.CapabilityEpoch = pin.Capability, pin.CapabilityEpoch
	return nil
}

func (r *run) returnDelegation(state, summary string, invocationID int64, citations []int) error {
	d := r.activeDelegation()
	if d == nil {
		return platform.ErrConflict
	}
	r.endUnsentCorrection("worker_" + state)
	d.State, d.Summary = state, summary
	d.ConversationID, d.ResultInvocationID, d.ResultSnapshotID = r.ConversationID, invocationID, r.CurrentSnapshot
	d.Citations = append([]int(nil), citations...)
	r.ConversationID, r.ConversationRevision = d.ParentConversationID, d.ParentRevision
	r.ModelCapability, r.CapabilityEpoch = d.ParentCapability, d.ParentCapabilityEpoch
	return nil
}

func (r *run) controlAllowed(name string) bool {
	d := r.activeDelegation()
	if d != nil {
		sp, ok := r.plan.specialist(d.Specialist)
		return ok && slices.Contains(sp.Controls, name)
	}
	if r.plan.CoordinatorControls == nil {
		return true
	}
	return slices.Contains(*r.plan.CoordinatorControls, name)
}

func (r *run) visibleControls() []ControlBrief {
	controls := r.plan.controlBriefs()
	if r.activeDelegation() == nil {
		if r.plan.CoordinatorControls != nil {
			filtered := make([]ControlBrief, 0, len(controls))
			for _, control := range controls {
				if r.controlAllowed(control.Control) {
					filtered = append(filtered, control)
				}
			}
			controls = filtered
		}
		if r.plan.findingsEnabled() {
			roles := []string{"answered_question", "delivered_evidence"}
			if r.plan.FindingsContract == FindingAssessmentContractV2 {
				roles = []string{"settled_proposition", "question_outcome", "delivered_evidence"}
			}
			controls = append(controls, ControlBrief{Control: RecordFindingControl, Tool: r.plan.FindingsContract, Roles: roles})
			if r.plan.FindingsContract == FindingAssessmentContractV2 && r.plan.DelegationContract == SpecialistDelegationContract {
				controls = append(controls, ControlBrief{
					Control: SettleAndRecordFindingControl,
					Tool:    r.plan.FindingsContract,
					Roles:   []string{"proposal", "checks", "finding", "delivered_evidence"},
				})
			}
		}
		if r.plan.RevisionContract == ResearchRevisionContract {
			// Revision is implemented in the ledger, but the model can only use it
			// if the two controls are in front of it.
			controls = append(controls,
				ControlBrief{Control: ReopenQuestionControl, Tool: ResearchRevisionContract,
					Roles: []string{"question_key", "evidence", "reason"}},
				ControlBrief{Control: ReviseFindingControl, Tool: ResearchRevisionContract,
					Roles: []string{"question_key", "finding_id", "expected_revision", "expected_conclusion_version", "disposition", "reason"}},
				ControlBrief{Control: CorrectCheckControl, Tool: ResearchRevisionContract,
					Roles: []string{"question_key", "check", "outcome", "basis", "reason"}})
		}
		if r.plan.DelegationContract == SpecialistDelegationContract && len(r.Invocations)+3 <= r.plan.MaxCalls {
			for _, sp := range r.plan.Specialists {
				// An assignment may settle an open question or explore before one
				// exists; the declared roles have to name both.
				controls = append(controls, ControlBrief{Control: "delegate_" + sp.Name, Tool: SpecialistDelegationContract,
					Roles: []string{"question_key", "explore"}})
			}
			if r.plan.parallelDelegationEnabled() {
				controls = append(controls, ControlBrief{Control: DelegateParallelControl, Tool: ParallelDelegationContract,
					Roles: []string{"tasks"}})
			}
		}
		if r.blackboardWriteEnabled() {
			controls = append(controls, ControlBrief{Control: UpdateBlackboardControl, Tool: BlackboardNoteContract,
				Roles: []string{"active_focus", "kind", "surface_key", "note"}})
		}
		return controls
	}
	filtered := []ControlBrief{}
	for _, control := range controls {
		if r.controlAllowed(control.Control) {
			filtered = append(filtered, control)
		}
	}
	// Tier-1 Domain Leads with AllowSubDelegation may fan out to Depth-2 Micro-Workers.
	// Depth-2 Micro-Workers never see delegation controls (hard Depth <= 2 cap).
	if d := r.activeDelegation(); d != nil && d.Depth < MaxDelegationDepth && r.plan.parallelDelegationEnabled() {
		if sp, ok := r.plan.specialist(d.Specialist); ok && sp.AllowSubDelegation {
			filtered = append(filtered, ControlBrief{Control: DelegateParallelControl, Tool: ParallelDelegationContract,
				Roles: []string{"tasks"}})
		}
	}
	if r.verifierCanAct() {
		filtered = append(filtered, ControlBrief{
			Control: VerifyFindingControl, Tool: VerifierContract,
			Roles: []string{"finding_id", "question_key", "verdict", "adjusted_severity", "basis", "counter_controls_checked"},
		})
	}
	if r.blackboardWriteEnabled() {
		filtered = append(filtered, ControlBrief{Control: UpdateBlackboardControl, Tool: BlackboardNoteContract,
			Roles: []string{"kind", "surface_key", "note"}})
	}
	return filtered
}

func (r *run) visibleSpecialists() []SpecialistPlan {
	if r.activeDelegation() != nil {
		return nil
	}
	return r.plan.Specialists
}
