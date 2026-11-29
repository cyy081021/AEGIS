package agentruntime

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

//go:embed export_field_check_v1.schema.json
var exportFieldCheckSchema []byte

//go:embed counter_comparison_v1.schema.json
var counterComparisonSchema []byte

// ExportFieldCheck is a draft profile for the fixed local exporter regression.
// Its recommendation cannot grant access to tools or accept a research finding.
const ExportFieldCheck = "export-field-check"
const CounterComparison = "counter-comparison"

func IsFixedResearchResult(key string) bool {
	return key == ExportFieldCheck || key == CounterComparison
}

// ResearchStatement is a model claim and its citations in that Invocation.
type ResearchStatement struct {
	Text string `json:"text"`
	Refs []int  `json:"source_indices"`
}

type exportCheckRecommendation struct {
	Action    string `json:"action"`
	Rationale string `json:"rationale"`
	Refs      []int  `json:"source_indices"`
}

type exportCheckDraft struct {
	Version        int               `json:"schema_version"`
	Judgment       string            `json:"judgment"`
	Hypothesis     string            `json:"hypothesis"`
	Observations   []json.RawMessage `json:"observations"`
	Conditions     []string          `json:"conditions"`
	Unresolved     []string          `json:"unresolved"`
	Recommendation json.RawMessage   `json:"recommendation"`
}

// ExportDecision extracts the already scoped recommendation from a version-one
// draft. Binding it to a concrete operation is the application's responsibility.
type ExportDecision struct {
	Judgment   string
	Hypothesis string
	Action     string
	Rationale  string
	References []int
	Conditions []string
	Unresolved []string
	Statements []ResearchStatement
}

func DecodeExportDecision(raw json.RawMessage, count int) (ExportDecision, bool) {
	return DecodeFixedResearchDecision(raw, count, ExportFieldCheck)
}

func DecodeFixedResearchDecision(raw json.RawMessage, count int, profile string) (ExportDecision, bool) {
	if !validFixedResearchDraft(raw, count, profile) {
		return ExportDecision{}, false
	}
	var draft exportCheckDraft
	var next exportCheckRecommendation
	if json.Unmarshal(raw, &draft) != nil || json.Unmarshal(draft.Recommendation, &next) != nil {
		return ExportDecision{}, false
	}
	observations := make([]ResearchStatement, len(draft.Observations))
	for i, raw := range draft.Observations {
		if json.Unmarshal(raw, &observations[i]) != nil {
			return ExportDecision{}, false
		}
	}
	return ExportDecision{Judgment: draft.Judgment, Hypothesis: draft.Hypothesis, Action: next.Action,
		Rationale: next.Rationale, References: next.Refs, Conditions: draft.Conditions,
		Unresolved: draft.Unresolved, Statements: observations}, true
}

func exportText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= limit
}

func exportTerms(terms []string) bool {
	if terms == nil || len(terms) > 4 {
		return false
	}
	for _, term := range terms {
		if !exportText(term, 260) {
			return false
		}
	}
	return true
}

func exportRefs(refs []int, count, min int) bool {
	if refs == nil || len(refs) < min || len(refs) > count {
		return false
	}
	seen := map[int]bool{}
	for _, n := range refs {
		if n < 1 || n > count || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}

func validFixedResearchDraft(raw json.RawMessage, count int, profile string) bool {
	var draft exportCheckDraft
	if !exactFields(raw, "schema_version", "judgment", "hypothesis", "observations", "conditions", "unresolved", "recommendation") ||
		json.Unmarshal(raw, &draft) != nil || draft.Version != 1 || !exportText(draft.Hypothesis, 320) ||
		!slices.Contains([]string{"pending", "observed_conformance", "observed_nonconformance", "insufficient"}, draft.Judgment) ||
		draft.Observations == nil || len(draft.Observations) > 6 || !exportTerms(draft.Conditions) || !exportTerms(draft.Unresolved) {
		return false
	}
	if (draft.Judgment == "observed_conformance" || draft.Judgment == "observed_nonconformance") && len(draft.Observations) == 0 {
		return false
	}
	if draft.Judgment == "insufficient" && len(draft.Unresolved) == 0 {
		return false
	}
	for _, entry := range draft.Observations {
		var note ResearchStatement
		if !exactFields(entry, "text", "source_indices") || json.Unmarshal(entry, &note) != nil ||
			!exportText(note.Text, 420) || !exportRefs(note.Refs, count, 1) {
			return false
		}
	}
	var rec exportCheckRecommendation
	if !exactFields(draft.Recommendation, "action", "rationale", "source_indices") ||
		json.Unmarshal(draft.Recommendation, &rec) != nil || !exportText(rec.Rationale, 360) {
		return false
	}
	if rec.Action == "request_evidence" || rec.Action == "finish" {
		return IsFixedResearchResult(profile) && (count > 0 || draft.Judgment == "insufficient") && exportRefs(rec.Refs, count, 0)
	}
	allowed := profile == ExportFieldCheck && slices.Contains([]string{"normal_input", "missing_public_id_input"}, rec.Action) ||
		profile == CounterComparison && slices.Contains([]string{"inspect_structure", "compare_reference", "compare_boundary"}, rec.Action)
	return allowed && draft.Judgment != "insufficient" && exportRefs(rec.Refs, count, 1)
}

func exportFieldWireSchema(schema map[string]any, count int) {
	props := schema["properties"].(map[string]any)
	obs := props["observations"].(map[string]any)
	rec := props["recommendation"].(map[string]any)["properties"].(map[string]any)
	if count == 0 {
		obs["maxItems"] = 0
		props["judgment"].(map[string]any)["enum"] = []string{"insufficient"}
		rec["action"].(map[string]any)["enum"] = []string{"request_evidence", "finish"}
		props["unresolved"].(map[string]any)["minItems"] = 1
	} else {
		item := obs["items"].(map[string]any)["properties"].(map[string]any)
		item["source_indices"].(map[string]any)["maxItems"] = count
		item["source_indices"].(map[string]any)["items"].(map[string]any)["maximum"] = count
	}
	rec["source_indices"].(map[string]any)["maxItems"] = count
	if count > 0 {
		rec["source_indices"].(map[string]any)["items"].(map[string]any)["maximum"] = count
	}
}
