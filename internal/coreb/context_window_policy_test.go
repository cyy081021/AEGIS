package coreb

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func TestContextWindowPolicyAppliesToNewResearchAndNotSignedReference(t *testing.T) {
	strict := strictProtocol()
	cases := []struct {
		name      string
		contracts *Contracts
		want      bool
	}{
		{"research", &Contracts{Result: agentruntime.ContractPin{Key: agentruntime.ResearchStep}, Protocol: strict}, true},
		{"document", &Contracts{Result: agentruntime.ContractPin{Key: agentruntime.DocumentReview}, Protocol: strict}, true},
		{"signed reference protocol", &Contracts{Result: agentruntime.ContractPin{Key: agentruntime.DocumentReview}, Protocol: signedReferenceProtocol()}, false},
		{"signed reference grant", &Contracts{Result: agentruntime.ContractPin{Key: agentruntime.ResearchStep}, Protocol: strict, SignedReferenceGrant: "grant"}, false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		if got := contextWindowApplies(tc.contracts); got != tc.want {
			t.Errorf("%s: contextWindowApplies = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHistoryExcerptEligibleForResearchButNotForCloudOrLegacy(t *testing.T) {
	v2 := documentWindowPolicy{Version: documentTokenPolicy, ConfiguredTokens: defaultDocumentWindowTokens}
	legacy := documentWindowPolicy{}
	research := &Contracts{Result: agentruntime.ContractPin{Key: agentruntime.ResearchStep}, Protocol: strictProtocol()}
	document := &Contracts{Result: agentruntime.ContractPin{Key: agentruntime.DocumentReview}, Protocol: strictProtocol()}
	b := boundTurn{}
	h := historySelection{}

	if !historyExcerptEligible(v2, research, b, h, 2) {
		t.Fatal("new research conversation should be eligible for the Token-triggered excerpt")
	}
	if historyExcerptEligible(legacy, research, b, h, 2) || historyExcerptEligible(v2, research, b, h, 1) {
		t.Fatal("legacy research or first turn must stay outside the excerpt path")
	}
	if !historyExcerptEligible(legacy, document, b, h, 2) {
		t.Fatal("the original document-review behavior must be preserved")
	}
	state := boundTurn{ResearchState: &contextmanager.ResearchState{}}
	if historyExcerptEligible(legacy, document, state, h, 2) {
		t.Fatal("legacy document conversations with a research state keep their old behavior")
	}
	if !historyExcerptEligible(v2, document, state, h, 2) {
		t.Fatal("new document conversations with a research state use the v2 policy")
	}
	if !historyExcerptEligible(v2, &Contracts{Result: agentruntime.ContractPin{Key: agentruntime.ExportFieldCheck}, Protocol: strictProtocol()}, b, h, 2) {
		t.Fatal("fixed research profiles share the new policy")
	}
	for _, key := range []string{agentruntime.QuestionProposal, agentruntime.QuestionCheck, agentruntime.RedTeamAction} {
		if !historyExcerptEligible(v2, &Contracts{Result: agentruntime.ContractPin{Key: key}, Protocol: strictProtocol()}, b, h, 2) {
			t.Fatalf("new v2 profile %s should be eligible", key)
		}
		if historyExcerptEligible(legacy, &Contracts{Result: agentruntime.ContractPin{Key: key}, Protocol: strictProtocol()}, b, h, 2) {
			t.Fatalf("legacy profile %s must stay on its old path", key)
		}
	}
	for _, key := range []string{agentruntime.DocumentFeedback, agentruntime.ContextSelection, agentruntime.ContextSelectionV2} {
		if historyExcerptEligible(v2, &Contracts{Result: agentruntime.ContractPin{Key: key}, Protocol: strictProtocol()}, b, h, 2) {
			t.Fatalf("profile %s has an independent history/verification path", key)
		}
	}
	summary := historySelection{local: &HistorySummary{}}
	imported := historySelection{imported: &agentruntime.Message{Role: "user", Content: "imported"}}
	if historyExcerptEligible(v2, research, b, summary, 2) || historyExcerptEligible(v2, research, b, imported, 2) {
		t.Fatal("history summaries and imports stay separate from the excerpt view")
	}
	signed := boundTurn{SignedReferenceGrant: 7}
	if historyExcerptEligible(v2, research, signed, h, 2) {
		t.Fatal("signed-reference conversations must not enter the excerpt path")
	}
}

func TestHistoryViewAllowedMatchesTheEligibleProfiles(t *testing.T) {
	for _, tc := range []struct {
		profile, view string
		document, ok  bool
	}{
		{agentruntime.DocumentReview, reviewHistoryVersion, true, true},
		{agentruntime.ResearchStep, historyExcerptVersion, false, true},
		{agentruntime.QuestionCheck, historyExcerptVersion, false, true},
		{agentruntime.DocumentFeedback, historyExcerptVersion, false, false},
		{agentruntime.ContextSelection, historyExcerptVersion, false, false},
		{agentruntime.DocumentReview, historyExcerptVersion, false, false},
		{agentruntime.ResearchStep, reviewHistoryVersion, false, false},
		{agentruntime.ResearchStep, "", false, false},
	} {
		document, ok := historyViewAllowed(tc.profile, tc.view)
		if ok != tc.ok || document != tc.document {
			t.Errorf("historyViewAllowed(%q, %q) = (%v, %v), want (%v, %v)",
				tc.profile, tc.view, document, ok, tc.document, tc.ok)
		}
	}
}

func TestHistoryExcerptViewReconstructsResearchQuestion(t *testing.T) {
	head := strings.Repeat("共同的研究前置说明与边界。", 12)
	tail := strings.Repeat("Keep the same evidence and cite its current index. ", 10)
	prior := head + "历史轮次的状态 A。\n" + tail
	current := head + "当前轮次的状态 B。\n" + tail
	msgs := []agentruntime.Message{
		{Role: "user", Content: prior},
		{Role: "assistant", Content: "Previous assistant draft stays verbatim."},
		{Role: "user", Content: current},
	}
	beforeAssistant, beforeCurrent := msgs[1], msgs[2]
	compactReviewQuestions(msgs, []int{0}, current, false, historyExcerptVersion)
	if msgs[1] != beforeAssistant || msgs[2] != beforeCurrent {
		t.Fatal("the assistant draft or current question changed")
	}
	var view reviewHistoryExcerpt
	if err := json.Unmarshal([]byte(msgs[0].Content), &view); err != nil {
		t.Fatalf("excerpt is not valid json: %v", err)
	}
	if view.View != historyExcerptVersion || view.Prefix == 0 || view.Suffix == 0 {
		t.Fatalf("unexpected excerpt view: %+v", view)
	}
	if current[:view.Prefix]+view.Middle+current[len(current)-view.Suffix:] != prior {
		t.Fatal("the excerpt did not preserve the historical question byte-for-byte")
	}
	if got := historyExcerptTag(agentruntime.DocumentReview); got != reviewHistoryVersion {
		t.Fatalf("document tag changed: %s", got)
	}
	if got := historyExcerptTag(agentruntime.ResearchStep); got != historyExcerptVersion {
		t.Fatalf("research tag = %s", got)
	}
}

func TestWorkingHistoryRemapUpdatesOnlySurvivingIndices(t *testing.T) {
	body := "Observed the negative control: ID missing."
	mk := func(index int) citation {
		return citation{Ordinal: index, Citation: index, ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{Kind: "execution_output", ID: 17, Version: 1, Role: "control",
				Origin: "explicit", Representation: "original_excerpt",
				Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))}, OriginalSHA256: requestHash([]byte(body)),
				ExcerptSHA256: requestHash([]byte(body))},
			Name: "fixed output", Content: body, ByteLength: int64(len(body)),
			Output: &contextmanager.FixedOutputRef{ExecutionID: 29, Role: "stdout"},
		}}
	}
	prior, current := mk(2), mk(1)
	messages := []agentruntime.Message{
		{Role: "system", Content: "Policy."},
		renderWorkingTestSources(t, false, "historical", prior)[0],
		{Role: "user", Content: "Prior question; version and limitations remain relevant."},
		{Role: "assistant", Content: "{\n  \"reason\": \"keep  sign  and whitespace\", \"citations\": [2]\n}"},
		renderWorkingTestSources(t, false, "current", current)[0],
		{Role: "user", Content: "Current goal and unresolved status."},
	}
	out, remap := projectWorkingHistoryRemap(messages,
		[]historySourceBlock{{start: 1, sources: []citation{prior}}},
		historySourceBlock{start: 4, sources: []citation{current}}, researchSourceAliases)
	if len(out) != 5 {
		t.Fatalf("expected one omitted source message, got %d messages", len(out))
	}
	if _, ok := remap[1]; ok {
		t.Fatal("an omitted source message still has an index")
	}
	for old, want := range map[int]int{0: 0, 2: 1, 3: 2, 4: 3, 5: 4} {
		if got, ok := remap[old]; !ok || got != want {
			t.Fatalf("remap[%d] = %d (ok=%v), want %d", old, got, ok, want)
		}
	}
	if !strings.HasPrefix(out[1].Content, "Historical user message 0") {
		t.Fatalf("the surviving historical question was not aliased in place: %q", out[1].Content[:80])
	}
}
