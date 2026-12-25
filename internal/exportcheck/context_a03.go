package exportcheck

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

func researchRef(kind string, id, revision int64) contextmanager.ResearchRecordRef {
	return contextmanager.ResearchRecordRef{Kind: kind, ID: strconv.FormatInt(id, 10), Revision: revision}
}

func note(record contextmanager.ResearchRecordRef, text string) contextmanager.ResearchNote {
	return contextmanager.ResearchNote{Record: record, Text: text}
}

// withSlotResearchProjection binds a concurrent delegation slot's tailored
// snapshot and active revision for Core-B dispatch.
func withSlotResearchProjection(ctx context.Context, expected run, slotOrdinal int, slotSnapshot int64, blobs artifact.Store) context.Context {
	return coreb.WithResearchStateReader(ctx, func(ctx context.Context, tx *sql.Tx, project int64, fixed contextmanager.FixedSnapshot) (contextmanager.ResearchState, error) {
		r, err := loadResearchRun(ctx, tx, project, expected.id)
		if err != nil {
			return contextmanager.ResearchState{}, err
		}
		if project != expected.project || !r.hasActiveParallelBatch() || fixed.ID != slotSnapshot {
			return contextmanager.ResearchState{}, platform.Reason(platform.ErrConflict,
				fmt.Sprintf("slot_projection_guard(project=%t parallel=%t snapshot=%t)",
					project == expected.project, r.hasActiveParallelBatch(), fixed.ID == slotSnapshot))
		}
		r.slotOverride = slotOrdinal
		state, err := researchView(ctx, tx, r, fixed, r.revision, len(r.Invocations), blobs,
			r.plan.ContextEvidence == contextmanager.ExperimentEvidenceContract)
		state.Presentation = r.plan.ContextPresentation
		if err == nil && r.plan.resultProfile() == agentruntime.ResearchStep {
			state.CitationUsage = func(selected []contextmanager.ResearchCitation) (string, error) {
				return questionCitationGuidance(r, selected)
			}
		}
		return state, err
	})
}

// withResearchProjection reads only committed B03 state under the Core-B
// binding transaction; other services cannot select a B03 run over HTTP.
func withResearchProjection(ctx context.Context, expected run, blobs artifact.Store) context.Context {
	return coreb.WithResearchStateReader(ctx, func(ctx context.Context, tx *sql.Tx, project int64, fixed contextmanager.FixedSnapshot) (contextmanager.ResearchState, error) {
		r, err := loadResearchRun(ctx, tx, project, expected.id)
		if err != nil {
			return contextmanager.ResearchState{}, err
		}
		if project != expected.project || r.revision != expected.revision || r.state != "pending_model" || r.CurrentSnapshot != fixed.ID {
			// Name which guard failed: a bare conflict here reads as "something
			// changed" and costs a whole provider call to localise.
			return contextmanager.ResearchState{}, platform.Reason(platform.ErrConflict,
				fmt.Sprintf("research_projection_guard(project=%t revision=%t state=%q snapshot=%t)",
					project == expected.project, r.revision == expected.revision, r.state, r.CurrentSnapshot == fixed.ID))
		}
		state, err := researchView(ctx, tx, r, fixed, r.revision, len(r.Invocations), blobs,
			r.plan.ContextEvidence == contextmanager.ExperimentEvidenceContract)
		state.Presentation = r.plan.ContextPresentation
		if err == nil && r.plan.resultProfile() == agentruntime.ResearchStep {
			state.CitationUsage = func(selected []contextmanager.ResearchCitation) (string, error) {
				// The calling round already loaded the question ledger. Do not
				// infer an empty ledger from the lightweight run read above.
				if expected.readingDocuments() {
					return documentCitationGuidance(r, selected)
				}
				return questionCitationGuidance(r, selected)
			}
		}
		return state, err
	})
}

func loadResearchRun(ctx context.Context, tx *sql.Tx, project, id int64) (run, error) {
	actor := platform.Actor(ctx)
	epoch, err := platform.MemberEpoch(ctx, tx, project, actor, "editor")
	if err != nil {
		return run{}, err
	}
	r, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+fields+
		" FROM export_check_runs WHERE project_id=$1 AND id=$2 AND actor=$3 AND member_generation=$4 FOR SHARE",
		project, id, actor, epoch))
	if err != nil {
		return r, err
	}
	label, err := checkedGoal(ctx, tx, project, r.plan)
	if err != nil {
		return r, err
	}
	if label != r.GoalLabel {
		return r, platform.ErrConflict
	}
	if err := checkDelegationParent(ctx, tx, r); err != nil {
		return r, err
	}
	return r, nil
}

