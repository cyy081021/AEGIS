package contextmanager

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const ResearchStateContract = "research-working-state@1"
const CompactResearchPresentation = "research-view-compact@1"

// ResearchRecordRef identifies a committed row revision in the already
// authorised project. The producer owns the row, revision and access fence.
type ResearchRecordRef struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type ResearchNote struct {
	Record ResearchRecordRef `json:"record"`
	Text   string            `json:"text"`
}

type ResearchHypothesis struct {
	ResearchNote
	State      string   `json:"state"`
	Conditions []string `json:"conditions"`
}

type ResearchExperiment struct {
	ResearchNote
	State string `json:"state"`
}

type ResearchObservation struct {
	Record    ResearchRecordRef  `json:"record"`
	Relation  string             `json:"relation"`
	Source    FixedSourceV2      `json:"source"`
	Execution *ResearchRecordRef `json:"execution,omitempty"`
	Input     *FixedSourceV2     `json:"input,omitempty"`
}

type ResearchBudget struct {
	Record    ResearchRecordRef `json:"record"`
	Remaining int64             `json:"remaining"`
	Unit      string            `json:"unit"`
}

// ResearchState is an input to rendering, not an alternative state store.
// A nil field means unknown; an explicitly empty list means known empty.
// The store that produces this value verifies every reference in one project
// and read transaction, and rechecks its revision before dispatch.
type ResearchState struct {
	ProjectID          int64                 `json:"project_id,string"`
	Revision           ResearchRecordRef     `json:"revision"`
	Goal               *ResearchNote         `json:"goal"`
	Amendments         []ResearchNote        `json:"user_amendments"`
	Acceptance         []ResearchNote        `json:"acceptance_conditions"`
	Versions           []ResearchNote        `json:"applicable_versions"`
	Hypotheses         []ResearchHypothesis  `json:"hypotheses"`
	Experiments        []ResearchExperiment  `json:"experiments"`
	Observations       []ResearchObservation `json:"observations"`
	Open               []ResearchNote        `json:"unresolved"`
	Budget             *ResearchBudget       `json:"budget"`
	Stop               []ResearchNote        `json:"stop_conditions"`
	Capabilities       []ResearchNote        `json:"available_capabilities"`
	ExperimentEvidence *ExperimentEvidence `json:"experiment_evidence,omitempty"`
	Presentation       string              `json:"-"`
	// HistoryCompactedThroughSeq is an optional monotonic epoch watermark
	// (coreb_messages.seq) owned by the run checkpoint. Historical research
	// turns at or before this watermark undergo deterministic L3 compaction
	// without altering source citation indices or recent turns.
	HistoryCompactedThroughSeq int64 `json:"-"`
	// CitationUsage is supplied by the trusted state owner. It is evaluated
	// after source selection and is display guidance, not persisted authority.
	CitationUsage func([]ResearchCitation) (string, error) `json:"-"`
}

type ResearchStateStamp struct {
	Contract           string            `json:"contract"`
	StateSHA           string            `json:"state_sha256"`
	ProjectID          int64             `json:"project_id,string"`
	Revision           ResearchRecordRef `json:"revision"`
	Presentation       string            `json:"presentation,omitempty"`
	ExperimentEvidence *struct {
		Contract string `json:"contract"`
	} `json:"experiment_evidence,omitempty"`
}

// ResearchStateSHA allows the state owner to check the dispatched revision
// without depending on citation order or display details.
func ResearchStateSHA(state ResearchState) (string, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	return sumHex(raw), nil
}

// ResearchCitation represents a retained current source after admission
// selection. The caller supplies only sources resolved in the same project.
type ResearchCitation struct {
	Index  int
	Source ResolvedFixedSource
}

type researchObservationView struct {
	ResearchObservation
	Citation      int `json:"current_citation"`
	InputCitation int `json:"input_citation,omitempty"`
}

const researchStateInstructions = "This is the current recorded research state. Null means unknown. Use the current goal, version scope and unresolved conditions as written. Earlier turns retain their historical meaning; earlier assistant drafts are tentative. Do not treat an execution status as confirmation of a hypothesis. Cite only current source numbers for evidence."

type researchStateView struct {
	Contract     string `json:"contract"`
	StateSHA     string `json:"state_sha256"`
	Instructions string `json:"interpretation"`
	ResearchState
	Observations       []researchObservationView `json:"observations"`
	ExperimentEvidence *experimentEvidenceView   `json:"experiment_evidence,omitempty"`
	CitationUsage      string                    `json:"citation_use,omitempty"`
}

