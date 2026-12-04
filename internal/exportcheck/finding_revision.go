package exportcheck

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

const ResearchRevisionContract = "research-revision@1"
const FindingRevisionContract = "finding-revision@1"
const ReopenQuestionControl = "reopen_question"
const ReviseFindingControl = "revise_finding"
const CorrectCheckControl = "correct_question_check"

// Revision is an Agent assessment, never an independent Review or Acceptance.
// Previous points to the immutable assessment that this one supersedes.
type FindingRevisionBasis struct {
	Contract    string                      `json:"contract"`
	Disposition string                      `json:"disposition"`
	Reason      string                      `json:"reason"`
	Previous    research.AgentFindingRecord `json:"previous"`
}

type reopenQuestionArguments struct {
	QuestionKey string `json:"question_key"`
	Evidence    string `json:"evidence"`
	Reason      string `json:"reason"`
}

type correctCheckArguments struct {
	QuestionKey string `json:"question_key"`
	Check       string `json:"check"`
	Outcome     string `json:"outcome"`
	Basis       string `json:"basis"`
	Reason      string `json:"reason"`
}

type reviseFindingArguments struct {
	QuestionKey               string             `json:"question_key"`
	FindingID                 int64              `json:"finding_id"`
	ExpectedRevision          int64              `json:"expected_revision"`
	ExpectedConclusionVersion int64              `json:"expected_conclusion_version"`
	Disposition               string             `json:"disposition"`
	Reason                    string             `json:"reason"`
	Assessment                *FindingAssessment `json:"assessment,omitempty"`
}

func hasLaterFinding(findings []ModelFinding, index int) bool {
	for _, later := range findings[index+1:] {
		if later.Record.FindingID == findings[index].Record.FindingID {
			return true
		}
	}
	return false
}

func (p Plan) validateResearchRevision() error {
	if p.RevisionContract == "" {
		return nil
	}
	if p.RevisionContract != ResearchRevisionContract || p.FindingsContract != FindingAssessmentContractV2 || p.resultProfile() != agentruntime.ResearchStep {
		return platform.Reason(platform.ErrInvalid, "unsupported_research_revision")
	}
	for _, control := range p.controls() {
		if control.name == ReopenQuestionControl || control.name == ReviseFindingControl || control.name == CorrectCheckControl {
			return platform.Reason(platform.ErrInvalid, "reserved_revision_control")
		}
	}
	return nil
}

func revisionText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && !strings.ContainsRune(s, '\x00')
}

func decodeRevisionArguments(args map[string]json.RawMessage, target any) error {
	raw, err := json.Marshal(args)
	if err != nil || len(raw) > 16000 {
		return platform.ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		return platform.Reason(platform.ErrInvalid, "research_revision_arguments_invalid")
	}
	return nil
}

