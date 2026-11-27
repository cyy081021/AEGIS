package coreb

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// historySourceBlock is emitted only for stored fixed-source records, never for
// JSON that happens to be present in a user message or an assistant draft.
type historySourceBlock struct{ start, end int }

// projectWorkingHistory replaces historical copies with aliases to this turn's
// complete citations. Each block ends immediately before its original question,
// so its aliases remain scoped to that historical turn. The current tail and
// the authoritative historical values are outside this transformation.
func projectWorkingHistory(messages []agentruntime.Message, blocks []historySourceBlock, currentStart int) []agentruntime.Message {
	if len(blocks) == 0 || currentStart >= len(messages)-1 {
		return messages
	}
	current := make(map[string]citation)
	ambiguous := make(map[string]bool)
	for _, message := range messages[currentStart : len(messages)-1] {
		source, key, ok := workingSource(message)
		if !ok {
			return messages
		}
		if _, exists := current[key]; exists {
			ambiguous[key] = true
		}
		current[key] = source
	}
	omit := make(map[int]bool)
	aliases := make(map[int]string)
	compactDraft := make(map[int]bool)
	for _, block := range blocks {
		mapping := make(map[string]int)
		for i := block.start; i < block.end; i++ {
			old, key, ok := workingSource(messages[i])
			newSource, exists := current[key]
			if ok && exists && !ambiguous[key] && reflect.DeepEqual(old.ResolvedFixedSource, newSource.ResolvedFixedSource) {
				mapping[strconv.Itoa(old.Citation)] = newSource.Citation
				omit[i] = true
			}
		}
		if len(mapping) == 0 {
			continue
		}
		question := messages[block.end].Content
		keep, shared := sharedTaskEnding(question, messages[len(messages)-1].Content)
		data, _ := json.Marshal(struct {
			HistoryToCurrent map[string]int `json:"history_to_current_citations"`
			SameSuffixBytes  int            `json:"same_suffix_as_current_question_bytes,omitempty"`
		}{mapping, shared})
		aliases[block.end] = string(data) + "\n" + keep
		compactDraft[block.end+1] = true
	}
	if len(omit) == 0 {
		return messages
	}
	out := make([]agentruntime.Message, 0, len(messages)-len(omit))
	for i, m := range messages {
		if omit[i] {
			continue
		}
		if i < currentStart && compactDraft[i] && m.Role == "assistant" {
			// Keep JSON members, lexical values and string contents verbatim.
			// Keep the prefix before the affected turn identical.
			var compact bytes.Buffer
			if json.Compact(&compact, []byte(m.Content)) == nil {
				m.Content = compact.String()
			}
		}
		if question, exists := aliases[i]; exists {
			m.Content = question
		}
		out = append(out, m)
	}
	return out
}

func workingSource(message agentruntime.Message) (citation, string, bool) {
	var v citation
	if message.Role != "user" || json.Unmarshal([]byte(message.Content), &v) != nil ||
		v.Citation < 1 || v.Ordinal < 1 || v.Content == "" || v.Range == nil ||
		v.ExcerptSHA256 != requestHash([]byte(v.Content)) {
		return v, "", false
	}
	// The complete canonical resolved source includes project-local identity,
	// pinned version/range, review, output execution and lineage. IDs alone or
	// matching body hashes cannot establish equivalence. Ordinals are remapped.
	data, err := json.Marshal(v.ResolvedFixedSource)
	return v, string(data), err == nil
}

// Keep the old turn's distinct state and alias only a complete, byte-identical
// ending already present in the unchanged current question. Start after a
// sentence or line boundary so a partially matching clause stays in history.
func sharedTaskEnding(prior, current string) (retained string, sharedBytes int) {
	const minSharedBytes = 192
	common := 0
	for common < min(len(prior), len(current)) && prior[len(prior)-1-common] == current[len(current)-1-common] {
		common++
	}
	begin := len(prior) - common
	for i := begin; i+1 < len(prior)-minSharedBytes; i++ {
		if prior[i] == '\n' || (prior[i] == '.' && prior[i+1] == ' ') {
			return prior[:i+1], len(prior) - i - 1
		}
	}
	return prior, 0
}
