package exportcheck

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
)

// ObservationRef is a display label and the parent output digest. It carries
// no authority to record evidence in the ledger.
type ObservationRef struct {
	ID      string `json:"id"`
	Control string `json:"control"`
	Digest  string `json:"digest"`
}

// observationRefs lists the observations this run actually made, in commit order.
// Nothing is synthesised: a control that ran without producing an observation
// contributes nothing, so a model cannot cite a run that did not happen.
func observationRefs(r run) []ObservationRef {
	refs := make([]ObservationRef, 0, len(r.Actions))
	for _, action := range r.Actions {
		if action.Observation == nil || action.Observation.ObservationID <= 0 {
			continue
		}
		refs = append(refs, ObservationRef{
			ID:      observationLabel(action.Observation.ObservationID),
			Control: action.Control,
			Digest:  action.Observation.SHA256,
		})
	}
	return refs
}

// admitQuestion turns a model proposal into a ledger entry, or rejects it.
//
// Source identity is resolved from the successful invocation before admission.
func admitQuestion(r run, raw json.RawMessage) (question.Question, *question.Ledger, error) {
	step, err := agentruntime.ValidateQuestionProposalRaw(raw)
	if err != nil {
		return question.Question{}, nil, platform.Reason(platform.ErrInvalid, "question_proposal_malformed")
	}
	ledger0 := r.ledger
	if ledger0 == nil {
		ledger0 = question.NewLedger()
	}
	// A declined proposal is a legal answer: the agent looked and found nothing
	// worth asking. It records nothing and ends the run.
	if step.Decline {
		return question.Question{}, ledger0, nil
	}
	raised, observed, err := resolveQuestionCitation(r.questionSources, step.RaisedBy)
	if err != nil {
		if contractReason(err) == "ledger_citation_not_delivered" {
			return question.Question{}, nil, r.citationRejection(step.RaisedBy)
		}
		return question.Question{}, nil, err
	}
	label := evidenceLabel(*raised)
	key := label
	if r.plan.DelegationContract == SpecialistDelegationContract {
		// An observation can motivate several distinct research questions. Keep
		// source identity in RaisedRef, not in the question's identity. A repeated
		// statement still cannot manufacture another open assignment.
		statement := strings.Join(strings.Fields(step.Statement), " ")
		for _, previous := range ledger0.All() {
			if strings.Join(strings.Fields(previous.Statement), " ") == statement {
				return question.Question{}, nil, platform.Reason(platform.ErrConflict, "question_already_raised")
			}
		}
		key = fmt.Sprintf("q-%x", sha256.Sum256([]byte(statement)))
	}
	// The ledger the round was opened with is the one the proposal is admitted
	// into, so the new event continues the stored sequence instead of colliding
	// with it.
	ledger := ledger0
	if _, err := question.Admit(ledger, question.Proposal{
		Key:       key,
		Statement: step.Statement,
		Lenses:    step.Lenses,
		RaisedBy:  label,
		RaisedRef: raised,
		Checks:    proposalChecks(step.Checks),
		Rationale: step.Rationale,
	}, observed); err != nil {
		return question.Question{}, nil, err
	}
	admitted, ok := ledger.Get(key)
	if !ok {
		return question.Question{}, nil, platform.Reason(platform.ErrConflict, "question_was_not_recorded")
	}
	return admitted, ledger, nil
}

func proposalChecks(names []string) []question.CheckKind {
	out := make([]question.CheckKind, 0, len(names))
	for _, name := range names {
		out = append(out, question.CheckKind(name))
	}
	return out
}

// QuestionBrief is the compact view of a question that fits in a round message:
// what was asked, where it stands, and which checks it still owes. The full
// record stays in the ledger.
type QuestionBrief struct {
	Key             string                   `json:"key"`
	Statement       string                   `json:"statement"`
	State           string                   `json:"state"`
	Pending         []string                 `json:"pending_checks,omitempty"`
	Unperformed     []string                 `json:"unperformed_checks,omitempty"`
	LegacyLabelOnly bool                     `json:"legacy_label_only,omitempty"`
	LabelOnlyChecks []string                 `json:"label_only_checks,omitempty"`
	RaisedSource    *QuestionSourceIdentity  `json:"raised_source,omitempty"`
	CompletedChecks []CompletedQuestionCheck `json:"completed_checks,omitempty"`
	// RecordFindingOutcome is the only question_outcome a record_finding for
	// this question would be admitted with right now. Empty means none: the
	// question must be checked, reopened or corrected first. It is derived from
	// the same preconditions findingEvidenceForOutcome enforces, so a request in
	// the other direction is not discovered by refusal.
	RecordFindingOutcome string `json:"record_finding_outcome,omitempty"`
}

