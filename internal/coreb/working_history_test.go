package coreb

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func TestWorkingHistoryPreservesCurrentCitationAndHistoricalMeaning(t *testing.T) {
	fixedSource := func(citationIndex int, version, execution int64, role string) citation {
		body := "Observed the negative control: ID missing."
		return citation{Ordinal: citationIndex, Citation: citationIndex, ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{Kind: "execution_output", ID: 17, Version: version, Role: role,
				Origin: "explicit", Representation: "original_excerpt", Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
				OriginalSHA256: requestHash([]byte(body)), ExcerptSHA256: requestHash([]byte(body))},
			Name: "fixed output", Content: body, ByteLength: int64(len(body)),
			Output: &contextmanager.FixedOutputRef{ExecutionID: execution, Role: "stdout"},
		}}
	}
	prior := fixedSource(2, 1, 29, "control")
	question := agentruntime.Message{Role: "user", Content: "Prior question; version and limitations remain relevant."}
	draft := agentruntime.Message{Role: "assistant", Content: "{\n  \"reason\": \"keep  sign  and whitespace\", \"citations\": [2]\n}"}
	current := fixedSource(1, 1, 29, "control")
	currentMessage := renderWorkingTestSources(t, false, "current", current)[0]
	latest := agentruntime.Message{Role: "user", Content: "Current goal and unresolved status."}
	for _, tc := range []struct {
		name string
		old  citation
		want bool
	}{
		{"exact identity", prior, true},
		{"different immutable version", fixedSource(2, 2, 29, "control"), false},
		{"different execution with byte-identical output", fixedSource(2, 1, 30, "control"), false},
		{"different source role", fixedSource(2, 1, 29, "other"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			priorMessage := renderWorkingTestSources(t, false, "historical", tc.old)[0]
			input := []agentruntime.Message{{Role: "system", Content: "Policy."}, priorMessage, question, draft, currentMessage, latest}
			saved := append([]agentruntime.Message(nil), input...)
			got := projectWorkingHistory(input, []historySourceBlock{{start: 1, sources: []citation{tc.old}}},
				historySourceBlock{start: 4, sources: []citation{current}}, exporterTaskAndDraftAliases)
			if !reflect.DeepEqual(saved, input) {
				t.Fatal("authoritative input changed")
			}
			if !tc.want {
				if !reflect.DeepEqual(got, input) {
					t.Fatalf("changed distinct source: %v", got)
				}
				return
			}
			if len(got) != 5 || got[3] != currentMessage || got[4] != latest ||
				got[1].Content != "{\"history_to_current_citations\":{\"2\":1}}\n"+question.Content ||
				!strings.Contains(got[2].Content, "\"keep  sign  and whitespace\"") ||
				strings.Contains(got[2].Content, "\n") {
				t.Fatalf("invalid work projection: %v", got)
			}
		})
	}
	input := []agentruntime.Message{{Role: "system", Content: "Policy."}, renderWorkingTestSources(t, false, "historical", prior)[0], question, draft}
	input = append(input, renderWorkingTestSources(t, false, "current", current, prior)...)
	input = append(input, latest)
	if got := projectWorkingHistory(input, []historySourceBlock{{start: 1, sources: []citation{prior}}},
		historySourceBlock{start: 4, sources: []citation{current, prior}}, exporterTaskAndDraftAliases); !reflect.DeepEqual(got, input) {
		t.Fatalf("ambiguous current citation was used: %v", got)
	}
}

