package agentruntime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DiagnoseResearchStep inspects a rejected research-step@1 payload and returns
// a concrete, secret-free OutputIssue naming the exact rule/field violated.
// It never weakens ValidateResearchStepRaw; it only explains rejections for
// structured logs and bounded corrective turns.
func DiagnoseResearchStep(raw json.RawMessage, sourceCount int) *OutputIssue {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return &OutputIssue{Code: "payload_empty", Field: "public_content"}
	}
	if len(raw) > stepPayloadBytes {
		return &OutputIssue{Code: "payload_too_large", Field: "public_content", Actual: strconv.Itoa(len(raw)), Limit: stepPayloadBytes}
	}
	if !utf8.Valid(raw) {
		return &OutputIssue{Code: "invalid_utf8", Field: "public_content"}
	}
	if err := uniqueKeys(raw); err != nil {
		if strings.Contains(err.Error(), "duplicate object member") {
			return &OutputIssue{Code: "duplicate_json_key", Field: "public_content"}
		}
		return &OutputIssue{Code: "malformed_json", Field: "public_content", Actual: describeMalformedJSON(trimmed, err)}
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &top); err != nil || top == nil {
		return &OutputIssue{Code: "malformed_json", Field: "public_content", Actual: describeMalformedJSON(trimmed, err)}
	}
	if name, ok := MisplacedActionControl(trimmed); ok {
		return &OutputIssue{Code: "action_fields_at_root", Field: "action", Actual: name}
	}
	if _, hasFinish := top["finish"]; hasFinish {
		return &OutputIssue{Code: "nested_finish_object", Field: "summary", Actual: "put summary at top level, not inside finish"}
	}
	if _, hasPropose := top["propose"]; hasPropose {
		return &OutputIssue{Code: "propose_instead_of_proposal", Field: "proposal", Actual: "use key proposal, not propose"}
	}
	if _, hasAct := top["act"]; hasAct {
		return &OutputIssue{Code: "act_instead_of_action", Field: "action", Actual: "use key action, not act"}
	}
	var step ResearchStepValue
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&step); err != nil {
		msg := err.Error()
		if idx := strings.Index(msg, "unknown field "); idx >= 0 {
			return &OutputIssue{Code: "unknown_field", Field: strings.Trim(msg[idx+len("unknown field "):], `" `)}
		}
		return &OutputIssue{Code: "schema_type_mismatch", Field: "research_step", Actual: truncateDiag(msg, 120)}
	}
	if dec.More() {
		return &OutputIssue{Code: "trailing_tokens", Field: "public_content"}
	}
	if step.SchemaVersion != 1 {
		return &OutputIssue{Code: "schema_version_invalid", Field: "schema_version", Actual: strconv.Itoa(step.SchemaVersion), Allowed: []string{"1"}}
	}
	thought := strings.TrimSpace(step.Thought)
	if thought == "" {
		return &OutputIssue{Code: "thought_missing", Field: "thought"}
	}
	if n := utf8.RuneCountInString(thought); n > stepThoughtLimit {
		return &OutputIssue{Code: "thought_too_long", Field: "thought", Actual: strconv.Itoa(n), Limit: stepThoughtLimit}
	}
	if len(step.Citations) > stepCitationLimit {
		return &OutputIssue{Code: "citations_too_many", Field: "citations", Actual: strconv.Itoa(len(step.Citations)), Limit: stepCitationLimit}
	}
	seen := map[int]bool{}
	for _, c := range step.Citations {
		if c < 1 {
			return &OutputIssue{Code: "citation_invalid", Field: "citations", Actual: strconv.Itoa(c)}
		}
		if seen[c] {
			return &OutputIssue{Code: "citation_duplicate", Field: "citations", Actual: strconv.Itoa(c)}
		}
		seen[c] = true
		if sourceCount > 0 && c > sourceCount {
			return &OutputIssue{Code: "citation_out_of_range", Field: "citations", Actual: strconv.Itoa(c), Limit: sourceCount}
		}
	}
	if err := ValidateResearchStep(step); err != nil {
		if issue, ok := OutputIssueOf(err); ok {
			return issue
		}
		return diagnoseStepKind(step)
	}
	return nil
}