// QuestionSourceIdentity exposes only the stable public object identity needed
// to find a source in the current turn. Invocation and snapshot coordinates
// remain private to the ledger and authorization path.
type QuestionSourceIdentity struct {
	Kind    string `json:"kind"`
	ID      int64  `json:"id"`
	Version int64  `json:"version"`
}

// CompletedQuestionCheck links one settled ledger check to its observation
// identity without exposing historical citation indexes.
type CompletedQuestionCheck struct {
	Check    string `json:"check"`
	Outcome  string `json:"outcome"`
	Evidence string `json:"evidence"`
}

// recordableFindingOutcome mirrors the preconditions of findingEvidenceForOutcome.
// It answers "which outcome would be admitted right now" without resolving
// citations, so the round message can state it instead of letting the model find
// out by being refused and losing the run.
func recordableFindingOutcome(q question.Question) string {
	if q.RaisedRef == nil || len(q.Checks) == 0 {
		return ""
	}
	bound, contradictions := 0, 0
	for _, check := range q.Checks {
		if check.Evidence == "" && check.Ref == nil && check.Outcome == "" && check.Basis == "" {
			continue // declared but never performed
		}
		if check.Evidence == "" || check.Ref == nil || check.Ref.Kind != "observation" {
			return ""
		}
		switch check.Outcome {
		case question.Supports, question.Contradicts, question.Inconclusive:
		default:
			return ""
		}
		if check.Outcome != question.Inconclusive && check.Basis == "" {
			return ""
		}
		if check.Outcome == question.Contradicts {
			contradictions++
		}
		bound++
	}
	if bound == 0 {
		return ""
	}
	switch q.State {
	case question.Answered:
		for _, check := range q.Checks {
			if check.Ref != nil && check.Outcome != question.Supports {
				return ""
			}
		}
		return string(question.Supports)
	case question.Refuted:
		if contradictions > 0 {
			return string(question.Contradicts)
		}
	}
	return ""
}

func questionBriefs(ledger *question.Ledger) []QuestionBrief {
	if ledger == nil {
		return nil
	}
	questions := ledger.All()
	if len(questions) == 0 {
		return nil
	}
	out := make([]QuestionBrief, 0, len(questions))
	for _, q := range questions {
		brief := QuestionBrief{Key: q.Key, Statement: q.Statement, State: string(q.State), LegacyLabelOnly: q.RaisedRef == nil}
		for _, check := range q.Checks {
			if check.Evidence == "" {
				brief.Pending = append(brief.Pending, string(check.Kind))
			} else if check.Ref == nil {
				brief.LabelOnlyChecks = append(brief.LabelOnlyChecks, string(check.Kind))
			}
		}
		out = append(out, brief)
	}
	return out
}

// questionBriefsAtVersion preserves the historical question view for versions
// 0 and 1. Version 2 adds explicit public evidence identities for model-facing
// citation selection. Version 3 retains those identities and labels checks on
// settled questions as unperformed, rather than suggesting they remain actions
// that can be checked. Unknown versions fail closed to the legacy projection
// and are rejected separately by Plan validation.
func questionBriefsAtVersion(ledger *question.Ledger, version int) []QuestionBrief {
	briefs := questionBriefs(ledger)
	if version != ResearchStateVersionV2 && version != ResearchStateVersionV3 || ledger == nil || len(briefs) == 0 {
		return briefs
	}
	byKey := make(map[string]question.Question, len(ledger.All()))
	for _, q := range ledger.All() {
		byKey[q.Key] = q
	}
	for i := range briefs {
		q := byKey[briefs[i].Key]
		if version == ResearchStateVersionV3 {
			briefs[i].RecordFindingOutcome = recordableFindingOutcome(q)
		}
		if version == ResearchStateVersionV3 && q.State != question.Open {
			briefs[i].Unperformed = briefs[i].Pending
			briefs[i].Pending = nil
		}
		if q.RaisedRef != nil {
			briefs[i].RaisedSource = &QuestionSourceIdentity{
				Kind: q.RaisedRef.Kind, ID: q.RaisedRef.ID, Version: q.RaisedRef.Version,
			}
		}
		for _, check := range q.Checks {
			// Evidence labels alone are legacy bookkeeping, not proof that a
			// completed check has a bound source identity.
			if check.Evidence == "" || check.Ref == nil {
				continue
			}
			briefs[i].CompletedChecks = append(briefs[i].CompletedChecks, CompletedQuestionCheck{
				Check: string(check.Kind), Outcome: string(check.Outcome), Evidence: evidenceLabel(*check.Ref),
			})
		}
	}
	return briefs
}