func renderWorkingTestSources(t *testing.T, doc bool, scope string, pins ...citation) []agentruntime.Message {
	t.Helper()
	raw, err := json.Marshal(pins)
	if err != nil {
		t.Fatal(err)
	}
	out, err := appendTurnSources(nil, string(raw), true, doc, scope)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWorkingHistoryOrdinaryDocumentViewPreservesDistinctVersionAndPriorDraft(t *testing.T) {
	body := "Version 2 allows three imports only with supervisor approval."
	source := citation{Ordinal: 1, Citation: 1, ResolvedFixedSource: contextmanager.ResolvedFixedSource{
		FixedSourceV2: contextmanager.FixedSourceV2{Kind: "material", ID: 6, Version: 2, Origin: "explicit",
			Role: "support", Representation: "original_excerpt", Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
			OriginalSHA256: requestHash([]byte(body)), ExcerptSHA256: requestHash([]byte(body))},
		Name: "Import manual", Content: body, ByteLength: int64(len(body)),
	}}
	priorVersion := source
	priorVersion.Version, priorVersion.Citation, priorVersion.Ordinal = 1, 2, 2
	priorQuestion := agentruntime.Message{Role: "user", Content: "Was approval known?\n" + strings.Repeat("Keep conditions and outstanding checks. ", 8)}
	finalQuestion := agentruntime.Message{Role: "user", Content: strings.Replace(priorQuestion.Content, "Was approval known?", "Is approval known now?", 1)}
	draft := agentruntime.Message{Role: "assistant", Content: "{\n  \"status\": \"partial\", \"summary\": \"Approval was not established.\"\n}"}
	other := agentruntime.Message{Role: "user", Content: "{\"history_to_current_citations\":{\"2\":1}}"}
	raw, err := json.Marshal([]citation{source, priorVersion})
	if err != nil {
		t.Fatal(err)
	}
	input := []agentruntime.Message{{Role: "system", Content: "Use only current source indices."}, other}
	var priorBlock, tail historySourceBlock
	input, err = appendHistorySources(input, string(raw), true, true, "historical", true, &priorBlock)
	if err != nil {
		t.Fatal(err)
	}
	input = append(input, priorQuestion, draft)
	raw, _ = json.Marshal([]citation{source})
	input, err = appendHistorySources(input, string(raw), true, true, "current", true, &tail)
	if err != nil {
		t.Fatal(err)
	}
	input = append(input, finalQuestion)
	original := append([]agentruntime.Message(nil), input...)
	got := projectWorkingHistory(input, []historySourceBlock{priorBlock}, tail, exactSourceAliases)
	want := append([]agentruntime.Message(nil), input[:2]...)
	want = append(want, input[3:]...)
	want[3].Content = "{\"history_to_current_citations\":{\"1\":1}}\n" + priorQuestion.Content
	if !reflect.DeepEqual(want, got) || !reflect.DeepEqual(original, input) {
		t.Fatalf("scope or reversible mapping changed: %v", got)
	}
}

func TestWorkingHistoryReplaysSealedExporterPair(t *testing.T) {
	raw, err := os.ReadFile("../../docs/verification/context-selector/a01-working-history/comparison.json")
	if err != nil {
		t.Fatal(err)
	}
	var archive struct {
		Rounds []struct {
			Original []agentruntime.Message `json:"original_messages"`
			Working  []agentruntime.Message `json:"working_messages"`
		} `json:"series"`
	}
	if err := json.Unmarshal(raw, &archive); err != nil || len(archive.Rounds) != 3 {
		t.Fatalf("invalid sealed pair: %v", err)
	}
	turn := archive.Rounds[2]
	var blocks []historySourceBlock
	// These offsets describe the sealed fixture, whose archived exporter
	// display format includes the complete pinned record for each source.
	for _, bounds := range [][2]int{{1, 2}, {4, 6}, {8, 12}} {
		block := historySourceBlock{start: bounds[0]}
		for _, m := range turn.Original[bounds[0]:bounds[1]] {
			var source citation
			if err := json.Unmarshal([]byte(m.Content), &source); err != nil {
				t.Fatal(err)
			}
			block.sources = append(block.sources, source)
		}
		blocks = append(blocks, block)
	}
	got := projectWorkingHistory(turn.Original, blocks[:2], blocks[2], exporterTaskAndDraftAliases)
	// A01 includes a separate, archived-name counterfactual. Fresh A01
	// stdout names differ only because its real execution allocated new IDs.
	if len(got) != len(turn.Working) {
		t.Fatalf("expected %d messages, got %d", len(turn.Working), len(got))
	}
	for i, msg := range turn.Working {
		if msg == got[i] {
			continue
		}
		var first, second citation
		if json.Unmarshal([]byte(msg.Content), &first) != nil || json.Unmarshal([]byte(got[i].Content), &second) != nil ||
			first.Output == nil || second.Output == nil || first.Output.Role != "stdout" || second.Output.Role != "stdout" {
			t.Fatalf("message %d differs from A01", i+1)
		}
		first.Name = second.Name
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("source %d differs beyond the stdout display name", i+1)
		}
	}
}

