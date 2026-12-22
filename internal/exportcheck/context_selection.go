package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func (p Plan) coordinatorHasDirectControl() bool {
	if p.CoordinatorControls != nil {
		return len(*p.CoordinatorControls) > 0
	}
	return len(p.Tools) > 0
}

func (r run) audienceRole() contextmanager.AudienceRole {
	d := r.activeDelegation()
	if d == nil {
		if r.plan.DelegationContract == SpecialistDelegationContract {
			if len(r.Delegations) > 0 || !r.plan.coordinatorHasDirectControl() {
				return contextmanager.RoleCoordinator
			}
			// A specialist-capable plan whose Coordinator executes tools directly
			// without having delegated yet behaves as an active investigator.
			return contextmanager.RoleStaticWorker
		}
		return contextmanager.RoleDocumentChat
	}
	name := strings.ToLower(d.Specialist)
	if sp, ok := r.plan.specialist(d.Specialist); ok {
		for _, ctrl := range sp.Controls {
			if r.plan.httpExperiment(ctrl) != nil {
				return contextmanager.RoleDynamicWorker
			}
		}
	}
	switch {
	case strings.Contains(name, "dynamic") || strings.Contains(name, "http") || strings.Contains(name, "probe"):
		return contextmanager.RoleDynamicWorker
	case strings.Contains(name, "doc") || strings.Contains(name, "logic"):
		return contextmanager.RoleDocsWorker
	case strings.Contains(name, "review") || strings.Contains(name, "verif"):
		return contextmanager.RoleReviewer
	default:
		return contextmanager.RoleStaticWorker
	}
}

func extractFocusTokens(texts ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, txt := range texts {
		if txt == "" {
			continue
		}
		fields := strings.FieldsFunc(txt, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune(`"'()[]{},;:<>！？，。（）【】`, r)
		})
		for _, f := range fields {
			tok := strings.ToLower(strings.Trim(f, "."))
			if len(tok) < 4 || seen[tok] {
				continue
			}
			// Keep path-like, route-like, or code-identifier tokens that reliably
			// connect static batches and dynamic probes to the active task.
			if strings.ContainsAny(tok, "/_-") || strings.HasSuffix(tok, ".php") || strings.HasSuffix(tok, ".go") || strings.HasSuffix(tok, ".js") {
				seen[tok] = true
				out = append(out, tok)
				if len(out) >= 24 {
					return out
				}
			}
		}
	}
	return out
}

func (r run) buildTaskFocus(ledger *question.Ledger) contextmanager.TaskFocus {
	focus := contextmanager.TaskFocus{Goal: r.plan.Purpose}
	var tokenSources []string
	if d := r.activeDelegation(); d != nil {
		focus.TaskID = d.QuestionKey
		tokenSources = append(tokenSources, d.Scope, d.Purpose)
	}
	if ledger != nil {
		for _, q := range ledger.All() {
			if focus.TaskID == "" && q.State == question.Open {
				focus.TaskID = q.Key
			}
			if q.Key == focus.TaskID || (focus.TaskID == "" && q.State == question.Open) {
				tokenSources = append(tokenSources, q.Statement)
			}
			// Protect evidence from questions that have active disagreements (both supports & contradicts).
			hasSup, hasCon := false, false
			for _, c := range q.Checks {
				if c.Outcome == question.Supports {
					hasSup = true
				}
				if c.Outcome == question.Contradicts {
					hasCon = true
				}
			}
			if hasSup && hasCon {
				if q.RaisedRef != nil && q.RaisedRef.Kind == "artifact" {
					focus.ActiveDisagreementIDs = append(focus.ActiveDisagreementIDs, fmt.Sprintf("artifact:%d", q.RaisedRef.ID))
				}
			}
		}
	}
	focus.FocusTokens = extractFocusTokens(tokenSources...)
	return focus
}

func actionTags(a Action) []string {
	tags := []string{a.Control}
	if a.MaterialQuery != nil && len(a.MaterialQuery.Query) > 0 {
		var q materialQueryArgs
		if json.Unmarshal(a.MaterialQuery.Query, &q) == nil {
			addQ := func(item materialQueryArgs) {
				for _, s := range []string{item.Path, item.Prefix, item.Query} {
					if strings.TrimSpace(s) != "" {
						tags = append(tags, s)
					}
				}
			}
			addQ(q)
			for _, sub := range q.Queries {
				addQ(sub)
			}
		}
	}
	if a.HTTPExperiment != nil && len(a.HTTPExperiment.Request) > 0 {
		var req httpExperimentArgs
		if json.Unmarshal(a.HTTPExperiment.Request, &req) == nil {
			if req.Path != "" {
				tags = append(tags, req.Path)
			}
			if req.Query != "" {
				tags = append(tags, req.Query)
			}
		}
	}
	return tags
}

