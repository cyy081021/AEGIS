package exportcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

// SettleAndRecordFindingControl is a Coordinator-only composite application
// action under finding-assessment@2 that atomically executes propose + 1..4
// checks + record_finding in a single database transaction with zero reduction
// in ledger, evidence-citation, or claim-grounding verification standards.
const SettleAndRecordFindingControl = "settle_and_record_finding"

type settleAndRecordArgs struct {
	Proposal json.RawMessage            `json:"proposal"`
	Checks   []json.RawMessage          `json:"checks"`
	Finding  map[string]json.RawMessage `json:"finding"`
}

func decodeSettleAndRecordArgs(args map[string]json.RawMessage) (settleAndRecordArgs, error) {
	cleaned := make(map[string]json.RawMessage, len(args))
	for k, v := range args {
		if k == "citations" {
			continue
		}
		cleaned[k] = v
	}
	raw, err := json.Marshal(cleaned)
	if err != nil || len(raw) > 20000 {
		return settleAndRecordArgs{}, platform.Reason(platform.ErrInvalid, "finding_arguments_invalid")
	}
	var out settleAndRecordArgs
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if decErr := dec.Decode(&out); decErr != nil || dec.Decode(new(any)) != io.EOF {
		log.Printf("settle_and_record_finding arguments invalid: %v", decErr)
		return settleAndRecordArgs{}, platform.Reason(platform.ErrInvalid, "finding_arguments_invalid")
	}
	if len(out.Proposal) == 0 || string(out.Proposal) == "null" ||
		len(out.Checks) == 0 || len(out.Checks) > 4 || len(out.Finding) == 0 {
		return settleAndRecordArgs{}, platform.Reason(platform.ErrInvalid, "finding_assessment_incomplete")
	}
	return out, nil
}

