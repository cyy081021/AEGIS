package coreb

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func TestCompactHistoricalResearchAssistantPreservesFactsAndNeverInflates(t *testing.T) {
	// 1. Verbose check turn preserves question_key, check, evidence, outcome, citations; shrinks thought & basis.
	checkRaw, _ := json.Marshal(agentruntime.ResearchStepValue{
		SchemaVersion: 1,
		Kind:          agentruntime.StepCheck,
		Thought:       strings.Repeat("detailed reasoning about middleware auth bypass ", 25),
		Citations:     []int{1, 4, 7},
		Check: &agentruntime.ResearchCheckBlock{
			QuestionKey: "q-auth-bypass-01",
			Check:       "mechanism",
			Evidence:    "obs:19",
			Outcome:     "supports",
			Basis:       strings.Repeat("WithAuth uses HasPrefix(/api/v1/health) skipping JWT check. ", 20),
		},
		BlackboardNote: &agentruntime.ResearchBlackboardNoteBlock{
			Kind:       "clue",
			SurfaceKey: "endpoint:GET /api/v1/health-metrics",
			Note:       strings.Repeat("shared note content ", 20),
		},
	})
	compacted := compactHistoricalResearchAssistant(string(checkRaw))
	if len(compacted) >= len(checkRaw) {
		t.Fatalf("expected substantial compaction, raw=%d compacted=%d", len(checkRaw), len(compacted))
	}
	step, err := agentruntime.DecodeResearchStep(json.RawMessage(compacted))
	if err != nil {
		t.Fatalf("compacted assistant message is not valid research-step JSON: %v (%s)", err, compacted)
	}
	if step.Kind != agentruntime.StepCheck || step.Check == nil ||
		step.Check.QuestionKey != "q-auth-bypass-01" || step.Check.Evidence != "obs:19" || step.Check.Outcome != "supports" ||
		len(step.Citations) != 3 || step.Citations[2] != 7 {
		t.Fatalf("factual ledger fields mutated during compaction: %+v", step)
	}
	if step.Check.Basis != compactedLedgerMarker || step.BlackboardNote.Note != compactedBoardMarker {
		t.Fatalf("expected ledger/blackboard compaction markers, got basis=%q note=%q", step.Check.Basis, step.BlackboardNote.Note)
	}

	// 2. Verbose record_finding keeps title/severity/question_key while shrinking prose fields.
	findRaw, _ := json.Marshal(agentruntime.ResearchStepValue{
		SchemaVersion: 1,
		Kind:          agentruntime.StepAct,
		Thought:       strings.Repeat("recording confirmed finding ", 20),
		Citations:     []int{2, 5},
		Action: &agentruntime.ResearchActionBlock{
			Tool: "record_finding",
			Arguments: map[string]json.RawMessage{
				"question_key": json.RawMessage(`"q-idor-02"`),
				"title":        json.RawMessage(`"Cross-tenant ticket IDOR"`),
				"severity":     json.RawMessage(`"high"`),
				"impact":       json.RawMessage(`"` + strings.Repeat("impact prose ", 30) + `"`),
				"remediation":  json.RawMessage(`"` + strings.Repeat("remediation prose ", 30) + `"`),
			},
		},
	})
	compFind := compactHistoricalResearchAssistant(string(findRaw))
	if len(compFind) >= len(findRaw)/2 {
		t.Fatalf("expected >50%% reduction on record_finding, raw=%d compacted=%d", len(findRaw), len(compFind))
	}
	if !strings.Contains(compFind, `"q-idor-02"`) || !strings.Contains(compFind, `"Cross-tenant ticket IDOR"`) || !strings.Contains(compFind, compactedFindingMarker) {
		t.Fatalf("expected preserved finding identity + marker, got %s", compFind)
	}

	// 3. Short read_source action must never inflate (returned verbatim).
	shortRaw := `{"schema_version":1,"kind":"act","thought":"read auth.go","action":{"tool":"read_source","arguments":{"op":"read","path":"auth.go"}}}`
	if got := compactHistoricalResearchAssistant(shortRaw); got != shortRaw {
		t.Fatalf("short action must stay verbatim, got %s", got)
	}
}