// selectAudienceFolding computes role- and task-aware metadata folding for
// action inputs and dynamic probe stdouts through contextmanager.SelectContext.
// Security invariants stay unconditional: http-experiment targets always fold
// so sealed credentials never enter model text, and raised_by artifacts stay
// protected so record_finding evidence delivery never breaks.
func (s *Service) selectAudienceFolding(ctx context.Context, tx *sql.Tx, r run) (foldedInputs map[int]bool, foldedStdouts map[int]bool, plan contextmanager.SelectionPlan, err error) {
	foldedInputs = map[int]bool{}
	foldedStdouts = map[int]bool{}
	if len(r.Actions) == 0 {
		return foldedInputs, foldedStdouts, plan, nil
	}

	var ledger *question.Ledger
	if tx != nil {
		ledger, err = loadLedger(ctx, tx, r.project, r.id)
		if err != nil {
			return nil, nil, plan, err
		}
	} else {
		ledger = r.ledger
	}

	raisedArtifacts := map[int64]bool{}
	if ledger != nil {
		for _, q := range ledger.All() {
			if q.RaisedRef != nil && q.RaisedRef.Kind == "artifact" {
				raisedArtifacts[q.RaisedRef.ID] = true
			}
		}
	}

	// Build SelectionCandidates for all eligible observed inputs and dynamic stdouts.
	candidates := make([]contextmanager.SelectionCandidate, 0, len(r.Actions)*2)
	inputActionByKey := map[string]int{}
	stdoutActionByKey := map[string]int{}

	for i, a := range r.Actions {
		if a.Observation == nil {
			continue
		}
		// Sealed http-experiment targets ALWAYS fold unconditionally.
		if a.HTTPExperiment != nil {
			foldedInputs[i] = true
		} else if !r.plan.IncludeOriginals && a.ResponseInput == nil &&
			(a.Capability == "http-probe" || a.Capability == "authz-matrix") {
			protected := false
			for _, in := range a.Inputs {
				if in.Role == "target" && raisedArtifacts[in.ID] {
					protected = true
					break
				}
			}
			if !protected {
				foldedInputs[i] = true
			}
		} else if a.MaterialQuery != nil {
			key := fmt.Sprintf("input:%d", i)
			inputActionByKey[key] = i
			isRaised := false
			var targetID int64
			for _, in := range a.Inputs {
				if in.Role == "target" {
					targetID = in.ID
					if raisedArtifacts[in.ID] {
						isRaised = true
					}
					break
				}
			}
			fullBytes := 8192
			if tx != nil && targetID > 0 {
				var sz int64
				if scanErr := tx.QueryRowContext(ctx, `SELECT coalesce(b.byte_length,octet_length(v.content))
					FROM artifact_versions v
					LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
					WHERE v.project_id=$1 AND v.artifact_id=$2 ORDER BY v.version DESC LIMIT 1`,
					r.project, targetID).Scan(&sz); scanErr == nil && sz > 0 {
					fullBytes = int(sz)
				}
			}
			tags := actionTags(a)
			if targetID > 0 {
				tags = append(tags, fmt.Sprintf("artifact:%d", targetID))
			}
			candidates = append(candidates, contextmanager.SelectionCandidate{
				Key:            key,
				Kind:           "artifact",
				Category:       "static_source",
				FullCost:       fullBytes,
				MetadataCost:   340,
				Sequence:       i + 1,
				Tags:           tags,
				Required:       isRaised,
				RequiredReason: "raised_by",
			})
		}

		if a.HTTPExperiment != nil || a.Capability == "http-probe" || a.Capability == "authz-matrix" {
			key := fmt.Sprintf("stdout:%d", i)
			stdoutActionByKey[key] = i
			fullBytes := int(a.Observation.ByteLength)
			if fullBytes <= 0 {
				fullBytes = 2048
			}
			candidates = append(candidates, contextmanager.SelectionCandidate{
				Key:          key,
				Kind:         "execution_output",
				Category:     "dynamic_output",
				FullCost:     fullBytes,
				MetadataCost: 340,
				Sequence:     i + 1,
				Tags:         actionTags(a),
			})
		}
	}

	if len(candidates) == 0 {
		return foldedInputs, foldedStdouts, plan, nil
	}

	role := r.audienceRole()
	budget := contextmanager.SelectionBudget{
		BudgetBasis:      contextmanager.BudgetBasisProfileBytesFallback,
		Available:        220000,
		FixedOverhead:    45000,
		HighWatermarkPct: 85,
		LowWatermarkPct:  65,
	}
	// Preserve exact sliding-window semantics for non-delegated single-agent runs
	// (including specialist-capable plans where the Coordinator directly runs tools
	// without delegating).
	if r.plan.DelegationContract != SpecialistDelegationContract ||
		(r.activeDelegation() == nil && len(r.Delegations) == 0 && r.plan.coordinatorHasDirectControl()) {
		budget.MaxFullByCategory = map[string]int{
			"static_source":  materialQueryFullWindow,
			"dynamic_output": probeStdoutFullWindow,
		}
	}
	plan = contextmanager.SelectContext(contextmanager.SelectionRequest{
		Role:       role,
		Focus:      r.buildTaskFocus(ledger),
		Budget:     budget,
		Candidates: candidates,
	})

	for key, idx := range inputActionByKey {
		if item, ok := plan.ByKey[key]; ok && item.Representation != contextmanager.RepFull {
			foldedInputs[idx] = true
		}
	}
	for key, idx := range stdoutActionByKey {
		if item, ok := plan.ByKey[key]; ok && item.Representation != contextmanager.RepFull {
			foldedStdouts[idx] = true
		}
	}
	return foldedInputs, foldedStdouts, plan, nil
}

