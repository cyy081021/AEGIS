package exportcheck

import (
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	ResearchStateVersionV2 = 2
	ResearchStateVersionV3 = 3
)

// validateResearchState accepts legacy state projections unchanged and gates
// the expanded public evidence mapping to the one workflow that can produce it.
func (p Plan) validateResearchState() error {
	switch p.ResearchStateVersion {
	case 0, 1:
		return nil
	case ResearchStateVersionV2, ResearchStateVersionV3:
		if p.resultProfile() != agentruntime.ResearchStep || p.QuestionSourcesContract != FixedSourceQuestionsContract {
			return platform.Reason(platform.ErrInvalid, "unsupported_research_state_version")
		}
		return nil
	default:
		return platform.Reason(platform.ErrInvalid, "unsupported_research_state_version")
	}
}

// questionStateGuidance explains how the versioned public identities map to
// current-turn citations. It does not alter the agent's responsibility for its
// own evidence judgment or finding assessment.
func questionStateGuidance(r run) string {
	switch r.plan.ResearchStateVersion {
	case ResearchStateVersionV2:
		if !r.plan.findingsEnabled() {
			return ""
		}
		return findingQuestionStateGuidance()
	case ResearchStateVersionV3:
		guidance := "research_state_version=3: A check is allowed only while the question state is open. For any non-open question, unperformed_checks means those checks were not run; it does not mean they were excluded or settled. Continue with a legitimate available control or finish when appropriate. Reopen a settled question only through reopen_question when research-revision@1 is enabled, citing fresh evidence and giving a reason. Decide the next step yourself; do not force a finish or propose a synonym merely to replace an unresolved check. "
		if r.plan.RevisionContract == ResearchRevisionContract {
			guidance = "research_state_version=3 with research-revision@1: On open questions, use check normally. On refuted questions, check may record only a declared unperformed_check; it preserves the refutation and all completed checks. Refutation does not mean remaining coverage is complete. To change a completed check, use correct_question_check for a misreading or reopen_question with fresh evidence. Other closed states cannot accept check. Decide whether further evidence is needed; do not duplicate questions or force a finish. "
		}
		if r.plan.findingsEnabled() {
			guidance += findingQuestionStateGuidance()
		}
		return guidance
	default:
		return ""
	}
}

func findingQuestionStateGuidance() string {
	return "Question evidence references in state are stable object identities, not citation indexes. For record_finding, cite the current source index matching raised_source (kind, id, version) and the current observation source matching every completed_checks[].evidence (obs:<id>), including supporting, contradicting and inconclusive checks. Cite any actual output or material used for the assessment as additional evidence. To cite a completed check, do not use its evidence label: every observation in the state carries both its label (obs:<id>) and current_citation, and the number to submit is that current_citation. A completed check whose evidence is obs:4 is cited with the current_citation shown next to obs:4 this turn; citing the label or an earlier turn's number is rejected. Describe only what an observation showed: a resource's own metadata describes the resource, not the caller, so do not state an identity's group, tenant, role or rights unless an observation reports them for that identity; if such a fact matters and no observation established it, record it as unknown or obtain it instead of asserting it in a basis. Pending checks are not evidence. If a required identity has no matching source in this turn, do not save the finding. Make your own evidence judgment; the ledger state alone does not prove a security issue. "
}
