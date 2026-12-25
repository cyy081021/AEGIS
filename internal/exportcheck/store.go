// Package exportcheck coordinates fixed, read-only exporter property checks
// through the existing conversation, workflow, and execution services.
package exportcheck

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
	"github.com/lib/pq"
)

//go:embed schema.sql
var schema string

//go:embed action_contract.sql
var actionContractSQL string

func EnsureTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, actionContractSQL)
	return err
}

func CheckSchema(ctx context.Context, db *sql.DB) error {
	var table bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('export_check_runs') IS NOT NULL").Scan(&table); err != nil {
		return err
	}
	if !table {
		return errors.New("export check database component is missing (run migrate)")
	}
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM fixed_research_action_schema WHERE singleton AND version=4)
	    AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='coreb_manifests'::regclass
	      AND conname='coreb_manifest_contract_shape' AND convalidated
	      AND strpos(pg_get_constraintdef(oid),'counter-comparison')>0
	      AND strpos(pg_get_constraintdef(oid),'redteam-action')>0
	      AND strpos(pg_get_constraintdef(oid),'question-proposal')>0
	      AND strpos(pg_get_constraintdef(oid),'question-check')>0
	      AND strpos(pg_get_constraintdef(oid),'research-step')>0)`).Scan(&table); err != nil {
		return err
	}
	if !table {
		return errors.New("fixed research action component is missing (run migrate)")
	}
	return nil
}

type Service struct {
	DB           *sql.DB
	Conversation coreb.Store
	Workflow     *workflow.Core
	Execution    *execution.Manager
}

// ToolPlan is one action the model may choose in this run. The control name is
// what the model sees; the tool is the registered local capability that runs.
// A run that declares its own tools no longer needs a profile branch in code.
type ToolPlan struct {
	MaterialQuery  *MaterialQueryContract  `json:"material_query,omitempty"`
	HTTPExperiment *HTTPExperimentContract `json:"http_experiment,omitempty"`
	BinaryReplay   *BinaryReplayContract   `json:"binary_replay,omitempty"`
	ResponseInput  *HTTPResponseInput      `json:"response_input,omitempty"`
	Control       string                     `json:"control"`
	Tool          string                     `json:"tool"`
	Version       string                     `json:"version,omitempty"`
	Inputs        []workflow.ArtifactBinding `json:"inputs"`
}

// BudgetLimits is the ceiling a run declares for itself. It never raises the
// absolute ceiling below; it only replaces the historic fixed envelope, and only
// upward. A run that omits it keeps exactly the historic 1-4 / 1-2 / 20-300.
type BudgetLimits struct {
	MaxCalls      int `json:"max_model_calls,omitempty"`
	MaxExecutions int `json:"max_executions,omitempty"`
	WallSeconds   int `json:"wall_seconds,omitempty"`
}

// Absolute ceilings. These bound what any declaration can ask for; they are a
// resource guard, not a research policy.
//
// They were 64 / 32 / 3600, which capped a run before its own analysis was
// finished: reading every file of a twenty-five file tree costs one execution
// each, and verifying a defect costs about six model calls, so four defects plus
// the reads already need most of the old budget. The ceiling is a guard against a
// runaway declaration, so it is set well above what a bounded task needs, and the
// per-run budget a plan actually declares stays visible in its own field.
const (
	MaxDeclarableCalls      = 512
	MaxDeclarableExecutions = 128
	MaxDeclarableWall       = 14400
)

// CorpusEntry is one authorised material a run may consult. The plan authorises
// the set; which entry an action reads is chosen at action time, so a question
// that points at material nobody scheduled can still be followed up.
type CorpusEntry struct {
	Name     string                   `json:"name"`
	Artifact workflow.ArtifactBinding `json:"artifact"`
}

type Plan struct {
	RevisionContract        string                   `json:"revision_contract,omitempty"`
	QuestionSourcesContract string                   `json:"question_sources_contract,omitempty"`
	ControlInputsContract   string                   `json:"control_inputs_contract,omitempty"`
	CoordinatorControls     *[]string                `json:"coordinator_controls,omitempty"`
	ResearchStateVersion    int                      `json:"research_state_version,omitempty"`
	FindingsContract           string                   `json:"findings_contract,omitempty"`
	DelegationContract         string                   `json:"delegation_contract,omitempty"`
	ParallelDelegationContract string                   `json:"parallel_delegation_contract,omitempty"`
	MaxConcurrentDelegations   int                      `json:"max_concurrent_delegations,omitempty"`
	CorrectionContract         string                   `json:"correction_contract,omitempty"`
	Mission                    *MissionProfile          `json:"mission,omitempty"`
	Specialists                []SpecialistPlan         `json:"specialists,omitempty"`
	RequestKey              string                   `json:"request_key"`
	Purpose                 string                   `json:"purpose"`
	GoalID                  int64                    `json:"goal_id"`
	GoalVersion             int64                    `json:"goal_version"`
	ManifestID              int64                    `json:"manifest_id"`
	ManifestVersion         int64                    `json:"manifest_version"`
	DefinitionID            int64                    `json:"definition_id"`
	DefinitionVersion       int64                    `json:"definition_version"`
	InitialSnapshotID       int64                    `json:"initial_snapshot_id"`
	Tool                    string                   `json:"tool"`
	Program                 workflow.ArtifactBinding `json:"program"`
	Protocol                workflow.ArtifactBinding `json:"protocol"`
	Normal                  workflow.ArtifactBinding `json:"normal_input"`
	Missing                 workflow.ArtifactBinding `json:"missing_input"`
	Counter                 *CounterInputs           `json:"counter_inputs,omitempty"`
	Tools                   []ToolPlan               `json:"tools,omitempty"`
	Corpus                  []CorpusEntry            `json:"corpus,omitempty"`
	IncludeOriginals        bool                     `json:"include_originals,omitempty"`
	ResultProfile           string                   `json:"result_profile,omitempty"`
	Budget                  *BudgetLimits            `json:"budget,omitempty"`
	// CostBudget is the user-configured total cost ceiling for this run, kept as
	// a decimal string so no rounding is introduced. The platform records it and
	// shows it as configuration; it does not enforce it, because no provider
	// price or usage metering exists server-side yet.
	CostBudget          string `json:"cost_budget,omitempty"`
	ContextEvidence     string `json:"context_evidence,omitempty"`
	ContextPresentation string `json:"context_presentation,omitempty"`
	ContextStderr       bool   `json:"context_stderr,omitempty"`
	MaxCalls            int    `json:"max_model_calls"`
	MaxExecutions       int    `json:"max_executions"`
	WallSeconds         int    `json:"wall_seconds"`
}

// ceilings resolves the envelope this run may use: the declared value when it is
// higher than the historic one, clamped by the absolute ceiling.
func (p Plan) ceilings() (calls, executions, wall int) {
	calls, executions, wall = 4, 2, 300
	if b := p.Budget; b != nil {
		if b.MaxCalls > calls {
			calls = min(b.MaxCalls, MaxDeclarableCalls)
		}
		if b.MaxExecutions > executions {
			executions = min(b.MaxExecutions, MaxDeclarableExecutions)
		}
		if b.WallSeconds > wall {
			wall = min(b.WallSeconds, MaxDeclarableWall)
		}
	}
	return calls, executions, wall
}

// validateCorpus checks that every authorised material is a real binding, that
// names are usable as control names, and that something is declared to read it.
// A corpus nobody can read is an authorisation that silently does nothing.
func (p Plan) validateCorpus() error {
	if len(p.Corpus) == 0 {
		return nil
	}
	reader := false
	for _, tool := range p.Tools {
		if tool.Tool == MaterialReadTool {
			reader = true
			break
		}
	}
	if !reader {
		return platform.Reason(platform.ErrInvalid, "corpus_requires_a_material_reader")
	}
	seen := map[string]bool{}
	for _, entry := range p.Corpus {
		if !validControlName(entry.Name) || seen[entry.Name] {
			return platform.Reason(platform.ErrInvalid, "corpus_entry_name_invalid")
		}
		seen[entry.Name] = true
		// Each entry is one material, so it is validated on its own: the role
		// uniqueness rule applies inside an action's binding set, not across the
		// corpus, where every entry may play the same role in a different action.
		if err := contextmanager.ValidateArtifactBindings([]workflow.ArtifactBinding{entry.Artifact}); err != nil {
			return platform.Reason(platform.ErrInvalid, "corpus_entry_binding_invalid")
		}
	}
	return nil
}

// validateBudget rejects a declaration that cannot authorise anything, and one
// that asks beyond the absolute ceiling instead of silently clamping it down.
func (p Plan) validateBudget() error {
	b := p.Budget
	if b == nil {
		return nil
	}
	if b.MaxCalls < 0 || b.MaxExecutions < 0 || b.WallSeconds < 0 ||
		b.MaxCalls > MaxDeclarableCalls || b.MaxExecutions > MaxDeclarableExecutions ||
		b.WallSeconds > MaxDeclarableWall {
		return platform.Reason(platform.ErrInvalid, "budget_ceiling_exceeded")
	}
	return nil
}

type Action struct {
	MaterialQuery  *MaterialQueryProvenance  `json:"material_query,omitempty"`
	HTTPExperiment *HTTPExperimentProvenance `json:"http_experiment,omitempty"`
	BinaryReplay   *BinaryReplayProvenance   `json:"binary_replay,omitempty"`
	ResponseInput  *HTTPInputProvenance      `json:"response_input,omitempty"`
	Delegation    int                            `json:"delegation,omitempty"`
	Ordinal       int                            `json:"ordinal"`
	InvocationID  int64                          `json:"invocation_id"`
	Revision      int64                          `json:"admitted_at_revision"`
	Capability    string                         `json:"capability"`
	Version       string                         `json:"capability_version"`
	Operation     string                         `json:"operation"`
	Control       string                         `json:"control"`
	Rationale     string                         `json:"rationale"`
	Hypothesis    string                         `json:"hypothesis"`
	References    []int                          `json:"source_indices"`
	Conditions    []string                       `json:"conditions"`
	Inputs        []workflow.ArtifactBinding     `json:"inputs"`
	State         string                         `json:"state"`
	WorkUnitID    int64                          `json:"work_unit_id,omitempty"`
	WorkflowRunID int64                          `json:"workflow_run_id,omitempty"`
	ExecutionID   int64                          `json:"execution_id,omitempty"`
	Observation   *research.ExecutionObservation `json:"observation,omitempty"`
	Environment   *ActionEnvironment             `json:"environment,omitempty"`
	ExecutionKey  string                         `json:"execution_key,omitempty"`
	RetryPolicy   string                         `json:"retry_policy,omitempty"`
	Admission     string                         `json:"admission,omitempty"`
	Failure       string                         `json:"failure_category,omitempty"`
	Outputs       []OutputMember                 `json:"output_members,omitempty"`
}

type Round struct {
	ConversationID int64           `json:"conversation_id,omitempty"`
	Delegation     int             `json:"delegation,omitempty"`
	ID             int64           `json:"id"`
	Snapshot       int64           `json:"snapshot_id"`
	State          string          `json:"state"`
	Judgment       string          `json:"judgment,omitempty"`
	Hypothesis     string          `json:"hypothesis,omitempty"`
	Action         string          `json:"suggested_action,omitempty"`
	Rationale      string          `json:"rationale,omitempty"`
	References     []int           `json:"source_indices,omitempty"`
	Unresolved     []string        `json:"unresolved,omitempty"`
	Conditions     []string        `json:"conditions,omitempty"`
	Provider       string          `json:"provider,omitempty"`
	Model          string          `json:"model,omitempty"`
	WireSHA256     string          `json:"request_sha256,omitempty"`
	Receipt        json.RawMessage `json:"provider_receipt,omitempty"`
	// Read projection only. Never reconstruct historical settings from a live provider.
	dispatch   *agentruntime.CloudDeployment
	lengthStop bool
}

type checkpoint struct {
	// Only StartCommission can supply these display names. The plan remains
	// the sole authority for input identity, version and permitted operations.
	InputTitles          map[string]string                 `json:"input_titles,omitempty"`
	ModelFindings        []ModelFinding                    `json:"model_findings,omitempty"`
	Verifications        []FindingVerification             `json:"finding_verifications,omitempty"`
	SpecialistPins       map[string]SpecialistPin          `json:"specialist_pins,omitempty"`
	Delegations          []Delegation                      `json:"delegations,omitempty"`
	DeliveredDelegations int                               `json:"delivered_delegation_ordinal,omitempty"`
	CompactionEpoch            int                               `json:"compaction_epoch,omitempty"`
	HistoryCompactedThroughSeq int64                             `json:"history_compacted_through_seq,omitempty"`
	FoldedInputActions         map[int]bool                      `json:"folded_input_actions,omitempty"`
	FoldedStdoutActions        map[int]bool                      `json:"folded_stdout_actions,omitempty"`
	NextBatchID          int                               `json:"next_batch_id,omitempty"`
	ActiveBatchStack     []int                             `json:"active_batch_stack,omitempty"`
	BlackboardFocus      string                            `json:"blackboard_focus,omitempty"`
	BlackboardNotes      []BlackboardNote                  `json:"blackboard_notes,omitempty"`
	GoalLabel            string                            `json:"goal_label"`
	CurrentSnapshot      int64                             `json:"current_snapshot_id"`
	ConversationID       int64                             `json:"conversation_id,omitempty"`
	ConversationRevision int64                             `json:"conversation_revision,omitempty"`
	Actions              []Action                          `json:"actions"`
	Invocations          []Round                           `json:"invocations"`
	Reason               string                            `json:"reason,omitempty"`
	Fence                execution.FixtureFence            `json:"fixture_fence"`
	Fences               map[string]execution.FixtureFence `json:"fences,omitempty"`
	StructureFence       *execution.FixtureFence           `json:"structure_fence,omitempty"`
	ModelEpoch           int64                             `json:"model_epoch"`
	ModelCapability      string                            `json:"model_capability"`
	CapabilityEpoch      int64                             `json:"capability_epoch"`
	Skill                agentcap.SkillResource            `json:"skill"`
	// Correction is the single extra turn this run was allowed, if it asked for
	// one. It lives beside the round history so a restart cannot grant a second.
	Correction        *CorrectionRecord  `json:"correction,omitempty"`
	CorrectionHistory []CorrectionRecord `json:"correction_history,omitempty"`
	// RefusalNotice is what the next message must say about a refused action.
	// RefusalUsed / RefusalScopes record which scopes (0=coordinator, >0=delegation
	// ordinal) have spent their single corrective refusal round, so a restart
	// cannot hand out another.
	RefusalNotice string `json:"refusal_notice,omitempty"`
	RefusalUsed   bool   `json:"refusal_used,omitempty"`
	RefusalScopes []int  `json:"refusal_scopes,omitempty"`
	// CorrectionNotice is retained only to read older checkpoints. New runs use
	// the frozen Correction.Request; an unbound legacy notice is never sent.
	CorrectionNotice string `json:"correction_notice,omitempty"`
}

type View struct {
	BudgetView      *CommissionBudgetView `json:"budget_view,omitempty"`
	ModelFindings   []ModelFinding        `json:"model_findings,omitempty"`
	Verifications   []FindingVerification `json:"finding_verifications,omitempty"`
	Delegations     []Delegation          `json:"delegations,omitempty"`
	ContractVersion int                   `json:"contract_version"`
	ID              int64                 `json:"id"`
	ProjectID       int64                 `json:"project_id"`
	Revision        int64                 `json:"revision"`
	State           string                `json:"state"`
	Deadline        time.Time             `json:"deadline"`
	Plan            Plan                  `json:"plan"`
	GoalLabel       string                `json:"goal_label"`
	CurrentSnapshot int64                 `json:"current_snapshot_id"`
	ConversationID  int64                 `json:"conversation_id,omitempty"`
	Actions         []Action              `json:"actions"`
	Invocations     []Round               `json:"invocations"`
	Reason          string                `json:"reason,omitempty"`
	SkillSHA256     string                `json:"skill_sha256"`
}

type run struct {
	id, project, revision, epoch int64
	actor, state                 string
	deadline, updatedAt          time.Time
	plan                         Plan
	checkpoint
	// ledger is the project ledger as of this round, history included. Carrying
	// the events matters: a question admitted in this round must continue the
	// stored sequence, or the insert would collide and be dropped.
	ledger          *question.Ledger
	graphs          *research.ProjectGraphs
	slotOverride    int
	questionSources []questionCitation
	// deliveredKinds is every source this turn actually delivered, keyed by the
	// citation index the model was shown. It exists to tell "you were never given
	// that" apart from "you were given it, but this action cannot use it".
	deliveredKinds map[int]string
}

type rowScanner interface{ Scan(...any) error }

func scanRun(row rowScanner) (run, error) {
	var r run
	var plan, cp []byte
	err := row.Scan(&r.id, &r.project, &r.actor, &r.epoch, &r.revision, &r.state, &r.deadline, &r.updatedAt, &plan, &cp)
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(plan, &r.plan); err != nil {
		return r, err
	}
	return r, json.Unmarshal(cp, &r.checkpoint)
}

const fields = "id,project_id,actor,member_generation,revision,state,deadline,updated_at,plan,checkpoint"

func (r run) contractVersion() int {
	if r.plan.Counter != nil {
		return 2
	}
	return 1
}

func (r run) view() View {
	return View{
		ModelFindings: r.ModelFindings, Verifications: r.Verifications, Delegations: r.Delegations, ContractVersion: r.contractVersion(),
		ID: r.id, ProjectID: r.project, Revision: r.revision, State: r.state, Deadline: r.deadline, Plan: r.plan,
		GoalLabel: r.GoalLabel, CurrentSnapshot: r.CurrentSnapshot, ConversationID: r.ConversationID,
		Actions: r.Actions, Invocations: r.Invocations, Reason: r.Reason, SkillSHA256: r.Skill.SHA256,
	}
}

func validatePlan(p Plan) error {
	if err := p.validateFindings(); err != nil {
		return err
	}
	if !validCostBudget(p.CostBudget) {
		return platform.Reason(platform.ErrInvalid, "cost_budget_invalid")
	}
	if p.ContextEvidence != "" && p.ContextEvidence != contextmanager.ExperimentEvidenceContract {
		return platform.Reason(platform.ErrInvalid, "unsupported_experiment_evidence")
	}
	if p.ContextPresentation != "" && (p.ContextPresentation != contextmanager.CompactResearchPresentation ||
		p.ContextEvidence != contextmanager.ExperimentEvidenceContract) {
		return platform.Reason(platform.ErrInvalid, "unsupported_research_presentation")
	}
	if p.ContextStderr && p.ContextEvidence != contextmanager.ExperimentEvidenceContract {
		return platform.Reason(platform.ErrInvalid, "stderr_requires_experiment_evidence")
	}
	calls, executions, wall := p.ceilings()
	if !workflow.IsRequestKey(p.RequestKey) || strings.TrimSpace(p.Purpose) == "" ||
		utf8.RuneCountInString(p.Purpose) > 240 || p.GoalID <= 0 || p.GoalVersion <= 0 ||
		p.ManifestID <= 0 || p.ManifestVersion <= 0 || p.DefinitionID <= 0 || p.DefinitionVersion <= 0 ||
		p.InitialSnapshotID <= 0 || p.MaxCalls < 1 || p.MaxCalls > calls ||
		p.MaxExecutions < 1 || p.MaxExecutions > executions || p.WallSeconds < 20 || p.WallSeconds > wall {
		// Name the ceiling that was crossed. A bare rejection made a request that
		// exceeded the declarable budget indistinguishable from a malformed key,
		// and the caller had to read this file to learn which of the three it was.
		switch {
		case p.MaxCalls > calls:
			return platform.Reason(platform.ErrInvalid, fmt.Sprintf("max_model_calls_exceeds_%d", calls))
		case p.MaxExecutions > executions:
			return platform.Reason(platform.ErrInvalid, fmt.Sprintf("max_executions_exceeds_%d", executions))
		case p.WallSeconds > wall:
			return platform.Reason(platform.ErrInvalid, fmt.Sprintf("wall_seconds_exceeds_%d", wall))
		}
		return platform.ErrInvalid
	}
	if err := p.validateBudget(); err != nil {
		return err
	}
	if err := p.validateCorpus(); err != nil {
		return err
	}
	if err := p.validateSpecialists(); err != nil {
		return err
	}
	if err := p.validateMission(); err != nil {
		return err
	}
	if err := p.validateQuestionSources(); err != nil {
		return err
	}
	if err := p.validateControlInputs(); err != nil {
		return err
	}
	if err := p.validateResearchState(); err != nil {
		return err
	}
	if err := p.validateMaterialQueries(); err != nil {
		return err
	}
	if err := p.validateHTTPExperiments(); err != nil {
		return err
	}
	if err := p.validateBinaryReplays(); err != nil {
		return err
	}
	if err := p.validateResponseInputs(); err != nil {
		return err
	}
	if err := p.validateCorrection(); err != nil {
		return err
	}
	return p.validateControls()
}

func (s *Service) Start(ctx context.Context, project int64, p Plan) (View, error) {
	// Only StartCommission can resolve the user's selection into an initial
	// package of original documents. The raw route keeps its original rules.
	if p.IncludeOriginals {
		return View{}, platform.Reason(platform.ErrInvalid, "commission_selection_required")
	}
	if err := validatePlan(p); err != nil {
		return View{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return View{}, err
	}
	defer tx.Rollback()
	view, err := s.startTx(ctx, tx, project, p, nil, nil)
	if err != nil {
		return View{}, err
	}
	return view, tx.Commit()
}

// startTx admits a validated plan and records its audit in the caller's
// transaction. A commission reads the local skill before its first write.
func (s *Service) startTx(ctx context.Context, tx *sql.Tx, project int64, p Plan, inputTitles map[string]string, resource *agentcap.SkillResource) (View, error) {
	specialists, err := readSpecialistManifests(ctx, tx, project, p)
	if err != nil {
		return View{}, err
	}
	manifest, err := coreb.ReadManifestTx(ctx, tx, project, p.ManifestID)
	if err != nil {
		return View{}, err
	}
	if manifest.Version != p.ManifestVersion || manifest.Contracts == nil || manifest.Contracts.Result.Key != p.resultProfile() {
		return View{}, platform.Reason(platform.ErrInvalid, "fixed_research_profile_required")
	}
	if err := p.checkQuestionSourceManifest(manifest); err != nil {
		return View{}, err
	}
	// Every tool this run may use is fenced now, so a later configuration or
	// authorization change is detected per tool instead of per profile.
	fences := map[string]execution.FixtureFence{}
	var fence execution.FixtureFence
	var structureFence *execution.FixtureFence
	if len(p.Tools) > 0 {
		for _, tool := range p.Tools {
			if _, seen := fences[tool.Tool]; seen {
				continue
			}
			current, e := s.Execution.FixedResearchFence(ctx, tx, project, tool.Tool)
			if e != nil {
				return View{}, e
			}
			program := ""
			for _, input := range tool.Inputs {
				if input.Role == "program" {
					program = input.SHA256
				}
			}
			if program == "" || program != current.Deployment {
				return View{}, platform.Reason(platform.ErrInvalid, "export_program_not_pinned")
			}
			fences[tool.Tool] = current
		}
		fence = fences[p.Tools[0].Tool]
	} else {
		fence, err = s.Execution.FixedResearchFence(ctx, tx, project, p.Tool)
		if err != nil {
			return View{}, err
		}
		if p.Program.SHA256 != fence.Deployment {
			return View{}, platform.Reason(platform.ErrInvalid, "export_program_not_pinned")
		}
		fences[p.Tool] = fence
		if p.Counter != nil {
			structure, e := s.Execution.FixedResearchFence(ctx, tx, project, r1fixture.ToolBStructure)
			if e != nil {
				return View{}, e
			}
			if structure.Member != fence.Member || structure.Execution != fence.Execution || structure.Deployment != p.Program.SHA256 {
				return View{}, platform.ErrInvalid
			}
			structureFence = &structure
			fences[r1fixture.ToolBStructure] = structure
		}
	}
	modelEpoch, err := agentcap.GrantEpoch(ctx, tx, project, agentcap.ModelInvokeKey)
	if err != nil {
		return View{}, err
	}
	capabilityEpoch, err := agentcap.GrantEpoch(ctx, tx, project, manifest.Snapshot.Capability)
	if err != nil {
		return View{}, err
	}
	if err = platform.Authorize(platform.WithActor(ctx, workflow.SchedulerActor), tx, project, "editor"); err != nil {
		return View{}, platform.Reason(platform.ErrForbidden, "project_scheduler_unavailable")
	}
	label, err := checkedGoal(ctx, tx, project, p)
	if err != nil {
		return View{}, err
	}
	if err = validateBindings(ctx, tx, project, p); err != nil {
		return View{}, err
	}
	if err = s.validateHTTPTemplates(ctx, tx, project, p); err != nil {
		return View{}, err
	}
	snapshot, err := s.loadInitial(ctx, tx, project, p)
	if err != nil {
		return View{}, err
	}
	// The fixed resource is fetched from the same verified local MCP adapter as
	// B02; it documents integrity checks, and carries no execution grant.
	if resource == nil {
		skill, err := agentcap.ReadDigestSkill(ctx)
		if err != nil {
			return View{}, execution.ErrUnavailable
		}
		resource = &skill
	}
	specialistPins, err := pinSpecialists(ctx, tx, project, specialists)
	if err != nil {
		return View{}, err
	}
	cp := checkpoint{InputTitles: inputTitles, SpecialistPins: specialistPins, GoalLabel: label, CurrentSnapshot: snapshot.ID, Fence: fence, StructureFence: structureFence, Fences: fences, Skill: *resource,
		ModelEpoch: modelEpoch, ModelCapability: manifest.Snapshot.Capability, CapabilityEpoch: capabilityEpoch,
		Actions: []Action{}, Invocations: []Round{}}
	planRaw, err := json.Marshal(p)
	if err != nil {
		return View{}, err
	}
	cpRaw, err := json.Marshal(cp)
	if err != nil {
		return View{}, err
	}
	out, err := scanRun(tx.QueryRowContext(ctx, `INSERT INTO export_check_runs
		(project_id,actor,member_generation,request_key,plan,checkpoint,state,deadline)
		VALUES($1,$2,$3,$4,$5::jsonb,$6::jsonb,'pending_model',clock_timestamp()+$7*interval '1 second')
		ON CONFLICT(project_id,actor,request_key) DO NOTHING RETURNING `+fields,
		project, platform.Actor(ctx), fence.Member, p.RequestKey, string(planRaw), string(cpRaw), p.WallSeconds))
	if errors.Is(err, sql.ErrNoRows) {
		var equal bool
		err = tx.QueryRowContext(ctx, `SELECT plan=$4::jsonb FROM export_check_runs WHERE project_id=$1 AND actor=$2 AND request_key=$3 AND member_generation=$5`,
			project, platform.Actor(ctx), p.RequestKey, string(planRaw), fence.Member).Scan(&equal)
		if err != nil {
			return View{}, err
		}
		if !equal {
			return View{}, platform.Reason(platform.ErrConflict, "idempotency_conflict")
		}
		out, err = scanRun(tx.QueryRowContext(ctx, "SELECT "+fields+" FROM export_check_runs WHERE project_id=$1 AND actor=$2 AND request_key=$3",
			project, platform.Actor(ctx), p.RequestKey))
		if err != nil {
			return View{}, err
		}
		return out.view(), nil
	}
	if err != nil {
		return View{}, err
	}
	if err = platform.Audit(ctx, tx, project, "export_check.start", out.id); err != nil {
		return View{}, err
	}
	return out.view(), nil
}

func checkedGoal(ctx context.Context, tx *sql.Tx, project int64, p Plan) (string, error) {
	var label string
	var version int64
	err := tx.QueryRowContext(ctx, `SELECT v.label,v.version FROM graph_nodes n JOIN graph_node_versions v ON (n.project_id,n.id)=(v.project_id,v.node_id)
		WHERE n.project_id=$1 AND n.id=$2 AND n.kind='goal' AND n.archived_at IS NULL ORDER BY v.version DESC LIMIT 1 FOR SHARE OF n`,
		project, p.GoalID).Scan(&label, &version)
	if err != nil {
		return "", err
	}
	if version != p.GoalVersion {
		return "", platform.Reason(platform.ErrConflict, "goal_version_changed")
	}
	return label, nil
}

func validateBindings(ctx context.Context, tx *sql.Tx, project int64, p Plan) error {
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT d.active FROM workflow_definitions d JOIN workflow_definition_versions v
		ON (d.project_id,d.id)=(v.project_id,v.definition_id) WHERE d.project_id=$1 AND d.id=$2 AND v.version=$3 AND v.contract_version=2`,
		project, p.DefinitionID, p.DefinitionVersion).Scan(&active)
	if err != nil {
		return err
	}
	if !active {
		return platform.Reason(platform.ErrConflict, "fixed_definition_inactive")
	}
	for _, control := range p.controls() {
		if err = contextmanager.VerifyArtifactBindings(ctx, tx, project, control.inputs); err != nil {
			return platform.Reason(platform.ErrInvalid, "fixed_input_not_verified")
		}
	}
	return nil
}

