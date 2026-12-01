package coreb

import (
	"encoding/json"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

const reviewHistoryVersion = "review-history@1"

// The first and last intervals both refer to the unmodified final user message.
// The historical turn keeps its original position and source numbering.
type reviewHistoryExcerpt struct {
	View         string `json:"view"`
	Prefix       int    `json:"same_start_as_final_user_message_utf8_bytes,omitempty"`
	PrefixEnds   string `json:"reused_start_ends_with,omitempty"`
	Middle       string `json:"original_middle"`
	Suffix       int    `json:"same_end_as_final_user_message_utf8_bytes,omitempty"`
	SuffixStarts string `json:"reused_end_begins_with,omitempty"`
}

func reviewBoundary(s string, at int) bool {
	if at == 0 || at == len(s) {
		return true
	}
	switch s[at-1] {
	case '\n':
		return true
	case '.', '!', '?':
		return s[at] == ' ' || s[at] == '\n' || s[at] == '\r'
	}
	r, _ := utf8.DecodeLastRuneInString(s[:at])
	return r == '。' || r == '！' || r == '？'
}

func reviewExcerpt(prior, current string) reviewHistoryExcerpt {
	common := min(len(prior), len(current))
	prefix := 0
	for prefix < common && prior[prefix] == current[prefix] {
		prefix++
	}
	for prefix > 0 && (!reviewBoundary(prior, prefix) || !reviewBoundary(current, prefix)) {
		prefix--
	}
	suffix := 0
	for prefix+suffix < common && prior[len(prior)-1-suffix] == current[len(current)-1-suffix] {
		suffix++
	}
	for suffix > 0 && (!reviewBoundary(prior, len(prior)-suffix) || !reviewBoundary(current, len(current)-suffix)) {
		suffix--
	}
	result := reviewHistoryExcerpt{View: reviewHistoryVersion, Prefix: prefix, Middle: prior[prefix : len(prior)-suffix], Suffix: suffix}
	// Short words from each boundary make the reused passages recognizable
	// without asking a reader to count bytes. Offsets remain authoritative.
	start := max(0, prefix-64)
	for start < prefix && !utf8.RuneStart(prior[start]) {
		start++
	}
	end := min(len(prior), len(prior)-suffix+64)
	for end < len(prior) && !utf8.RuneStart(prior[end]) {
		end++
	}
	result.PrefixEnds = prior[start:prefix]
	result.SuffixStarts = prior[len(prior)-suffix : end]
	return result
}

// Only indices obtained from stored historical user records are eligible.
// Keep source messages, assistant drafts and the current question verbatim.
func compactReviewQuestions(messages []agentruntime.Message, historicalUsers []int, current string) {
	for _, index := range historicalUsers {
		message := &messages[index]
		excerpt := reviewExcerpt(message.Content, current)
		if excerpt.Prefix == 0 && excerpt.Suffix == 0 {
			continue
		}
		data, _ := json.Marshal(excerpt)
		original, _ := json.Marshal(message.Content)
		projected, _ := json.Marshal(string(data))
		if len(projected) < len(original) {
			message.Content = string(data)
		}
	}
}

// Persist the representation with the server-measured capacity report.
// Preflight uses this private marker to recheck the current pins and parents.
func markReviewHistory(report string) (string, error) {
	var record map[string]json.RawMessage
	if err := json.Unmarshal([]byte(report), &record); err != nil {
		return "", err
	}
	tag, _ := json.Marshal(reviewHistoryVersion)
	record["history_view"] = tag
	raw, err := json.Marshal(record)
	return string(raw), err
}