// ContextFence also runs for accepted invocations resumed after service
// restart. Attaching the just-admitted invocation advances bookkeeping by one
// revision and does not alter the projected facts or reserved budget.
func ContextFence(blobs artifact.Store) coreb.ResearchStateFence {
	return func(ctx context.Context, tx *sql.Tx, project int64, stamp contextmanager.ResearchStateStamp) error {
		id, err := strconv.ParseInt(stamp.Revision.ID, 10, 64)
		if err != nil || stamp.Revision.Kind != "export_check_run" || id < 1 {
			return platform.ErrConflict
		}
		r, err := loadResearchRun(ctx, tx, project, id)
		if err != nil {
			return err
		}
		if r.hasActiveParallelBatch() {
			// Concurrent delegation batch: verify deadline, presentation, and
			// that an active slot owns the stamped revision & snapshot while
			// sibling slots progress concurrently.
			if !time.Now().Before(r.deadline) {
				return platform.ErrConflict
			}
			if stamp.Presentation != r.plan.ContextPresentation {
				return platform.ErrConflict
			}
			if stamp.ExperimentEvidence != nil && stamp.ExperimentEvidence.Contract != contextmanager.ExperimentEvidenceContract {
				return platform.ErrConflict
			}
			for _, d := range (&r).activeDelegations() {
				if d.BatchID > 0 && d.SlotSnapshotID > 0 && stamp.Revision.Revision >= d.AssignedAtRevision && stamp.Revision.Revision <= r.revision {
					if _, err := contextmanager.LoadFixed(ctx, tx, project, d.SlotSnapshotID, blobs); err != nil {
						return err
					}
					return nil
				}
			}
			return platform.ErrConflict
		}
		past := len(r.Invocations)
		if r.state == "awaiting_model" && r.revision == stamp.Revision.Revision+1 && past > 0 &&
			r.Invocations[past-1].Snapshot == r.CurrentSnapshot {
			past--
		} else if r.state != "pending_model" || r.revision != stamp.Revision.Revision {
			return platform.ErrConflict
		}
		if !time.Now().Before(r.deadline) {
			return platform.ErrConflict
		}
		fixed, err := contextmanager.LoadFixed(ctx, tx, project, r.CurrentSnapshot, blobs)
		if err != nil {
			return err
		}
		withEvidence := stamp.ExperimentEvidence != nil
		if stamp.Presentation != r.plan.ContextPresentation {
			return platform.ErrConflict
		}
		if withEvidence && stamp.ExperimentEvidence.Contract != contextmanager.ExperimentEvidenceContract {
			return platform.ErrConflict
		}
		state, err := researchView(ctx, tx, r, fixed, stamp.Revision.Revision, past, blobs, withEvidence)
		if err != nil {
			return err
		}
		sha, err := contextmanager.ResearchStateSHA(state)
		if err != nil {
			return err
		}
		if sha != stamp.StateSHA {
			return platform.ErrConflict
		}
		return nil
	}
}

// capabilityNotes describes the controls this actor may actually run. A control
// the coordinator may not run used to be described anyway, so the model learned
// its name and input shape from the state, used it correctly, was refused, and
// the run ended; transfer-divided-001 did exactly that. Describing a control
// belongs to the specialist roster, which already names who owns it.
func capabilityNotes(r run) []contextmanager.ResearchNote {
	var out []contextmanager.ResearchNote
	for i, control := range r.plan.controls() {
		if !r.controlAllowed(control.name) {
			continue
		}
		inputNote := "its inputs are already bound."
		if r.plan.materialQuery(control.name) != nil {
			inputNote = r.plan.materialQueryBrief(control.name)
		}
		if r.plan.httpExperiment(control.name) != nil {
			inputNote = r.plan.httpExperimentBrief(control.name)
		}
		if r.plan.binaryReplay(control.name) != nil {
			inputNote = r.plan.binaryReplayBrief(control.name)
		}
		if r.plan.responseInput(control.name) != nil {
			// The path is not a free parameter. transfer-divided-002 spent its one
			// correctable refusal trying to reach an audit surface through a
			// request control, because nothing said the template fixes the path.
			inputNote = "a fixed target template accepts a resource ID from a delivered HTTP observation via http-response-input@1; the request path comes from that template and is not selectable, so this control reaches only the surface its template names."
		}
		out = append(out, note(
			contextmanager.ResearchRecordRef{Kind: "fixed_capability", ID: fmt.Sprintf("control-%d", i+1), Revision: 1},
			fmt.Sprintf("Control %q runs the registered %q capability; %s", control.name, control.capability, inputNote)))
	}
	return out
}

