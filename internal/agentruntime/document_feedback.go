package agentruntime

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

const DocumentFeedback = "document-feedback"
const DocumentReadHandlesLimit = 2
const DocumentSearchQueryLimit = 120

var readHandle = regexp.MustCompile(`^h(?:[1-9]|1[0-6])$`)

// DocumentStep is the bounded, provider-neutral request or final document result.
// The Runtime assigns the correlation ID when it records the tool receipt.
type DocumentStep struct {
	Action  string          `json:"action"`
	Query   string          `json:"query,omitempty"`
	Handles []string        `json:"handles,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
}

func feedbackSchema(document json.RawMessage, count int, allowed map[string]bool) map[string]any {
	var result map[string]any
	_ = json.Unmarshal(document, &result)
	documentWireSchema(result, count)
	branch := func(action, field string, content map[string]any) map[string]any {
		return map[string]any{"type": "object", "required": []string{"action", field}, "additionalProperties": false,
			"properties": map[string]any{"action": map[string]any{"type": "string", "enum": []string{action}}, field: content}}
	}
	options := []map[string]any{
		branch("read", "handles", map[string]any{"type": "array", "minItems": 1, "maxItems": DocumentReadHandlesLimit, "uniqueItems": true,
			"items": map[string]any{"type": "string", "pattern": readHandle.String()}}),
		branch("search", "query", map[string]any{"type": "string", "minLength": 1, "maxLength": DocumentSearchQueryLimit}),
		branch("finish", "result", result),
	}
	actions := []string{"read", "search", "finish"}
	var branches []map[string]any
	for i, action := range actions {
		if allowed == nil || allowed[action] {
			branches = append(branches, options[i])
		}
	}
	return map[string]any{"anyOf": branches}
}

func feedbackAllowed(messages json.RawMessage) map[string]bool {
	var msgs []Message
	var projection struct {
		Available []string `json:"available_actions"`
	}
	allowed := map[string]bool{"finish": true}
	if json.Unmarshal(messages, &msgs) == nil && len(msgs) > 0 && msgs[len(msgs)-1].Role == "user" &&
		json.Unmarshal([]byte(msgs[len(msgs)-1].Content), &projection) == nil {
		for _, action := range projection.Available {
			allowed[action] = true
		}
	}
	return allowed
}

func DecodeDocumentStep(raw json.RawMessage, count int) (DocumentStep, error) {
	var fields map[string]json.RawMessage
	var step DocumentStep
	if !utf8.Valid(raw) || len(raw) > 20000 || uniqueKeys(raw) != nil || json.Unmarshal(raw, &fields) != nil ||
		len(fields) != 2 || json.Unmarshal(fields["action"], &step.Action) != nil {
		return step, errOutput
	}
	switch step.Action {
	case "search":
		if json.Unmarshal(fields["query"], &step.Query) != nil || strings.TrimSpace(step.Query) == "" || utf8.RuneCountInString(step.Query) > DocumentSearchQueryLimit {
			return step, errOutput
		}
	case "read":
		if json.Unmarshal(fields["handles"], &step.Handles) != nil || len(step.Handles) < 1 || len(step.Handles) > DocumentReadHandlesLimit {
			return step, errOutput
		}
		for i, h := range step.Handles {
			if !readHandle.MatchString(h) || (i > 0 && h == step.Handles[0]) {
				return step, errOutput
			}
		}
	case "finish":
		step.Result = bytes.Clone(fields["result"])
		if !validDocument(string(step.Result), count) {
			return step, errOutput
		}
	default:
		return step, errOutput
	}
	return step, nil
}
