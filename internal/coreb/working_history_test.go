package coreb

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func TestWorkingHistoryPreservesCurrentCitationAndHistoricalMeaning(t *testing.T) {
	rawSource := func(citationIndex int, version, execution int64, role string) agentruntime.Message {
		body := "Observed the negative control: ID missing."
		data, err := json.Marshal(citation{Ordinal: citationIndex, Citation: citationIndex, ResolvedFixedSource: contextmanager.ResolvedFixedSource{
			FixedSourceV2: contextmanager.FixedSourceV2{Kind: "execution_output", ID: 17, Version: version, Role: role,
				Origin: "explicit", Representation: "original_excerpt", Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
				OriginalSHA256: requestHash([]byte(body)), ExcerptSHA256: requestHash([]byte(body))},
			Name: "fixed output", Content: body, ByteLength: int64(len(body)),
			Output: &contextmanager.FixedOutputRef{ExecutionID: execution, Role: "stdout"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return agentruntime.Message{Role: "user", Content: string(data)}
	}
	prior := rawSource(2, 1, 29, "control")
	question := agentruntime.Message{Role: "user", Content: "Prior question; version and limitations remain relevant."}
	draft := agentruntime.Message{Role: "assistant", Content: "{\n  \"reason\": \"keep  sign  and whitespace\", \"citations\": [2]\n}"}
	current := rawSource(1, 1, 29, "control")
	latest := agentruntime.Message{Role: "user", Content: "Current goal and unresolved status."}
	for _, tc := range []struct {
		name string
		old  agentruntime.Message
		want bool
	}{
		{"exact identity", prior, true},
		{"different immutable version", rawSource(2, 2, 29, "control"), false},
		{"different execution with byte-identical output", rawSource(2, 1, 30, "control"), false},
		{"different source role", rawSource(2, 1, 29, "other"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []agentruntime.Message{{Role: "system", Content: "Policy."}, tc.old, question, draft, current, latest}
			saved := append([]agentruntime.Message(nil), input...)
			got := projectWorkingHistory(input, []historySourceBlock{{start: 1, end: 2}}, 4)
			if !reflect.DeepEqual(saved, input) {
				t.Fatal("authoritative input changed")
			}
			if !tc.want {
				if !reflect.DeepEqual(got, input) {
					t.Fatalf("changed distinct source: %v", got)
				}
				return
			}
			if len(got) != 5 || got[3] != current || got[4] != latest ||
				got[1].Content != "{\"history_to_current_citations\":{\"2\":1}}\n"+question.Content ||
				!strings.Contains(got[2].Content, "\"keep  sign  and whitespace\"") ||
				strings.Contains(got[2].Content, "\n") {
				t.Fatalf("invalid work projection: %v", got)
			}
		})
	}
	input := []agentruntime.Message{{Role: "system", Content: "Policy."}, prior, question, draft, current, rawSource(2, 1, 29, "control"), latest}
	if got := projectWorkingHistory(input, []historySourceBlock{{start: 1, end: 2}}, 4); !reflect.DeepEqual(got, input) {
		t.Fatalf("ambiguous current citation was used: %v", got)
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
