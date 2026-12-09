package agentruntime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCorrectionDiagnosisRequiresOnlyWhitelistedShapeErrors(t *testing.T) {
	cases := []struct {
		name string
		step ResearchStepValue
		want bool
	}{
		{"summary", ResearchStepValue{SchemaVersion: 1, Kind: StepFinish, Thought: "inspect", Summary: strings.Repeat("界", stepSummaryLimit+29)}, true},
		{"summary and bad citation", ResearchStepValue{SchemaVersion: 1, Kind: StepFinish, Thought: "inspect", Summary: strings.Repeat("x", stepSummaryLimit+29), Citations: []int{2}}, false},
		{"outcome", ResearchStepValue{SchemaVersion: 1, Kind: StepCheck, Thought: "inspect",
			Check: &ResearchCheckBlock{QuestionKey: "q-1", Check: "reproduce", Evidence: "obs:1", Outcome: "refutes", Basis: "observed"}}, true},
		{"outcome and overlong basis", ResearchStepValue{SchemaVersion: 1, Kind: StepCheck, Thought: "inspect",
			Check: &ResearchCheckBlock{QuestionKey: "q-1", Check: "reproduce", Evidence: "obs:1", Outcome: "refutes", Basis: strings.Repeat("x", checkBasisLimit+1)}}, false},
		{"check name", ResearchStepValue{SchemaVersion: 1, Kind: StepCheck, Thought: "inspect",
			Check: &ResearchCheckBlock{QuestionKey: "q-1", Check: "repeat", Evidence: "obs:1", Outcome: "inconclusive"}}, false},
		{"proposal", ResearchStepValue{SchemaVersion: 1, Kind: StepPropose, Thought: "inspect",
			Proposal: &ResearchProposalBlock{Statement: "A property", RaisedBy: "1", Checks: []string{"repeat"}}}, true},
		{"proposal and duplicate", ResearchStepValue{SchemaVersion: 1, Kind: StepPropose, Thought: "inspect",
			Proposal: &ResearchProposalBlock{Statement: "A property", RaisedBy: "1", Checks: []string{"repeat", "repeat"}}}, false},
		{"proposal and rationale", ResearchStepValue{SchemaVersion: 1, Kind: StepPropose, Thought: "inspect",
			Proposal: &ResearchProposalBlock{Statement: "A property", RaisedBy: "1", Checks: []string{"repeat"}, Rationale: strings.Repeat("x", proposalRationaleLimit+1)}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.step)
			if err != nil {
				t.Fatal(err)
			}
			original := string(raw)
			_, got := DiagnoseResearchStepCorrection(raw, 1)
			if got != tc.want {
				t.Fatalf("eligible=%v, want %v", got, tc.want)
			}
			if string(raw) != original {
				t.Fatal("diagnosis changed the original response")
			}
		})
	}
	duplicate := []byte(`{"schema_version":1,"kind":"finish","thought":"a","thought":"b","summary":""}`)
	if _, ok := DiagnoseResearchStepCorrection(duplicate, 1); ok {
		t.Fatal("duplicate JSON fields were eligible")
	}
}
