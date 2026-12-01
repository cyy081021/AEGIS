package exportcheck

import (
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// FixedSourceQuestionsContract enables questions grounded in ordinary material
// actually delivered to the deciding invocation. It does not turn reference
// text into an execution observation or evidence of a successful experiment.
const FixedSourceQuestionsContract = "fixed-source-questions@1"

func (p Plan) validateQuestionSources() error {
	if p.QuestionSourcesContract == "" {
		return nil
	}
	if p.QuestionSourcesContract != FixedSourceQuestionsContract ||
		p.resultProfile() != agentruntime.ResearchStep || p.DelegationContract != SpecialistDelegationContract {
		return platform.Reason(platform.ErrInvalid, "unsupported_question_sources_contract")
	}
	return nil
}

func (p Plan) checkQuestionSourceManifest(m coreb.Manifest) error {
	if p.QuestionSourcesContract == "" {
		return nil
	}
	if m.Contracts == nil || m.Contracts.Profile.Key != agentruntime.ResearchStep ||
		(m.Contracts.Profile.Version != 2 && m.Contracts.Profile.Version != 3 && m.Contracts.Profile.Version != 4) {
		return platform.Reason(platform.ErrInvalid, "question_source_prompt_incompatible")
	}
	return nil
}
