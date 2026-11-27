package agentruntime

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const ContextSelection = "context-selection"
const ContextSelectionV2 = "context-selection-v2"

func IsContextSelection(key string) bool {
	return key == ContextSelection || key == ContextSelectionV2
}

//go:embed context_selection_v1.schema.json
var contextSelectionSchema []byte

var selectionHandle = regexp.MustCompile("^span-[1-9][0-9]?$")

type SelectedSpan struct {
	Handle   string   `json:"span_handle"`
	Priority int      `json:"priority"`
	Bundle   string   `json:"bundle"`
	Covers   []string `json:"covers"`
	Role     string   `json:"role"`
}
type SelectionCoverage struct {
	Status    string   `json:"status"`
	Covered   []string `json:"covered"`
	Missing   []string `json:"missing"`
	Conflicts []string `json:"conflicts"`
}
type SelectionPlan struct {
	Contract string            `json:"contract"`
	Selected []SelectedSpan    `json:"selected"`
	Coverage SelectionCoverage `json:"coverage"`
	Reads    []json.RawMessage `json:"read_requests"`
	Decision string            `json:"decision"`
}

func exactFields(raw json.RawMessage, names ...string) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || len(obj) != len(names) {
		return false
	}
	for _, name := range names {
		if len(obj[name]) == 0 || string(obj[name]) == "null" {
			return false
		}
	}
	return true
}
func selectionTerms(items []string, minItems, maxItems, runeLimit int) bool {
	if items == nil || len(items) < minItems || len(items) > maxItems {
		return false
	}
	for _, item := range items {
		if strings.TrimSpace(item) == "" || utf8.RuneCountInString(item) > runeLimit {
			return false
		}
	}
	return true
}

// DecodeSelection checks the provider-neutral contract. Candidate membership
// and mandatory spans are checked again against the actual fixed input.
func DecodeSelection(raw json.RawMessage) (SelectionPlan, error) {
	return decodeSelection(raw, "context-selection@1", 160)
}

// DecodeSelectionV2 accepts the extended conflict explanation bound. Historical
// v1 decoding remains byte-for-byte strict on its original 160-rune ceiling.
func DecodeSelectionV2(raw json.RawMessage) (SelectionPlan, error) {
	return decodeSelection(raw, "context-selection@2", 240)
}

func decodeSelection(raw json.RawMessage, contract string, conflictLimit int) (SelectionPlan, error) {
	var plan SelectionPlan
	var objects struct {
		Selected []json.RawMessage `json:"selected"`
		Coverage json.RawMessage   `json:"coverage"`
	}
	if !utf8.Valid(raw) || len(raw) > 20000 || uniqueKeys(raw) != nil ||
		!exactFields(raw, "contract", "selected", "coverage", "read_requests", "decision") ||
		json.Unmarshal(raw, &objects) != nil || json.Unmarshal(raw, &plan) != nil ||
		!exactFields(objects.Coverage, "status", "covered", "missing", "conflicts") ||
		plan.Contract != contract || plan.Decision != "selection_ready" ||
		plan.Reads == nil || len(plan.Reads) != 0 || plan.Selected == nil || len(plan.Selected) > 16 {
		return SelectionPlan{}, errOutput
	}
	c := plan.Coverage
	if !slices.Contains([]string{"sufficient", "partial", "insufficient", "uncertain"}, c.Status) ||
		!selectionTerms(c.Covered, 0, 12, 160) || !selectionTerms(c.Missing, 0, 12, 160) || !selectionTerms(c.Conflicts, 0, 12, conflictLimit) ||
		(len(plan.Selected) == 0 && (len(c.Covered) > 0 || len(c.Conflicts) > 0)) ||
		(c.Status == "sufficient" && (len(plan.Selected) == 0 || len(c.Covered) == 0 || len(c.Missing) != 0)) ||
		(c.Status == "partial" && (len(c.Covered) == 0 || len(c.Missing) == 0)) ||
		(c.Status != "sufficient" && len(c.Missing) == 0 && len(c.Conflicts) == 0) {
		return SelectionPlan{}, errOutput
	}
	seen := map[string]bool{}
	for i, src := range plan.Selected {
		if !exactFields(objects.Selected[i], "span_handle", "priority", "bundle", "covers", "role") ||
			!selectionHandle.MatchString(src.Handle) || seen[src.Handle] ||
			src.Priority < 1 || src.Priority > 16 || utf8.RuneCountInString(src.Bundle) > 40 ||
			!selectionTerms(src.Covers, 1, 6, 160) ||
			!slices.Contains([]string{"supporting", "counterevidence", "condition", "background"}, src.Role) {
			return SelectionPlan{}, errOutput
		}
		seen[src.Handle] = true
	}
	return plan, nil
}
