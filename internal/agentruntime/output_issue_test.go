package agentruntime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The frozen receipts under docs/verification are the only honest input for this
// classification: they are what a real model actually returned. A synthetic draft
// proves the code path, not that the path matches what models do.
func frozenDraft(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "docs", "verification", "codex-specialist", name)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("frozen receipt not available: %v", err)
	}
	var receipt struct {
		Invocation struct {
			Raw string `json:"raw_result"`
		} `json:"invocation_receipt"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	// raw_result holds the provider envelope; the draft is its single choice.
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(receipt.Invocation.Raw), &envelope); err == nil && len(envelope.Choices) == 1 {
		return []byte(envelope.Choices[0].Message.Content)
	}
	return []byte(receipt.Invocation.Raw)
}

func TestFrozenDraftsClassifyAsExpected(t *testing.T) {
	cases := map[string]struct {
		file    string
		code    string
		field   string
		allowed []string
	}{
		// A real reply that wrote outcome=refutes; the accepted enum is narrower.
		"illegal outcome": {file: "deepseek-material-001/rounds/round-04.json", code: "enum_invalid", field: "check.outcome"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			raw := frozenDraft(t, tc.file)
			_, err := ValidateResearchStepRaw(raw)
			if err == nil {
				t.Fatalf("the frozen draft must still be rejected")
			}
			issue, ok := OutputIssueOf(err)
			if !ok {
				t.Fatalf("expected a typed diagnosis, got %v", err)
			}
			if issue.Code != tc.code || issue.Field != tc.field {
				t.Fatalf("got %s in %s, want %s in %s", issue.Code, issue.Field, tc.code, tc.field)
			}
		})
	}
}

// The closing-statement limit rose from 800 to 1200 code points after two runs
// stopped at 828 and 816. The real reply that used to overrun it now validates,
// and the typed diagnosis must still fire above the new limit.
func TestSummaryOverrunFollowsTheRaisedLimit(t *testing.T) {
	historical := frozenDraft(t, "deepseek-contract-repair-001/rounds/round-05.json")
	if _, err := ValidateResearchStepRaw(historical); err != nil {
		t.Fatalf("the historical reply should now be within the limit: %v", err)
	}
	over := []byte(`{"schema_version":1,"kind":"finish","thought":"inspect","summary":"` +
		strings.Repeat("x", stepSummaryLimit+1) + `"}`)
	_, err := ValidateResearchStepRaw(over)
	issue, ok := OutputIssueOf(err)
	if !ok || issue.Code != "summary_too_long" || issue.Limit != stepSummaryLimit {
		t.Fatalf("above the limit the diagnosis must still be typed: %v", err)
	}
}

// A draft that mixes mutually exclusive payloads is not repairable by re-asking:
// the model has not decided what it means, so no diagnosis is offered.
func TestMutuallyExclusivePayloadIsNotDiagnosed(t *testing.T) {
	raw := frozenDraft(t, "live-002/rounds/round-01.json")
	_, err := ValidateResearchStepRaw(raw)
	if err == nil {
		t.Fatalf("the frozen draft must still be rejected")
	}
	if _, ok := OutputIssueOf(err); ok {
		t.Fatalf("an undecided draft must not be offered a correction: %v", err)
	}
}
