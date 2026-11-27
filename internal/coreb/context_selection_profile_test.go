package coreb

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestSelectionJSONObjectPromptKeepsFrozenDefault(t *testing.T) {
	snapshot := agentconfig.Snapshot{Profile: "test-selector", Version: 1}
	baseline, baselineSystem, err := v2Profile(snapshot, agentruntime.ContextSelection)
	if err != nil {
		t.Fatal(err)
	}
	configured, configuredSystem, err := v2ProfileForProtocol(snapshot, agentruntime.ContextSelection, selectorJSONObjectProtocol())
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Profile.Version != 1 || configured.Profile.Version != 2 ||
		baseline.Profile.SHA256 == configured.Profile.SHA256 || baseline.Result != configured.Result {
		t.Fatalf("expected new prompt pin and unchanged result pin: %#v, %#v", baseline, configured)
	}
	if !strings.Contains(baselineSystem, selectionPrompt) || strings.Contains(baselineSystem, "context-selection-guidance@1") ||
		!strings.Contains(configuredSystem, selectionPrompt+selectionJSONObjectGuidanceV1) {
		t.Fatal("only the explicit protocol may extend the frozen Selector prompt")
	}
	for _, rule := range []string{
		`Echo the fixed contract "context-selection@1" under contract`,
		"Do not add a type field",
		"160 Unicode code points per entry",
		"Retain useful selected spans",
		"An unrelated unknown does not establish a gap",
	} {
		if !strings.Contains(configuredSystem, rule) {
			t.Errorf("opt-in guidance did not state %q", rule)
		}
	}
}
