package contextmanager

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHistoricalResearchKeepsRecordedRefutationAndGaps(t *testing.T) {
	body := "Measured value: 17"
	sha := sumHex([]byte(body))
	pin := FixedSourceV2{Kind: "execution_output", ID: 8, Version: 2, Origin: "explicit", Role: "measurement",
		Representation: "original_excerpt", OriginalSHA256: sha, ExcerptSHA256: sha, Range: &ByteRange{0, int64(len(body))}}
	execution := ResearchRecordRef{Kind: "execution", ID: "12", Revision: 1}
	note := ResearchNote{Record: ResearchRecordRef{Kind: "assessment", ID: "5", Revision: 2}, Text: "Operating limit remains unknown."}
	state := ResearchState{ProjectID: 1, Revision: ResearchRecordRef{Kind: "run", ID: "2", Revision: 5},
		Goal:        &ResearchNote{Record: ResearchRecordRef{Kind: "goal", ID: "4", Revision: 3}, Text: "Measure pinned version."},
		Experiments: []ResearchExperiment{{ResearchNote: ResearchNote{Record: execution, Text: "private action details"}, State: "unknown"}},
		Observations: []ResearchObservation{{Record: ResearchRecordRef{Kind: "observation", ID: "6", Revision: 1}, Relation: "refutes",
			Execution: &execution, Source: pin}},
		Open: []ResearchNote{note}, Capabilities: []ResearchNote{{Record: execution, Text: "not inherited"}}}
	selected := []ResearchCitation{{Index: 2, Source: ResolvedFixedSource{FixedSourceV2: pin, ByteLength: int64(len(body)), Content: body,
		Output: &FixedOutputRef{ExecutionID: 12, Role: "stdout"}}}}
	wire, err := RenderResearchState(1, state, selected)
	if err != nil {
		t.Fatal(err)
	}
	history, err := ReadHistoricalResearch(1, string(wire), 2)
	if err != nil {
		t.Fatal(err)
	}
	if history.Goal.Record.Revision != 3 || history.Observations[0].Relation != "refutes" ||
		history.Observations[0].Citation != 2 || history.Open[0] != note || history.Experiments[0].State != "unknown" {
		t.Fatalf("historical relationships or limits lost: %+v", history)
	}
	output, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(output), "available_capabilities") || strings.Contains(string(output), "private action details") {
		t.Fatalf("handed off action details: %s", output)
	}
	if _, err = ReadHistoricalResearch(1, string(wire), 1); err == nil {
		t.Fatal("retained observation with unresolved citation")
	}
	if _, err = ReadHistoricalResearch(2, string(wire), 2); err == nil {
		t.Fatal("accepted projection from another project")
	}
}
