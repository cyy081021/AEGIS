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

func TestCompactExperimentEvidenceTrimsAgedSucceededRunsKeepingRecentFourAndGaps(t *testing.T) {
	runs := make([]experimentRunView, 0, 8)
	for i := 1; i <= 8; i++ {
		inv := ResearchRecordRef{Kind: "invocation", ID: string(rune('0' + i)), Revision: 1}
		wf := ResearchRecordRef{Kind: "workflow_run", ID: string(rune('0' + i)), Revision: 1}
		env := &EnvironmentPin{ID: 1, ToolVersion: "r1@1", Digest: strings.Repeat("a", 64), OS: "linux", Arch: "amd64"}
		members := []experimentMemberView{
			{ExperimentSlot: ExperimentSlot{Direction: "input", Role: "program", Ordinal: 0}, Coverage: "reference_only", Locator: &artifactLocation{ID: 1, Version: 1, SHA256: strings.Repeat("1", 64)}},
			{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stdout", Ordinal: 0}, Coverage: "reference_only", Citation: i},
			{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stderr", Ordinal: 0}, Coverage: "unavailable", Gap: ""},
		}
		// Run 2 has a real gap; it must NOT be trimmed!
		if i == 2 {
			members[2].Gap = "not_recorded"
		}
		runs = append(runs, experimentRunView{
			ExperimentContextRun: ExperimentContextRun{
				Action:       ResearchRecordRef{Kind: "accepted_action", ID: "1/1", Revision: int64(i)},
				AdmittedFrom: &inv,
				WorkflowRun:  &wf,
				ExecutionID:  int64(i),
				Environment:  env,
				State:        "succeeded",
				Purpose:      "read_source",
			},
			Members:             members,
			ObservationCitation: i + 10,
		})
	}
	ev := &experimentEvidenceView{Contract: ExperimentEvidenceContract, Runs: runs}
	compacted := compactExperimentEvidence(ev)
	// Run 1 (index 0, aged, no gap): boilerplate stripped, cited stdout kept.
	if compacted.Runs[0].Environment != nil || compacted.Runs[0].AdmittedFrom != nil || len(compacted.Runs[0].Members) != 1 || compacted.Runs[0].Members[0].Citation != 1 {
		t.Fatalf("aged succeeded run 1 not compacted cleanly: %+v", compacted.Runs[0])
	}
	// Run 2 (index 1, aged WITH gap): preserved untouched.
	if compacted.Runs[1].Environment == nil || len(compacted.Runs[1].Members) != 3 {
		t.Fatalf("aged run 2 with gap must not be trimmed: %+v", compacted.Runs[1])
	}
	// Recent 4 runs (indices 4..7): preserved in full detail.
	for i := 4; i < 8; i++ {
		if compacted.Runs[i].Environment == nil || len(compacted.Runs[i].Members) != 3 {
			t.Fatalf("recent run %d was unexpectedly trimmed: %+v", i+1, compacted.Runs[i])
		}
	}
	beforeRaw, _ := json.Marshal(ev)
	afterRaw, _ := json.Marshal(compacted)
	if len(afterRaw) >= len(beforeRaw) {
		t.Fatalf("expected compacted evidence to be smaller: before=%d after=%d", len(beforeRaw), len(afterRaw))
	}
}

func TestCompactExperimentEvidencePreservesUniqueEnvironmentAndVerifiedEmptyOutput(t *testing.T) {
	runs := make([]experimentRunView, 0, 6)
	zero := int64(0)
	for i := 1; i <= 6; i++ {
		env := &EnvironmentPin{ID: 1, ToolVersion: "r1@1", Digest: strings.Repeat("a", 64), OS: "linux", Arch: "amd64"}
		if i == 1 {
			// Run 1 ran in a unique older environment (different tool version & digest).
			env = &EnvironmentPin{ID: 99, ToolVersion: "r1@0-legacy", Digest: strings.Repeat("b", 64), OS: "linux", Arch: "arm64"}
		}
		members := []experimentMemberView{
			{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stdout", Ordinal: 0}, Coverage: "full_text", Citation: i},
			{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "stderr", Ordinal: 0}, Coverage: "empty_verified", ByteLength: &zero},
			{ExperimentSlot: ExperimentSlot{Direction: "output", Role: "aux", Ordinal: 0}, Coverage: "unavailable"},
		}
		runs = append(runs, experimentRunView{
			ExperimentContextRun: ExperimentContextRun{
				Action:      ResearchRecordRef{Kind: "accepted_action", ID: "1/1", Revision: int64(i)},
				ExecutionID: int64(i),
				Environment: env,
				State:       "succeeded",
				Purpose:     "probe",
			},
			Members:             members,
			ObservationCitation: i + 10,
		})
	}
	compacted := compactExperimentEvidence(&experimentEvidenceView{Contract: ExperimentEvidenceContract, Runs: runs})
	// P0-2: Run 1's unique environment MUST survive compaction, while Run 2's identical environment may fold.
	if compacted.Runs[0].Environment == nil || compacted.Runs[0].Environment.ID != 99 {
		t.Fatalf("P0-2 regression: unique aged environment was dropped: %+v", compacted.Runs[0].Environment)
	}
	if compacted.Runs[1].Environment != nil {
		t.Fatalf("duplicate aged environment matching recent runs should fold: %+v", compacted.Runs[1].Environment)
	}
	// P0-3: Both cited stdout and empty_verified stderr MUST survive compaction; uncited unavailable aux drops.
	for _, idx := range []int{0, 1} {
		if len(compacted.Runs[idx].Members) != 2 {
			t.Fatalf("P0-3 regression on run %d: expected 2 members (stdout + empty_verified stderr), got %+v", idx+1, compacted.Runs[idx].Members)
		}
		if compacted.Runs[idx].Members[1].Coverage != "empty_verified" || compacted.Runs[idx].Members[1].Role != "stderr" {
			t.Fatalf("P0-3 regression on run %d: verified empty output lost: %+v", idx+1, compacted.Runs[idx].Members)
		}
	}
}
