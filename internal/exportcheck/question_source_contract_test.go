package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/coreb"
)

func TestFixedSourceQuestionPromptIsExplicit(t *testing.T) {
	r := delegationTestRun(t)
	r.ConversationID = 0
	old, err := roundMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	r.plan.QuestionSourcesContract = FixedSourceQuestionsContract
	if err := r.plan.validateQuestionSources(); err != nil {
		t.Fatal(err)
	}
	fresh, err := roundMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(old, FixedSourceQuestionsContract) || !strings.Contains(fresh, FixedSourceQuestionsContract) || !strings.Contains(fresh, "before execution") || strings.Contains(fresh, "read_vpn_log") {
		t.Fatal("new source instruction not assembled or historical instruction changed")
	}
	r.ConversationID = 55
	next, err := roundMessage(r)
	if err != nil || !strings.Contains(next, FixedSourceQuestionsContract) {
		t.Fatal("followup lost source contract", err)
	}
	for _, version := range []int{0, 1, 6} {
		m := coreb.Manifest{Contracts: &coreb.Contracts{Profile: agentruntime.ContractPin{Key: agentruntime.ResearchStep, Version: version}}}
		if r.plan.checkQuestionSourceManifest(m) == nil {
			t.Fatalf("accepted incompatible version %d", version)
		}
	}
	m := coreb.Manifest{Contracts: &coreb.Contracts{Profile: agentruntime.ContractPin{Key: agentruntime.ResearchStep, Version: 2}}}
	if err := r.plan.checkQuestionSourceManifest(m); err != nil {
		t.Fatal(err)
	}
	m.Contracts.Profile.Version = 3
	if err := r.plan.checkQuestionSourceManifest(m); err != nil {
		t.Fatalf("fixed-source questions must remain compatible with the additive v3 wording: %v", err)
	}
	m.Contracts.Profile.Version = 4
	if err := r.plan.checkQuestionSourceManifest(m); err != nil {
		t.Fatalf("fixed-source questions must accept the additive v4 length guidance: %v", err)
	}
	m.Contracts.Profile.Version = 5
	if err := r.plan.checkQuestionSourceManifest(m); err != nil {
		t.Fatalf("fixed-source questions must accept the v5 execution-control guidance: %v", err)
	}
	r.plan.QuestionSourcesContract = "unknown"
	if r.plan.validateQuestionSources() == nil {
		t.Fatal("unknown source contract accepted")
	}
}
