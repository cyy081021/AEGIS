package coreb

import (
	"encoding/json"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
)

const reviewHistoryVersion = "review-history@1"

// historyExcerptVersion is the same lossless user-question excerpt view used
// by research steps and workers. Document reviews keep their original tag so
// existing receipts remain byte-compatible.
const historyExcerptVersion = "history-excerpt@1"

// historyExcerptProfile reports whether a result profile can use the lossless
// user-question excerpt under the version-2 Token policy. Document feedback has
// its own confirmation flow and context selection has a selector protocol; both
// keep their existing representations and verification paths.
func historyExcerptProfile(profile string) bool {
	return profile != agentruntime.DocumentFeedback && !agentruntime.IsContextSelection(profile)
}

// historyViewAllowed maps a stored history_view tag to its verification mode.
// Only ordinary document review uses the document source envelope; every other
// allowed excerpt profile uses the raw citation JSON.
func historyViewAllowed(profile, view string) (document, ok bool) {
	if profile == agentruntime.DocumentReview && view == reviewHistoryVersion {
		return true, true
	}
	if view == historyExcerptVersion && profile != agentruntime.DocumentReview && historyExcerptProfile(profile) {
		return false, true
	}
	return false, false
}

// historyExcerptEligible limits the lossless question-excerpt view to new
// version-2 conversations (all result profiles except the two explicit
// exceptions above), while preserving the original ordinary-document path for
// conversations whose first receipt predates the Token policy.
func historyExcerptEligible(window documentWindowPolicy, contracts *Contracts, b boundTurn, h historySelection, seq int64) bool {
	if contracts == nil || seq <= 1 || h.local != nil || h.imported != nil ||
		contracts.SignedReferenceGrant != "" || contracts.Protocol == signedReferenceProtocol() || b.SignedReferenceGrant != 0 {
		return false
	}
	if contracts.Result.Key == agentruntime.DocumentReview && b.ResearchState == nil {
		return true
	}
	return window.Version == documentTokenPolicy && historyExcerptProfile(contracts.Result.Key)
}

func historyExcerptTag(profile string) string {
	if profile == agentruntime.DocumentReview {
		return reviewHistoryVersion
	}
	return historyExcerptVersion
}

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

func reviewExcerpt(prior, current, view string) reviewHistoryExcerpt {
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
	result := reviewHistoryExcerpt{View: view, Prefix: prefix, Middle: prior[prefix : len(prior)-suffix], Suffix: suffix}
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
// The view is lossless: the shared start and end are offsets into the unchanged
// current question, and every byte of the historical message is represented.
func compactReviewQuestions(messages []agentruntime.Message, historicalUsers []int, current string, measureTokens bool, view string) {
	if view == "" {
		view = reviewHistoryVersion
	}
	for _, index := range historicalUsers {
		message := &messages[index]
		excerpt := reviewExcerpt(message.Content, current, view)
		if excerpt.Prefix == 0 && excerpt.Suffix == 0 {
			continue
		}
		data, _ := json.Marshal(excerpt)
		if measureTokens {
			// This is only a candidate. An individual UTF-8 length cannot
			// predict the tokenizer's cost of the complete rendered prompt.
			message.Content = string(data)
			continue
		}
		original, _ := json.Marshal(message.Content)
		projected, _ := json.Marshal(string(data))
		if len(projected) < len(original) {
			message.Content = string(data)
		}
	}
}

// Persist the representation with the server-measured capacity report.
// Preflight uses this private marker to recheck the current pins and parents.
func markReviewHistory(report string, comparison *modelcapacity.CompressionMeter, view string) (string, error) {
	if view == "" {
		view = reviewHistoryVersion
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal([]byte(report), &record); err != nil {
		return "", err
	}
	tag, _ := json.Marshal(view)
	record["history_view"] = tag
	if comparison != nil {
		encoded, err := json.Marshal(comparison)
		if err != nil {
			return "", err
		}
		record["document_compression"] = encoded
	}
	raw, err := json.Marshal(record)
	return string(raw), err
}