func researchView(ctx context.Context, tx *sql.Tx, r run, fixed contextmanager.FixedSnapshot, revision int64, past int, blobs artifact.Store, withEvidence bool) (contextmanager.ResearchState, error) {
	anchor := researchRef("export_check_run", r.id, revision)
	goal := note(researchRef("goal", r.plan.GoalID, r.plan.GoalVersion), r.GoalLabel)
	historyWatermark := r.HistoryCompactedThroughSeq
	if activeDel := r.activeDelegation(); activeDel != nil {
		historyWatermark = activeDel.HistoryCompactedThroughSeq
	}
	out := contextmanager.ResearchState{ProjectID: r.project, Revision: anchor, Goal: &goal,
		HistoryCompactedThroughSeq: historyWatermark,
		Budget:                     &contextmanager.ResearchBudget{Record: anchor, Remaining: int64(r.plan.MaxCalls - past - 1), Unit: "model_calls_after_this"},
		Stop: []contextmanager.ResearchNote{
			note(anchor, fmt.Sprintf("Wall deadline %s; %d eligible executions remain.", r.deadline.UTC().Format(time.RFC3339), r.plan.MaxExecutions-len(r.Actions))),
			note(anchor, "Review only the fixed controls. A model draft, successful process or workflow cannot confirm a Finding."),
		},
		Capabilities: []contextmanager.ResearchNote{note(contextmanager.ResearchRecordRef{Kind: "fixed_capability", ID: r.plan.Tool, Revision: 1},
			"Use the registered r1@1 exporter on either already bound input. Previous controls and authorization still constrain actual execution.")},
	}
	if len(r.plan.Tools) > 0 || len(r.plan.Corpus) > 0 {
		// A declared run has no exporter profile to describe. Its capabilities are
		// the controls the plan actually offers, so the state names them instead
		// of a fixed tool that may not exist.
		out.Capabilities = capabilityNotes(r)
		out.Stop = append(out.Stop, note(anchor,
			"Stop when the evidence settles the question or the budget ends. A receipt is not a property judgment."))
	}
	if r.plan.Counter != nil {
		out.Capabilities = []contextmanager.ResearchNote{
			note(contextmanager.ResearchRecordRef{Kind: "fixed_capability", ID: r1fixture.ToolBStructure, Revision: 2},
				"Read only the pinned counter's format and declared sections."),
			note(contextmanager.ResearchRecordRef{Kind: "fixed_capability", ID: r1fixture.ToolBCounter, Revision: 1},
				"Count colors using one of the two pinned sample artifacts."),
		}
	}
	var spec *contextmanager.ResolvedFixedSource
	for _, source := range fixed.TypedSources {
		if source.Kind == "material" {
			record := source
			spec = &record
			break
		}
	}
	if spec == nil {
		return out, platform.Reason(platform.ErrConflict, "research_state_has_no_material_source")
	}
	out.Acceptance = []contextmanager.ResearchNote{note(researchRef(spec.Kind, spec.ID, spec.Version), spec.Content)}
	seen := map[contextmanager.ArtifactBinding]bool{}
	for _, control := range r.plan.controls() {
		for _, binding := range control.inputs {
			if seen[binding] {
				continue
			}
			seen[binding] = true
			out.Versions = append(out.Versions, note(researchRef(binding.Kind, binding.ID, binding.Version),
				fmt.Sprintf("%s pinned artifact, SHA-256 %s.", binding.Role, binding.SHA256)))
		}
	}
	out.Experiments = []contextmanager.ResearchExperiment{}
	out.Observations = []contextmanager.ResearchObservation{}
	if withEvidence {
		out.ExperimentEvidence = &contextmanager.ExperimentEvidence{Contract: contextmanager.ExperimentEvidenceContract, Runs: []contextmanager.ExperimentContextRun{}}
	}
	for _, action := range r.Actions {
		if action.State != "observed" || action.Observation == nil {
			// Concurrent parallel slots may have in-flight or isolated-failed
			// actions; skip them rather than blocking sibling or parent dispatch.
			if action.Delegation > 0 {
				if d := (&r).delegationByOrdinal(action.Delegation); d != nil && d.BatchID > 0 {
					continue
				}
			}
			// B03 stops before model dispatch on an interrupted/failed action.
			return out, platform.Reason(platform.ErrConflict, "research_state_action_not_settled")
		}
		obs := action.Observation
		execution := researchRef("execution", action.ExecutionID, 1)
		var environment int64
		var toolVersion, os, arch, digest string
		if err := tx.QueryRowContext(ctx, `SELECT e.environment_id,v.tool_version,v.runtime_os,v.arch,v.digest
			FROM executions e JOIN execution_environments v ON v.id=e.environment_id
			WHERE e.project_id=$1 AND e.id=$2 AND e.actor=$3 AND e.state='succeeded'`, r.project, action.ExecutionID, r.actor).
			Scan(&environment, &toolVersion, &os, &arch, &digest); err != nil {
			return out, err
		}
		out.Versions = append(out.Versions, note(researchRef("execution_environment", environment, 1),
			fmt.Sprintf("Execution %d used %s, %s/%s, deployment %s.", action.ExecutionID, toolVersion, os, arch, digest)))
		out.Experiments = append(out.Experiments, contextmanager.ResearchExperiment{
			ResearchNote: note(execution, action.Control+": "+obs.Label), State: "succeeded",
		})
		var pinned *contextmanager.FixedSourceV2
		for _, source := range fixed.TypedSources {
			if source.Kind == "execution_output" && source.ID == obs.ArtifactID &&
				source.Version == obs.ArtifactVersion &&
				(source.ExcerptSHA256 == obs.SHA256 || (source.Representation == "metadata" && source.OriginalSHA256 == obs.SHA256)) &&
				source.Output != nil && source.Output.ExecutionID == action.ExecutionID {
				exact := source.FixedSourceV2
				pinned = &exact
				break
			}
		}
		if pinned == nil {
			return out, platform.ErrConflict
		}
		foldInput := action.canFoldInput() && pinnedInputIsMetadata(fixed, r.plan.evidenceInputRole(action))
		input, err := r.observedInputPin(ctx, tx, action, foldInput)
		if err != nil {
			return out, err
		}
		out.Observations = append(out.Observations, contextmanager.ResearchObservation{
			Record: researchRef("observation", obs.ObservationID, 1), Relation: "unclassified", Source: *pinned, Execution: &execution, Input: input,
		})
		if withEvidence {
			delivery, err := actionEvidence(ctx, tx, r, action, fixed, blobs)
			if err != nil {
				return out, err
			}
			out.ExperimentEvidence.Runs = append(out.ExperimentEvidence.Runs, delivery)
		}
	}
	for _, prior := range r.Invocations[:past] {
		if prior.State != "succeeded" || prior.Hypothesis == "" {
			continue
		}
		source := researchRef("invocation", prior.ID, 1)
		out.Hypotheses = append(out.Hypotheses, contextmanager.ResearchHypothesis{
			ResearchNote: note(source, "Earlier tentative model draft: "+prior.Hypothesis),
			State:        "open",
			Conditions:   prior.Conditions,
		})
		for _, unresolved := range prior.Unresolved {
			out.Open = append(out.Open, note(source, "Earlier draft left open: "+unresolved))
		}
	}
	return out, nil
}

