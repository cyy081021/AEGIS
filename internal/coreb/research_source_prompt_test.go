package coreb

import (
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
	fresh, freshText, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	if old.Profile.Version != 1 || fresh.Profile.Version != 2 || old.Profile.SHA256 == fresh.Profile.SHA256 || old.Result != fresh.Result || old.Policy != fresh.Policy || old.Protocol != fresh.Protocol {
		t.Fatal("prompt must have a distinct pin without changing result, policy or protocol")
	}
	if strings.Contains(oldText, "fixed-source-questions@1") || !strings.Contains(oldText, "the observations[].id that raised it") {
		t.Fatal("historical prompt changed")
	}
	for _, text := range []string{"fixed-source-questions@1", "before any tool is run", "remains unverified", "Never invent an obs identifier"} {
		if !strings.Contains(freshText, text) {
			t.Fatalf("missing %q", text)
		}
	}
	if _, _, err := v2ProfileAtVersion(snap, agentruntime.ResearchStep, strictProtocol(), 4, 3); err == nil {
		t.Fatal("unimplemented prompt version accepted")
	}
}
