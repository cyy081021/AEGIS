package exportcheck

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func archivedResponseCitationCase(t *testing.T) (agentruntime.ResearchStepValue, research.ExecutionObservation, []contextmanager.ResearchCitation) {
	t.Helper()
	raw, err := os.ReadFile("testdata/response-input-missing-citations.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Provenance struct {
			RawSHA string `json:"raw_result_sha256"`
			Reason string `json:"historical_reason"`
		} `json:"provenance"`
		RawResult   string                        `json:"raw_result"`
		Observation research.ExecutionObservation `json:"observation"`
		Delivered   []struct {
			Index  int                                `json:"index"`
			Source contextmanager.ResolvedFixedSource `json:"source"`
		} `json:"delivered"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if workflow.SHA256(fixture.RawResult) != fixture.Provenance.RawSHA || fixture.Provenance.Reason != "response_input_admission" {
		t.Fatal("archived failure was rewritten")
	}
	var receipt struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(fixture.RawResult), &receipt); err != nil || len(receipt.Choices) != 1 {
		t.Fatal("invalid archive receipt", err)
	}
	step, err := agentruntime.ValidateResearchStepRaw([]byte(receipt.Choices[0].Message.Content))
	if err != nil || step.Kind != agentruntime.StepAct || step.Action == nil || len(step.Citations) != 0 {
		t.Fatal("original shape-valid, citation-missing failure changed", err)
	}
	args, err := decodeHTTPArguments(step.Action.Arguments)
	if err != nil || args.SourceObservation != observationLabel(fixture.Observation.ObservationID) {
		t.Fatal("archived action does not select the recorded observation", err)
	}
	var delivered []contextmanager.ResearchCitation
	for _, source := range fixture.Delivered {
		delivered = append(delivered, contextmanager.ResearchCitation{Index: source.Index, Source: source.Source})
	}
	return step, fixture.Observation, delivered
}

func TestHTTPResponseCitationArchivedFailureAndDiagnosticCopies(t *testing.T) {
	for _, tc := range []struct {
		name      string
		citations []int
		mutate    func([]contextmanager.ResearchCitation) []contextmanager.ResearchCitation
		want      string
	}{
		{"original_missing", nil, nil, "missing_citations"},
		{"empty", []int{}, nil, "missing_citations"},
		{"stdout", []int{1}, nil, ""},
		{"observation", []int{2}, nil, ""},
		{"both", []int{1, 2}, nil, ""},
		{"unrelated_handbook", []int{3}, nil, "source_mismatch"},
		{"template_is_not_response", []int{4}, nil, "source_mismatch"},
		{"index_not_in_current_delivery", []int{5}, nil, "source_mismatch"},
		{"no_body", []int{2}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation { return s[1:] }, "source_not_delivered"},
		{"no_observation", []int{1}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation {
			return append(s[:1], s[2:]...)
		}, "source_not_delivered"},
		{"wrong_body_version", []int{1}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation {
			s[0].Source.Version++
			return s
		}, "source_not_delivered"},
		{"wrong_observation_version", []int{1}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation {
			s[1].Source.Version++
			return s
		}, "source_not_delivered"},
		{"wrong_kind_same_id", []int{2}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation {
			s[1].Source.Kind = "material"
			return s
		}, "source_not_delivered"},
		{"wrong_hash", []int{2}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation {
			s[0].Source.OriginalSHA256 = strings.Repeat("0", 64)
			return s
		}, "source_not_delivered"},
		{"partial_range", []int{2}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation {
			s[0].Source.Range.End--
			return s
		}, "source_not_delivered"},
		{"tampered_body", []int{2}, func(s []contextmanager.ResearchCitation) []contextmanager.ResearchCitation {
			s[0].Source.Content += "x"
			return s
		}, "source_not_delivered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step, observation, delivered := archivedResponseCitationCase(t)
			before, _ := json.Marshal(step)
			if tc.mutate != nil {
				delivered = tc.mutate(delivered)
			}
			// Only the diagnostic copy supplies alternate citations; no model call,
			// admission transaction, derived artifact or tool execution is made.
			err := validateResponseInputCitations(delivered, observation, tc.citations)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, platform.ErrInvalid) || responseInputAdmissionReason(err) != "response_input_"+tc.want {
				t.Fatalf("want %s, got %v", tc.want, err)
			}
			after, _ := json.Marshal(step)
			if string(before) != string(after) {
				t.Fatal("rewrote original action")
			}
		})
	}
}

func TestHTTPResponseCitationReasonProjection(t *testing.T) {
	for _, reason := range []string{"missing_citations", "source_not_delivered", "source_mismatch"} {
		err := fmt.Errorf("wrapped: %w", responseInputError(reason))
		if responseInputAdmissionReason(err) != "response_input_"+reason {
			t.Fatal(err)
		}
	}
	for _, err := range []error{platform.ErrForbidden, responseInputError("observation_unavailable"), responseInputError("output_changed"), errors.New("private detail")} {
		if responseInputAdmissionReason(err) != "response_input_admission" {
			t.Fatal("exposed unrelated internal reason", err)
		}
	}
}

func TestHTTPResponseCitationContractInInitialAndFollowupMessages(t *testing.T) {
	p := Plan{ResultProfile: agentruntime.ResearchStep, ContextEvidence: contextmanager.ExperimentEvidenceContract,
		ControlInputsContract: FixedControlInputsContract, QuestionSourcesContract: FixedSourceQuestionsContract,
		DelegationContract: SpecialistDelegationContract,
		Tools: []ToolPlan{{Control: "compare", Tool: "authz-matrix", ResponseInput: &HTTPResponseInput{HTTPResponseInputContract},
			Inputs: []workflow.ArtifactBinding{{Kind: "artifact", Role: "target", ID: 1, Version: 1, SHA256: strings.Repeat("1", 64)}}}}}
	for _, conversation := range []int64{0, 10} {
		r := run{plan: p}
		r.ConversationID = conversation
		message, err := roundMessage(r)
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(message, "State and constraints: ")
		if len(parts) != 2 {
			t.Fatal("missing assembled state")
		}
		var state struct {
			Controls []ControlBrief `json:"available_controls"`
		}
		if err := json.Unmarshal([]byte(parts[1]), &state); err != nil || len(state.Controls) != 1 {
			t.Fatal("missing control contract", err)
		}
		brief := state.Controls[0].ResponseInput
		if brief == nil || brief.GuidanceVersion != 2 || !brief.Citations.Required || brief.Citations.MinItems != 1 ||
			!strings.Contains(brief.Citations.Source, "top-level") || !strings.Contains(brief.Citations.Source, "both must be delivered") {
			t.Fatalf("conditional citation rule not delivered: %#v", brief)
		}
		if conversation == 0 && (!strings.Contains(message, "Example assumption only") || !strings.Contains(message, responseInputActExample("compare"))) {
			t.Fatal("initial example not delivered or unlabelled")
		}
		t.Logf("assembled conversation=%d utf8_bytes=%d (not a token count)", conversation, len(message))
	}
	example, err := agentruntime.ValidateResearchStepRaw([]byte(responseInputActExample("compare")))
	if err != nil || example.Action.Tool != "compare" || len(example.Citations) != 1 || example.Citations[0] != 4 {
		t.Fatal("inconsistent act example", err)
	}
	if _, err := decodeHTTPArguments(example.Action.Arguments); err != nil {
		t.Fatal(err)
	}
	// Ordinary actions and the existing generic schema retain their old meaning.
	if _, err := agentruntime.ValidateResearchStepRaw([]byte(`{"schema_version":1,"kind":"act","thought":"read","action":{"tool":"read","arguments":{}}}`)); err != nil {
		t.Fatal(err)
	}
	p.Tools[0].ResponseInput = nil
	ordinary, err := roundMessage(run{plan: p})
	if err != nil || strings.Contains(ordinary, "guidance_version") || strings.Contains(ordinary, "HTTP response input guidance") {
		t.Fatal("ordinary profile changed", err)
	}
}