func isExperimentOperand(role string) bool {
	return role == "test-input" || role == "fixture-input"
}

func actionEvidence(ctx context.Context, tx *sql.Tx, r run, action Action, fixed contextmanager.FixedSnapshot, blobs artifact.Store) (contextmanager.ExperimentContextRun, error) {
	invocation := researchRef("invocation", action.InvocationID, 1)
	workflow := researchRef("workflow_run", action.WorkflowRunID, 1)
	observation := researchRef("observation", action.Observation.ObservationID, 1)
	delivery := contextmanager.ExperimentContextRun{
		Action:       contextmanager.ResearchRecordRef{Kind: "accepted_action", ID: fmt.Sprintf("%d/%d", r.id, action.Ordinal), Revision: action.Revision},
		AdmittedFrom: &invocation, WorkflowRun: &workflow,
		ExecutionID: action.ExecutionID, State: "succeeded", Purpose: action.Control + ": " + action.Operation,
		Observation: &observation, ObservationRole: action.contextRole("observation"),
	}
	policy := make([]contextmanager.ExperimentDelivery, 0, len(action.Inputs)+3)
	for i, input := range action.Inputs {
		rule := contextmanager.ExperimentDelivery{ExperimentSlot: contextmanager.ExperimentSlot{Direction: "input", Role: input.Role, Ordinal: i}, ContentNeed: "reference", AdmittedInput: &input}
		if isExperimentOperand(input.Role) {
			rule.ContentNeed, rule.SourceRole = "full_text", r.plan.evidenceInputRole(action)
		}
		policy = append(policy, rule)
	}
	stdoutNeed := "full_text"
	if pinnedInputIsMetadata(fixed, action.contextRole("stdout")) {
		stdoutNeed = "reference"
	}
	policy = append(policy,
		contextmanager.ExperimentDelivery{ExperimentSlot: contextmanager.ExperimentSlot{Direction: "output", Role: "stdout"}, ContentNeed: stdoutNeed, SourceRole: action.contextRole("stdout")},
		contextmanager.ExperimentDelivery{ExperimentSlot: contextmanager.ExperimentSlot{Direction: "output", Role: "stderr"}, ContentNeed: "full_text"},
		contextmanager.ExperimentDelivery{ExperimentSlot: contextmanager.ExperimentSlot{Direction: "output", Role: "parsed"}, ContentNeed: "reference"},
	)
	if r.plan.ContextStderr {
		policy[len(policy)-2].SourceRole = action.contextRole("stderr")
	}
	return contextmanager.ReadExperimentContext(ctx, tx, r.project, blobs, fixed, delivery, policy)
}