func (s *Service) loadInitial(ctx context.Context, tx *sql.Tx, project int64, p Plan) (contextmanager.FixedSnapshot, error) {
	out, err := contextmanager.LoadFixed(ctx, tx, project, p.InitialSnapshotID, s.Conversation.Blobs)
	if err != nil {
		return out, err
	}
	if out.ContractVersion != 2 || out.Search != 0 || len(out.TypedSources) == 0 {
		return out, platform.Reason(platform.ErrInvalid, "fixed_snapshot_not_admissible")
	}
	if p.IncludeOriginals {
		return out, p.validateCommissionSources(out.TypedSources)
	}
	if len(out.TypedSources) > 4 {
		return out, platform.Reason(platform.ErrInvalid, "fixed_snapshot_not_admissible")
	}
	for _, src := range out.TypedSources {
		if src.Kind != "material" || src.Origin != "explicit" || src.Optional || src.Representation != "original_excerpt" {
			return out, platform.Reason(platform.ErrInvalid, "fixed_snapshot_source_not_admissible")
		}
	}
	return out, nil
}

func (s *Service) Read(ctx context.Context, project, id int64) (View, error) {
	// A run and the receipts used to meter it must come from one snapshot,
	// even when a provider responds during this read.
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return View{}, err
	}
	defer tx.Rollback()
	out, err := readOwnedRun(ctx, tx, project, id)
	if err != nil {
		return View{}, err
	}
	if out.plan.Counter != nil {
		for i := range out.Actions {
			action := &out.Actions[i]
			if action.ExecutionID != 0 {
				action.Outputs, err = outputMembers(ctx, tx, project, action.ExecutionID)
				if err != nil {
					return View{}, err
				}
			}
		}
	}
	view, err := out.meteredView(ctx, tx)
	if err != nil {
		return View{}, err
	}
	return view, tx.Commit()
}

