package contextmanager

import "strconv"

const compactResearchInstructions = "Current state: null means unknown. Apply current scope and gaps. Earlier drafts are tentative; execution status does not confirm a hypothesis. Cite current sources. An acceptance citation supplies its text."

type compactResearchNote struct {
	Record   ResearchRecordRef `json:"record"`
	Text     string            `json:"text,omitempty"`
	Citation int               `json:"current_citation,omitempty"`
}

type compactObservationView struct {
	Record        ResearchRecordRef  `json:"record"`
	Relation      string             `json:"relation"`
	Execution     *ResearchRecordRef `json:"execution,omitempty"`
	Citation      int                `json:"current_citation"`
	InputCitation int                `json:"input_citation,omitempty"`
}

type compactResearchView struct {
	researchStateView
	Presentation string                   `json:"presentation"`
	Acceptance   []compactResearchNote    `json:"acceptance_conditions"`
	Observations []compactObservationView `json:"observations"`
}

// compactResearchState consumes only a verified view. Observation pins are
// carried by the same request's already-validated current source messages.
func compactResearchState(full researchStateView, selected []ResearchCitation) compactResearchView {
	view := compactResearchView{researchStateView: full, Presentation: CompactResearchPresentation}
	view.Instructions = compactResearchInstructions
	if full.Acceptance != nil {
		view.Acceptance = make([]compactResearchNote, 0, len(full.Acceptance))
	}
	for _, note := range full.Acceptance {
		projection := compactResearchNote{Record: note.Record, Text: note.Text}
		if citation := acceptanceCitation(note, selected); citation != 0 {
			projection.Citation, projection.Text = citation, ""
		}
		view.Acceptance = append(view.Acceptance, projection)
	}
	if full.Observations != nil {
		view.Observations = make([]compactObservationView, 0, len(full.Observations))
	}
	for _, observation := range full.Observations {
		view.Observations = append(view.Observations, compactObservationView{
			Record: observation.Record, Relation: observation.Relation, Execution: observation.Execution,
			Citation: observation.Citation, InputCitation: observation.InputCitation,
		})
	}
	if full.ExperimentEvidence != nil && len(full.ExperimentEvidence.Runs) > 4 {
		view.ExperimentEvidence = compactExperimentEvidence(full.ExperimentEvidence)
	}
	return view
}

// compactExperimentEvidence keeps the 4 most recent runs in full detail and
// trims repetitive boilerplate (admitted_from, workflow_run, redundant
// environment pins that match a retained recent run, and uncited
// reference-only/unavailable slots without gaps) from older succeeded runs.
// Unique older environments, verified-empty outputs (coverage=empty_verified),
// observation citations, gaps, truncations, and active citations remain intact.
func compactExperimentEvidence(ev *experimentEvidenceView) *experimentEvidenceView {
	out := &experimentEvidenceView{
		Contract:       ev.Contract,
		Interpretation: ev.Interpretation,
		Runs:           make([]experimentRunView, len(ev.Runs)),
	}
	recentCutoff := len(ev.Runs) - 4
	recentEnvs := make([]EnvironmentPin, 0, 4)
	for i := recentCutoff; i < len(ev.Runs); i++ {
		if ev.Runs[i].Environment != nil {
			recentEnvs = append(recentEnvs, *ev.Runs[i].Environment)
		}
	}
	hasRecentEnv := func(env *EnvironmentPin) bool {
		if env == nil {
			return false
		}
		for _, r := range recentEnvs {
			if r == *env {
				return true
			}
		}
		return false
	}
	for i, rv := range ev.Runs {
		if i >= recentCutoff || rv.State != "succeeded" || rv.ObservationGap != "" {
			out.Runs[i] = rv
			continue
		}
		hasGapOrTruncated := false
		for _, m := range rv.Members {
			if m.Gap != "" || m.Truncated {
				hasGapOrTruncated = true
				break
			}
		}
		if hasGapOrTruncated {
			out.Runs[i] = rv
			continue
		}
		trimmed := rv
		trimmed.AdmittedFrom = nil
		trimmed.WorkflowRun = nil
		// P0-2: Only omit Environment when an identical EnvironmentPin is already
		// preserved in the retained recent runs; keep unique older environments intact.
		if hasRecentEnv(rv.Environment) {
			trimmed.Environment = nil
		}
		compactMembers := make([]experimentMemberView, 0, len(rv.Members))
		for _, m := range rv.Members {
			// P0-3: Retain cited members AND verified-empty outputs (never drop
			// empty_verified to look like uncollected/omitted output).
			if m.Citation != 0 || m.Coverage == "empty_verified" || m.Gap != "" || m.Truncated {
				compactMembers = append(compactMembers, m)
			}
		}
		trimmed.Members = compactMembers
		out.Runs[i] = trimmed
	}
	return out
}

func acceptanceCitation(note ResearchNote, selected []ResearchCitation) int {
	match := 0
	for _, candidate := range selected {
		source := candidate.Source
		if source.Kind != note.Record.Kind || strconv.FormatInt(source.ID, 10) != note.Record.ID ||
			source.Version != note.Record.Revision || source.Optional || source.Representation != "original_excerpt" ||
			source.Range == nil || source.Range.Start != 0 || source.Range.End != source.ByteLength ||
			source.Content != note.Text || int64(len(source.Content)) != source.ByteLength ||
			source.OriginalSHA256 != source.ExcerptSHA256 || sumHex([]byte(source.Content)) != source.OriginalSHA256 {
			continue
		}
		if match != 0 {
			return 0
		}
		match = candidate.Index
	}
	return match
}