// The existing run, grants, Conversation receipt and fixed citations are locked
// with the question/Finding change and the run checkpoint. No second executor,
// model request, review or background reconciliation is introduced.
func (s *Service) applyResearchRevision(ctx context.Context, r *run, step agentruntime.ResearchStepValue) error {
	if r.plan.RevisionContract != ResearchRevisionContract || r.activeDelegation() != nil || step.Action == nil {
		return platform.Reason(platform.ErrInvalid, "research_revision_unavailable")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, turn, sources, err := s.lockRevisionDecision(ctx, tx, r, step)
	if err != nil {
		return err
	}
	current.ledger, err = loadLedger(ctx, tx, current.project, current.id)
	if err != nil {
		return err
	}
	next := *r
	next.ledger = current.ledger
	switch step.Action.Tool {
	case ReopenQuestionControl:
		var args reopenQuestionArguments
		if err := decodeRevisionArguments(step.Action.Arguments, &args); err != nil {
			return err
		}
		if !revisionText(args.QuestionKey, 100) || !revisionText(args.Reason, 1200) {
			return platform.ErrInvalid
		}
		ref, observed, err := resolveQuestionCitation(sources, args.Evidence)
		if err != nil {
			return err
		}
		if _, err := matchRevisionEvidence([]FindingEvidence{publicFindingEvidence(*ref)}, sources, step.Citations); err != nil {
			return err
		}
		if err := current.ledger.ReopenWithEvidence(args.QuestionKey, args.Reason, *ref, observed...); err != nil {
			return err
		}
		if err := saveLedger(ctx, tx, current.project, current.id, current.ledger); err != nil {
			return err
		}
	case CorrectCheckControl:
		var args correctCheckArguments
		if err := decodeRevisionArguments(step.Action.Arguments, &args); err != nil {
			return err
		}
		if !revisionText(args.QuestionKey, 100) || !revisionText(args.Reason, 1200) {
			return platform.ErrInvalid
		}
		q, ok := current.ledger.Get(args.QuestionKey)
		if !ok {
			return platform.Reason(platform.ErrInvalid, "question_unknown")
		}
		// Correct reinterprets the bound observation; it cannot silently use a
		// different source or an observation absent from this model delivery.
		for _, check := range q.Checks {
			if string(check.Kind) == args.Check && check.Ref != nil {
				if _, err := matchRevisionEvidence([]FindingEvidence{publicFindingEvidence(*check.Ref)}, sources, step.Citations); err != nil {
					return err
				}
			}
		}
		if _, err := current.ledger.Correct(args.QuestionKey, args.Reason, question.Check{
			Kind: question.CheckKind(args.Check), Outcome: question.Outcome(args.Outcome), Basis: args.Basis,
		}); err != nil {
			return err
		}
		if err := saveLedger(ctx, tx, current.project, current.id, current.ledger); err != nil {
			return err
		}
	case ReviseFindingControl:
		var args reviseFindingArguments
		if err := decodeRevisionArguments(step.Action.Arguments, &args); err != nil {
			return err
		}
		if !revisionText(args.QuestionKey, 100) || !revisionText(args.Reason, 1200) || args.FindingID <= 0 || args.ExpectedRevision <= 0 || args.ExpectedConclusionVersion <= 0 {
			return platform.ErrInvalid
		}
		if args.Disposition != "withdrawn" && args.Disposition != "revised" {
			return platform.Reason(platform.ErrInvalid, "finding_revision_disposition_invalid")
		}
		previous, found := latestModelFinding(current.ModelFindings, args.FindingID)
		if !found || previous.Assessment.QuestionKey != args.QuestionKey {
			return platform.Reason(platform.ErrInvalid, "finding_revision_not_owned")
		}
		if previous.Record.ConclusionVersion != args.ExpectedConclusionVersion || previous.Record.FindingRevision != args.ExpectedRevision {
			return platform.ErrConflict
		}
		q, ok := current.ledger.Get(args.QuestionKey)
		if !ok {
			return platform.ErrInvalid
		}
		newRef, ok := newerReopenEvidence(current, q.Key, previous.InvocationID)
		if !ok {
			// A corrected check stands in for new evidence: the finding was wrong
			// because the observation was read wrongly, and the correction records
			// that reading beside the original.
			newRef, ok = lastCorrectionEvidence(current, q.Key, previous.Question)
		}
		if !ok && !sameEvidenceReassessment(previous, q, args) {
			return platform.Reason(platform.ErrInvalid, "finding_revision_requires_new_observation")
		}
		assessment := previous.Assessment
		if args.Disposition == "withdrawn" {
			if args.Assessment != nil || (previous.Revision != nil && previous.Revision.Disposition == "withdrawn") {
				return platform.Reason(platform.ErrInvalid, "finding_withdrawal_invalid")
			}
		} else {
			if args.Assessment == nil || args.Assessment.QuestionKey != q.Key {
				return platform.Reason(platform.ErrInvalid, "finding_revision_assessment_missing")
			}
			raw, _ := json.Marshal(args.Assessment)
			var fields map[string]json.RawMessage
			_ = json.Unmarshal(raw, &fields)
			assessment, err = decodeFindingAssessmentForContract(fields, FindingAssessmentContractV2)
			if err != nil {
				return err
			}
			if _, err := findingEvidenceForOutcome(q, sources, step.Citations, assessment.QuestionOutcome); err != nil {
				return err
			}
		}
		required := append([]FindingEvidence(nil), previous.Evidence...)
		if ok {
			required = append(required, publicFindingEvidence(newRef))
		}
		if q.RaisedRef != nil {
			required = append(required, publicFindingEvidence(*q.RaisedRef))
		}
		for _, check := range q.Checks {
			if check.Ref != nil {
				required = append(required, publicFindingEvidence(*check.Ref))
			}
		}
		evidence, err := matchRevisionEvidence(required, sources, step.Citations)
		if err != nil {
			return err
		}
		links, err := revisionObservationLinks(ctx, tx, current, evidence)
		if err != nil {
			return err
		}
		basis := &FindingRevisionBasis{FindingRevisionContract, args.Disposition, args.Reason, previous.Record}
		frozenQuestion := freezeFindingQuestion(q)
		public, err := json.Marshal(struct {
			Contract   string                `json:"contract"`
			Assessment FindingAssessment     `json:"assessment"`
			Evidence   []FindingEvidence     `json:"evidence"`
			Question   *FindingQuestionBasis `json:"question"`
			Revision   *FindingRevisionBasis `json:"revision"`
		}{FindingRevisionContract, assessment, evidence, frozenQuestion, basis})
		if err != nil {
			return err
		}
		title := assessment.Title
		if args.Disposition == "withdrawn" {
			title = "Withdrawn Agent assessment: " + title
		}
		record, err := research.ReviseAgentFindingTx(ctx, tx, current.project, current.plan.GoalID, current.plan.GoalVersion, current.id, turn.ID, previous.Record, args.ExpectedRevision, public, title, links)
		if err != nil {
			return err
		}
		next.ModelFindings = append(append([]ModelFinding(nil), current.ModelFindings...), ModelFinding{Contract: FindingAssessmentContractV2, Assessment: assessment, Record: record, Evidence: evidence, InvocationID: turn.ID, SnapshotID: turn.Snapshot, Question: frozenQuestion, Revision: basis})
	default:
		return platform.ErrInvalid
	}
	if err := s.save(ctx, tx, &next, "pending_model", ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*r = next
	return nil
}

func latestModelFinding(items []ModelFinding, id int64) (ModelFinding, bool) {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Record.FindingID == id {
			return items[i], true
		}
	}
	return ModelFinding{}, false
}

// An assessment may overstate the scope or impact even when its question and
// checks are correct. Reassess that interpretation without inventing new
// evidence or mutating the ledger. The caller still validates the complete
// assessment, current question direction, citations, grants and revision CAS.
// This proves provenance, not the truth of the model's revised prose.
func sameEvidenceReassessment(previous ModelFinding, q question.Question, args reviseFindingArguments) bool {
	return args.Disposition == "revised" && args.Assessment != nil &&
		args.Assessment.QuestionOutcome == previous.Assessment.QuestionOutcome &&
		previous.Question != nil && reflect.DeepEqual(previous.Question, freezeFindingQuestion(q))
}

func publicFindingEvidence(ref question.EvidenceRef) FindingEvidence {
	return FindingEvidence{ref.Kind, ref.ID, ref.Version, ref.SHA256, ref.ExcerptSHA256, ref.Offset, ref.Length}
}

// A correction must change the question/check basis frozen in this assessment.
// A Finding created after a correction cannot reuse that historical correction
// as authority to withdraw itself without a further change of judgment.
func lastCorrectionEvidence(r run, key string, previous *FindingQuestionBasis) (question.EvidenceRef, bool) {
	q, ok := r.ledger.Get(key)
	if !ok || previous == nil || reflect.DeepEqual(previous, freezeFindingQuestion(q)) {
		return question.EvidenceRef{}, false
	}
	events := r.ledger.Events()
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.QuestionKey == key && e.Kind == question.EventCorrected && e.EvidenceRef != nil {
			return *e.EvidenceRef, true
		}
	}
	return question.EvidenceRef{}, false
}

