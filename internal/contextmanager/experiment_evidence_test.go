package contextmanager

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExperimentDeliverySeparatesContentFromLocator(t *testing.T) {
	const body = "蓝色\npositive-control"
	n := int64(len(body))
	pin := FixedSourceV2{Kind: "execution_output", ID: 55, Version: 3, Origin: "explicit", Role: "control-output",
		Representation: "original_excerpt", OriginalSHA256: sumHex([]byte(body)), ExcerptSHA256: sumHex([]byte(body)), Range: &ByteRange{0, n}}
	match := ResolvedFixedSource{FixedSourceV2: pin, ByteLength: n, Content: body, Output: &FixedOutputRef{ExecutionID: 7, Role: "stdout"}}
	rule := ExperimentDelivery{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stdout"}, ContentNeed: "full_text", SourceRole: pin.Role}
	member := ExperimentMember{ExperimentDelivery: rule, Source: &pin, ByteLength: n}
	got, err := renderExperimentMember(7, member, []ResearchCitation{{Index: 4, Source: match}})
	if err != nil || got.Citation != 4 || got.Coverage != "full_text" || got.Gap != "" || got.Locator != nil {
		t.Fatalf("verified content: %+v %v", got, err)
	}
	got, err = renderExperimentMember(7, member, nil)
	if err != nil || got.Citation != 0 || got.Coverage != "reference_only" || got.Gap != "required_content_missing" || got.Locator == nil {
		t.Fatalf("known locator without sent content: %+v %v", got, err)
	}
	preview := match
	preview.Range, preview.Content, preview.Optional = &ByteRange{0, 6}, "蓝色", true
	preview.ExcerptSHA256 = sumHex([]byte(preview.Content))
	got, err = renderExperimentMember(7, member, []ResearchCitation{{Index: 4, Source: preview}})
	if err != nil || got.Coverage != "preview" || got.Gap != "required_content_missing" {
		t.Fatalf("partial text: %+v %v", got, err)
	}
	member.ArtifactRange = &ByteRange{0, 6}
	member.ContentNeed = "exact_range"
	got, err = renderExperimentMember(7, member, []ResearchCitation{{Index: 4, Source: preview}})
	if err != nil || got.Coverage != "preview" || got.Gap != "" {
		t.Fatalf("delivered exact requested range: %+v %v", got, err)
	}
	member.ArtifactRange = &ByteRange{0, n + 1}
	if _, err = renderExperimentMember(7, member, nil); err == nil {
		t.Fatal("invalid original range accepted")
	}
}

func TestExperimentDeliveryRejectsSameTextWithWrongIdentity(t *testing.T) {
	text := "same bytes"
	digest := sumHex([]byte(text))
	pin := FixedSourceV2{Kind: "execution_output", ID: 55, Version: 3, Origin: "explicit", Role: "bound",
		Representation: "original_excerpt", OriginalSHA256: digest, ExcerptSHA256: digest, Range: &ByteRange{0, int64(len(text))}}
	rule := ExperimentDelivery{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stdout", Ordinal: 1}, ContentNeed: "full_text", SourceRole: pin.Role}
	member := ExperimentMember{ExperimentDelivery: rule, Source: &pin, ByteLength: pin.Range.End}
	for _, test := range []struct {
		name string
		edit func(*ResolvedFixedSource)
	}{
		{"different artifact", func(s *ResolvedFixedSource) { s.ID++ }},
		{"different version", func(s *ResolvedFixedSource) { s.Version++ }},
		{"different execution", func(s *ResolvedFixedSource) { s.Output.ExecutionID++ }},
		{"different ordinal", func(s *ResolvedFixedSource) { s.Output.Ordinal++ }},
		{"content corruption", func(s *ResolvedFixedSource) { s.Content = "other data" }},
		{"invalid source range", func(s *ResolvedFixedSource) { s.Range = &ByteRange{0, 999} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := ResolvedFixedSource{FixedSourceV2: pin, ByteLength: pin.Range.End, Content: text, Output: &FixedOutputRef{ExecutionID: 7, Role: "stdout", Ordinal: 1}}
			test.edit(&src)
			if _, err := renderExperimentMember(7, member, []ResearchCitation{{Index: 1, Source: src}}); err == nil {
				t.Fatal("accepted mismatched source")
			}
		})
	}
}

func TestExperimentDeliveryKeepsOrdinaryAndSignedSourceIdentitiesSeparate(t *testing.T) {
	const body = "Unrelated inventory protocol."
	length := int64(len(body))
	digest := sumHex([]byte(body))
	ordinary := FixedSourceV2{Kind: "artifact", ID: 55, Version: 3, Origin: "explicit", Role: "protocol",
		Representation: "original_excerpt", OriginalSHA256: digest, ExcerptSHA256: digest, Range: &ByteRange{0, length}}
	signed := ordinary
	signed.SignedReference = &SignedReference{ContractVersion: 1, ReleaseID: 90, Version: "v1", Revision: 1}
	wrongRelease := signed
	wrongRelease.SignedReference = &SignedReference{ContractVersion: 1, ReleaseID: 91, Version: "v1", Revision: 1}
	delivery := ExperimentDelivery{ExperimentSlot: ExperimentSlot{Direction: "input", Role: "protocol"},
		ContentNeed: "full_text", SourceRole: ordinary.Role}
	for _, tc := range []struct {
		name             string
		pinned, selected FixedSourceV2
		match            bool
	}{
		{"ordinary", ordinary, ordinary, true},
		{"signed exact binding", signed, signed, true},
		{"signed cannot replace ordinary", ordinary, signed, false},
		{"ordinary cannot replace signed", signed, ordinary, false},
		{"another signed release cannot replace binding", signed, wrongRelease, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			member := ExperimentMember{ExperimentDelivery: delivery, Source: &tc.pinned, ByteLength: length}
			source := ResolvedFixedSource{FixedSourceV2: tc.selected, ByteLength: length, Content: body}
			view, err := renderExperimentMember(7, member, []ResearchCitation{{Index: 2, Source: source}})
			if tc.match && (err != nil || view.Citation != 2 || view.Coverage != "full_text") {
				t.Fatalf("exact source did not resolve: %+v %v", view, err)
			}
			if !tc.match && err == nil {
				t.Fatal("mismatched release identity was accepted")
			}
		})
	}
}

func TestExperimentDeliveryKeepsUnknownAndEmptyDistinct(t *testing.T) {
	state := ResearchState{ProjectID: 8, Revision: ResearchRecordRef{Kind: "run", ID: "9", Revision: 1}}
	old, err := RenderResearchState(8, state, nil)
	if err != nil {
		t.Fatal(err)
	}
	var stamp ResearchStateStamp
	if err := json.Unmarshal(old, &stamp); err != nil || stamp.ExperimentEvidence != nil || strings.Contains(string(old), "experiment_evidence") {
		t.Fatalf("legacy output changed: %s %v", old, err)
	}
	role := ExperimentDelivery{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stderr"}, ContentNeed: "full_text"}
	pin := FixedSourceV2{Kind: "execution_output", ID: 23, Version: 1, Role: "stderr-original",
		Origin: "explicit", Representation: "metadata", OriginalSHA256: sumHex(nil)}
	empty, err := renderExperimentMember(14, ExperimentMember{ExperimentDelivery: role, Source: &pin}, nil)
	if err != nil || empty.Coverage != "empty_verified" || empty.Gap != "" || empty.ByteLength == nil || *empty.ByteLength != 0 {
		t.Fatalf("empty must be known: %+v %v", empty, err)
	}
	state.ExperimentEvidence = &ExperimentEvidence{Contract: ExperimentEvidenceContract, Runs: []ExperimentContextRun{{
		Action: ResearchRecordRef{Kind: "accepted_action", ID: "9/1", Revision: 2}, State: "unknown", Purpose: "fixed reference comparison",
		Members: []ExperimentMember{{ExperimentDelivery: role, Missing: "outcome_unknown"}},
	}}}
	raw, err := RenderResearchState(8, state, nil)
	if err != nil {
		t.Fatal(err)
	}
	projected := struct {
		ExperimentEvidence experimentEvidenceView `json:"experiment_evidence"`
	}{}
	if err = json.Unmarshal(raw, &projected); err != nil {
		t.Fatal(err)
	}
	run := projected.ExperimentEvidence.Runs[0]
	if run.ExitCode != nil || run.Members[0].Coverage != "unavailable" || run.Members[0].Gap != "outcome_unknown" || run.Members[0].ByteLength != nil {
		t.Fatalf("unknown was presented as measured: %s", raw)
	}
	if _, err = RenderResearchState(9, state, nil); err == nil {
		t.Fatal("accepted another project's state")
	}
}

func TestStderrCaptureGapAndLocatorRemainDistinct(t *testing.T) {
	body := "retained diagnostic bytes"
	sha := sumHex([]byte(body))
	rule := ExperimentDelivery{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stderr"}, ContentNeed: "full_text", SourceRole: "error-log"}
	pin := FixedSourceV2{Kind: "execution_output", ID: 26, Version: 1, Role: rule.SourceRole, Origin: "explicit",
		Representation: "original_excerpt", OriginalSHA256: sha, ExcerptSHA256: sha, Range: &ByteRange{0, int64(len(body))}}
	src := ResolvedFixedSource{FixedSourceV2: pin, Content: body, ByteLength: int64(len(body)), Output: &FixedOutputRef{ExecutionID: 1, Role: "stderr"}}
	member := ExperimentMember{ExperimentDelivery: rule, Source: &pin, ByteLength: src.ByteLength, Truncated: true}
	view, err := renderExperimentMember(1, member, []ResearchCitation{{Index: 3, Source: src}})
	if err != nil || !view.Truncated || view.Gap != "capture_truncated" || view.Citation != 3 || view.ByteLength == nil || *view.ByteLength != src.ByteLength {
		t.Fatalf("truncated capture must retain its flag and the captured bytes: %+v %v", view, err)
	}
	member.Truncated = false
	view, err = renderExperimentMember(1, member, nil)
	if err != nil || view.Coverage != "reference_only" || view.Locator == nil || view.Gap != "required_content_missing" {
		t.Fatalf("locator must not count as body: %+v %v", view, err)
	}
	view, err = renderExperimentMember(1, ExperimentMember{ExperimentDelivery: rule, Missing: "not_recorded"}, nil)
	if err != nil || view.Coverage != "unavailable" || view.Gap != "not_recorded" || view.ByteLength != nil || view.Locator != nil {
		t.Fatalf("missing capture must not count as measured empty: %+v %v", view, err)
	}
}

func TestExperimentEvidenceAllowsUpTo128RunsAndFoldedInputMetadata(t *testing.T) {
	runs := make([]ExperimentContextRun, 0, 20)
	for i := 1; i <= 20; i++ {
		runs = append(runs, ExperimentContextRun{
			Action:  ResearchRecordRef{Kind: "accepted_action", ID: "9/" + string(rune('a'+i-1)), Revision: 1},
			State:   "unknown",
			Purpose: "bounded source read",
			Members: []ExperimentMember{{
				ExperimentDelivery: ExperimentDelivery{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stdout"}, ContentNeed: "full_text"},
				Missing:            "outcome_unknown",
			}},
		})
	}
	stdoutBody := `{"sha256":"abc","bytes":5}`
	stdoutSHA := sumHex([]byte(stdoutBody))
	obsBody := "material-read ok"
	obsSHA := sumHex([]byte(obsBody))
	inputSHA := sumHex([]byte("old query json payload"))

	stdoutPin := FixedSourceV2{Kind: "execution_output", ID: 10, Version: 1, Origin: "explicit", Role: "material-read-a1-stdout",
		Representation: "original_excerpt", OriginalSHA256: stdoutSHA, ExcerptSHA256: stdoutSHA, Range: &ByteRange{Start: 0, End: int64(len(stdoutBody))}}
	obsPin := FixedSourceV2{Kind: "observation", ID: 11, Version: 1, Origin: "explicit", Role: "material-read-a1-observation",
		Representation: "original_excerpt", OriginalSHA256: obsSHA, ExcerptSHA256: obsSHA, Range: &ByteRange{Start: 0, End: int64(len(obsBody))}}
	foldedInputPin := FixedSourceV2{Kind: "artifact", ID: 12, Version: 1, Origin: "explicit", Role: "material-read-a1-input",
		Representation: "metadata", OriginalSHA256: inputSHA}

	execRef := ResearchRecordRef{Kind: "execution", ID: "1", Revision: 1}
	state := ResearchState{
		ProjectID: 8,
		Revision:  ResearchRecordRef{Kind: "run", ID: "9", Revision: 1},
		Observations: []ResearchObservation{{
			Record:    ResearchRecordRef{Kind: "observation", ID: "11", Revision: 1},
			Relation:  "unclassified",
			Source:    stdoutPin,
			Execution: &execRef,
			Input:     &foldedInputPin,
		}},
		ExperimentEvidence: &ExperimentEvidence{Contract: ExperimentEvidenceContract, Runs: runs},
	}
	sources := []ResearchCitation{
		{Index: 1, Source: ResolvedFixedSource{FixedSourceV2: stdoutPin, ByteLength: int64(len(stdoutBody)), Content: stdoutBody, Output: &FixedOutputRef{ExecutionID: 1, Role: "stdout"}}},
		{Index: 2, Source: ResolvedFixedSource{FixedSourceV2: obsPin, ByteLength: int64(len(obsBody)), Content: obsBody}},
		{Index: 3, Source: ResolvedFixedSource{FixedSourceV2: foldedInputPin, ByteLength: 22}},
	}
	raw, err := RenderResearchState(8, state, sources)
	if err != nil {
		t.Fatalf("20 runs + folded metadata input rejected: %v", err)
	}
	if !strings.Contains(string(raw), `"input_citation":3`) {
		t.Fatalf("expected input_citation=3 in rendered state: %s", raw)
	}

	// Metadata must still be rejected for observation.Source (only Input may fold).
	badObsState := state
	badObsState.Observations = []ResearchObservation{{
		Record:   ResearchRecordRef{Kind: "observation", ID: "99", Revision: 1},
		Relation: "unclassified",
		Source:   foldedInputPin,
	}}
	if _, err := RenderResearchState(8, badObsState, sources); err == nil {
		t.Fatal("accepted metadata representation as observation source")
	}

	// Over 128 runs must still be rejected.
	tooMany := make([]ExperimentContextRun, 129)
	for i := range tooMany {
		tooMany[i] = ExperimentContextRun{
			Action:  ResearchRecordRef{Kind: "accepted_action", ID: "9/" + strings.Repeat("x", 1) + string(rune('a'+(i%26))) + string(rune('a'+((i/26)%26))), Revision: 1},
			State:   "unknown",
			Purpose: "overflow",
		}
	}
	state.ExperimentEvidence = &ExperimentEvidence{Contract: ExperimentEvidenceContract, Runs: tooMany}
	if _, err := RenderResearchState(8, state, sources); err == nil {
		t.Fatal("accepted 129 experiment runs beyond cap")
	}
}