func (s *Service) settleAndRecordModelFinding(ctx context.Context, r *run, step agentruntime.ResearchStepValue) error {
	if r.plan.FindingsContract != FindingAssessmentContractV2 || r.activeDelegation() != nil ||
		step.Action == nil || step.Action.Tool != SettleAndRecordFindingControl {
		return platform.Reason(platform.ErrInvalid, "finding_control_unavailable")
	}
	req, err := decodeSettleAndRecordArgs(step.Action.Arguments)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return err
	}
	if current.revision != r.revision || current.state != "awaiting_model" || len(current.Invocations) == 0 || current.activeDelegation() != nil {
		return platform.ErrConflict
	}
	turn := current.Invocations[len(current.Invocations)-1]
	if len(r.Invocations) == 0 || turn.ID != r.Invocations[len(r.Invocations)-1].ID || turn.Snapshot != current.CurrentSnapshot {
		return platform.ErrConflict
	}
	for _, grant := range []struct {
		key   string
		epoch int64
	}{{agentcap.ModelInvokeKey, current.ModelEpoch}, {current.ModelCapability, current.CapabilityEpoch}} {
		actual, err := agentcap.GrantEpoch(ctx, tx, r.project, grant.key)
		if err != nil {
			return err
		}
		if actual != grant.epoch {
			return platform.ErrForbidden
		}
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT m.content FROM coreb_invocations i JOIN coreb_conversations c
		ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant')
		WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND i.state='succeeded'
		AND c.actor=$4 AND c.actor_generation=$5 AND i.actor_generation=$5 AND c.state='open'
		AND c.revision=$6 AND c.next_seq=i.user_seq+2 AND clock_timestamp()<$7 FOR SHARE OF c,i`,
		current.project, turn.ID, current.ConversationID, current.actor, current.epoch, r.ConversationRevision, current.deadline).Scan(&raw)
	if err != nil {
		return err
	}
	actualStep, err := agentruntime.ValidateResearchStepRaw(raw)
	want, _ := json.Marshal(step)
	got, _ := json.Marshal(actualStep)
	if err != nil || !bytes.Equal(want, got) {
		return platform.Reason(platform.ErrConflict, "finding_receipt_mismatch")
	}
	delivered, err := s.Conversation.DeliveredFixedCitations(ctx, tx, current.project, current.ConversationID, turn.ID, turn.Snapshot)
	if err != nil {
		return err
	}
	proposalSources, err := questionEvidenceForDecision(current, turn, delivered, agentruntime.QuestionProposal)
	if err != nil {
		return err
	}
	checkSources, err := questionEvidenceForDecision(current, turn, delivered, agentruntime.QuestionCheck)
	if err != nil {
		return err
	}
	ledger, err := loadLedger(ctx, tx, current.project, current.id)
	if err != nil {
		return err
	}
	work := current
	work.ledger = ledger
	work.questionSources = proposalSources

	// 1. Validate and admit proposal through the exact standard ledger path.
	var propMap map[string]any
	if err := json.Unmarshal(req.Proposal, &propMap); err != nil || propMap == nil {
		return platform.Reason(platform.ErrInvalid, "question_proposal_malformed")
	}
	propMap["schema_version"] = 1
	propPayload, err := json.Marshal(propMap)
	if err != nil {
		return err
	}
	admitted, nextLedger, err := admitQuestion(work, propPayload)
	if err != nil {
		return err
	}
	if admitted.Key == "" {
		return platform.Reason(platform.ErrInvalid, "question_proposal_malformed")
	}
	work.ledger = nextLedger
	work.questionSources = checkSources

	// 2. Record each check through the exact standard check & observation-only ledger path.
	updatedLedger, err := applySettleChecks(work, admitted.Key, req.Checks)
	if err != nil {
		return err
	}
	work.ledger = updatedLedger

	q, ok := work.ledger.Get(admitted.Key)
	if !ok {
		return platform.Reason(platform.ErrConflict, "finding_question_missing")
	}
	for _, existing := range current.ModelFindings {
		if existing.Assessment.QuestionKey == q.Key {
			return platform.Reason(platform.ErrConflict, "finding_already_recorded")
		}
	}

	// 3. Validate finding assessment with auto-filled question_key and strict contract rules.
	findingArgs := make(map[string]json.RawMessage, len(req.Finding)+1)
	for k, v := range req.Finding {
		findingArgs[k] = v
	}
	qKeyJSON, _ := json.Marshal(q.Key)
	findingArgs["question_key"] = qKeyJSON
	if _, hasOut := findingArgs["question_outcome"]; !hasOut {
		if derivedOut := recordableFindingOutcome(q); derivedOut != "" {
			outJSON, _ := json.Marshal(derivedOut)
			findingArgs["question_outcome"] = outJSON
		}
	}
	assessment, err := decodeFindingAssessmentForContract(findingArgs, FindingAssessmentContractV2)
	if err != nil {
		return err
	}

	// 4. Verify delivered & cited evidence and anti-hallucination claim identifiers.
	evidence, err := findingEvidenceForOutcome(q, proposalSources, step.Citations, assessment.QuestionOutcome)
	if err != nil {
		return err
	}
	if err := s.verifyClaimInCitedEvidence(ctx, tx, current, assessment, evidence); err != nil {
		return err
	}

	// 5. Persist ledger, finding, graph sync, and checkpoint atomically in one transaction.
	if err := saveLedger(ctx, tx, current.project, current.id, work.ledger); err != nil {
		return err
	}
	if err := syncQuestionGraphTx(ctx, tx, current, q); err != nil {
		return err
	}
	var links []research.AgentFindingEvidence
	for _, e := range evidence {
		if e.Kind != "observation" {
			continue
		}
		for _, a := range current.Actions {
			if o := a.Observation; o != nil && o.ObservationID == e.ID {
				var linkID int64
				if err := tx.QueryRowContext(ctx, `SELECT id FROM observation_evidence WHERE project_id=$1 AND evidence_id=$2 AND observation_id=$3 AND observation_version=$4`,
					current.project, o.EvidenceID, e.ID, e.Version).Scan(&linkID); err != nil {
					return err
				}
				links = append(links, research.AgentFindingEvidence{ObservationID: e.ID, ObservationVersion: e.Version, LinkID: linkID})
			}
		}
	}
	questionBasis := freezeFindingQuestion(q)
	public, err := json.Marshal(struct {
		Contract   string                `json:"contract"`
		Assessment FindingAssessment     `json:"assessment"`
		Evidence   []FindingEvidence     `json:"evidence"`
		Question   *FindingQuestionBasis `json:"question,omitempty"`
	}{FindingAssessmentContractV2, assessment, evidence, questionBasis})
	if err != nil {
		return err
	}
	record, err := research.RecordAgentFindingTx(ctx, tx, current.project, current.plan.GoalID, current.plan.GoalVersion, current.id, turn.ID, public, assessment.Title, links)
	if err != nil {
		return err
	}
	if err := syncFindingGraphTx(ctx, tx, current, assessment.QuestionKey, record); err != nil {
		return err
	}
	r.ledger = work.ledger
	r.ModelFindings = append(r.ModelFindings, ModelFinding{
		Contract: FindingAssessmentContractV2, Assessment: assessment, Record: record,
		Evidence: evidence, InvocationID: turn.ID, SnapshotID: turn.Snapshot, Question: questionBasis,
	})
	if err := s.save(ctx, tx, r, "pending_model", ""); err != nil {
		return err
	}
	return tx.Commit()
}

func applySettleChecks(work run, questionKey string, checks []json.RawMessage) (*question.Ledger, error) {
	// Record each check through the standard check & observation-only ledger path.
	// If an earlier check in the same atomic batch already settled the question
	// (either Answered via all required "supports" checks, or Refuted via a
	// "contradicts" check), accept a subsequent corroborating check of the SAME
	// polarity after validating its schema and delivered observation reference,
	// rather than rejecting with question_is_closed. Conflicting polarities
	// still fail closed with question_is_closed.
	for _, rawChk := range checks {
		var chkMap map[string]any
		if err := json.Unmarshal(rawChk, &chkMap); err != nil || chkMap == nil {
			return nil, platform.Reason(platform.ErrInvalid, "question_check_malformed")
		}
		chkMap["schema_version"] = 1
		chkMap["question_key"] = questionKey
		chkPayload, err := json.Marshal(chkMap)
		if err != nil {
			return nil, err
		}
		if curQ, exists := work.ledger.Get(questionKey); exists && (curQ.State == question.Refuted || curQ.State == question.Answered) {
			parsedChk, valErr := agentruntime.ValidateQuestionCheckRaw(chkPayload)
			if valErr != nil {
				return nil, platform.Reason(platform.ErrInvalid, "question_check_malformed")
			}
			corroborates := (curQ.State == question.Refuted && parsedChk.Outcome == "contradicts") ||
				(curQ.State == question.Answered && parsedChk.Outcome == "supports")
			if !corroborates {
				return nil, platform.Reason(platform.ErrConflict, "question_is_closed")
			}
			if _, _, evErr := resolveQuestionCitation(work.questionSources, parsedChk.Evidence); evErr != nil {
				return nil, evErr
			}
			continue
		}
		_, updatedLedger, err := recordQuestionCheck(work, chkPayload)
		if err != nil {
			return nil, err
		}
		work.ledger = updatedLedger
	}
	return work.ledger, nil
}

func settleFindingGuidance(r run) string {
	if r.plan.FindingsContract != FindingAssessmentContractV2 || r.plan.DelegationContract != SpecialistDelegationContract || r.activeDelegation() != nil {
		return ""
	}
	return "FAST ATOMIC RECORDING: When all observations (obs:N) needed to prove a finding are already delivered in this turn, you may use act tool \"settle_and_record_finding\" instead of 4 separate propose/check/record_finding turns. Arguments: {\"proposal\":{\"statement\":\"...\",\"raised_by\":\"obs:N\",\"checks\":[\"reproduce\",\"mechanism\"]},\"checks\":[{\"check\":\"reproduce\",\"evidence\":\"obs:N\",\"outcome\":\"supports\",\"basis\":\"...\"},...],\"finding\":{\"question_outcome\":\"supports\",\"title\":\"...\",\"severity\":\"high\",\"severity_basis\":\"...\",\"impact\":\"...\",\"conditions\":[\"...\"],\"reproduction\":[\"...\"],\"remediation\":\"...\"}} plus top-level citations to every referenced observation/material (NEVER put \"citations\" inside action, proposal, checks, or finding). Keep each field concise (<=300 chars) so the JSON stays compact and balanced. All ledger, evidence-citation, and claim-grounding checks apply identically in one atomic transaction. "
}