func TestLongHorizon64TurnEpochHistoryCompactionStabilityAndShrinkage(t *testing.T) {
	// Simulate a 64-turn research conversation with fixed sources and verbose ~2.5KB assistant turns.
	buildTranscript := func(totalTurns int, compactThroughTurn int) ([]agentruntime.Message, int) {
		msgs := []agentruntime.Message{{Role: "system", Content: "system-v7"}}
		src1 := citation{
			Ordinal:  1,
			Citation: 1,
			ResolvedFixedSource: contextmanager.ResolvedFixedSource{
				FixedSourceV2: contextmanager.FixedSourceV2{
					Kind: "material", ID: 1, Version: 1, Role: "objective",
					Origin: "explicit", Representation: "original_excerpt",
					OriginalSHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("a", 64),
				},
				Content: "VaultGrid audit objective",
			},
		}
		srcMsg1 := agentruntime.Message{Role: "user", Content: "Current source [1] (material:1): VaultGrid audit objective"}
		blocks := make([]historySourceBlock, 0, totalTurns)
		compactUsers := map[int]bool{}

		for turn := 1; turn <= totalTurns; turn++ {
			seq := int64(turn*2 - 1)
			block := historySourceBlock{start: len(msgs), sources: []citation{src1}, sequence: seq}
			msgs = append(msgs, srcMsg1)
			blocks = append(blocks, block)

			userIdx := len(msgs)
			userContent := fmt.Sprintf("Turn %d directive.\n%s\n%s\n{\"observations\":%q,\"questions\":%q}",
				turn, strings.Repeat("Repeated operational guidance line. ", 15), researchStateAnchor,
				strings.Repeat("obs ", 40), strings.Repeat("q ", 40))
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: userContent})
			if compactThroughTurn > 0 && turn <= compactThroughTurn {
				compactUsers[userIdx] = true
			}

			astRaw, _ := json.Marshal(agentruntime.ResearchStepValue{
				SchemaVersion: 1,
				Kind:          agentruntime.StepCheck,
				Thought:       fmt.Sprintf("Turn %d deep analysis: %s", turn, strings.Repeat("trace guard path ", 40)),
				Citations:     []int{1},
				Check: &agentruntime.ResearchCheckBlock{
					QuestionKey: fmt.Sprintf("q-%02d", turn),
					Check:       "mechanism",
					Evidence:    fmt.Sprintf("obs:%d", turn),
					Outcome:     "supports",
					Basis:       fmt.Sprintf("Turn %d detailed basis: %s", turn, strings.Repeat("evidence detail ", 50)),
				},
			})
			astContent := string(astRaw)
			if compactThroughTurn > 0 && turn <= compactThroughTurn {
				astContent = compactHistoricalResearchAssistant(astContent)
			}
			msgs = append(msgs, agentruntime.Message{Role: "assistant", Content: astContent})
		}
		tail := historySourceBlock{start: len(msgs), sources: []citation{src1}}
		msgs = append(msgs, srcMsg1)
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: `{"contract":"research-working-state@1"}`})
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: fmt.Sprintf("Current turn %d question", totalTurns+1)})

		out, remap := projectResearchAppendOnly(msgs, blocks, tail)
		for oldIdx := range compactUsers {
			if moved, ok := remap[oldIdx]; ok && out[moved].Role == "user" {
				out[moved].Content = compactHistoricalResearchUser(out[moved].Content)
			}
		}
		raw, _ := json.Marshal(out)
		return out, len(raw)
	}

	// 1. Before crossing watermark (compactThrough=0), 64 verbose turns grow large (~160KB+).
	uncompactedMsgs, uncompactedBytes := buildTranscript(64, 0)
	// 2. Advance watermark once to turn 56 (preserving latest 8 turns verbatim).
	compactedMsgs, compactedBytes := buildTranscript(64, 56)

	if compactedBytes >= uncompactedBytes/2 {
		t.Fatalf("expected >50%% byte reduction after epoch compaction at 64 turns: uncompacted=%d compacted=%d", uncompactedBytes, compactedBytes)
	}
	// Fixed source [1] must remain verbatim in place.
	if !verifyAppendOnlyResearchMessages(compactedMsgs, []agentruntime.Message{{Role: "user", Content: "Current source [1] (material:1): VaultGrid audit objective"}}, "Current turn 65 question") {
		t.Fatal("append-only source citation verification failed after L3 history compaction")
	}
	// Latest 8 turns (turns 57..64) must remain uncompacted.
	lastRaw, _ := json.Marshal(compactedMsgs[len(compactedMsgs)-3])
	if strings.Contains(string(lastRaw), compactedLedgerMarker) {
		t.Fatalf("recent turn 64 should remain uncompacted, got %s", string(lastRaw))
	}

	// 3. Subsequent 10 turns (65..74) with frozen watermark=56 must keep the entire
	// compacted prefix (everything before the tail) 100% bit-for-bit identical!
	basePrefixLen := len(compactedMsgs) - 2 // exclude volatile working state & current question
	for nextTurn := 65; nextTurn <= 74; nextTurn++ {
		nextMsgs, _ := buildTranscript(nextTurn, 56)
		for i := 0; i < basePrefixLen; i++ {
			if nextMsgs[i] != compactedMsgs[i] {
				t.Fatalf("prefix drifted at turn %d message[%d]:\ngot:  %+v\nwant: %+v", nextTurn, i, nextMsgs[i], compactedMsgs[i])
			}
		}
	}
	_ = uncompactedMsgs
}
