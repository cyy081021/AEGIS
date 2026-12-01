package exportcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

const FindingAssessmentContract = "finding-assessment@1"
const RecordFindingControl = "record_finding"

// This is an application action within research-step@1, not an executable tool
// or a new Runtime. An agent must explicitly assess a supported security issue.
type FindingAssessment struct {
	QuestionKey   string   `json:"question_key"`
	Title         string   `json:"title"`
	Severity      string   `json:"severity"`
	SeverityBasis string   `json:"severity_basis"`
	Impact        string   `json:"impact"`
	Conditions    []string `json:"conditions"`
	Reproduction  []string `json:"reproduction"`
	Remediation   string   `json:"remediation"`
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
	Contract     string                      `json:"contract"`
	Assessment   FindingAssessment           `json:"assessment"`
	Record       research.AgentFindingRecord `json:"record"`
	Evidence     []FindingEvidence           `json:"evidence"`
	InvocationID int64                       `json:"invocation_id"`
	SnapshotID   int64                       `json:"snapshot_id"`
}

type findingBrief struct {
	QuestionKey string `json:"question_key"`
	Title       string `json:"title"`
	Severity    string `json:"severity"`
	FindingID   int64  `json:"finding_id"`
}

func (r run) findingBriefs() []findingBrief {
	var out []findingBrief
	for _, f := range r.ModelFindings {
		out = append(out, findingBrief{f.Assessment.QuestionKey, f.Assessment.Title, f.Assessment.Severity, f.Record.FindingID})
	}
	return out
}

func (p Plan) validateFindings() error {
	if p.FindingsContract == "" {
		return nil
	}
	if p.FindingsContract != FindingAssessmentContract || p.resultProfile() != agentruntime.ResearchStep {
		return platform.Reason(platform.ErrInvalid, "unsupported_finding_assessment")
	}
	for _, control := range p.controls() {
		if control.name == RecordFindingControl {
			return platform.Reason(platform.ErrInvalid, "reserved_finding_control")
		}
	}
	return nil
}

func decodeFindingAssessment(args map[string]json.RawMessage) (FindingAssessment, error) {
	var out FindingAssessment
	raw, err := json.Marshal(args)
	if err != nil || len(raw) > 12000 {
		return out, platform.ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF {
		return out, platform.Reason(platform.ErrInvalid, "finding_arguments_invalid")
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
	if q.State != question.Answered || q.RaisedRef == nil || len(q.Checks) == 0 {
		return nil, platform.Reason(platform.ErrInvalid, "finding_question_not_supported")
	}
	refs := []*question.EvidenceRef{q.RaisedRef}
	for _, c := range q.Checks {
		if c.Ref == nil || c.Ref.Kind != "observation" || c.Outcome != question.Supports || c.Basis == "" {
			return nil, platform.Reason(platform.ErrInvalid, "finding_check_not_supported")
		}
		refs = append(refs, c.Ref)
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
	return result, nil
}

func (s *Service) recordModelFinding(ctx context.Context, r *run, step agentruntime.ResearchStepValue) error {
	if r.plan.FindingsContract != FindingAssessmentContract || r.activeDelegation() != nil || step.Action == nil || step.Action.Tool != RecordFindingControl {
		return platform.Reason(platform.ErrInvalid, "finding_control_unavailable")
	}
	assessment, err := decodeFindingAssessment(step.Action.Arguments)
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
	evidence, err := findingEvidence(q, sources, step.Citations)
	if err != nil {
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
	public, err := json.Marshal(struct {
		Contract   string            `json:"contract"`
		Assessment FindingAssessment `json:"assessment"`
		Evidence   []FindingEvidence `json:"evidence"`
	}{FindingAssessmentContract, assessment, evidence})
	if err != nil {
		return err
	}
	record, err := research.RecordAgentFindingTx(ctx, tx, current.project, current.plan.GoalID, current.plan.GoalVersion, current.id, turn.ID, public, assessment.Title, links)
	if err != nil {
		return err
	}
	r.ModelFindings = append(r.ModelFindings, ModelFinding{FindingAssessmentContract, assessment, record, evidence, turn.ID, turn.Snapshot})
	if err := s.save(ctx, tx, r, "pending_model", ""); err != nil {
		return err
	}
	return tx.Commit()
}

func findingGuidance(r run) string {
	if r.plan.FindingsContract != FindingAssessmentContract || r.activeDelegation() != nil {
		return ""
	}
	origin := "observation"
	if r.plan.QuestionSourcesContract == FixedSourceQuestionsContract {
		origin = "source"
	}
	return "When an answered question establishes a security issue, record it with act tool record_finding before finishing. arguments must contain question_key, title, severity (informational/low/medium/high/critical/unknown), severity_basis, impact, conditions (nonempty string array), reproduction (nonempty string array), remediation. Cite the current source indices of the " + origin + " that raised the question and all completed checks. Explain only demonstrated impact and conditions; tests and supporting check outcomes do not themselves prove your interpretation. This saves an agent-assessed candidate Finding with evidence, without waiting for human review. Do not record a refuted or unresolved question, or duplicate an already recorded finding. "
}
