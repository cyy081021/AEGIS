package coreb

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestCounterPromptVersionsExposeExistingSchema(t *testing.T) {
	snapshot := agentconfig.Snapshot{Profile: "fixed-counter-test", Version: 1}
	protocol := cloudProtocol(agentruntime.OpenAIProtocol)
	legacy, base, err := v2ProfileForProtocol(snapshot, agentruntime.CounterComparison, protocol)
	if err != nil || legacy.Profile.Version != 1 {
		t.Fatalf("counter default changed: %#v %v", legacy, err)
	}
	explicitLegacy, legacyText, err := v2ProfileAtVersion(snapshot, agentruntime.CounterComparison, protocol, 4, 1)
	if err != nil || explicitLegacy != legacy || legacyText != base {
		t.Fatal("explicit legacy version drifted")
	}
	v2, enumText, err := v2ProfileAtVersion(snapshot, agentruntime.CounterComparison, protocol, 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	v3, objectText, err := v2ProfileAtVersion(snapshot, agentruntime.CounterComparison, protocol, 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Result != legacy.Result || v3.Result != legacy.Result || v2.Policy != legacy.Policy ||
		v3.Policy != legacy.Policy || v2.Protocol != legacy.Protocol || v3.Protocol != legacy.Protocol ||
		v2.Profile.Version != 2 || v3.Profile.Version != 3 || v2.Profile.SHA256 == legacy.Profile.SHA256 ||
		v2.Profile.SHA256 == v3.Profile.SHA256 {
		t.Fatalf("unexpected pin changes: %#v %#v %#v", legacy, v2, v3)
	}
	if strings.Replace(enumText, counterJudgmentGuidance, "", 1) != base ||
		strings.Replace(objectText, counterObservationGuidance, "", 1) != enumText {
		t.Fatal("more than the selected guidance changed")
	}
	_, raw, _ := agentruntime.ResultContract(agentruntime.CounterComparison)
	var schema struct {
		Properties struct {
			Judgment struct {
				Enum []string `json:"enum"`
			} `json:"judgment"`
			Observations struct {
				Items struct {
					Required []string `json:"required"`
				} `json:"items"`
			} `json:"observations"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for _, value := range schema.Properties.Judgment.Enum {
		if !strings.Contains(counterJudgmentGuidance, value) {
			t.Errorf("missing judgment enum %q", value)
		}
	}
	for _, field := range schema.Properties.Observations.Items.Required {
		if !strings.Contains(counterObservationGuidance, field) {
			t.Errorf("missing observation field %q", field)
		}
	}
	if _, _, err := v2ProfileAtVersion(snapshot, agentruntime.CounterComparison, protocol, 4, 4); err == nil {
		t.Fatal("accepted an unpublished prompt version")
	}
	if _, _, err := v2ProfileAtVersion(snapshot, agentruntime.DocumentReview, protocol, 4, 2); err == nil {
		t.Fatal("counter guidance leaked to another result profile")
	}
}

func TestExportPromptV2KeepsResultAndAuthorityPins(t *testing.T) {
	snapshot := agentconfig.Snapshot{Profile: "export-assurance", Version: 1}
	protocol := cloudProtocol(agentruntime.OpenAIProtocol)
	legacy, before, err := v2ProfileForProtocol(snapshot, agentruntime.ExportFieldCheck, protocol)
	if err != nil || legacy.Profile.Version != 1 {
		t.Fatalf("export default changed: %#v %v", legacy, err)
	}
	v2, after, err := v2ProfileAtVersion(snapshot, agentruntime.ExportFieldCheck, protocol, 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Profile.Version != 2 || v2.Profile.SHA256 == legacy.Profile.SHA256 ||
		v2.Result != legacy.Result || v2.Policy != legacy.Policy || v2.Protocol != legacy.Protocol ||
		v2.SignedReferenceGrant != legacy.SignedReferenceGrant ||
		strings.Replace(after, exportFieldGuidanceV2, "", 1) != before {
		t.Fatal("export revision must add only format guidance and a new profile pin")
	}
	for _, requirement := range []string{
		"all seven fields and no extras", "schema_version: integer 1",
		"pending, observed_conformance, observed_nonconformance, insufficient", "1 to 320 Unicode code points",
		"0 to 6 objects", "1 to 420 Unicode code points", "0 to 4 nonblank strings",
		"1 to 260 Unicode code points", "normal_input, missing_public_id_input, request_evidence, finish",
		"1 to 360 Unicode code points", "at most 16 entries", "no entry above the current source count",
	} {
		if !strings.Contains(after, requirement) {
			t.Errorf("missing guidance %q", requirement)
		}
	}
	if _, _, err := v2ProfileAtVersion(snapshot, agentruntime.ExportFieldCheck, protocol, 4, 3); err == nil {
		t.Fatal("accepted an unpublished export prompt version")
	}
}