// meteredView is a read-only projection inside the owner's transaction.
// The checkpoint records application progress (including "decided"). Only
// Core B can say whether an invocation is still queued, running or settled.
// Never put the projection back into the checkpoint.
func (r run) meteredView(ctx context.Context, tx *sql.Tx) (View, error) {
	view := r.view()
	if len(view.Invocations) > 0 {
		view.Invocations = slices.Clone(view.Invocations)
		ids := make([]int64, len(view.Invocations))
		conversations := make([]int64, len(view.Invocations))
		for i, round := range view.Invocations {
			ids[i], conversations[i] = round.ID, round.conversation(r.ConversationID)
		}
		rows, err := tx.QueryContext(ctx, `SELECT q.pos, i.state, i.provider, i.model,
			coalesce(i.wire_request_sha256,''), coalesce(d.receipt,'null'::jsonb), d.deployment,
			i.state='invalid_output' AND EXISTS (
				SELECT 1 FROM corec2_invocation_outputs o
				WHERE (o.project_id,o.invocation_id)=(i.project_id,i.id)
				AND o.receipt='complete' AND o.model_finish='length' AND o.signed_http IS NULL)
			FROM unnest($3::bigint[], $4::bigint[]) WITH ORDINALITY AS q(id, conversation, pos)
			JOIN coreb_invocations i ON (i.project_id,i.actor_generation,i.conversation_id,i.id)=($1,$2,q.conversation,q.id)
			LEFT JOIN coreb_provider_dispatches d ON (d.project_id,d.invocation_id)=(i.project_id,i.id)
			ORDER BY q.pos`, r.project, r.epoch, pq.Array(ids), pq.Array(conversations))
		if err != nil {
			return View{}, err
		}
		defer rows.Close()
		for i := range view.Invocations {
			if !rows.Next() {
				if err := rows.Err(); err != nil {
					return View{}, err
				}
				return View{}, sql.ErrNoRows
			}
			var pos int
			var deployment []byte
			round := &view.Invocations[i]
			if err := rows.Scan(&pos, &round.State, &round.Provider, &round.Model, &round.WireSHA256, &round.Receipt, &deployment, &round.lengthStop); err != nil {
				return View{}, err
			}
			if pos != i+1 {
				return View{}, platform.ErrConflict
			}
			if string(round.Receipt) == "null" {
				round.Receipt = nil
			}
			var d agentruntime.CloudDeployment
			if len(deployment) > 0 && json.Unmarshal(deployment, &d) == nil &&
				d.Provider == round.Provider && d.Model == round.Model && d.ReasoningMode() != "" {
				round.dispatch = &d
			}
		}
		if rows.Next() {
			return View{}, platform.ErrConflict
		}
		if err := rows.Err(); err != nil {
			return View{}, err
		}
	}
	budget := budgetFromView(view)
	view.BudgetView = &budget
	return view, nil
}