func diagnoseStepKind(step ResearchStepValue) *OutputIssue {
	switch step.Kind {
	case StepPropose:
		if step.Proposal == nil {
			return &OutputIssue{Code: "missing_payload", Field: "proposal"}
		}
		if step.Check != nil || step.Action != nil || step.Summary != "" {
			return &OutputIssue{Code: "multiple_payloads", Field: "proposal"}
		}
		p := step.Proposal
		if n := utf8.RuneCountInString(strings.TrimSpace(p.Statement)); n == 0 || n > proposalStatementLimit {
			return &OutputIssue{Code: "statement_invalid", Field: "proposal.statement", Actual: strconv.Itoa(n), Limit: proposalStatementLimit}
		}
		if n := utf8.RuneCountInString(strings.TrimSpace(p.RaisedBy)); n == 0 || n > proposalSourceLimit {
			return &OutputIssue{Code: "raised_by_invalid", Field: "proposal.raised_by", Actual: strconv.Itoa(n), Limit: proposalSourceLimit}
		}
		if len(p.Checks) == 0 || len(p.Checks) > proposalCheckLimit {
			return &OutputIssue{Code: "checks_count_invalid", Field: "proposal.checks", Actual: strconv.Itoa(len(p.Checks)), Limit: proposalCheckLimit}
		}
		if n := utf8.RuneCountInString(p.Rationale); n > proposalRationaleLimit {
			return &OutputIssue{Code: "rationale_too_long", Field: "proposal.rationale", Actual: strconv.Itoa(n), Limit: proposalRationaleLimit}
		}
		return &OutputIssue{Code: "proposal_invalid", Field: "proposal"}
	case StepCheck:
		if step.Check == nil {
			return &OutputIssue{Code: "missing_payload", Field: "check"}
		}
		if step.Proposal != nil || step.Action != nil || step.Summary != "" {
			return &OutputIssue{Code: "multiple_payloads", Field: "check"}
		}
		c := step.Check
		if strings.TrimSpace(c.QuestionKey) == "" || utf8.RuneCountInString(c.QuestionKey) > checkKeyLimit {
			return &OutputIssue{Code: "question_key_invalid", Field: "check.question_key", Limit: checkKeyLimit}
		}
		if strings.TrimSpace(c.Evidence) == "" || utf8.RuneCountInString(c.Evidence) > checkEvidenceLimit {
			return &OutputIssue{Code: "evidence_invalid", Field: "check.evidence", Limit: checkEvidenceLimit}
		}
		if (c.Outcome == "supports" || c.Outcome == "contradicts") && strings.TrimSpace(c.Basis) == "" {
			return &OutputIssue{Code: "basis_required", Field: "check.basis"}
		}
		if n := utf8.RuneCountInString(c.Basis); n > checkBasisLimit {
			return &OutputIssue{Code: "basis_too_long", Field: "check.basis", Actual: strconv.Itoa(n), Limit: checkBasisLimit}
		}
		return &OutputIssue{Code: "check_invalid", Field: "check"}
	case StepAct:
		if step.Action == nil {
			return &OutputIssue{Code: "missing_payload", Field: "action"}
		}
		if step.Proposal != nil || step.Check != nil || step.Summary != "" {
			return &OutputIssue{Code: "multiple_payloads", Field: "action"}
		}
		tool := strings.TrimSpace(step.Action.Tool)
		if tool == "" || utf8.RuneCountInString(tool) > stepToolMaxRunes || !validRedTeamToolName(tool) {
			return &OutputIssue{Code: "tool_invalid", Field: "action.tool", Actual: truncateDiag(tool, 64)}
		}
		if len(step.Action.Arguments) > 16 {
			return &OutputIssue{Code: "too_many_arguments", Field: "action.arguments", Actual: strconv.Itoa(len(step.Action.Arguments)), Limit: 16}
		}
		return &OutputIssue{Code: "action_invalid", Field: "action"}
	case StepFinish:
		return &OutputIssue{Code: "multiple_payloads", Field: "finish"}
	default:
		return &OutputIssue{Code: "enum_invalid", Field: "kind", Actual: truncateDiag(step.Kind, 32), Allowed: []string{StepPropose, StepCheck, StepAct, StepFinish}}
	}
}

func describeMalformedJSON(trimmed []byte, err error) string {
	if bytes.HasPrefix(trimmed, []byte("```")) {
		return "markdown_code_fence"
	}
	if len(trimmed) > 0 && trimmed[0] != '{' {
		return "non_object_prefix"
	}
	var synErr *json.SyntaxError
	if errors.As(err, &synErr) {
		return fmt.Sprintf("syntax_error@offset=%d:%s", synErr.Offset, truncateDiag(synErr.Error(), 64))
	}
	if err != nil {
		return truncateDiag(err.Error(), 64)
	}
	return "not_json_object"
}

func truncateDiag(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}
