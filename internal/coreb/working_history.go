package coreb

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// historySourceBlock is emitted only from stored fixed-source records, never
// from JSON in a user message, an assistant draft, or the profile's rendering.
type historySourceBlock struct {
	start    int
	sources  []citation
	sequence int64
}

type workingHistoryStyle uint8

const (
	noWorkingHistory workingHistoryStyle = iota
	exactSourceAliases
	exporterTaskAndDraftAliases
	researchSourceAliases
)

type workingHistoryAlias struct {
	HistoryToCurrent map[string]int `json:"history_to_current_citations"`
	SameSuffixBytes  int            `json:"same_suffix_as_current_question_bytes,omitempty"`
}

// projectWorkingHistory replaces historical copies with aliases to this turn's
// complete citations. Each block ends immediately before its original question,
// so its aliases remain scoped to that historical turn. The current tail and
// the authoritative historical values are outside this transformation.
func projectWorkingHistory(messages []agentruntime.Message, blocks []historySourceBlock, tail historySourceBlock, style workingHistoryStyle) []agentruntime.Message {
	if len(blocks) == 0 || (len(tail.sources) == 0 && style != researchSourceAliases) {
		return messages
	}
	current := make(map[string]citation)
	ambiguous := make(map[string]bool)
	numbers := make(map[int]bool)
	for _, source := range tail.sources {
		key, ok := workingSourceKey(source)
		if !ok || numbers[source.Citation] {
			return messages
		}
		numbers[source.Citation] = true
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
		oldNumbers := make(map[int]bool)
		duplicate := make(map[int]bool)
		for _, src := range block.sources {
			duplicate[src.Citation] = oldNumbers[src.Citation]
			oldNumbers[src.Citation] = true
		}
		for offset, old := range block.sources {
			key, ok := workingSourceKey(old)
			newSource, exists := current[key]
			if ok && exists && !duplicate[old.Citation] && !ambiguous[key] && reflect.DeepEqual(old.ResolvedFixedSource, newSource.ResolvedFixedSource) {
				mapping[strconv.Itoa(old.Citation)] = newSource.Citation
				omit[block.start+offset] = true
			}
		}
		if len(mapping) == 0 && style != researchSourceAliases {
			continue
		}
		end := block.start + len(block.sources)
		question := messages[end].Content
		if style == researchSourceAliases {
			aliases[end] = describeResearchHistory(block.sequence, mapping) + "\n" + question
			continue
		}
		alias := workingHistoryAlias{HistoryToCurrent: mapping}
		if style == exporterTaskAndDraftAliases {
			question, alias.SameSuffixBytes = sharedTaskEnding(question, messages[len(messages)-1].Content)
			compactDraft[end+1] = true
		}
		data, _ := json.Marshal(alias)
		aliases[end] = string(data) + "\n" + question
	}
	if len(aliases) == 0 {
		return messages
	}
	out := make([]agentruntime.Message, 0, len(messages)-len(omit))
	for i, m := range messages {
		if omit[i] {
			continue
		}
		if i < tail.start && compactDraft[i] && m.Role == "assistant" {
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

func describeResearchHistory(seq int64, mapping map[string]int) string {
	var text strings.Builder
	fmt.Fprintf(&text, "Historical user message %d. Source numbers in this turn are historical.", seq)
	var numbers []string
	for old := range mapping {
		numbers = append(numbers, old)
	}
	slices.Sort(numbers)
	for _, old := range numbers {
		fmt.Fprintf(&text, " Historical source #%s is the same fixed source as current source #%d.", old, mapping[old])
	}
	return text.String()
}

func workingSourceKey(v citation) (string, bool) {
	if v.Citation < 1 || v.Ordinal < 1 || v.Content == "" || v.Range == nil ||
		v.ExcerptSHA256 != requestHash([]byte(v.Content)) {
		return "", false
	}
	// The complete canonical resolved source includes project-local identity,
	// pinned version/range, review, output execution and lineage. IDs alone or
	// matching body hashes cannot establish equivalence. Ordinals are remapped.
	data, err := json.Marshal(v.ResolvedFixedSource)
	return string(data), err == nil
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
