package exportcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

const FindingAssessmentContract = "finding-assessment@1"
const FindingAssessmentContractV2 = "finding-assessment@2"
const RecordFindingControl = "record_finding"

// This is an application action within research-step@1, not an executable tool
// or a new Runtime. An agent must explicitly assess a supported security issue.
type FindingAssessment struct {
	QuestionKey     string   `json:"question_key"`
	QuestionOutcome string   `json:"question_outcome,omitempty"`
	Title           string   `json:"title"`
	Severity        string   `json:"severity"`
	SeverityBasis   string   `json:"severity_basis"`
	Impact          string   `json:"impact"`
	Conditions      []string `json:"conditions"`
	Reproduction    []string `json:"reproduction"`
	Remediation     string   `json:"remediation"`
}

// Preserve the proposition being assessed, including its direction. Refuting
// a safety property may establish a defect; refuting a suspected defect may
// exclude it. Neither conclusion creates a Finding without an explicit assessment.
type FindingQuestionBasis struct {
	Statement     string              `json:"statement"`
	State         string              `json:"state"`
	Checks        []FindingCheckBasis `json:"checks"`
	PendingChecks []string            `json:"pending_checks"`
}

type FindingCheckBasis struct {
	Kind     string           `json:"kind"`
	Outcome  string           `json:"outcome"`
	Basis    string           `json:"basis"`
	Evidence *FindingEvidence `json:"evidence,omitempty"`
}

func freezeFindingQuestion(q question.Question) *FindingQuestionBasis {
	basis := &FindingQuestionBasis{Statement: q.Statement, State: string(q.State), Checks: []FindingCheckBasis{}, PendingChecks: []string{}}
	for _, check := range q.Checks {
		item := FindingCheckBasis{Kind: string(check.Kind), Outcome: string(check.Outcome), Basis: check.Basis}
		if check.Ref != nil {
			r := check.Ref
			item.Evidence = &FindingEvidence{r.Kind, r.ID, r.Version, r.SHA256, r.ExcerptSHA256, r.Offset, r.Length}
		}
		if check.Outcome == "" {
			basis.PendingChecks = append(basis.PendingChecks, string(check.Kind))
		}
		basis.Checks = append(basis.Checks, item)
	}
	return basis
}

type FindingEvidence struct {
	Kind          string `json:"kind"`
	ID            int64  `json:"id"`
	Version       int64  `json:"version"`
	SHA256        string `json:"sha256"`
	ExcerptSHA256 string `json:"excerpt_sha256"`
	Offset        int64  `json:"offset"`
	Length        int64  `json:"length"`
}

// Only the private owned-run view has invocation/snapshot linkage. The public
// assessment Artifact contains the assessment and public fixed evidence only.
type ModelFinding struct {
	Revision     *FindingRevisionBasis       `json:"revision,omitempty"`
	Contract     string                      `json:"contract"`
	Assessment   FindingAssessment           `json:"assessment"`
	Record       research.AgentFindingRecord `json:"record"`
	Evidence     []FindingEvidence           `json:"evidence"`
	InvocationID int64                       `json:"invocation_id"`
	SnapshotID   int64                       `json:"snapshot_id"`
	Question     *FindingQuestionBasis       `json:"question,omitempty"`
}

type findingBrief struct {
	ConclusionVersion int64  `json:"conclusion_version,omitempty"`
	FindingRevision   int64  `json:"finding_revision,omitempty"`
	Disposition       string `json:"disposition,omitempty"`
	UnderReassessment bool   `json:"under_reassessment,omitempty"`
	QuestionKey       string `json:"question_key"`
	Title             string `json:"title"`
	Severity            string               `json:"severity,omitempty"`
	VerificationVerdict string               `json:"verification_verdict,omitempty"`
	FindingID           int64                `json:"finding_id"`
	// Claim and Evidence are what a reviewer needs to judge whether the saved
	// evidence supports the saved claim. Without them a worker assigned to check
	// a finding could see its title and question but not what it asserts or what
	// it rests on, so it could not say whether the evidence supports the claim.
	Claim    string               `json:"claim,omitempty"`
	Evidence []findingEvidenceRef `json:"evidence,omitempty"`
}

// findingEvidenceRef is the public identity of one saved evidence member. It
// carries no historical citation index, so it cannot be replayed as a current
// source position.
type findingEvidenceRef struct {
	Kind    string `json:"kind"`
	ID      int64  `json:"id"`
	Version int64  `json:"version"`
}

