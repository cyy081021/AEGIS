package contextmanager

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResearchStateDeliversLatestScopeAndPinsCounterevidence(t *testing.T) {
	ref := func(kind, id string, rev int64) ResearchRecordRef { return ResearchRecordRef{kind, id, rev} }
	note := func(kind, id string, rev int64, text string) ResearchNote {
		return ResearchNote{ref(kind, id, rev), text}
	}
	body := "负对照输出空标识，进程退出 0。"
	source := ResolvedFixedSource{FixedSourceV2: FixedSourceV2{
		Kind: "execution_output", ID: 145, Version: 2, Role: "negative", Origin: "explicit",
		Representation: "original_excerpt", Range: &ByteRange{0, int64(len(body))},
		OriginalSHA256: sumHex([]byte(body)), ExcerptSHA256: sumHex([]byte(body)),
	}, Content: body, Output: &FixedOutputRef{ExecutionID: 77, Role: "stdout", Ordinal: 1}}
	second := ref("execution", "77", 2)
	target := note("goal", "42", 4, "只判断构建 v2 的负对照，环境 C。")
	state := ResearchState{
		ProjectID: 9, Revision: ref("research_run", "run-1", 8), Goal: &target,
		Amendments: []ResearchNote{note("goal_revision", "42", 4, "把范围从 v1 改为 v2。")},
		Acceptance: []ResearchNote{note("goal", "42", 4, "缺失标识时应拒绝。")},
		Versions: []ResearchNote{
			note("artifact", "18", 2, "构建 v2。"),
			note("environment", "3", 1, "环境 C。"),
		},
		Hypotheses: []ResearchHypothesis{{note("hypothesis", "7", 1, "v1 草稿仅供历史参考。"), "unresolved", []string{"不得视为已验证"}}},
		Experiments: []ResearchExperiment{
			{note("execution", "77", 2, "v2 负对照。"), "succeeded"},
			{note("execution", "78", 1, "尚无回执。"), "unknown"},
			{note("job", "91", 1, "待处理。"), "pending"},
		},
		Observations: []ResearchObservation{{Record: ref("observation", "90", 2), Relation: "refutes", Source: source.FixedSourceV2, Execution: &second}},
		Open:         []ResearchNote{note("goal", "42", 4, "仍缺环境 D。")},
		Stop:         []ResearchNote{},
	}

	raw, err := RenderResearchState(9, state, []ResearchCitation{{3, source}})
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Contract string `json:"contract"`
		StateSHA string `json:"state_sha256"`
		ResearchState
		Observations []researchObservationView `json:"observations"`
	}
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatal(err)
	}
	if projection.Contract != ResearchStateContract || projection.Goal.Text != target.Text ||
		projection.Experiments[1].State != "unknown" || projection.Open[0].Text != state.Open[0].Text ||
		projection.Observations[0].Citation != 3 || projection.Observations[0].Relation != "refutes" ||
		projection.Budget != nil || projection.Stop == nil || projection.Capabilities != nil {
		t.Fatalf("current state was omitted or promoted: %s", raw)
	}
	renumbered, err := RenderResearchState(9, state, []ResearchCitation{{1, source}})
	if err != nil || !strings.Contains(string(renumbered), `"current_citation":1`) ||
		!strings.Contains(string(renumbered), projection.StateSHA) {
		t.Fatalf("citation renumbering changed the authoritative state digest: %s %v", renumbered, err)
	}
	foreign := state
	foreign.ProjectID++
	if _, err := RenderResearchState(9, foreign, []ResearchCitation{{3, source}}); err == nil {
		t.Fatal("foreign project accepted")
	}
	state.Presentation = CompactResearchPresentation
	state.ExperimentEvidence = &ExperimentEvidence{Contract: ExperimentEvidenceContract}
	compact, err := RenderResearchState(9, state, []ResearchCitation{{3, source}})
	if err != nil {
		t.Fatal(err)
	}
	var short compactResearchView
	if err = json.Unmarshal(compact, &short); err != nil || short.Goal.Text != target.Text ||
		short.Amendments[0].Text != state.Amendments[0].Text ||
		short.Hypotheses[0].Conditions[0] != state.Hypotheses[0].Conditions[0] ||
		short.Observations[0].Citation != 3 || short.Observations[0].Relation != "refutes" ||
		short.Open[0].Text != state.Open[0].Text {
		t.Fatalf("compact loss of current scope, counterevidence or unknown conditions: %s %v", compact, err)
	}
	for _, name := range []string{"wrong version", "wrong execution", "corrupt content", "optional", "wrong range", "missing", "ambiguous"} {
		t.Run(name, func(t *testing.T) {
			changed := source
			switch name {
			case "wrong version":
				changed.Version++
			case "wrong execution":
				changed.Output = &FixedOutputRef{ExecutionID: 78, Role: "stdout", Ordinal: 1}
			case "corrupt content":
				changed.Content = "coincidental"
			case "optional":
				changed.Optional = true
			case "wrong range":
				changed.Range = &ByteRange{1, source.Range.End + 1}
			}
			citations := []ResearchCitation{{3, changed}}
			if name == "missing" {
				citations = nil
			} else if name == "ambiguous" {
				citations = append(citations, ResearchCitation{4, changed})
			}
			if _, err := RenderResearchState(9, state, citations); err == nil {
				t.Fatal("invalid observation citation accepted")
			}
		})
	}
}
