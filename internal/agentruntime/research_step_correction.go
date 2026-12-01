package agentruntime

import "encoding/json"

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
	if !ok {
		return ResearchStepValue{}, nil, false
	}
	for _, citation := range step.Citations {
		if citation > sourceCount {
			return ResearchStepValue{}, nil, false
		}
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
