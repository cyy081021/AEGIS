package agentruntime

import (
	"fmt"
	"strings"
)

// OutputIssue is a diagnosis of a rejected draft.
//
// It exists so a caller can tell the model which field was wrong and what the
// allowed values were, without loosening acceptance: the validator still returns
// an error, and every caller that ignores the type keeps the old behaviour.
//
// Only issues a model can mechanically fix belong here. Anything that needs a
// judgement about what the research meant stays a plain rejection.
type OutputIssue struct {
	// Code is a stable identifier: enum_invalid, summary_too_long.
	Code string
	// Field is the path a reader would look at, e.g. check.outcome.
	Field string
	// Actual is what the draft contained, truncated for display.
	Actual string
	// Allowed lists the accepted values when the field is an enumeration.
	Allowed []string
	// Limit is the maximum size when the field is bounded.
	Limit int
}

func (e *OutputIssue) Error() string {
	switch e.Code {
	case "summary_too_long":
		return fmt.Sprintf("output issue: %s exceeds %d", e.Field, e.Limit)
	case "enum_invalid":
		return fmt.Sprintf("output issue: %s=%q is not one of %s", e.Field, e.Actual, strings.Join(e.Allowed, "/"))
	default:
		if e.Field != "" && e.Limit > 0 && e.Actual != "" {
			return fmt.Sprintf("output issue: %s in %s (%s > %d)", e.Code, e.Field, e.Actual, e.Limit)
		}
		if e.Field != "" && e.Actual != "" {
			return fmt.Sprintf("output issue: %s in %s (%s)", e.Code, e.Field, e.Actual)
		}
		if e.Field != "" {
			return fmt.Sprintf("output issue: %s in %s", e.Code, e.Field)
		}
		return "output issue: " + e.Code
	}
}

// OutputIssueOf reports the diagnosis carried by err, if any.
func OutputIssueOf(err error) (*OutputIssue, bool) {
	issue, ok := err.(*OutputIssue)
	return issue, ok
}