// reopenEvidenceForWithdrawal returns the latest reopen evidence for a question
// regardless of when it was produced, so a misreading can be corrected.
func reopenEvidenceForWithdrawal(r run, key string) (question.EvidenceRef, bool) {
	events := r.ledger.Events()
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.QuestionKey == key && e.Kind == question.EventReopened && e.EvidenceRef != nil &&
			e.EvidenceRef.Kind == "observation" {
			return *e.EvidenceRef, true
		}
	}
	return question.EvidenceRef{}, false
}

func newerReopenEvidence(r run, key string, oldInvocation int64) (question.EvidenceRef, bool) {
	positions := map[int64]int{}
	for i, turn := range r.Invocations {
		positions[turn.ID] = i
	}
	oldPosition, ok := positions[oldInvocation]
	if !ok {
		return question.EvidenceRef{}, false
	}
	events := r.ledger.Events()
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.QuestionKey != key || e.Kind != question.EventReopened || e.EvidenceRef == nil {
			continue
		}
		position, ok := positions[e.EvidenceRef.InvocationID]
		if ok && position > oldPosition && e.EvidenceRef.Kind == "observation" {
			return *e.EvidenceRef, true
		}
		break
	}
	return question.EvidenceRef{}, false
}

func matchRevisionEvidence(required []FindingEvidence, sources []questionCitation, citations []int) ([]FindingEvidence, error) {
	cited := map[int]bool{}
	for _, n := range citations {
		cited[n] = true
	}
	var result []FindingEvidence
	seen := map[FindingEvidence]bool{}
	for _, ref := range required {
		found := false
		for _, source := range sources {
			r := source.ref
			if !cited[source.index] || r.Kind != ref.Kind || r.ID != ref.ID || r.Version != ref.Version || r.SHA256 != ref.SHA256 || r.Offset > ref.Offset || r.Offset+r.Length < ref.Offset+ref.Length {
				continue
			}
			current := publicFindingEvidence(r)
			if !seen[current] {
				result = append(result, current)
				seen[current] = true
			}
			found = true
			break
		}
		if !found {
			return nil, platform.Reason(platform.ErrInvalid, "finding_revision_evidence_not_delivered_or_cited")
		}
	}
	return result, nil
}

