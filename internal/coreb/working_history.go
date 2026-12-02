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
			// A field the model already receives in full this turn is not history:
			// repeating it in every earlier question buys nothing and costs bytes.
			question = pointAtCurrentField(question, messages[len(messages)-1].Content, "available_controls")
			question = dropDuplicatedProse(question, messages[len(messages)-1].Content)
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
	fmt.Fprintf(&text, "Historical user message %d. Source numbers here are historical. Same fixed sources (historical->current):", seq)
	var numbers []string
	for old := range mapping {
		numbers = append(numbers, old)
	}
	slices.Sort(numbers)
	for _, old := range numbers {
		fmt.Fprintf(&text, " #%s->#%d", old, mapping[old])
	}
	if len(numbers) > 0 {
		text.WriteByte('.')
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

// pointAtCurrentField replaces a JSON member whose value is byte-identical to the
// current turn's value with a pointer to it. Only exact matches are touched: a
// historical value that differs is a state change and stays as written.
func pointAtCurrentField(history, current, field string) string {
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
	if !ok || oldValue == "" {
		return history
	}
	newValue, ok := stateMemberValue(current, field)
	if !ok || oldValue != newValue {
		return history
	}
	return history[:at] + section[:valueStart] + `"same as the current turn"` + section[valueStart+len(oldValue):]
}

// stateMemberValue reads the same member from the current turn, anchored the same
// way, so both sides are compared as the state section defines them.
func stateMemberValue(current, field string) (string, bool) {
	at := strings.Index(current, researchStateAnchor)
	if at < 0 {
		at = 0
	}
	return jsonMemberValue(current[at:], field)
}

// jsonMemberValue returns the raw serialized value of one top-level member.
func jsonMemberValue(body, field string) (string, bool) {
	offset := topLevelMember(body, field)
	if offset < 0 {
		return "", false
	}
	return jsonValueAt(body, offset+len(field)+3)
}

// jsonValueAt returns the raw value that starts at or after start.
func jsonValueAt(body string, start int) (string, bool) {
	if start >= len(body) {
		return "", false
	}
	switch body[start] {
	case '"':
		for i := start + 1; i < len(body); i++ {
			if body[i] == '\\' {
				i++
				continue
			}
			if body[i] == '"' {
				return body[start : i+1], true
			}
		}
		return "", false
	case '[', '{':
		open, close := body[start], byte(']')
		if open == '{' {
			close = '}'
		}
		depth := 0
		inString := false
		for i := start; i < len(body); i++ {
			c := body[i]
			if inString {
				if c == '\\' {
					i++
					continue
				}
				if c == '"' {
					inString = false
				}
				continue
			}
			switch c {
			case '"':
				inString = true
			case open:
				depth++
			case close:
				depth--
				if depth == 0 {
					return body[start : i+1], true
				}
			}
		}
		return "", false
	default:
		for i := start; i < len(body); i++ {
			if body[i] == ',' || body[i] == '}' {
				return strings.TrimSpace(body[start:i]), true
			}
		}
		return strings.TrimSpace(body[start:]), true
	}
}

// researchStateAnchor marks the only part of a historical question that describes
// current state; a same-named member outside it is a different thing.
const researchStateAnchor = "State and constraints"

// topLevelMember finds a member only at depth 1 of the outer object. A same-named
// member nested inside another object is a different value and must not be used.
func topLevelMember(body, field string) int {
	depth := 0
	inString := false
	for i := 0; i < len(body); i++ {
		c := body[i]
		if inString {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			if depth == 1 && strings.HasPrefix(body[i+1:], field+`":`) {
				return i
			}
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		}
	}
	return -1
}

// dropDuplicatedSentencesInText removes sentences the current turn already carries
// verbatim. It only ever sees prose: callers pass decoded string values, so the
// surrounding structure is never at risk here.
func dropDuplicatedSentencesInText(text, current string) string {
	if text == "" || current == "" {
		return text
	}
	var out strings.Builder
	rest := text
	for {
		cut := strings.Index(rest, ". ")
		if cut < 0 {
			out.WriteString(rest)
			break
		}
		sentence := rest[:cut+1]
		rest = rest[cut+2:]
		if len(sentence) >= 80 && strings.Contains(current, sentence) {
			continue
		}
		out.WriteString(sentence)
		out.WriteByte(' ')
	}
	return strings.TrimRight(out.String(), " ")
}

// dropDuplicatedProse removes prose the current turn already carries, reaching it
// through decoded values so the encoder alone decides the serialized form.
func dropDuplicatedProse(history, current string) string {
	if history == "" || current == "" {
		return history
	}
	var value any
	if json.Unmarshal([]byte(history), &value) != nil {
		return dropDuplicatedSentencesInText(history, current)
	}
	if !dropInValues(value, current) {
		return history
	}
	out, err := json.Marshal(value)
	if err != nil {
		return history
	}
	return string(out)
}

func dropInValues(value any, current string) bool {
	switch node := value.(type) {
	case string:
		// The caller writes the value back only when this reports a change, so the
		// trimmed string has to reach it. Returning true alone dropped it.
		return dropDuplicatedSentencesInText(node, current) != node
	case map[string]any:
		changed := false
		for key, item := range node {
			node[key] = dropValue(item, current)
			if node[key] != item {
				changed = true
			}
		}
		return changed
	case []any:
		changed := false
		for i, item := range node {
			node[i] = dropValue(item, current)
			if node[i] != item {
				changed = true
			}
		}
		return changed
	default:
		return false
	}
}

// dropValue returns the value with duplicated prose removed, at any depth.
func dropValue(value any, current string) any {
	switch node := value.(type) {
	case string:
		return dropDuplicatedSentencesInText(node, current)
	case map[string]any:
		for key, item := range node {
			node[key] = dropValue(item, current)
		}
	case []any:
		for i, item := range node {
			node[i] = dropValue(item, current)
		}
	}
	return value
}