func TestSharedTaskEndingIsLosslessAndRetainsDistinctState(t *testing.T) {
	common := strings.Repeat("Preserve all fixed versions, negative observations and unresolved conditions. ", 5)
	prior := "Only the normal check is complete. " + common
	current := "Both checks are complete and the result is unknown. " + common
	prefix, n := sharedTaskEnding(prior, current)
	if n == 0 || prefix != "Only the normal check is complete." || prefix+current[len(current)-n:] != prior {
		t.Fatalf("cannot reconstruct the prior task: %q, %d", prefix, n)
	}
	if text, n := sharedTaskEnding("Sources changed. Too short.", "Sources unchanged. Too short."); n != 0 || text != "Sources changed. Too short." {
		t.Fatal("short fragment should remain inline")
	}
}

func TestResearchWorkingHistoryScopesNonIdenticalCitationsAndKeepsChineseGoal(t *testing.T) {
	body := "相同观察：输出已生成，退出 0。"
	pin := func(index int, id, version, execution int64) citation {
		return citation{Ordinal: index, Citation: index, ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{Kind: "execution_output", ID: id, Version: version, Role: "stdout",
				Origin: "explicit", Representation: "original_excerpt", Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
				OriginalSHA256: requestHash([]byte(body)), ExcerptSHA256: requestHash([]byte(body))},
			Content: body, Name: "synthetic output", ByteLength: int64(len(body)),
			Output: &contextmanager.FixedOutputRef{ExecutionID: execution, Role: "stdout", Ordinal: 1},
		}}
	}
	first, other := pin(1, 10, 1, 24), pin(1, 11, 2, 25)
	next := []citation{pin(1, 10, 2, 29), pin(2, 11, 2, 25), pin(3, 10, 1, 24)}
	draft := agentruntime.Message{Role: "assistant", Content: "{\n \"hypothesis\": \"旧版观察不代表确认\", \"citations\": [1]\n}"}
	contextText := strings.Repeat("必须保留反证、未知事项与真实条件。", 12)
	controls := `State and constraints {"available_controls":["inspect_item","session_state"],"questions":[]}`
	q1 := agentruntime.Message{Role: "user", Content: "当时只考虑环境 A。\n" + contextText + controls}
	q2 := agentruntime.Message{Role: "user", Content: "另一个环境中的观察。\n" + contextText + controls}
	current := agentruntime.Message{Role: "user", Content: "现改为只验构建 v2 与环境 B。\n" + contextText + controls}
	s := []agentruntime.Message{{Role: "system", Content: "Respect scope."}}
	s = append(s, renderWorkingTestSources(t, false, "historical", first)[0], q1, draft)
	s = append(s, renderWorkingTestSources(t, false, "historical", other)[0], q2, draft)
	s = append(s, renderWorkingTestSources(t, false, "current", next...)...)
	s = append(s, current)
	blocks := []historySourceBlock{{start: 1, sources: []citation{first}, sequence: 1}, {start: 4, sources: []citation{other}, sequence: 3}}
	got := projectWorkingHistory(s, blocks, historySourceBlock{start: 7, sources: next}, researchSourceAliases)
	// The historical question is kept, except for the control list it repeats.
	wantQ1 := pointAtCurrentField(q1.Content, current.Content, "available_controls")
	wantQ2 := pointAtCurrentField(q2.Content, current.Content, "available_controls")
	if len(got) != len(s)-2 || !strings.HasSuffix(got[1].Content, "\n"+wantQ1) ||
		!strings.Contains(got[1].Content, "Historical user message 1.") ||
		!strings.Contains(got[1].Content, "Same fixed sources (historical->current): #1->#3.") ||
		!strings.HasSuffix(got[3].Content, "\n"+wantQ2) ||
		!strings.Contains(got[3].Content, "Historical user message 3.") ||
		!strings.Contains(got[3].Content, "Same fixed sources (historical->current): #1->#2.") ||
		!strings.Contains(got[1].Content, `"available_controls":"same as the current turn"`) ||
		!strings.Contains(got[3].Content, `"available_controls":"same as the current turn"`) ||
		got[2] != draft || got[4] != draft || !reflect.DeepEqual(got[5:], s[7:]) {
		t.Fatalf("history scope or current pin changed: %v", got)
	}
	// A02's older encoding is still byte-reconstructable for a Unicode tail.
	prefix, n := sharedTaskEnding(q1.Content, current.Content)
	if n <= 0 || prefix+current.Content[len(current.Content)-n:] != q1.Content {
		t.Fatal("shared UTF-8 tail cannot be reconstructed")
	}
}

