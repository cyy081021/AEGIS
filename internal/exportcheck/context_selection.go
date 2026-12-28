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
	if a.BinaryReplay != nil && len(a.BinaryReplay.Request) > 0 {
		var req binaryReplayArgs
		if json.Unmarshal(a.BinaryReplay.Request, &req) == nil {
			if req.Path != "" {
				tags = append(tags, req.Path)
			}
			for _, arg := range req.Argv {
				if strings.TrimSpace(arg) != "" && len(arg) <= 64 {
					tags = append(tags, arg)
				}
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
		} else if a.MaterialQuery != nil || a.BinaryReplay != nil {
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
			if a.MaterialQuery != nil && a.Observation.ByteLength > 0 {
				fullBytes += int(a.Observation.ByteLength)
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
			// Keep exact ByteLength including 0-byte verified empty outputs so tiny
			// or empty outputs are never inflated by metadata folding.
			fullBytes := int(a.Observation.ByteLength)
			if fullBytes < 0 {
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
	estSourceBytes := 0
	for _, c := range candidates {
		estSourceBytes += c.FullCost
	}
	budget := s.resolveAudienceSelectionBudget(ctx, tx, r, estSourceBytes)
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
			// When a material-query result input folds to metadata, also fold its
			// redundant material-read wrapper stdout (obs:N observation stays full).
			if r.Actions[idx].MaterialQuery != nil {
				foldedStdouts[idx] = true
			}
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

// selectEpochFolding applies step-wise high-watermark compaction for ongoing
// conversations so already-emitted non-secret sources stay full in the cached
// append-only prefix until projected context crosses the 68% high watermark
// (providing a 16% hysteresis band above the 52% low watermark so compaction
// folds decisively once and avoids turn-by-turn prefix thrashing).
// Newly spawned workers inherit the Coordinator's current folding state as
// their Turn-1 baseline so their fixed-source prefix stays byte-for-byte
// identical to the parent's warm KV cache.
// Security invariants stay unconditional: sealed http-experiment/probe targets
// always fold immediately at birth regardless of watermark or inherited state.
func (s *Service) selectEpochFolding(ctx context.Context, tx *sql.Tx, r *run) (foldedInputs map[int]bool, foldedStdouts map[int]bool, err error) {
	activeDel := r.activeDelegation()
	getSaved := func() (map[int]bool, map[int]bool) {
		if activeDel != nil {
			return activeDel.FoldedInputActions, activeDel.FoldedStdoutActions
		}
		return r.FoldedInputActions, r.FoldedStdoutActions
	}
	saveFolded := func(fi, fo map[int]bool, bumpEpoch bool) {
		if activeDel != nil {
			activeDel.FoldedInputActions = fi
			activeDel.FoldedStdoutActions = fo
			return
		}
		if bumpEpoch {
			r.CompactionEpoch++
		}
		r.FoldedInputActions = fi
		r.FoldedStdoutActions = fo
	}

	// Run Turn 1 (no Coordinator conversation or no actions yet): compute an
	// initial baseline folding snapshot immediately.
	if r.ConversationID == 0 || len(r.Actions) == 0 {
		fi, fo, _, err := s.selectAudienceFolding(ctx, tx, *r)
		if err != nil {
			return nil, nil, err
		}
		saveFolded(fi, fo, false)
		return fi, fo, nil
	}

	// Ongoing conversation (or newly spawned worker inheriting from a warm parent):
	// hold prior epoch's folding decisions frozen unless projected total bytes
	// cross the 68% high watermark.
	savedIn, savedOut := getSaved()
	inheritedParent := false
	if activeDel != nil && activeDel.ConversationID == 0 && len(savedIn) == 0 && len(savedOut) == 0 {
		savedIn = r.FoldedInputActions
		savedOut = r.FoldedStdoutActions
		inheritedParent = true
	}
	fi := make(map[int]bool, len(savedIn))
	for k, v := range savedIn {
		if v {
			fi[k] = true
		}
	}
	fo := make(map[int]bool, len(savedOut))
	for k, v := range savedOut {
		if v {
			fo[k] = true
		}
	}

	var ledger *question.Ledger
	if tx != nil {
		ledger, err = loadLedger(ctx, tx, r.project, r.id)
		if err != nil {
			return nil, nil, err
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

	estSourceBytes := 0
	for i, a := range r.Actions {
		if a.Observation == nil {
			continue
		}
		// Unconditional security sealing for http-experiment & non-original probe targets.
		if a.HTTPExperiment != nil {
			fi[i] = true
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
				fi[i] = true
			}
		}
		if a.MaterialQuery != nil || a.BinaryReplay != nil {
			// Include both the target artifact and the material-read wrapper stdout + JSON pin overhead.
			estSourceBytes += 900
			if fi[i] {
				estSourceBytes += 680
			} else {
				fullBytes := 4096
				if tx != nil {
					for _, in := range a.Inputs {
						if in.Role == "target" && in.ID > 0 {
							var sz int64
							if scanErr := tx.QueryRowContext(ctx, `SELECT coalesce(b.byte_length,octet_length(v.content))
								FROM artifact_versions v
								LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
								WHERE v.project_id=$1 AND v.artifact_id=$2 ORDER BY v.version DESC LIMIT 1`,
								r.project, in.ID).Scan(&sz); scanErr == nil && sz > 0 {
								fullBytes = int(sz)
							}
							break
						}
					}
				}
				estSourceBytes += fullBytes
				if a.Observation.ByteLength > 0 {
					estSourceBytes += int(a.Observation.ByteLength)
				}
			}
		}
		if a.HTTPExperiment != nil || a.Capability == "http-probe" || a.Capability == "authz-matrix" {
			estSourceBytes += 900
			if fo[i] {
				estSourceBytes += 340
			} else if a.Observation.ByteLength > 0 {
				estSourceBytes += int(a.Observation.ByteLength)
			}
		}
	}

	budget, lastWireBytes := s.resolveAudienceSelectionBudgetWithWire(ctx, tx, *r, estSourceBytes)
	highMark := (budget.Available * 68) / 100
	projectedTotal := max(budget.FixedOverhead+estSourceBytes, lastWireBytes)
	if highMark > 0 && projectedTotal <= highMark {
		if inheritedParent {
			saveFolded(fi, fo, false)
		}
		if advanceHistoryCompactionWatermark(ctx, tx, r, activeDel, budget, estSourceBytes, lastWireBytes, false) && activeDel == nil {
			r.CompactionEpoch++
		}
		return fi, fo, nil
	}

	// High-watermark crossed: trigger one step-wise compaction epoch.
	fiCompact, foCompact, _, err := s.selectAudienceFolding(ctx, tx, *r)
	if err != nil {
		return nil, nil, err
	}
	foldingChanged := !boolMapEqual(fi, fiCompact) || !boolMapEqual(fo, foCompact)
	historyAdvanced := advanceHistoryCompactionWatermark(ctx, tx, r, activeDel, budget, estSourceBytes, lastWireBytes, foldingChanged)
	saveFolded(fiCompact, foCompact, foldingChanged || historyAdvanced)
	return fiCompact, foCompact, nil
}

func boolMapEqual(a, b map[int]bool) bool {
	for k, v := range a {
		if v && !b[k] {
			return false
		}
	}
	for k, v := range b {
		if v && !a[k] {
			return false
		}
	}
	return true
}

const (
	historyCompactKeepRecentTurns   = 8
	historyCompactMinDeltaTurns     = 12
	historyCompactNonSourceMinBytes = 64 << 10
)

// advanceHistoryCompactionWatermark monotonically advances the persisted L3
// historical-turn compaction watermark (leaving the most recent 8 turns intact)
// only when either source compaction fired or uncompacted non-source history
// crosses the high-watermark threshold. Between epochs the watermark stays
// frozen so historical prefix bytes remain 100% cache-stable.
func advanceHistoryCompactionWatermark(ctx context.Context, tx *sql.Tx, r *run, activeDel *Delegation, budget contextmanager.SelectionBudget, estSourceBytes, lastWireBytes int, sourceCompacted bool) bool {
	if tx == nil || r == nil {
		return false
	}
	convID := r.ConversationID
	currentWatermark := r.HistoryCompactedThroughSeq
	if activeDel != nil {
		convID = activeDel.ConversationID
		currentWatermark = activeDel.HistoryCompactedThroughSeq
	}
	if convID <= 0 {
		return false
	}
	var uncompactedTurns int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM coreb_messages
		WHERE project_id=$1 AND conversation_id=$2 AND role='user' AND seq>$3`,
		r.project, convID, currentWatermark).Scan(&uncompactedTurns); err != nil {
		return false
	}
	if uncompactedTurns <= historyCompactKeepRecentTurns {
		return false
	}
	observedNonSource := budget.FixedOverhead
	if delta := lastWireBytes - estSourceBytes; delta > observedNonSource {
		observedNonSource = delta
	}
	nonSourceThreshold := historyCompactNonSourceMinBytes
	if pct := (budget.Available * 35) / 100; pct > 0 && pct < nonSourceThreshold {
		nonSourceThreshold = pct
	}
	shouldAdvance := sourceCompacted ||
		(uncompactedTurns >= historyCompactKeepRecentTurns+historyCompactMinDeltaTurns && observedNonSource >= nonSourceThreshold)
	if !shouldAdvance {
		return false
	}
	var targetSeq int64
	err := tx.QueryRowContext(ctx, `SELECT seq FROM coreb_messages
		WHERE project_id=$1 AND conversation_id=$2 AND role='user'
		ORDER BY seq DESC OFFSET $3 LIMIT 1`,
		r.project, convID, historyCompactKeepRecentTurns).Scan(&targetSeq)
	if err != nil || targetSeq <= currentWatermark {
		return false
	}
	if activeDel != nil {
		activeDel.HistoryCompactedThroughSeq = targetSeq
	} else {
		r.HistoryCompactedThroughSeq = targetSeq
	}
	return true
}

// freezeRunSnapshotTx builds and freezes a FixedSnapshot for the run's current
// audience role and task focus using step-wise epoch folding.
// Pins are emitted in strictly ascending append-only order (seed sources first,
// then Actions[0..n-1] chronologically) so historical citation indices never
// shift as new actions append.
func (s *Service) freezeRunSnapshotTx(ctx context.Context, tx *sql.Tx, r *run) (int64, error) {
	seed, err := s.loadInitial(ctx, tx, r.project, r.plan)
	if err != nil {
		return 0, err
	}
	foldedInputs, foldedStdouts, err := s.selectEpochFolding(ctx, tx, r)
	if err != nil {
		return 0, err
	}
	pins := make([]contextmanager.FixedSourceV2, 0, len(seed.TypedSources)+len(r.Actions)*3)
	for _, record := range seed.TypedSources {
		pins = append(pins, record.FixedSourceV2)
	}
	for i, action := range r.Actions {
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
		if r.plan.ContextStderr {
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
