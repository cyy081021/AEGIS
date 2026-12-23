package contextmanager

import (
	"fmt"
	"reflect"
	"slices"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const ExperimentEvidenceContract = "experiment-evidence@1"

// ExperimentEvidence uses committed records from the existing state owner.
// Source bodies are rendered by the current fixed snapshot once, separately.
type ExperimentEvidence struct {
	Contract string                 `json:"contract"`
	Runs     []ExperimentContextRun `json:"runs"`
}

type ExperimentContextRun struct {
	Action          ResearchRecordRef  `json:"action"`
	AdmittedFrom    *ResearchRecordRef `json:"admitted_from,omitempty"`
	WorkflowRun     *ResearchRecordRef `json:"workflow_run,omitempty"`
	Conditions      []string           `json:"conditions,omitempty"`
	ExecutionID     int64              `json:"execution_id,string,omitempty"`
	Environment     *EnvironmentPin    `json:"environment,omitempty"`
	State           string             `json:"state"`
	Purpose         string             `json:"purpose"`
	ExitCode        *int               `json:"exit_code"`
	Members         []ExperimentMember `json:"members"`
	Observation     *ResearchRecordRef `json:"observation,omitempty"`
	ObservationRole string             `json:"observation_source_role,omitempty"`
}

type EnvironmentPin struct {
	ID          int64  `json:"id,string"`
	ToolVersion string `json:"tool_version"`
	Digest      string `json:"digest"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
}

// ExperimentSlot is the authority's exact input/output membership coordinate.
type ExperimentSlot struct {
	Direction string `json:"direction"`
	Role      string `json:"role"`
	Ordinal   int    `json:"ordinal"`
}

type ExperimentDelivery struct {
	ExperimentSlot
	ContentNeed   string           `json:"content_need"` // reference, full_text, exact_range
	SourceRole    string           `json:"source_role,omitempty"`
	ArtifactRange *ByteRange       `json:"artifact_range,omitempty"` // optional location in the original, even for binary
	AdmittedInput *ArtifactBinding `json:"admitted_input,omitempty"`
}

type ExperimentMember struct {
	ExperimentDelivery
	Source     *FixedSourceV2 `json:"source,omitempty"`
	ByteLength int64          `json:"byte_length"`
	Truncated  bool           `json:"capture_truncated,omitempty"`
	Missing    string         `json:"missing,omitempty"`
}

type experimentMemberView struct {
	ExperimentSlot
	ArtifactRange *ByteRange        `json:"artifact_range,omitempty"`
	ContentNeed   string            `json:"content_need,omitempty"`
	Citation      int               `json:"current_citation,omitempty"`
	Coverage      string            `json:"coverage"`
	Gap           string            `json:"gap,omitempty"`
	Locator       *artifactLocation `json:"locator,omitempty"`
	ByteLength    *int64            `json:"byte_length,omitempty"`
	Truncated     bool              `json:"capture_truncated,omitempty"`
}

type artifactLocation struct {
	ID      int64  `json:"id,string"`
	Version int64  `json:"version"`
	SHA256  string `json:"original_sha256"`
}

type experimentRunView struct {
	ExperimentContextRun
	Members             []experimentMemberView `json:"members"`
	ObservationCitation int                    `json:"observation_citation,omitempty"`
	ObservationGap      string                 `json:"observation_gap,omitempty"`
}

type experimentEvidenceView struct {
	Contract       string              `json:"contract"`
	Interpretation string              `json:"interpretation"`
	Runs           []experimentRunView `json:"runs"`
}

func renderExperimentEvidence(e *ExperimentEvidence, observations []researchObservationView, sources []ResearchCitation) (*experimentEvidenceView, error) {
	if e == nil {
		return nil, nil
	}
	if e.Contract != ExperimentEvidenceContract || len(e.Runs) > 128 {
		return nil, evidenceIntegrity("unsupported_experiment_evidence")
	}
	view := &experimentEvidenceView{Contract: e.Contract, Runs: []experimentRunView{},
		Interpretation: "Use current citations. Locators, gaps and unknown results do not establish unobserved facts."}
	seen := map[ResearchRecordRef]bool{}
	for _, run := range e.Runs {
		if !validResearchRef(run.Action) || seen[run.Action] || run.Purpose == "" || !utf8.ValidString(run.Purpose) ||
			(run.AdmittedFrom != nil && !validResearchRef(*run.AdmittedFrom)) ||
			(run.WorkflowRun != nil && !validResearchRef(*run.WorkflowRun)) ||
			!slices.Contains([]string{"pending", "queued", "running", "succeeded", "failed", "unknown", "blocked", "cancelled", "timed_out", "revoked"}, run.State) ||
			len(run.Members) > 32 || run.ExecutionID < 0 || (run.ExecutionID == 0 && (run.ExitCode != nil || run.Environment != nil || run.Observation != nil)) ||
			(run.ExecutionID > 0 && (run.Environment == nil || run.Environment.ID < 1 || !validDigest(run.Environment.Digest))) ||
			(run.State == "unknown" && run.ExitCode != nil) ||
			(run.Observation == nil && run.ObservationRole != "") ||
			(run.Observation != nil && !bindingRole.MatchString(run.ObservationRole)) {
			return nil, evidenceIntegrity("invalid_experiment_state")
		}
		seen[run.Action] = true
		rv := experimentRunView{ExperimentContextRun: run, Members: []experimentMemberView{}}
		if run.Observation != nil {
			found := false
			for _, o := range observations {
				if o.Record != *run.Observation {
					continue
				}
				if found || o.Execution == nil || *o.Execution != experimentExecutionRef(run.ExecutionID) {
					return nil, evidenceIntegrity("experiment_observation_mismatch")
				}
				found = true
			}
			if !found {
				return nil, evidenceIntegrity("experiment_observation_mismatch")
			}
			for _, selected := range sources {
				source := selected.Source
				if source.Role != run.ObservationRole {
					continue
				}
				if source.Kind != "observation" ||
					*run.Observation != (ResearchRecordRef{Kind: "observation", ID: fmt.Sprint(source.ID), Revision: source.Version}) ||
					rv.ObservationCitation != 0 {
					return nil, evidenceIntegrity("experiment_observation_mismatch")
				}
				index, err := researchObservationCitation(*run.Observation, source.FixedSourceV2, nil, sources)
				if err != nil {
					return nil, evidenceIntegrity("experiment_observation_content_invalid")
				}
				rv.ObservationCitation = index
			}
			if rv.ObservationCitation == 0 {
				rv.ObservationGap = "required_content_missing"
			}
		}
		slots := map[ExperimentSlot]bool{}
		for _, member := range run.Members {
			if slots[member.ExperimentSlot] || !validExperimentDelivery(member.ExperimentDelivery) {
				return nil, evidenceIntegrity("invalid_experiment_member")
			}
			slots[member.ExperimentSlot] = true
			mv, err := renderExperimentMember(run.ExecutionID, member, sources)
			if err != nil {
				return nil, err
			}
			rv.Members = append(rv.Members, mv)
		}
		view.Runs = append(view.Runs, rv)
	}
	return view, nil
}

func validExperimentDelivery(d ExperimentDelivery) bool {
	return slices.Contains([]string{"input", "output"}, d.Direction) && d.Role != "" && utf8.ValidString(d.Role) &&
		d.Ordinal >= 0 && slices.Contains([]string{"reference", "full_text", "exact_range"}, d.ContentNeed) &&
		(d.SourceRole == "" || bindingRole.MatchString(d.SourceRole)) &&
		(d.AdmittedInput == nil || (d.Direction == "input" && d.AdmittedInput.Kind == "artifact" &&
			d.AdmittedInput.Role == d.Role && d.AdmittedInput.ID > 0 && d.AdmittedInput.Version > 0 && validDigest(d.AdmittedInput.SHA256))) &&
		(d.ArtifactRange == nil || d.ArtifactRange.Start >= 0 && d.ArtifactRange.End > d.ArtifactRange.Start) &&
		(d.ContentNeed != "exact_range" || d.ArtifactRange != nil)
}

func renderExperimentMember(execution int64, member ExperimentMember, sources []ResearchCitation) (experimentMemberView, error) {
	out := experimentMemberView{ExperimentSlot: member.ExperimentSlot, Truncated: member.Truncated}
	if member.Source == nil {
		if !slices.Contains([]string{"not_recorded", "not_run", "outcome_unknown"}, member.Missing) || member.Truncated || member.ByteLength != 0 {
			return out, evidenceIntegrity("invalid_experiment_gap")
		}
		out.Coverage, out.Gap, out.ContentNeed = "unavailable", member.Missing, member.ContentNeed
		return out, nil
	}
	pin := member.Source
	kind := "artifact"
	if member.Direction == "output" {
		kind = "execution_output"
	}
	if execution < 1 || member.Missing != "" || pin.Kind != kind || pin.ID < 1 || pin.Version < 1 ||
		!validDigest(pin.OriginalSHA256) || member.ByteLength < 0 || !bindingRole.MatchString(pin.Role) ||
		(member.ArtifactRange != nil && member.ArtifactRange.End > member.ByteLength) ||
		(pin.Range != nil && !validExperimentRange(*pin.Range, member.ByteLength)) {
		return out, evidenceIntegrity("experiment_member_identity_mismatch")
	}
	out.Coverage, out.ByteLength, out.ArtifactRange = "reference_only", &member.ByteLength, member.ArtifactRange
	out.Locator = &artifactLocation{ID: pin.ID, Version: pin.Version, SHA256: pin.OriginalSHA256}
	if member.ByteLength == 0 {
		if pin.OriginalSHA256 != sumHex(nil) || (member.Truncated || pin.Representation != "metadata") {
			return out, evidenceIntegrity("invalid_empty_experiment_capture")
		}
		out.Coverage = "empty_verified"
	}
	for _, selected := range sources {
		src := selected.Source
		if member.SourceRole == "" || src.Role != member.SourceRole {
			continue
		}
		if out.Citation != 0 || src.Kind != pin.Kind || src.ID != pin.ID || src.Version != pin.Version ||
			src.Origin != pin.Origin || src.Role != pin.Role || src.Representation != pin.Representation ||
			src.OriginalSHA256 != pin.OriginalSHA256 || src.ByteLength != member.ByteLength ||
			!reflect.DeepEqual(src.SignedReference, pin.SignedReference) {
			return out, evidenceIntegrity("experiment_member_identity_mismatch")
		}
		if member.Direction == "output" && (src.Output == nil || src.Output.ExecutionID != execution ||
			src.Output.Role != member.Role || src.Output.Ordinal != member.Ordinal) {
			return out, evidenceIntegrity("experiment_member_execution_mismatch")
		}
		out.Citation, out.Locator = selected.Index, nil
		if src.Representation == "metadata" {
			if src.Range != nil || src.Content != "" || src.ExcerptSHA256 != "" {
				return out, evidenceIntegrity("experiment_member_content_invalid")
			}
			continue
		}
		if src.Range == nil || pin.Range == nil || src.Range.Start != pin.Range.Start || src.Range.End > pin.Range.End ||
			!validExperimentRange(*src.Range, src.ByteLength) ||
			int64(len(src.Content)) != src.Range.End-src.Range.Start || !utf8.ValidString(src.Content) ||
			sumHex([]byte(src.Content)) != src.ExcerptSHA256 ||
			(*src.Range == *pin.Range && src.ExcerptSHA256 != pin.ExcerptSHA256) ||
			(*src.Range != *pin.Range && !src.Optional) {
			return out, evidenceIntegrity("experiment_member_content_invalid")
		}
		switch {
		case src.Range.Start == 0 && src.Range.End == src.ByteLength:
			out.Coverage = "full_text"
		case *src.Range == *pin.Range:
			out.Coverage = "exact_range"
		default:
			out.Coverage = "preview"
		}
	}
	switch {
	case member.Truncated:
		out.Gap, out.ContentNeed = "capture_truncated", member.ContentNeed
	case member.ContentNeed == "full_text" && out.Coverage != "full_text" && out.Coverage != "empty_verified":
		out.Gap, out.ContentNeed = "required_content_missing", member.ContentNeed
	case member.ContentNeed == "exact_range":
		for _, selected := range sources {
			if selected.Index == out.Citation && selected.Source.Range != nil &&
				selected.Source.Range.Start <= member.ArtifactRange.Start && selected.Source.Range.End >= member.ArtifactRange.End {
				return out, nil
			}
		}
		out.Gap, out.ContentNeed = "required_range_missing", member.ContentNeed
	}
	return out, nil
}

func validExperimentRange(r ByteRange, length int64) bool {
	return r.Start >= 0 && r.End > r.Start && r.End <= length && r.End-r.Start <= MaxItemBytes
}

func experimentExecutionRef(id int64) ResearchRecordRef {
	return ResearchRecordRef{Kind: "execution", ID: fmt.Sprint(id), Revision: 1}
}

func evidenceIntegrity(code string) error {
	return platform.Reason(platform.ErrConflict, code)
}