func pinnedInputIsMetadata(fixed contextmanager.FixedSnapshot, role string) bool {
	for _, src := range fixed.TypedSources {
		if src.Role == role {
			return src.Representation == "metadata"
		}
	}
	return false
}

func (r run) observedInputPin(ctx context.Context, tx *sql.Tx, action Action, foldMetadata bool) (*contextmanager.FixedSourceV2, error) {
	if action.Capability == r1fixture.ToolBStructure {
		return nil, nil
	}
	// The data role belongs to the declaration, not to this function: a tool that
	// reads a material names it "target", and hardcoding the historic two names
	// made every new tool fail after its execution.
	role := ""
	for _, binding := range action.Inputs {
		if binding.Role != "program" && binding.Role != "protocol" {
			role = binding.Role
			break
		}
	}
	if role == "" {
		return nil, nil
	}
	var artifactID, version, length int64
	var digest string
	var matches int
	err := tx.QueryRowContext(ctx, `SELECT i.artifact_id,i.artifact_version,coalesce(b.byte_length,octet_length(v.content)),encode(v.sha256,'hex'),count(*) OVER ()
		FROM execution_input_members i
		JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(i.project_id,i.artifact_id,i.artifact_version)
		LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
		WHERE i.project_id=$1 AND i.execution_id=$2 AND i.role=$3 ORDER BY i.ordinal LIMIT 1`,
		r.project, action.ExecutionID, role).Scan(&artifactID, &version, &length, &digest, &matches)
	if err != nil {
		return nil, err
	}
	if matches != 1 {
		return nil, platform.ErrConflict
	}
	for _, binding := range action.Inputs {
		if binding.Role == role && binding.ID == artifactID && binding.Version == version && binding.SHA256 == digest {
			if length < 1 || length > contextmanager.MaxItemBytes {
				return nil, platform.Reason(platform.ErrInvalid, "export_input_exceeds_context_bound")
			}
			if foldMetadata && action.canFoldInput() {
				pin := metadataPin("artifact", artifactID, version, r.plan.evidenceInputRole(action), digest)
				return &pin, nil
			}
			pin := sourcePin("artifact", artifactID, version, r.plan.evidenceInputRole(action), length, digest)
			return &pin, nil
		}
	}
	return nil, platform.ErrConflict
}