func (r run) findingBriefs() []findingBrief {
	var out []findingBrief
	for i, f := range r.ModelFindings {
		brief := findingBrief{
			QuestionKey: f.Assessment.QuestionKey, Title: f.Assessment.Title,
			Severity: f.Assessment.Severity, FindingID: f.Record.FindingID,
			VerificationVerdict: r.verificationSummaryLine(f.Record.FindingID, f.Assessment.QuestionKey),
		}
		brief.Claim = f.Assessment.Impact
		for _, e := range f.Evidence {
			brief.Evidence = append(brief.Evidence, findingEvidenceRef{Kind: e.Kind, ID: e.ID, Version: e.Version})
		}
		if r.plan.RevisionContract == ResearchRevisionContract {
			if hasLaterFinding(r.ModelFindings, i) {
				continue
			}
			brief.ConclusionVersion, brief.FindingRevision = f.Record.ConclusionVersion, f.Record.FindingRevision
			brief.Disposition = "assessed"
			if f.Revision != nil {
				brief.Disposition = f.Revision.Disposition
				if f.Revision.Disposition == "withdrawn" {
					brief.Severity = ""
				}
			}
			if r.ledger != nil {
				if q, ok := r.ledger.Get(f.Assessment.QuestionKey); ok {
					brief.UnderReassessment = q.State == question.Open
				}
			}
		}
		out = append(out, brief)
	}
	return out
}

func (p Plan) validateFindings() error {
	if err := p.validateResearchRevision(); err != nil {
		return err
	}
	if p.FindingsContract == "" {
		return nil
	}
	if !p.findingsEnabled() || p.resultProfile() != agentruntime.ResearchStep {
		return platform.Reason(platform.ErrInvalid, "unsupported_finding_assessment")
	}
	for _, control := range p.controls() {
		if control.name == RecordFindingControl || control.name == SettleAndRecordFindingControl {
			return platform.Reason(platform.ErrInvalid, "reserved_finding_control")
		}
	}
	return nil
}

func (p Plan) findingsEnabled() bool {
	return p.FindingsContract == FindingAssessmentContract || p.FindingsContract == FindingAssessmentContractV2
}

func decodeFindingAssessment(args map[string]json.RawMessage) (FindingAssessment, error) {
	return decodeFindingAssessmentForContract(args, FindingAssessmentContract)
}