func readOwnedRun(ctx context.Context, tx *sql.Tx, project, id int64) (run, error) {
	actor := platform.Actor(ctx)
	epoch, err := platform.MemberEpoch(ctx, tx, project, actor, "editor")
	if err != nil {
		return run{}, err
	}
	return scanRun(tx.QueryRowContext(ctx, "SELECT "+fields+
		" FROM export_check_runs WHERE project_id=$1 AND id=$2 AND actor=$3 AND member_generation=$4",
		project, id, actor, epoch))
}

func (s *Service) save(ctx context.Context, tx *sql.Tx, r *run, state, reason string) error {
	r.settleCorrection(state, reason)
	r.Reason = reason
	cp, err := json.Marshal(r.checkpoint)
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `UPDATE export_check_runs SET state=$4,checkpoint=$5::jsonb,revision=revision+1,updated_at=clock_timestamp()
		WHERE project_id=$1 AND id=$2 AND revision=$3 RETURNING revision`, r.project, r.id, r.revision, state, string(cp)).Scan(&r.revision)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.ErrConflict
	}
	if err != nil {
		return err
	}
	r.state = state
	return platform.Audit(ctx, tx, r.project, "export_check."+state, r.id)
}

func (s *Service) transition(ctx context.Context, r *run, state, reason string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.save(ctx, tx, r, state, reason); err != nil {
		return err
	}
	return tx.Commit()
}

