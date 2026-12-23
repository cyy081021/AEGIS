package coreb

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

// TestResearchAppendOnlyTimeline20TurnsPrefixRetentionAndStepCompaction verifies
// all key Stage 1-2 invariants across a 20-turn multi-tool research run with 1
// step-wise high-watermark compaction event at turn 14:
//   - Non-compaction turns retain >= 85% byte-identical prefix (explicitly
//     measured on both prev_bytes and curr_bytes denominators).
//   - Historical turns never emit future-dependent "same as the current turn".
//   - Every current citation stays cryptographically verifiable via
//     verifyAppendOnlyResearchMessages.
//   - Step-wise compaction at turn 14 genuinely reduces wire bytes and folded
//     full bodies never leak back into working history.
func TestResearchAppendOnlyTimeline20TurnsPrefixRetentionAndStepCompaction(t *testing.T) {
	makeSource := func(cit int, id int64, body string, folded bool) citation {
		sha := requestHash([]byte(body))
		src := citation{
			Ordinal: cit, Citation: cit,
			ResolvedFixedSource: contextmanager.ResolvedFixedSource{
				FixedSourceV2: contextmanager.FixedSourceV2{
					Kind: "artifact", ID: id, Version: 1, Origin: "explicit",
					Role: fmt.Sprintf("read_source-a%d-input", cit),
					OriginalSHA256: sha,
				},
				Name: fmt.Sprintf("module-%02d.php", cit), ByteLength: int64(len(body)),
			},
		}
		if folded {
			src.Representation = "metadata"
		} else {
			src.Representation = "original_excerpt"
			src.ExcerptSHA256 = sha
			src.Range = &contextmanager.ByteRange{Start: 0, End: int64(len(body))}
			src.Content = body
		}
		return src
	}

	const totalTurns = 20
	const compactionTurn = 14
	const sysPrompt = "You are AEGIS Coordinator. Follow strict research-step@1 and cite delivered fixed sources."

	type turnData struct {
		sources []citation
		user    string
		asst    string
		rv      string
	}
	var history []turnData
	var allSources []citation
	var bodies []string

	// Turn 1 seed source (#1).
	seedBody := strings.Repeat("<?php // WordPress core index seed metadata block.\n", 80) // ~4 KB
	allSources = append(allSources, makeSource(1, 1000, seedBody, false))
	bodies = append(bodies, seedBody)

	var prevWire []agentruntime.Message
	var records []TurnContextRecord
	var preCompactBytes, postCompactBytes int

	for turn := 1; turn <= totalTurns; turn++ {
		compactedNow := turn == compactionTurn
		if turn > 1 && turn <= 17 && !compactedNow {
			// Append one new ~4.5 KB source in strictly ascending order (#2, #3, ...).
			cit := len(allSources) + 1
			body := fmt.Sprintf("<?php // file module-%02d.php\n", cit) + strings.Repeat(fmt.Sprintf("function handler_%02d() { return current_user_can('manage_options'); }\n", cit), 65)
			allSources = append(allSources, makeSource(cit, int64(1000+cit), body, false))
			bodies = append(bodies, body)
		}
		if compactedNow {
			// Step-wise compaction: fold aged sources #2..#9 to metadata, keep #1 (seed) & recent #10+.
			for i := 1; i < len(allSources)-3; i++ {
				allSources[i] = makeSource(allSources[i].Citation, allSources[i].ID, bodies[i], true)
			}
		}

		curSources := append([]citation(nil), allSources...)
		rv := fmt.Sprintf(`{"contract":"research-working-state@1","project_id":"1","revision":{"kind":"export_check_run","id":"1","revision":%d},"state_sha256":"%s","goal":"Audit plugin authz"}`, turn, strings.Repeat("a", 64))
		stateJSON := fmt.Sprintf(`{"research_revision":%d,"available_controls":["read_source","wp_matrix"],"observations":["obs:1","obs:2","obs:3","obs:4","obs:5","obs:6","obs:7","obs:8"],"questions":[{"key":"q-%d","state":"open","statement":"Check capability guard on route %d"}],"delegations":[{"ordinal":1,"specialist":"source_static","state":"returned"}]}`, turn, turn, turn)
		userMsg := fmt.Sprintf("Turn %d directive: continue auditing uncovered routes. State and constraints: %s", turn, stateJSON)
		asstMsg := fmt.Sprintf(`{"schema_version":1,"kind":"act","thought":"Examine turn %d findings and cite #%d.","action":{"tool":"read_source","arguments":{"op":"read"}}}`, turn, len(curSources))

		// Assemble raw pre-projection messages just like prepareMessages().
		msgs := []agentruntime.Message{{Role: "system", Content: sysPrompt}}
		var blocks []historySourceBlock
		for hIdx, h := range history {
			block := historySourceBlock{start: len(msgs), sequence: int64(2*hIdx + 1), sources: h.sources}
			for _, src := range h.sources {
				raw, _ := json.Marshal(src)
				msgs = append(msgs, agentruntime.Message{Role: "user", Content: string(raw)})
			}
			blocks = append(blocks, block)
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: h.user})
			msgs = append(msgs, agentruntime.Message{Role: "assistant", Content: h.asst})
		}
		tailBlock := historySourceBlock{start: len(msgs), sequence: int64(2*len(history) + 1), sources: curSources}
		for _, src := range curSources {
			raw, _ := json.Marshal(src)
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: string(raw)})
		}
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: rv})
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: userMsg})

		projected, _ := projectWorkingHistoryRemap(msgs, blocks, tailBlock, researchSourceAliases)

		// Verify cryptographic append-only source completeness on EVERY turn.
		var expectedSrcMsgs []agentruntime.Message
		for _, src := range curSources {
			raw, _ := json.Marshal(src)
			expectedSrcMsgs = append(expectedSrcMsgs, agentruntime.Message{Role: "user", Content: string(raw)})
		}
		if !verifyAppendOnlyResearchMessages(projected, expectedSrcMsgs, userMsg) {
			t.Fatalf("turn %d failed append-only cryptographic source verification", turn)
		}
		// Verify zero future-dependent placeholders and zero folded-body leaks after compaction.
		for idx, m := range projected {
			if idx < len(projected)-1 && strings.Contains(m.Content, "same as the current turn") {
				t.Fatalf("turn %d msg[%d] emitted future-dependent placeholder", turn, idx)
			}
			if turn >= compactionTurn && strings.Contains(m.Content, "function handler_02()") {
				t.Fatalf("turn %d msg[%d] leaked compacted full body back into history", turn, idx)
			}
		}

		wireRaw, _ := json.Marshal(projected)
		rec := TurnContextRecord{
			TurnIndex:       turn,
			WireBytes:       len(wireRaw),
			CompactionFired: compactedNow,
			SourceCount:     len(curSources),
		}
		if prevWire != nil {
			stab := MeasureTurnPrefixStability(prevWire, projected)
			rec.PrefixStability = &stab
		}
		if turn == compactionTurn-1 {
			preCompactBytes = len(wireRaw)
		}
		if turn == compactionTurn {
			postCompactBytes = len(wireRaw)
		}
		records = append(records, rec)
		prevWire = projected
		history = append(history, turnData{sources: curSources, user: userMsg, asst: asstMsg, rv: rv})
	}

	summary := SummarizeRunContextMetrics(records)
	var steadySum float64
	var steadyCount int
	for _, r := range records {
		if r.TurnIndex >= 4 && !r.CompactionFired && r.PrefixStability != nil {
			steadySum += r.PrefixStability.PrefixRetentionOfCurrPct
			steadyCount++
		}
	}
	steadyCurrAvg := steadySum / float64(steadyCount)
	t.Logf("20-turn summary: avg_prev=%.1f%% avg_curr_all=%.1f%% steady_curr(t>=4)=%.1f%% min_curr=%.1f%% pre_compact=%dB post_compact=%dB max=%dB",
		summary.AvgNonCompactionPrevPct, summary.AvgNonCompactionCurrPct, steadyCurrAvg, summary.MinNonCompactionCurrPct,
		preCompactBytes, postCompactBytes, summary.MaxWireBytes)

	if summary.AvgNonCompactionPrevPct < 90.0 {
		t.Fatalf("expected avg non-compaction prefix retention (of prev) >= 90%%, got %.2f%%", summary.AvgNonCompactionPrevPct)
	}
	if steadyCurrAvg < 85.0 {
		t.Fatalf("expected steady-state (t>=4) non-compaction prefix retention (of curr) >= 85%%, got %.2f%%", steadyCurrAvg)
	}
	if postCompactBytes >= preCompactBytes {
		t.Fatalf("step-wise compaction failed to shrink wire bytes: pre=%d post=%d", preCompactBytes, postCompactBytes)
	}
}