// questionsFor reads the project ledger in its own short transaction. It is a
// read: nothing here may move a question's state.
func (s *Service) questionsFor(ctx context.Context, project, runID int64) (*question.Ledger, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return loadLedger(ctx, tx, project, runID)
}

// recordQuestionCheck writes one completed check and lets the ledger decide what
// it means. The model reports evidence and a verdict; it never states the
// conclusion, so "answered" and "refuted" are always derived from the check set.
func recordQuestionCheck(r run, raw json.RawMessage) (question.Question, *question.Ledger, error) {
	step, err := agentruntime.ValidateQuestionCheckRaw(raw)
	if err != nil {
		return question.Question{}, nil, platform.Reason(platform.ErrInvalid, "question_check_malformed")
	}
	if r.ledger == nil {
		return question.Question{}, nil, platform.Reason(platform.ErrConflict, "question_ledger_missing")
	}
	// A check may only cite an observation this run actually made. Without this,
	// a model could refute a question by naming evidence that never existed, and
	// the ledger would record the refutation as if it were supported.
	ref, observed, err := resolveQuestionCitation(r.questionSources, step.Evidence)
	if err != nil {
		return question.Question{}, nil, err
	}
	ledger := r.ledger
	record := ledger.Record
	if q, ok := ledger.Get(step.QuestionKey); ok && q.State == question.Refuted && r.plan.RevisionContract == ResearchRevisionContract {
		record = ledger.Supplement
	}
	if _, err := record(step.QuestionKey, question.Check{
		Kind:     question.CheckKind(step.Check),
		Evidence: observationLabel(ref.ID),
		Ref:      ref,
		Outcome:  question.Outcome(step.Outcome),
		Basis:    step.Basis,
	}, observed...); err != nil {
		return question.Question{}, nil, err
	}
	current, ok := ledger.Get(step.QuestionKey)
	if !ok {
		return question.Question{}, nil, platform.Reason(platform.ErrConflict, "question_unknown")
	}
	if err := closeIfSettled(ledger, current); err != nil {
		return question.Question{}, nil, err
	}
	settled, _ := ledger.Get(step.QuestionKey)
	return settled, ledger, nil
}

// closeIfSettled applies the derivation the ledger already enforces: one
// contradiction refutes, every check supporting answers, anything else stays
// open. A refused close is not an error here: it means the question is simply
// not settled yet.
func closeIfSettled(ledger *question.Ledger, q question.Question) error {
	for _, check := range q.Checks {
		if check.Outcome == question.Contradicts && check.Evidence != "" {
			_, err := ledger.Close(q.Key, question.Refuted, "contradicted by "+string(check.Kind))
			if err != nil && !isNotSettled(err) {
				return err
			}
			return nil
		}
	}
	_, err := ledger.Close(q.Key, question.Answered, "")
	if err != nil && !isNotSettled(err) {
		return err
	}
	return nil
}

// notSettledReasons are the ledger's ways of saying "the checks do not decide
// this yet". They are a normal state during research, not failures.
var notSettledReasons = []string{
	"question_checks_incomplete",
	"question_checks_inconclusive",
	"question_has_a_contradicting_check",
	"question_refutation_needs_a_contradicting_check",
	"question_is_closed",
}

func isNotSettled(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	for _, reason := range notSettledReasons {
		if strings.Contains(text, reason) {
			return true
		}
	}
	return false
}