func runLockKey(id int64) string { return fmt.Sprintf("aegis:export-check/%d", id) }

// The connection owns this lock across service transactions. Recovering a
// checkpoint never overrides the independent invocation or tool owner lock.
func (s *Service) withRun(ctx context.Context, project, id int64, fn func(run) error) error {
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var locked bool
	lockKey := runLockKey(id)
	err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1,0))", lockKey).Scan(&locked)
	if err != nil || !locked {
		if err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			return err
		}
		return platform.ErrConflict
	}
	defer func() {
		unlock, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		var ok bool
		if err := conn.QueryRowContext(unlock, "SELECT pg_advisory_unlock(hashtextextended($1,0))", lockKey).Scan(&ok); err != nil || !ok {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	out, err := scanRun(conn.QueryRowContext(ctx, "SELECT "+fields+" FROM export_check_runs WHERE project_id=$1 AND id=$2", project, id))
	if err != nil {
		return err
	}
	return fn(out)
}

func active(state string) bool {
	switch state {
	case "pending_model", "awaiting_model", "pending_work", "awaiting_work", "awaiting_workflow", "awaiting_execution", "cancelling":
		return true
	default:
		return false
	}
}

func (s *Service) Cancel(ctx context.Context, project, id, revision int64) error {
	if revision <= 0 {
		return platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := readOwnedRun(ctx, tx, project, id)
	if err != nil {
		return err
	}
	if (r.state == "cancelled" || r.state == "cancelling") && revision+1 == r.revision {
		return tx.Commit()
	}
	if revision != r.revision || !active(r.state) || r.state == "cancelling" {
		return platform.ErrConflict
	}
	// The scheduler can skip a busy run. A human stop request should instead
	// queue briefly behind its current poll. The same key serializes both paths.
	// save still compares the caller's revision after the wait, and commits
	// the stop request together with its audit event. Never replay a newer run.
	wait, cancel := context.WithTimeout(ctx, time.Second)
	_, err = tx.ExecContext(wait, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", runLockKey(id))
	waitErr := wait.Err()
	cancel()
	if err != nil {
		if errors.Is(waitErr, context.DeadlineExceeded) && ctx.Err() == nil {
			return platform.ErrConflict
		}
		return err
	}
	if err = s.save(ctx, tx, &r, "cancelling", "actor_requested_stop"); err != nil {
		return err
	}
	return tx.Commit()
}
