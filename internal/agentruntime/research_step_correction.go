package agentruntime

import "encoding/json"

// MisplacedActionControl diagnoses one unambiguous spelling error. Return a
// name for a catalogue check only, never a corrected or executable draft.
func MisplacedActionControl(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || len(raw) > stepPayloadBytes || uniqueKeys(raw) != nil {
		return "", false
	}
	var fields map[string]json.RawMessage
	var action ResearchActionBlock
	step := ResearchStepValue{Action: &action}
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 5 ||
		json.Unmarshal(fields["schema_version"], &step.SchemaVersion) != nil ||
		json.Unmarshal(fields["kind"], &step.Kind) != nil || step.Kind != StepAct ||
		json.Unmarshal(fields["thought"], &step.Thought) != nil ||
		json.Unmarshal(fields["tool"], &action.Tool) != nil ||
		json.Unmarshal(fields["arguments"], &action.Arguments) != nil ||
		action.Arguments == nil || len(action.Arguments) != 0 || ValidateResearchStep(step) != nil {
		return "", false
	}
	return action.Tool, true
}

// DiagnoseResearchStepCorrection checks the rest of a rejected shape using the
// normal validator. The temporary values below are diagnostic only; the caller
// retains the original bytes and asks the model for a new reply.
func DiagnoseResearchStepCorrection(raw json.RawMessage, sourceCount int) (*OutputIssue, bool) {
	_, issue, ok := ResearchStepCorrectionProbe(raw, sourceCount)
	return issue, ok
}

// ResearchStepCorrectionProbe returns a disposable value for read-only admission
// checks. Its placeholders are never dispatched, persisted or used as a verdict.
func ResearchStepCorrectionProbe(raw json.RawMessage, sourceCount int) (ResearchStepValue, *OutputIssue, bool) {
	if sourceCount < 1 || sourceCount > 16 || uniqueKeys(raw) != nil {
		return ResearchStepValue{}, nil, false
	}
	step, err := DecodeResearchStep(raw)
	if err != nil {
		return ResearchStepValue{}, nil, false
	}
	issue, ok := OutputIssueOf(ValidateResearchStep(step))
	if !ok || step.FirstExcessCitation(sourceCount) != 0 {
		return ResearchStepValue{}, nil, false
	}
	switch {
	case issue.Code == "summary_too_long" && issue.Field == "summary":
		step.Summary = ""
	case issue.Code == "enum_invalid" && issue.Field == "check.outcome":
		step.Check.Outcome = "inconclusive"
	case issue.Code == "enum_invalid" && issue.Field == "proposal.checks":
		seen := make(map[string]bool)
		for _, check := range step.Proposal.Checks {
			if seen[check] {
				return ResearchStepValue{}, nil, false
			}
			seen[check] = true
		}
		for i, check := range step.Proposal.Checks {
			if validProposalCheck(check) {
				continue
			}
			for _, candidate := range ProposalChecks {
				if !seen[candidate] {
					step.Proposal.Checks[i] = candidate
					seen[candidate] = true
					break
				}
			}
		}
	default:
		return ResearchStepValue{}, nil, false
	}
	return step, issue, ValidateResearchStep(step) == nil
}