func revisionObservationLinks(ctx context.Context, tx *sql.Tx, r run, evidence []FindingEvidence) ([]research.AgentFindingEvidence, error) {
	var links []research.AgentFindingEvidence
	for _, e := range evidence {
		if e.Kind != "observation" {
			continue
		}
		found := false
		for _, a := range r.Actions {
			if o := a.Observation; o != nil && a.State == "observed" && o.ObservationID == e.ID {
				var linkID int64
				if err := tx.QueryRowContext(ctx, `SELECT id FROM observation_evidence WHERE project_id=$1 AND evidence_id=$2 AND observation_id=$3 AND observation_version=$4`, r.project, o.EvidenceID, e.ID, e.Version).Scan(&linkID); err != nil {
					return nil, err
				}
				links = append(links, research.AgentFindingEvidence{ObservationID: e.ID, ObservationVersion: e.Version, LinkID: linkID})
				found = true
				break
			}
		}
		if !found {
			return nil, platform.ErrConflict
		}
	}
	if len(links) == 0 {
		return nil, platform.ErrInvalid
	}
	return links, nil
}

func (s *Service) lockRevisionDecision(ctx context.Context, tx *sql.Tx, r *run, step agentruntime.ResearchStepValue) (run, Round, []questionCitation, error) {
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return current, Round{}, nil, err
	}
	if current.revision != r.revision || current.state != "awaiting_model" || len(current.Invocations) == 0 || current.activeDelegation() != nil || current.plan.RevisionContract != ResearchRevisionContract {
		return current, Round{}, nil, platform.ErrConflict
	}
	turn := current.Invocations[len(current.Invocations)-1]
	if len(r.Invocations) == 0 || turn.ID != r.Invocations[len(r.Invocations)-1].ID || turn.Snapshot != current.CurrentSnapshot {
		return current, turn, nil, platform.ErrConflict
	}
	for _, grant := range []struct {
		key   string
		epoch int64
	}{{agentcap.ModelInvokeKey, current.ModelEpoch}, {current.ModelCapability, current.CapabilityEpoch}} {
		actual, err := agentcap.GrantEpoch(ctx, tx, r.project, grant.key)
		if err != nil {
			return current, turn, nil, err
		}
		if actual != grant.epoch {
			return current, turn, nil, platform.ErrForbidden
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
		return current, turn, nil, err
	}
	actual, err := agentruntime.ValidateResearchStepRaw(raw)
	want, _ := json.Marshal(step)
	got, _ := json.Marshal(actual)
	if err != nil || !bytes.Equal(want, got) {
		return current, turn, nil, platform.Reason(platform.ErrConflict, "research_revision_receipt_mismatch")
	}
	delivered, err := s.Conversation.DeliveredFixedCitations(ctx, tx, current.project, current.ConversationID, turn.ID, turn.Snapshot)
	if err != nil {
		return current, turn, nil, err
	}
	sources, err := questionEvidenceForDecision(current, turn, delivered, agentruntime.QuestionProposal)
	return current, turn, sources, err
}

func researchRevisionGuidance(r run) string {
	if r.plan.RevisionContract != ResearchRevisionContract || r.activeDelegation() != nil {
		return ""
	}
	return "research-revision@1: New evidence: use reopen_question {question_key,evidence,reason}, cite the new delivered observation, then check it. Renaming old evidence is not new evidence. Misread existing evidence: use correct_question_check {question_key,check,outcome,basis,reason} on a closed question and cite that check's delivered observation; this keeps its evidence and recomputes the question state. To change a saved Finding, use revise_finding {question_key,finding_id,expected_revision:finding_revision,expected_conclusion_version:conclusion_version,disposition:withdrawn|revised,reason}. Cite all previous and current check evidence. withdrawn needs a reopen or correction basis; omit assessment. revised needs a complete record_finding assessment consistent with the current question. If only the assessment overstated scope or impact, revise it on the same evidence and unchanged question/checks/outcome; do not fabricate a new observation or correction. Explain conditions, impact and remaining uncertainty. All old assessments/events remain historical; no independent Review or Acceptance is created. Do not duplicate a Finding to hide a revision. "
}