func TestDescribeResearchHistoryKeepsEmptyAndSortedSourceAttribution(t *testing.T) {
	empty := describeResearchHistory(4, nil)
	if empty != "Historical user message 4. Source numbers here are historical. Same fixed sources (historical->current):" {
		t.Fatalf("empty source attribution lost historical scope: %q", empty)
	}
	got := describeResearchHistory(5, map[string]int{"3": 9, "1": 7, "2": 4})
	want := "Historical user message 5. Source numbers here are historical. Same fixed sources (historical->current): #1->#7 #2->#4 #3->#9."
	if got != want {
		t.Fatalf("source aliases are not complete and stable: got %q, want %q", got, want)
	}
}

func TestResearchWorkingHistoryOmitsOlderFullArtifactWhenFoldedToMetadata(t *testing.T) {
	body := `{"path":"wp-includes/mod-01.php","content":"large php body"}`
	sha := requestHash([]byte(body))
	oldFull := citation{
		Ordinal: 1, Citation: 1,
		ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{
				Kind: "artifact", ID: 42, Version: 1, Origin: "explicit",
				Role: "read_source-a1-input", Representation: "original_excerpt",
				OriginalSHA256: sha, ExcerptSHA256: sha,
				Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
			},
			Name: "material-query-result", ByteLength: int64(len(body)), Content: body,
		},
	}
	curMeta := citation{
		Ordinal: 5, Citation: 5,
		ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{
				Kind: "artifact", ID: 42, Version: 1, Origin: "explicit",
				Role: "read_source-a1-input", Representation: "metadata",
				OriginalSHA256: sha,
			},
			Name: "material-query-result", ByteLength: int64(len(body)),
		},
	}
	oldMsg := renderWorkingTestSources(t, false, "historical", oldFull)[0]
	curMsg := renderWorkingTestSources(t, false, "current", curMeta)[0]
	msgs := []agentruntime.Message{
		{Role: "system", Content: "Policy."},
		oldMsg,
		{Role: "user", Content: "Turn 1 prompt."},
		{Role: "assistant", Content: `{"kind":"act"}`},
		curMsg,
		{Role: "user", Content: "Turn 2 prompt."},
	}
	got := projectWorkingHistory(
		msgs,
		[]historySourceBlock{{start: 1, sources: []citation{oldFull}, sequence: 1}},
		historySourceBlock{start: 4, sources: []citation{curMeta}, sequence: 2},
		researchSourceAliases,
	)
	if len(got) != 5 {
		t.Fatalf("expected old full artifact copy to be omitted after folding to metadata: len=%d", len(got))
	}
	if !strings.Contains(got[1].Content, "#1->#5") {
		t.Fatalf("expected folded citation alias #1->#5, got: %s", got[1].Content)
	}
	for _, m := range got {
		if strings.Contains(m.Content, "large php body") {
			t.Fatalf("folded artifact body leaked back into working history: %s", m.Content)
		}
	}
}

