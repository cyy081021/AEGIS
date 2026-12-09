package agentruntime

import (
	_ "embed"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

//go:embed document_review_v1.schema.json
var documentReviewSchema []byte

const DocumentReview = "document-review"

const DocumentSummaryLimit = 500

const noEvidenceEnglish = "The supplied sources do not establish an answer."
const noEvidenceChinese = "现有资料不足以回答。"

func noEvidenceSummary(s string) bool {
	return s == noEvidenceEnglish || s == noEvidenceChinese
}

// MaxSourceCount is how many sources one invocation may carry. It matches the
// database snapshot bound, so a run that pins more material is refused early
// rather than at the insert.
const MaxSourceCount = 256

func validSourceCount(pin ContractPin, n int) bool {
	return n >= 0 && n <= MaxSourceCount && (n > 0 || (pin.Key == DocumentReview || pin.Key == ExportFieldCheck || pin.Key == DocumentFeedback || IsContextSelection(pin.Key)))
}

func documentWireSchema(schema map[string]any, count int) {
	var eligible []any
	for _, branch := range schema["anyOf"].([]any) {
		props := branch.(map[string]any)["properties"].(map[string]any)
		citations := props["citations"].(map[string]any)
		if citations["minItems"].(float64) == 0 {
			eligible = append(eligible, branch)
		} else if count > 0 {
			citations["maxItems"] = count
			citations["items"].(map[string]any)["maximum"] = count
			eligible = append(eligible, branch)
		}
	}
	schema["anyOf"] = eligible
}

func validDocument(raw string, count int) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil || len(fields) != 3 {
		return false
	}
	var status, summary string
	var cites []int
	if json.Unmarshal(fields["status"], &status) != nil || json.Unmarshal(fields["summary"], &summary) != nil ||
		json.Unmarshal(fields["citations"], &cites) != nil || cites == nil ||
		strings.TrimSpace(summary) == "" || utf8.RuneCountInString(summary) > DocumentSummaryLimit || len(cites) > count {
		return false
	}
	switch status {
	case "complete", "partial", "conflicting_sources":
		if len(cites) == 0 {
			return false
		}
	case "insufficient_sources":
		if len(cites) == 0 && !noEvidenceSummary(summary) {
			return false
		}
	default:
		return false
	}
	seen := map[int]bool{}
	for _, n := range cites {
		if n < 1 || n > count || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}