// RenderResearchState verifies the evidence binding against the actual selected
// sources. Losing an observation to selection is an error, never a silent trim.
func RenderResearchState(project int64, state ResearchState, sources []ResearchCitation) ([]byte, error) {
	if project < 1 || state.ProjectID != project || !validResearchRef(state.Revision) {
		return nil, fmt.Errorf("research state identity or project mismatch")
	}
	if err := validateResearchSections(state); err != nil {
		return nil, err
	}

	var observations []researchObservationView
	if state.Observations != nil {
		observations = make([]researchObservationView, 0, len(state.Observations))
	}
	seen := make(map[int]bool)
	for _, source := range sources {
		if source.Index < 1 || seen[source.Index] {
			return nil, fmt.Errorf("invalid research citation numbering")
		}
		seen[source.Index] = true
	}
	for _, observation := range state.Observations {
		if !validResearchRef(observation.Record) || !slices.Contains([]string{"supports", "refutes", "unclassified"}, observation.Relation) ||
			(observation.Execution != nil && !validResearchRef(*observation.Execution)) {
			return nil, fmt.Errorf("invalid research observation")
		}
		index, err := researchObservationCitation(observation.Record, observation.Source, observation.Execution, sources)
		if err != nil {
			return nil, err
		}
		view := researchObservationView{ResearchObservation: observation, Citation: index}
		if observation.Input != nil {
			view.InputCitation, err = researchObservationCitation(ResearchRecordRef{}, *observation.Input, nil, sources)
			if err != nil {
				return nil, fmt.Errorf("recorded experiment input: %w", err)
			}
		}
		observations = append(observations, view)
	}
	evidence, err := renderExperimentEvidence(state.ExperimentEvidence, observations, sources)
	if err != nil {
		return nil, err
	}
	sha, err := ResearchStateSHA(state)
	if err != nil {
		return nil, err
	}
	full := researchStateView{
		Contract: ResearchStateContract, StateSHA: sha, Instructions: researchStateInstructions,
		ResearchState: state, Observations: observations, ExperimentEvidence: evidence,
	}
	if state.CitationUsage != nil {
		full.CitationUsage, err = state.CitationUsage(sources)
		if err != nil {
			return nil, err
		}
	}
	switch state.Presentation {
	case "":
		return json.Marshal(full)
	case CompactResearchPresentation:
		// Compaction is about the size of the research record, not about whether
		// experiment evidence exists yet. A run that has asked a question but run
		// nothing still needs a bounded context.
		return json.Marshal(compactResearchState(full, sources))
	}
	return nil, fmt.Errorf("unsupported research presentation")
}

func researchObservationCitation(record ResearchRecordRef, ref FixedSourceV2, execution *ResearchRecordRef, sources []ResearchCitation) (int, error) {
	// The delivered source that *is* this observation wins over the fixed source
	// it was derived from: a finding must cite the observation, and the derived
	// stdout sits at a different index.
	if record.Kind == "observation" {
		if id, convErr := strconv.ParseInt(record.ID, 10, 64); convErr == nil {
			for _, selected := range sources {
				if selected.Source.Kind == "observation" && selected.Source.ID == id {
					return selected.Index, nil
				}
			}
		}
	}
	match := 0
	found := false
	for _, selected := range sources {
		src := selected.Source
		if !reflect.DeepEqual(src.FixedSourceV2, ref) {
			continue
		}
		if found {
			return 0, fmt.Errorf("ambiguous research observation citation")
		}
		found = true
		if execution != nil && src.Output != nil &&
			(execution.Kind != "execution" || execution.ID != strconv.FormatInt(src.Output.ExecutionID, 10)) {
			return 0, fmt.Errorf("research observation execution mismatch")
		}
		if record.Kind == "" && src.Representation == "metadata" && !src.Optional &&
			src.Range == nil && src.Content == "" && src.ExcerptSHA256 == "" && validDigest(src.OriginalSHA256) {
			match = selected.Index
		} else if src.Content != "" && src.Range != nil && !src.Optional && utf8.ValidString(src.Content) &&
			src.Range.Start >= 0 && src.Range.End-src.Range.Start == int64(len(src.Content)) &&
			sumHex([]byte(src.Content)) == src.ExcerptSHA256 {
			match = selected.Index
		}
	}
	if match == 0 {
		return 0, fmt.Errorf("required research observation is not in the current verified input")
	}
	return match, nil
}

func validResearchRef(ref ResearchRecordRef) bool {
	return utf8.ValidString(ref.Kind) && utf8.ValidString(ref.ID) &&
		strings.TrimSpace(ref.Kind) != "" && strings.TrimSpace(ref.ID) != "" && ref.Revision > 0
}

func validResearchNote(note ResearchNote) bool {
	return validResearchRef(note.Record) && utf8.ValidString(note.Text) && strings.TrimSpace(note.Text) != ""
}

func validateResearchSections(state ResearchState) error {
	if state.Goal != nil && !validResearchNote(*state.Goal) {
		return fmt.Errorf("invalid research goal")
	}
	for _, notes := range [][]ResearchNote{state.Amendments, state.Acceptance, state.Versions, state.Open, state.Stop, state.Capabilities} {
		for _, note := range notes {
			if !validResearchNote(note) {
				return fmt.Errorf("invalid research state note")
			}
		}
	}
	for _, hypothesis := range state.Hypotheses {
		if !validResearchNote(hypothesis.ResearchNote) ||
			!slices.Contains([]string{"open", "under_test", "supported_by_observations", "refuted", "unresolved"}, hypothesis.State) {
			return fmt.Errorf("invalid research hypothesis")
		}
		for _, condition := range hypothesis.Conditions {
			if !utf8.ValidString(condition) || strings.TrimSpace(condition) == "" {
				return fmt.Errorf("invalid research hypothesis condition")
			}
		}
	}
	for _, experiment := range state.Experiments {
		if !validResearchNote(experiment.ResearchNote) ||
			!slices.Contains([]string{"pending", "queued", "running", "succeeded", "failed", "unknown", "blocked", "cancelled", "timed_out", "revoked"}, experiment.State) {
			return fmt.Errorf("invalid research experiment")
		}
	}
	if state.Budget != nil && (!validResearchRef(state.Budget.Record) || state.Budget.Remaining < 0 || strings.TrimSpace(state.Budget.Unit) == "") {
		return fmt.Errorf("invalid research budget")
	}
	return nil
}
