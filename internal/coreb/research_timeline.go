package coreb

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// archivedHistoricalFields lists volatile per-turn state snapshot members inside
// "State and constraints" that are superseded by later turns. Each is replaced
// once at history-freeze time with a self-contained marker independent of the
// current turn so historical bytes and semantics never drift across turns.
var archivedHistoricalFields = []string{
	"available_controls",
	"completed_controls",
	"observations",
	"questions",
	"blackboard_working_set",
	"recorded_findings",
	"delegations",
}

const archivedStateMarker = `"archived_at_turn_snapshot"`

// projectResearchAppendOnly projects a research-step conversation into a
// KV-cache-friendly chronological append-only timeline:
//   - Fixed sources with stable ascending citation_index stay in place at the
//     earliest turn they appeared and are not re-emitted at the tail.
//   - Only newly added (delta) sources appear at the current turn before the
//     volatile tail ([research-working-state@1, current user question]).
//   - Historical user messages are frozen purely from their own bytes (never
//     referencing "current turn"), keeping both prefix bytes and semantics stable.
func projectResearchAppendOnly(messages []agentruntime.Message, blocks []historySourceBlock, tail historySourceBlock) ([]agentruntime.Message, map[int]int) {
	currentByKey := make(map[string]int, len(tail.sources))
	ambiguousKey := make(map[string]bool)
	currentMeta := make(map[string]citation)
	ambiguousMeta := make(map[string]bool)
	numbers := make(map[int]bool, len(tail.sources))
	for offset, src := range tail.sources {
		key, ok := workingSourceKey(src)
		if !ok || numbers[src.Citation] {
			return messages, identityIndexMap(messages)
		}
		numbers[src.Citation] = true
		if _, exists := currentByKey[key]; exists {
			ambiguousKey[key] = true
		}
		currentByKey[key] = offset
		if (src.Kind == "artifact" || src.Kind == "execution_output") &&
			src.Representation == "metadata" && !src.Optional && src.SignedReference == nil {
			if mkey, mok := foldedSourceIdentityKey(src); mok {
				if _, exists := currentMeta[mkey]; exists {
					ambiguousMeta[mkey] = true
				}
				currentMeta[mkey] = src
			}
		}
	}

	omit := make(map[int]bool)
	aliases := make(map[int]string)
	emittedExact := make(map[string]int)
	tailEmitted := make(map[int]bool)

	for _, block := range blocks {
		shifted := make(map[string]int)
		oldNumbers := make(map[int]bool)
		duplicate := make(map[int]bool)
		for _, src := range block.sources {
			duplicate[src.Citation] = oldNumbers[src.Citation]
			oldNumbers[src.Citation] = true
		}
		for offset, old := range block.sources {
			key, ok := workingSourceKey(old)
			if !ok || duplicate[old.Citation] {
				continue
			}
			// Already emitted verbatim in an even earlier historical turn.
			if prevCit, seen := emittedExact[key]; seen && prevCit == old.Citation {
				omit[block.start+offset] = true
				continue
			}
			if curOff, exists := currentByKey[key]; exists && !ambiguousKey[key] {
				cur := tail.sources[curOff]
				if reflect.DeepEqual(old.ResolvedFixedSource, cur.ResolvedFixedSource) {
					if old.Citation == cur.Citation && !tailEmitted[curOff] {
						// Stable ascending citation: keep verbatim in-place here and
						// suppress duplicate re-emission at the current turn's tail.
						emittedExact[key] = old.Citation
						tailEmitted[curOff] = true
						continue
					}
					// Legacy shifted citation fallback: omit old copy and record remap.
					shifted[strconv.Itoa(old.Citation)] = cur.Citation
					omit[block.start+offset] = true
					continue
				}
			}
			// Folded source superseded by metadata in the current snapshot: omit old
			// full copy so compacted payloads never leak back into working history.
			if (old.Kind == "artifact" || old.Kind == "execution_output") &&
				old.Representation == "original_excerpt" && !old.Optional && old.SignedReference == nil {
				if mkey, mok := foldedSourceIdentityKey(old); mok {
					if newMeta, mexists := currentMeta[mkey]; mexists && !ambiguousMeta[mkey] {
						if old.Citation != newMeta.Citation {
							shifted[strconv.Itoa(old.Citation)] = newMeta.Citation
						}
						omit[block.start+offset] = true
					}
				}
			}
		}

		end := block.start + len(block.sources)
		frozen := freezeHistoricalResearchQuestion(messages[end].Content)
		if len(shifted) > 0 {
			aliases[end] = describeResearchHistory(block.sequence, shifted) + "\n" + frozen
		} else if strings.HasPrefix(frozen, "Historical user message ") {
			aliases[end] = frozen
		} else {
			aliases[end] = fmt.Sprintf("Historical user message %d.\n%s", block.sequence, frozen)
		}
	}

	// Suppress tail sources that are already present verbatim in an earlier turn.
	for offset := range tail.sources {
		if tailEmitted[offset] {
			omit[tail.start+offset] = true
		}
	}

	out := make([]agentruntime.Message, 0, len(messages)-len(omit))
	remap := make(map[int]int, len(messages))
	for i, m := range messages {
		if omit[i] {
			continue
		}
		if rewritten, exists := aliases[i]; exists {
			m.Content = rewritten
		}
		remap[i] = len(out)
		out = append(out, m)
	}
	return out, remap
}

// freezeHistoricalResearchQuestion replaces volatile state-snapshot members
// inside a historical turn's "State and constraints" JSON with a fixed,
// self-contained archive marker. It never inspects the current turn, so
// historical message bytes and meaning remain immutable across all future turns.
func freezeHistoricalResearchQuestion(history string) string {
	at := strings.Index(history, researchStateAnchor)
	if at < 0 {
		return history
	}
	out := history
	for _, field := range archivedHistoricalFields {
		out = archiveStateField(out, field, 64)
	}
	return out
}

func archiveStateField(history, field string, minBytes int) string {
	at := strings.Index(history, researchStateAnchor)
	if at < 0 {
		return history
	}
	section := history[at:]
	offset := topLevelMember(section, field)
	if offset < 0 {
		return history
	}
	valueStart := offset + len(field) + 3
	oldValue, ok := jsonValueAt(section, valueStart)
	if !ok || len(oldValue) < minBytes {
		return history
	}
	return history[:at] + section[:valueStart] + archivedStateMarker + section[valueStart+len(oldValue):]
}

// verifyAppendOnlyResearchMessages verifies that an append-only research
// effective_messages payload ends with the exact current user question and
// contains every expected current citation message verbatim as a prior user
// message (preserving full cryptographic provenance without requiring all
// sources to be redundantly re-emitted contiguously at the tail).
func verifyAppendOnlyResearchMessages(all []agentruntime.Message, expectedSources []agentruntime.Message, userQuestion string) bool {
	if len(all) < 2 {
		return false
	}
	last := all[len(all)-1]
	if last.Role != "user" || last.Content != userQuestion {
		return false
	}
	if len(expectedSources) == 0 {
		return true
	}
	present := make(map[string]int, len(all)-1)
	for _, m := range all[:len(all)-1] {
		if m.Role == "user" {
			present[m.Content]++
		}
	}
	for _, want := range expectedSources {
		if want.Role != "user" || present[want.Content] < 1 {
			return false
		}
		present[want.Content]--
	}
	return true
}