func TestResearchWorkingHistoryOmitsOlderFullProbeStdoutWhenFoldedToMetadata(t *testing.T) {
	body := `{"status":200,"response_body_utf8":"LARGE_AGED_PROBE_STDOUT_PAYLOAD"}`
	sha := requestHash([]byte(body))
	oldFull := citation{
		Ordinal: 1, Citation: 1,
		ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{
				Kind: "execution_output", ID: 88, Version: 1, Origin: "explicit",
				Role: "wp_matrix-a1-stdout", Representation: "original_excerpt",
				OriginalSHA256: sha, ExcerptSHA256: sha,
				Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
			},
			Name: "stdout", ByteLength: int64(len(body)), Content: body,
			Output: &contextmanager.FixedOutputRef{ExecutionID: 101, Role: "stdout", Ordinal: 0},
		},
	}
	curMeta := citation{
		Ordinal: 7, Citation: 7,
		ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{
				Kind: "execution_output", ID: 88, Version: 1, Origin: "explicit",
				Role: "wp_matrix-a1-stdout", Representation: "metadata",
				OriginalSHA256: sha,
			},
			Name: "stdout", ByteLength: int64(len(body)),
			Output: &contextmanager.FixedOutputRef{ExecutionID: 101, Role: "stdout", Ordinal: 0},
		},
	}
	oldMsg := renderWorkingTestSources(t, false, "historical", oldFull)[0]
	curMsg := renderWorkingTestSources(t, false, "current", curMeta)[0]
	msgs := []agentruntime.Message{
		{Role: "system", Content: "Policy."},
		oldMsg,
		{Role: "user", Content: "Turn 1 prompt."},
		{Role: "assistant", Content: `{"kind":"act"}`},
		curMsg,
		{Role: "user", Content: "Turn 2 prompt."},
	}
	got := projectWorkingHistory(
		msgs,
		[]historySourceBlock{{start: 1, sources: []citation{oldFull}, sequence: 1}},
		historySourceBlock{start: 4, sources: []citation{curMeta}, sequence: 2},
		researchSourceAliases,
	)
	if len(got) != 5 {
		t.Fatalf("expected old full execution_output copy to be omitted after folding: len=%d", len(got))
	}
	if !strings.Contains(got[1].Content, "#1->#7") {
		t.Fatalf("expected folded stdout alias #1->#7, got: %s", got[1].Content)
	}
	for _, m := range got {
		if strings.Contains(m.Content, "LARGE_AGED_PROBE_STDOUT_PAYLOAD") {
			t.Fatalf("folded probe stdout leaked back into working history: %s", m.Content)
		}
	}

	// Different execution ID must NOT be aliased or omitted even with identical output bytes.
	otherExec := curMeta
	otherExec.Output = &contextmanager.FixedOutputRef{ExecutionID: 999, Role: "stdout", Ordinal: 0}
	msgsOther := []agentruntime.Message{
		{Role: "system", Content: "Policy."},
		oldMsg,
		{Role: "user", Content: "Turn 1 prompt."},
		{Role: "assistant", Content: `{"kind":"act"}`},
		renderWorkingTestSources(t, false, "current", otherExec)[0],
		{Role: "user", Content: "Turn 2 prompt."},
	}
	gotOther := projectWorkingHistory(
		msgsOther,
		[]historySourceBlock{{start: 1, sources: []citation{oldFull}, sequence: 1}},
		historySourceBlock{start: 4, sources: []citation{otherExec}, sequence: 2},
		researchSourceAliases,
	)
	if len(gotOther) != 6 {
		t.Fatalf("distinct execution_output was erroneously omitted: len=%d", len(gotOther))
	}
}

