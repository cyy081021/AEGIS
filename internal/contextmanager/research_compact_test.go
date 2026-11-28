package contextmanager

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCompactAcceptanceQuotesOnlyTheExactCurrentSource(t *testing.T) {
	note := ResearchNote{ResearchRecordRef{"material", "9", 5}, "只在当前版本比较 2 与 1。"}
	digest := sumHex([]byte(note.Text))
	original := ResolvedFixedSource{
		FixedSourceV2: FixedSourceV2{
			Kind: "material", ID: 9, Version: 5, Origin: "explicit", Role: "scope",
			Representation: "original_excerpt", OriginalSHA256: digest, ExcerptSHA256: digest,
			Range: &ByteRange{0, int64(len(note.Text))},
		},
		Content: note.Text, ByteLength: int64(len(note.Text)),
	}
	otherVersion := original
	otherVersion.Version++
	preview := original
	preview.Optional = true
	corrupt := original
	corrupt.OriginalSHA256 = strings.Repeat("f", 64)
	otherRecord := original
	otherRecord.ID++
	out := compactResearchState(researchStateView{ResearchState: ResearchState{Acceptance: []ResearchNote{note}}}, []ResearchCitation{
		{1, otherVersion}, {2, otherRecord}, {3, preview}, {4, original},
	})
	if len(out.Acceptance) != 1 || out.Acceptance[0].Citation != 4 || out.Acceptance[0].Text != "" {
		t.Fatalf("wrong citation: %+v", out.Acceptance)
	}
	for _, candidates := range [][]ResearchCitation{
		{{1, otherVersion}, {2, otherRecord}, {3, preview}, {4, corrupt}}, {{4, original}, {5, original}},
	} {
		out = compactResearchState(researchStateView{ResearchState: ResearchState{Acceptance: []ResearchNote{note}}}, candidates)
		if out.Acceptance[0].Citation != 0 || out.Acceptance[0].Text != note.Text {
			t.Fatalf("ambiguous or unverified acceptance text was omitted: %+v", out.Acceptance)
		}
	}
}

func TestCompactPresentationKeepsExperimentCoverageAndIdentity(t *testing.T) {
	// Synthetic projection inputs. Actual stderr custody is tested separately by
	// the execution owner. Use equal bytes in different versions/executions.
	body := "诊断：2 个样本"
	makeRun := func(id, version int64, environment *EnvironmentPin, state string) (ExperimentContextRun, ResearchCitation) {
		source := ResolvedFixedSource{
			FixedSourceV2: FixedSourceV2{Kind: "execution_output", ID: 50, Version: version, Origin: "explicit", Role: "stderr-" + environment.Digest[:1],
				Representation: "original_excerpt", OriginalSHA256: sumHex([]byte(body)), ExcerptSHA256: sumHex([]byte(body)), Range: &ByteRange{0, int64(len(body))}},
			Content: body, ByteLength: int64(len(body)), Output: &FixedOutputRef{ExecutionID: id, Role: "stderr"},
		}
		return ExperimentContextRun{
			Action: experimentExecutionRef(id), ExecutionID: id, Environment: environment, State: state, Purpose: "Check the difference",
			Members: []ExperimentMember{{ExperimentDelivery: ExperimentDelivery{
				ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stderr"}, ContentNeed: "full_text", SourceRole: source.Role,
			}, Source: &source.FixedSourceV2, ByteLength: source.ByteLength}},
		}, ResearchCitation{Index: int(id), Source: source}
	}
	first, a := makeRun(1, 2, &EnvironmentPin{ID: 71, Digest: strings.Repeat("a", 64)}, "failed")
	second, b := makeRun(2, 3, &EnvironmentPin{ID: 72, Digest: strings.Repeat("b", 64)}, "succeeded")
	emptySource := FixedSourceV2{Kind: "execution_output", ID: 51, Version: 1, Role: "empty-result",
		Origin: "explicit", Representation: "metadata", OriginalSHA256: sumHex(nil)}
	stderr := ExperimentDelivery{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stderr"}, ContentNeed: "full_text"}
	empty := ExperimentContextRun{Action: experimentExecutionRef(3), ExecutionID: 3, Environment: first.Environment,
		State: "succeeded", Purpose: "Verify empty capture", Members: []ExperimentMember{{ExperimentDelivery: stderr, Source: &emptySource}}}
	missing := ExperimentContextRun{Action: experimentExecutionRef(4), State: "unknown",
		Purpose: "Check missing capture", Members: []ExperimentMember{{ExperimentDelivery: stderr, Missing: "outcome_unknown"}}}
	evidence := &ExperimentEvidence{Contract: ExperimentEvidenceContract, Runs: []ExperimentContextRun{first, second, empty, missing}}
	state := ResearchState{ProjectID: 3, Revision: ResearchRecordRef{"run", "1", 3}, ExperimentEvidence: evidence,
		Experiments: []ResearchExperiment{
			{ResearchNote{ResearchRecordRef{"job", "4", 1}, "No result yet"}, "unknown"},
			{ResearchNote{ResearchRecordRef{"job", "5", 1}, "Not run"}, "pending"},
		},
	}
	sources := []ResearchCitation{a, b}
	full, err := RenderResearchState(3, state, sources)
	if err != nil {
		t.Fatal(err)
	}
	state.Presentation = CompactResearchPresentation
	compact, err := RenderResearchState(3, state, sources)
	if err != nil {
		t.Fatal(err)
	}
	var before, after researchStateView
	if err = json.Unmarshal(full, &before); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(compact, &after); err != nil {
		t.Fatal(err)
	}
	runs := after.ExperimentEvidence.Runs
	if before.StateSHA != after.StateSHA || runs[0].Environment.ID == runs[1].Environment.ID ||
		runs[0].Members[0].Citation != 1 || runs[1].Members[0].Citation != 2 ||
		runs[0].Members[0].Coverage != "full_text" || runs[1].Members[0].Coverage != "full_text" ||
		runs[2].Members[0].Coverage != "empty_verified" || runs[3].Members[0].Coverage != "unavailable" ||
		after.Experiments[0].State != "unknown" || after.Experiments[1].State != "pending" {
		t.Fatalf("delivery or state identity changed: %s", compact)
	}
	sources[1].Source.Output = a.Source.Output
	if _, err = RenderResearchState(3, state, sources); err == nil {
		t.Fatal("matching bytes hid mismatched execution identity")
	}
}
