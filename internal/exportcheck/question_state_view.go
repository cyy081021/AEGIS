package exportcheck

import (
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const ResearchStateVersionV2 = 2

// validateResearchState accepts legacy state projections unchanged and gates
// the expanded public evidence mapping to the one workflow that can produce it.
func (p Plan) validateResearchState() error {
	switch p.ResearchStateVersion {
	case 0, 1:
		return nil
	case ResearchStateVersionV2:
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
	if r.plan.ResearchStateVersion != ResearchStateVersionV2 || !r.plan.findingsEnabled() {
		return ""
	}
	return "Question evidence references in state are stable object identities, not citation indexes. For record_finding, cite the current source index matching raised_source (kind, id, version) and the current observation source matching every completed_checks[].evidence (obs:<id>), including supporting, contradicting and inconclusive checks. Cite any actual output or material used for the assessment as additional evidence. Pending checks are not evidence. If a required identity has no matching source in this turn, do not save the finding. Make your own evidence judgment; the ledger state alone does not prove a security issue. "
}