// applyResearchStep runs one round of the combined profile: the model decides
// whether to ask, to check, to act or to stop, and the platform applies the same
// rules regardless of which it chose.
func (s *Service) applyResearchStep(ctx context.Context, r *run, proposal *Round, raw json.RawMessage, revision int64) error {
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil {
		// Keep the rejected body in the local log: without it, every shape
		// mismatch costs another provider call to diagnose.
		log.Printf("research run %d: research-step rejected (%v): %.400s", r.id, err, string(raw))
		return s.transition(ctx, r, "blocked", "research_step_malformed")
	}
	proposal.State = "decided"
	r.ConversationRevision = revision
	proposal.Rationale = step.Thought
	// A new decision replaces whatever the last refusal said; if this one is
	// refused too, refusalRetry fills the notice again.
	r.RefusalNotice = ""
	ledger, loadErr := s.questionsFor(ctx, r.project, r.id)
	if loadErr != nil {
		return s.admissionError(ctx, r, loadErr, "question_ledger_load")
	}
	r.ledger = ledger
	if step.BlackboardNote != nil && !(step.Kind == agentruntime.StepAct && step.Action != nil && step.Action.Tool == UpdateBlackboardControl) {
		applyBlackboardSidecar(r, r.activeDelegation(), step.BlackboardNote)
	}

	switch step.Kind {
	case agentruntime.StepPropose:
		rawProposal, encodeErr := proposalBlockJSON(step.Proposal)
		if encodeErr != nil {
			return s.transition(ctx, r, "blocked", "research_step_malformed")
		}
		admitted, admitErr := s.writeQuestionDecision(ctx, r, agentruntime.QuestionProposal, rawProposal)
		if admitErr != nil {
			log.Printf("research run %d: proposal rejected: %v", r.id, admitErr)
			if retried, retryErr := s.refusalRetry(ctx, r, "question_step_rejected", admitErr); retried || retryErr != nil {
				return retryErr
			}
			return s.transition(ctx, r, "blocked", "question_step_rejected")
		}
		if admitted.Key != "" {
			proposal.Hypothesis = admitted.Statement
		}
	case agentruntime.StepCheck:
		rawCheck, encodeErr := checkBlockJSON(step.Check)
		if encodeErr != nil {
			return s.transition(ctx, r, "blocked", "research_step_malformed")
		}
		settled, checkErr := s.writeQuestionDecision(ctx, r, agentruntime.QuestionCheck, rawCheck)
		if checkErr != nil {
			log.Printf("research run %d: check rejected: %v", r.id, checkErr)
			if retried, retryErr := s.refusalRetry(ctx, r, "question_step_rejected", checkErr); retried || retryErr != nil {
				return retryErr
			}
			return s.transition(ctx, r, "blocked", "question_step_rejected")
		}
		proposal.Judgment = string(settled.State)
	case agentruntime.StepAct:
		if step.Action == nil {
			return s.transition(ctx, r, "blocked", "research_step_malformed")
		}
		if r.plan.RevisionContract == ResearchRevisionContract && (step.Action.Tool == ReopenQuestionControl ||
			step.Action.Tool == ReviseFindingControl || step.Action.Tool == CorrectCheckControl) {
			if err := s.applyResearchRevision(ctx, r, step); err != nil {
				return s.admissionError(ctx, r, err, "research_revision_admission")
			}
			return nil
		}
		if step.Action.Tool == RecordFindingControl {
			if err := s.recordModelFinding(ctx, r, step); err != nil {
				return s.admissionError(ctx, r, err, "finding_admission")
			}
			return nil
		}
		if step.Action.Tool == SettleAndRecordFindingControl {
			if err := s.settleAndRecordModelFinding(ctx, r, step); err != nil {
				return s.admissionError(ctx, r, err, "finding_admission")
			}
			return nil
		}
		if step.Action.Tool == VerifierContract {
			return s.admissionError(ctx, r, platform.Reason(platform.ErrInvalid, "verify_finding_tool_name_invalid"), "finding_verification")
		}
		if step.Action.Tool == VerifyFindingControl {
			active := r.activeDelegation()
			last := r.Invocations[len(r.Invocations)-1]
			if _, err := s.admitFindingVerifications(ctx, r, active, last, step); err != nil {
				return s.admissionError(ctx, r, err, "finding_verification")
			}
			return s.transition(ctx, r, "pending_model", "")
		}
		if step.Action.Tool == UpdateBlackboardControl {
			if err := admitBlackboardUpdate(r, r.activeDelegation(), step.Action.Arguments); err != nil {
				return s.admissionError(ctx, r, err, "blackboard_update")
			}
			return s.transition(ctx, r, "pending_model", "")
		}
		if step.Action.Tool == DelegateParallelControl && r.plan.parallelDelegationEnabled() {
			parentOrd := 0
			parentCap, parentEpoch := r.ModelCapability, r.CapabilityEpoch
			if active := r.activeDelegation(); active != nil {
				parentOrd = active.Ordinal
				parentCap, parentEpoch = active.Pin.Capability, active.Pin.CapabilityEpoch
			}
			if _, err := r.beginParallelDelegation(parentOrd, step.Action.Arguments, step.Thought, proposal.ID, r.ConversationID, r.ConversationRevision, r.CurrentSnapshot, parentCap, parentEpoch); err != nil {
				return s.admissionError(ctx, r, err, "specialist_admission")
			}
			return s.transition(ctx, r, "awaiting_model", "")
		}
		name := strings.TrimPrefix(step.Action.Tool, "delegate_")
		_, isSpecialist := r.plan.specialist(name)
		if strings.HasPrefix(step.Action.Tool, "delegate_") && isSpecialist && r.plan.DelegationContract == SpecialistDelegationContract {
			if err := r.beginDelegation(name, step.Action.Arguments, step.Thought); err != nil {
				return s.admissionError(ctx, r, err, "specialist_admission")
			}
			return s.transition(ctx, r, "pending_model", "")
		}
		if r.plan.responseInput(step.Action.Tool) != nil || r.plan.materialQuery(step.Action.Tool) != nil || r.plan.httpExperiment(step.Action.Tool) != nil || r.plan.binaryReplay(step.Action.Tool) != nil {
			if err := s.admitControlArguments(ctx, r, step.Action.Tool, step.Thought, "", step.Citations, nil, step.Action.Arguments); err != nil {
				return s.admissionError(ctx, r, err, responseInputAdmissionReason(err))
			}
			return nil
		}
		if len(step.Action.Arguments) != 0 {
			if commissionCounterFixture && r.misaddressedSample(step, raw) {
				if reserved, err := s.retrySampleChoice(ctx, r, proposal, raw); reserved || err != nil {
					return err
				}
			}
			if r.plan.hasParameterizedControl() || r.activeDelegation() != nil {
				return s.admissionError(ctx, r, platform.Reason(platform.ErrInvalid, "unknown_or_fixed_control"), "control_arguments_unsupported")
			}
			return s.transition(ctx, r, "blocked", "control_arguments_unsupported")
		}
		return s.admitControl(ctx, r, step.Action.Tool, step.Thought, "", step.Citations, nil)
	case agentruntime.StepFinish:
		proposal.Judgment = "finished"
		if r.activeDelegation() != nil {
			sources, err := s.delegationSources(ctx, *r, *proposal, step.Citations)
			if err != nil {
				return s.admissionError(ctx, r, err, "specialist_result_sources")
			}
			r.activeDelegation().Evidence = sources
			if err := r.returnDelegation("returned", step.Summary, proposal.ID, step.Citations); err != nil {
				return err
			}
			return s.transition(ctx, r, "pending_model", "")
		}
		return s.transition(ctx, r, "finished", "model_finished")
	}
	if assignment := r.activeDelegation(); assignment != nil {
		sp, ok := r.plan.specialist(assignment.Specialist)
		if !ok {
			return platform.ErrConflict
		}
		if r.assignedCalls(assignment.Ordinal) >= sp.MaxCalls || len(r.Invocations)+1 >= r.plan.MaxCalls {
			if err := r.returnDelegation("budget_exhausted", "", 0, nil); err != nil {
				return err
			}
			return s.transition(ctx, r, "pending_model", "")
		}
	}
	if len(r.Invocations) >= r.plan.MaxCalls {
		// The run stopped because the call allowance ran out, not because the model
		// chose to stop: there is no finish turn and therefore no coverage
		// statement. Recording it as finished would let a truncated run be counted
		// as a completed one.
		return s.transition(ctx, r, "budget_exhausted", "question_budget_reached")
	}
	// The round that just ended left the run in awaiting_model. Sending the next
	// round requires the state a dispatch is defined for, and the projection
	// guard checks exactly that.
	if err := s.transition(ctx, r, "pending_model", ""); err != nil {
		return err
	}
	return s.sendRound(ctx, r)
}

// proposalBlockJSON rewrites the combined step's proposal into the shape the
// ledger admits, so one admission path serves both contracts.
func proposalBlockJSON(block *agentruntime.ResearchProposalBlock) (json.RawMessage, error) {
	if block == nil {
		return nil, platform.Reason(platform.ErrInvalid, "research_step_malformed")
	}
	return json.Marshal(map[string]any{
		"schema_version": 1,
		"statement":      block.Statement,
		"lenses":         block.Lenses,
		"raised_by":      block.RaisedBy,
		"checks":         block.Checks,
		"rationale":      block.Rationale,
	})
}

func checkBlockJSON(block *agentruntime.ResearchCheckBlock) (json.RawMessage, error) {
	if block == nil {
		return nil, platform.Reason(platform.ErrInvalid, "research_step_malformed")
	}
	return json.Marshal(map[string]any{
		"schema_version": 1,
		"question_key":   block.QuestionKey,
		"check":          block.Check,
		"evidence":       block.Evidence,
		"outcome":        block.Outcome,
		"basis":          block.Basis,
	})
}
