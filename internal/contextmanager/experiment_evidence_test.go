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