func slicesContainsFixed(sources []contextmanager.ResolvedFixedSource, target contextmanager.FixedSourceV2) bool {
	return slices.ContainsFunc(sources, func(src contextmanager.ResolvedFixedSource) bool {
		return reflect.DeepEqual(src.FixedSourceV2, target)
	})
}

func (r run) audienceChangedSinceLastInvocation() bool {
	if len(r.Invocations) == 0 {
		return false
	}
	cur := 0
	if d := r.activeDelegation(); d != nil {
		cur = d.Ordinal
	}
	return r.Invocations[len(r.Invocations)-1].Delegation != cur
}

// refreshAudienceSnapshot refreezes CurrentSnapshot for the active recipient's
// role and task focus when crossing a Coordinator <-> Worker boundary, so each
// role receives a tailored working set without altering any committed evidence.
func (s *Service) refreshAudienceSnapshot(ctx context.Context, r *run) error {
	if r.pendingCorrection() || r.plan.IncludeOriginals || len(r.Actions) == 0 ||
		r.plan.DelegationContract != SpecialistDelegationContract || !r.audienceChangedSinceLastInvocation() {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	snapID, err := s.freezeRunSnapshotTx(ctx, tx, r)
	if err != nil {
		return err
	}
	if snapID == r.CurrentSnapshot {
		return nil
	}
	updated := *r
	updated.CurrentSnapshot = snapID
	if err := s.save(ctx, tx, &updated, "pending_model", ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*r = updated
	return nil
}

// freezeRunSnapshotTx builds and freezes a FixedSnapshot for the run's current
// audience role and task focus using contextmanager.SelectContext.
func (s *Service) freezeRunSnapshotTx(ctx context.Context, tx *sql.Tx, r *run) (int64, error) {
	seed, err := s.loadInitial(ctx, tx, r.project, r.plan)
	if err != nil {
		return 0, err
	}
	foldedInputs, foldedStdouts, _, err := s.selectAudienceFolding(ctx, tx, *r)
	if err != nil {
		return 0, err
	}
	var pins []contextmanager.FixedSourceV2
	for i := len(r.Actions) - 1; i >= 0; i-- {
		action := r.Actions[i]
		o := action.Observation
		if o == nil {
			continue
		}
		stdoutPin := sourcePin("execution_output", o.ArtifactID, o.ArtifactVersion, action.contextRole("stdout"), o.ByteLength, o.SHA256)
		if foldedStdouts[i] {
			stdoutPin = metadataPin("execution_output", o.ArtifactID, o.ArtifactVersion, action.contextRole("stdout"), o.SHA256)
		}
		pins = append(pins,
			stdoutPin,
			sourcePin("observation", o.ObservationID, 1, action.contextRole("observation"), int64(len(o.Label)), workflow.SHA256(o.Label)),
		)
	}
	for _, record := range seed.TypedSources {
		pins = append(pins, record.FixedSourceV2)
	}
	for i, action := range r.Actions {
		if action.Observation == nil {
			continue
		}
		input, err := r.observedInputPin(ctx, tx, action, foldedInputs[i])
		if err != nil {
			return 0, err
		}
		if input != nil {
			if r.plan.IncludeOriginals {
				if !slicesContainsFixed(seed.TypedSources, *input) {
					return 0, sql.ErrNoRows
				}
			} else {
				pins = append(pins, *input)
			}
		}
	}
	if r.plan.ContextStderr {
		for _, action := range r.Actions {
			if action.Observation == nil {
				continue
			}
			stderr, err := observedStderrPin(ctx, tx, r.project, action, s.Conversation.Blobs)
			if err != nil {
				return 0, err
			}
			if stderr != nil {
				pins = append(pins, *stderr)
			}
		}
	}
	snap, err := contextmanager.FreezeV2(ctx, tx, r.project, contextmanager.PinRequestV2{ContractVersion: 2, Sources: pins}, s.Conversation.Blobs)
	if err != nil {
		return 0, err
	}
	return snap.ID, nil
}
