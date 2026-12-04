package coreb

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestResearchSourcePromptVersionPreservesOriginalManifest(t *testing.T) {
	snap := agentconfig.Snapshot{Profile: "research-step", Version: 1, System: "local system", Provider: "local"}
	old, oldText, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	explicit, explicitText, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 1)
	if err != nil || old != explicit || oldText != explicitText {
		t.Fatalf("v1 compatibility: %v", err)
	}
	v2, v2Text, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	if old.Profile.Version != 1 || v2.Profile.Version != 2 || old.Profile.SHA256 == v2.Profile.SHA256 || old.Result != v2.Result || old.Policy != v2.Policy || old.Protocol != v2.Protocol {
		t.Fatal("v2 prompt must have a distinct pin without changing result, policy or protocol")
	}
	if v2.Profile.SHA256 != "780070085b9327cd6a1b2644a95d423a815132acf08618489e159efd6096dda1" {
		t.Fatal("published research-step v2 prompt pin changed")
	}
	if strings.Contains(oldText, "fixed-source-questions@1") || !strings.Contains(oldText, "the observations[].id that raised it") {
		t.Fatal("historical prompt changed")
	}
	for _, text := range []string{"fixed-source-questions@1", "before any tool is run", "remains unverified", "Never invent an obs identifier"} {
		if !strings.Contains(v2Text, text) {
			t.Fatalf("missing %q", text)
		}
	}
	if strings.Contains(v2Text, researchStepCheckOutcomeGuidanceV3) {
		t.Fatal("v2 prompt changed when adding v3 outcome wording")
	}
	v3, v3Text, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	if v3.Profile.Version != 3 || v3.Profile.SHA256 == v2.Profile.SHA256 || v3.Result != v2.Result || v3.Policy != v2.Policy || v3.Protocol != v2.Protocol {
		t.Fatal("v3 must pin only the new prompt while preserving result, policy and protocol")
	}
	for _, text := range []string{"fixed-source-questions@1", "before any tool is run", "remains unverified", "Never invent an obs identifier",
		"check.outcome", "exactly one of supports, contradicts or inconclusive", "supports means it supports that statement",
		"contradicts means it contradicts that statement", "inconclusive means this check cannot decide it", "Do not substitute synonyms such as refutes"} {
		if !strings.Contains(v3Text, text) {
			t.Fatalf("v3 system prompt is missing %q", text)
		}
	}
	v4, v4Text, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 4)
	if err != nil || v4.Profile.Version != 4 || v4.Result != v3.Result || v4.Policy != v3.Policy || v4.Protocol != v3.Protocol || v4.Profile.SHA256 == v3.Profile.SHA256 {
		t.Fatalf("v4 must change only the prompt pin: %v", err)
	}
	if strings.Contains(v3Text, researchStepLengthGuidanceV4) || !strings.Contains(v4Text, researchStepCheckOutcomeGuidanceV3) ||
		!strings.Contains(v4Text, "Unicode code points") ||
		!strings.Contains(v4Text, fmt.Sprintf("finish.summary at most %d", agentruntime.ResearchStepSummaryLimit())) {
		t.Fatal("v4 bounds missing, drifted from the validator, or historical v3 changed")
	}
	if _, _, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 5); err == nil {
		t.Fatal("unknown prompt version accepted")
	}
}