func TestResearchWorkingHistoryDeduplicatesUnchangedLargeStateFields(t *testing.T) {
	d1 := `{"specialist":"docs_logic","summary":"` + strings.Repeat("detailed findings ", 20) + `"}`
	d2 := `{"specialist":"source_static","summary":"` + strings.Repeat("static audit ", 20) + `"}`
	changedQuestions := `[{"key":"q-1","state":"open","statement":"` + strings.Repeat("old question ", 8) + `"}]`
	currentQuestions := `[{"key":"q-1","state":"answered","statement":"` + strings.Repeat("old question ", 8) + `"}]`
	h1 := `Turn 1. State and constraints: {"available_controls":["read_source"],"delegations":[` + d1 + `],"questions":` + changedQuestions + `,"completed_controls":[]}`
	h2 := `Turn 2. State and constraints: {"available_controls":["read_source"],"delegations":[` + d1 + `],"questions":` + changedQuestions + `,"completed_controls":[]}`
	curWithOne := `Turn 3. State and constraints: {"available_controls":["read_source"],"delegations":[` + d1 + `],"questions":` + currentQuestions + `,"completed_controls":[]}`
	curWithTwo := `Turn 3. State and constraints: {"available_controls":["read_source"],"delegations":[` + d1 + `,` + d2 + `],"questions":` + currentQuestions + `,"completed_controls":[]}`

	runProj := func(cur string) []agentruntime.Message {
		msgs := []agentruntime.Message{
			{Role: "system", Content: "Policy."},
			{Role: "user", Content: h1},
			{Role: "assistant", Content: `{"kind":"act"}`},
			{Role: "user", Content: h2},
			{Role: "assistant", Content: `{"kind":"act"}`},
			{Role: "user", Content: cur},
		}
		return projectWorkingHistory(
			msgs,
			[]historySourceBlock{{start: 1, sources: nil, sequence: 1}, {start: 3, sources: nil, sequence: 3}},
			historySourceBlock{start: 5, sources: nil, sequence: 5},
			researchSourceAliases,
		)
	}

	got1 := runProj(curWithOne)
	got2 := runProj(curWithTwo)

	wantAlias := `"delegations":"prefix of the current turn (first 1 items)"`
	if !strings.Contains(got1[1].Content, wantAlias) || !strings.Contains(got2[1].Content, wantAlias) {
		t.Fatalf("expected append-only delegations prefix alias, got1=%s got2=%s", got1[1].Content, got2[1].Content)
	}
	// KV-cache stability: historical message bytes must be identical before and after d2 appends!
	if got1[1].Content != got2[1].Content || got1[3].Content != got2[3].Content {
		t.Fatalf("historical prefix bytes drifted when a new delegation appended:\ngot1=%s\ngot2=%s", got1[1].Content, got2[1].Content)
	}
	if strings.Contains(got2[1].Content, "detailed findings") {
		t.Fatalf("prefixed delegations body was not removed from history: %s", got2[1].Content)
	}
	if !strings.Contains(got2[1].Content, `"state":"open"`) {
		t.Fatalf("changed historical questions must remain verbatim: %s", got2[1].Content)
	}
	if !strings.Contains(got2[1].Content, `"completed_controls":[]`) {
		t.Fatalf("tiny empty array should stay inline instead of bloating: %s", got2[1].Content)
	}

	// Mutated historical element (not a byte-identical prefix) must NEVER be collapsed.
	d1Modified := `{"specialist":"docs_logic","summary":"MODIFIED"}`
	curModified := `Turn 3. State and constraints: {"available_controls":["read_source"],"delegations":[` + d1Modified + `,` + d2 + `],"questions":` + currentQuestions + `,"completed_controls":[]}`
	gotMod := runProj(curModified)
	if !strings.Contains(gotMod[1].Content, "detailed findings") {
		t.Fatalf("mutated historical delegation element was erroneously collapsed: %s", gotMod[1].Content)
	}

	// T07: If current turn's array was trimmed (subset smaller than history) or reordered,
	// history MUST NOT emit an invalid "first K items" prefix alias.
	curTrimmed := `Turn 3. State and constraints: {"available_controls":["read_source"],"delegations":[` + d2 + `],"questions":` + currentQuestions + `,"completed_controls":[]}`
	gotTrim := runProj(curTrimmed)
	if strings.Contains(gotTrim[1].Content, "prefix of the current turn") {
		t.Fatalf("invalid prefix alias emitted when current array no longer starts with historical prefix: %s", gotTrim[1].Content)
	}
}