func decodeFindingAssessmentForContract(args map[string]json.RawMessage, contract string) (FindingAssessment, error) {
	var out FindingAssessment
	normalized := make(map[string]json.RawMessage, len(args))
	for k, v := range args {
		// Ignore a redundant "citations" key inside action.arguments/finding;
		// authoritative evidence citations are still strictly enforced via top-level step.Citations.
		if k == "citations" {
			continue
		}
		if k == "conditions" || k == "reproduction" {
			var single string
			if json.Unmarshal(v, &single) == nil {
				if strings.TrimSpace(single) != "" {
					if wrapped, mErr := json.Marshal([]string{single}); mErr == nil {
						normalized[k] = wrapped
						continue
					}
				}
			}
		}
		normalized[k] = v
	}
	raw, err := json.Marshal(normalized)
	if err != nil || len(raw) > 12000 {
		return out, platform.ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if decErr := d.Decode(&out); decErr != nil || d.Decode(new(any)) != io.EOF {
		log.Printf("finding_arguments_invalid: %v", decErr)
		return out, platform.Reason(platform.ErrInvalid, "finding_arguments_invalid")
	}
	if contract == FindingAssessmentContract {
		if _, exists := args["question_outcome"]; exists {
			return out, platform.Reason(platform.ErrInvalid, "finding_arguments_invalid")
		}
	} else if contract != FindingAssessmentContractV2 ||
		(out.QuestionOutcome != string(question.Supports) && out.QuestionOutcome != string(question.Contradicts)) {
		return out, platform.Reason(platform.ErrInvalid, "finding_question_outcome_invalid")
	}
	validText := func(s string, max int) bool {
		return strings.TrimSpace(s) != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !strings.ContainsRune(s, '\x00')
	}
	if !validText(out.QuestionKey, 100) || !validText(out.Title, 180) || !validText(out.SeverityBasis, 1200) ||
		!validText(out.Impact, 1200) || !validText(out.Remediation, 1200) || len(out.Conditions) == 0 || len(out.Conditions) > 8 ||
		len(out.Reproduction) == 0 || len(out.Reproduction) > 8 {
		return out, platform.Reason(platform.ErrInvalid, "finding_assessment_incomplete")
	}
	switch out.Severity {
	case "informational", "low", "medium", "high", "critical", "unknown":
	default:
		return out, platform.Reason(platform.ErrInvalid, "finding_severity_invalid")
	}
	for _, list := range [][]string{out.Conditions, out.Reproduction} {
		for _, item := range list {
			if !validText(item, 600) {
				return out, platform.Reason(platform.ErrInvalid, "finding_assessment_incomplete")
			}
		}
	}
	return out, nil
}

func findingEvidence(q question.Question, sources []questionCitation, citations []int) ([]FindingEvidence, error) {
	return findingEvidenceForOutcome(q, sources, citations, string(question.Supports))
}

func findingEvidenceForOutcome(q question.Question, sources []questionCitation, citations []int, outcome string) ([]FindingEvidence, error) {
	contradicted := outcome == string(question.Contradicts) && q.State == question.Refuted
	supported := outcome == string(question.Supports) && q.State == question.Answered
	if (!supported && !contradicted) || q.RaisedRef == nil || len(q.Checks) == 0 {
		return nil, platform.Reason(platform.ErrInvalid, "finding_question_not_supported")
	}
	refs := []*question.EvidenceRef{q.RaisedRef}
	hasContradiction := false
	for _, c := range q.Checks {
		// A real counterexample may settle a universal claim before every
		// planned check is performed. Keep all completed evidence, without
		// turning the still-pending checks into fictitious observations.
		if contradicted && c.Outcome == "" && c.Ref == nil && c.Evidence == "" && c.Basis == "" {
			continue
		}
		if c.Ref == nil || c.Ref.Kind != "observation" || c.Evidence == "" ||
			(c.Outcome != question.Supports && c.Outcome != question.Contradicts && c.Outcome != question.Inconclusive) ||
			(c.Outcome != question.Inconclusive && c.Basis == "") || (supported && c.Outcome != question.Supports) {
			return nil, platform.Reason(platform.ErrInvalid, "finding_check_not_supported")
		}
		hasContradiction = hasContradiction || c.Outcome == question.Contradicts
		refs = append(refs, c.Ref)
	}
	if contradicted && !hasContradiction {
		return nil, platform.Reason(platform.ErrInvalid, "finding_check_not_supported")
	}
	cited := map[int]bool{}
	for _, n := range citations {
		cited[n] = true
	}
	type sourceIdentity struct {
		kind        string
		id, version int64
	}
	seen := map[sourceIdentity]bool{}
	var result []FindingEvidence
	for _, ref := range refs {
		matched := false
		for _, source := range sources {
			r := source.ref
			if r.Kind == ref.Kind && r.ID == ref.ID && r.Version == ref.Version && r.SHA256 == ref.SHA256 &&
				r.ProjectID == ref.ProjectID && r.RunID == ref.RunID && r.Offset <= ref.Offset && r.Offset+r.Length >= ref.Offset+ref.Length && cited[source.index] {
				matched = true
				key := sourceIdentity{r.Kind, r.ID, r.Version}
				if !seen[key] {
					result = append(result, FindingEvidence{r.Kind, r.ID, r.Version, r.SHA256, r.ExcerptSHA256, r.Offset, r.Length})
					seen[key] = true
				}
				break
			}
		}
		if !matched {
			return nil, platform.Reason(platform.ErrInvalid, "finding_evidence_not_delivered_or_cited")
		}
	}
	// A finding may rest on observations beyond the question's own checks: the
	// question can be answered on one object while the defect the finding
	// describes sits on another. Those cited observations used to be dropped
	// silently, so a finding could lean on one object's correct isolation and
	// claim a defect elsewhere with no trace in its saved evidence. Keep every
	// observation the model actually cited for this assessment.
	for _, source := range sources {
		if source.ref.Kind != "observation" || !cited[source.index] {
			continue
		}
		key := sourceIdentity{source.ref.Kind, source.ref.ID, source.ref.Version}
		if seen[key] {
			continue
		}
		result = append(result, FindingEvidence{source.ref.Kind, source.ref.ID, source.ref.Version,
			source.ref.SHA256, source.ref.ExcerptSHA256, source.ref.Offset, source.ref.Length})
		seen[key] = true
	}
	return result, nil
}

func (s *Service) recordModelFinding(ctx context.Context, r *run, step agentruntime.ResearchStepValue) error {
	if !r.plan.findingsEnabled() || r.activeDelegation() != nil || step.Action == nil || step.Action.Tool != RecordFindingControl {
		return platform.Reason(platform.ErrInvalid, "finding_control_unavailable")
	}
	assessment, err := decodeFindingAssessmentForContract(step.Action.Arguments, r.plan.FindingsContract)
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
	for _, existing := range current.ModelFindings {
		if existing.Assessment.QuestionKey == assessment.QuestionKey {
			return platform.Reason(platform.ErrConflict, "finding_already_recorded")
		}
	}
	// Keep current grants and the receipt identity in the same transaction as
	// publishing the candidate and advancing the run checkpoint.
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
	actual, err := agentruntime.ValidateResearchStepRaw(raw)
	want, _ := json.Marshal(step)
	got, _ := json.Marshal(actual)
	if err != nil || !bytes.Equal(want, got) {
		return platform.Reason(platform.ErrConflict, "finding_receipt_mismatch")
	}
	delivered, err := s.Conversation.DeliveredFixedCitations(ctx, tx, current.project, current.ConversationID, turn.ID, turn.Snapshot)
	if err != nil {
		return err
	}
	// The originating material remains background evidence. Completed checks
	// still require this run's actual observations, validated independently.
	sources, err := questionEvidenceForDecision(current, turn, delivered, agentruntime.QuestionProposal)
	if err != nil {
		return err
	}
	ledger, err := loadLedger(ctx, tx, current.project, current.id)
	if err != nil {
		return err
	}
	q, ok := ledger.Get(assessment.QuestionKey)
	if !ok {
		return platform.Reason(platform.ErrInvalid, "finding_question_missing")
	}
	outcome := assessment.QuestionOutcome
	if current.plan.FindingsContract == FindingAssessmentContract {
		outcome = string(question.Supports)
	}
	evidence, err := findingEvidenceForOutcome(q, sources, step.Citations, outcome)
	if err != nil {
		return err
	}
	if err := s.verifyClaimInCitedEvidence(ctx, tx, current, assessment, evidence); err != nil {
		return err
	}
	var links []research.AgentFindingEvidence
	for _, e := range evidence {
		if e.Kind != "observation" {
			continue
		}
		// These IDs come only from committed outputs of this run; no model may
		// substitute a project-wide link or fabricate an Execution receipt.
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
	var questionBasis *FindingQuestionBasis
	if current.plan.FindingsContract == FindingAssessmentContractV2 {
		questionBasis = freezeFindingQuestion(q)
	}
	public, err := json.Marshal(struct {
		Contract   string                `json:"contract"`
		Assessment FindingAssessment     `json:"assessment"`
		Evidence   []FindingEvidence     `json:"evidence"`
		Question   *FindingQuestionBasis `json:"question,omitempty"`
	}{current.plan.FindingsContract, assessment, evidence, questionBasis})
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
	r.ModelFindings = append(r.ModelFindings, ModelFinding{Contract: current.plan.FindingsContract, Assessment: assessment, Record: record, Evidence: evidence, InvocationID: turn.ID, SnapshotID: turn.Snapshot, Question: questionBasis})
	if err := s.save(ctx, tx, r, "pending_model", ""); err != nil {
		return err
	}
	return tx.Commit()
}

func findingGuidance(r run) string {
	if !r.plan.findingsEnabled() || r.activeDelegation() != nil {
		return ""
	}
	origin := "observation"
	if r.plan.QuestionSourcesContract == FixedSourceQuestionsContract {
		origin = "source"
	}
	if r.plan.FindingsContract == FindingAssessmentContractV2 {
		return "When actual evidence establishes a security issue, record it with act tool record_finding. Recording a finding does not end the research: it saves what is established so far, and any remaining budget may still be spent on objects or boundaries that no check has covered. arguments must contain question_key, question_outcome (exactly supports for an answered proposition or contradicts for a refuted proposition), title, severity (informational/low/medium/high/critical/unknown), severity_basis, impact, conditions (nonempty string array), reproduction (nonempty string array), remediation. Interpret the original proposition: refuting a safety property can demonstrate a defect; refuting a suspected defect does not demonstrate that defect. The finding must describe the issue the named question is about. When the evidence shows an issue that no question covers, propose a question for it and check it first; attaching it to an unrelated open question is refused as finding_question_not_supported. Explain what security issue the evidence actually establishes, its demonstrated conditions and impact; do not infer a vulnerability merely from a ledger state. Cite the current source indices of the " + origin + " that raised the question and every completed check. Pending checks are not successful tests. This saves an agent-assessed candidate with the proposition and fixed evidence, without waiting for human review. Do not record unresolved questions or duplicate an existing finding. " + settleFindingGuidance(r)
	}
	return "When an answered question establishes a security issue, record it with act tool record_finding before finishing. arguments must contain question_key, title, severity (informational/low/medium/high/critical/unknown), severity_basis, impact, conditions (nonempty string array), reproduction (nonempty string array), remediation. Cite the current source indices of the " + origin + " that raised the question and all completed checks. Explain only demonstrated impact and conditions; tests and supporting check outcomes do not themselves prove your interpretation. This saves an agent-assessed candidate Finding with evidence, without waiting for human review. Do not record a refuted or unresolved question, or duplicate an already recorded finding. "
}
