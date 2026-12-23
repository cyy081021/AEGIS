package exportcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	VerifierContract     = "finding-verification@1"
	VerifyFindingControl = "verify_finding"
)

// FindingVerification records an independent verifier specialist's adversarial
// judgment on a candidate ModelFinding, grounded in delivered fixed evidence.
type FindingVerification struct {
	Contract               string               `json:"contract"`
	FindingID              int64                `json:"finding_id"`
	QuestionKey            string               `json:"question_key"`
	Verdict                string               `json:"verdict"` // confirmed | downgraded | refuted | needs_recheck
	AdjustedSeverity       string               `json:"adjusted_severity,omitempty"`
	Basis                  string               `json:"basis"`
	CounterControlsChecked []string             `json:"counter_controls_checked,omitempty"`
	VerifierSpecialist     string               `json:"verifier_specialist"`
	DelegationOrdinal      int                  `json:"delegation_ordinal"`
	InvocationID           int64                `json:"invocation_id"`
	SnapshotID             int64                `json:"snapshot_id"`
	Evidence               []DelegationEvidence `json:"evidence,omitempty"`
}

type verifyFindingArgs struct {
	FindingID              int64    `json:"finding_id"`
	QuestionKey            string   `json:"question_key"`
	Verdict                string   `json:"verdict"`
	AdjustedSeverity       string   `json:"adjusted_severity,omitempty"`
	Basis                  string   `json:"basis"`
	CounterControlsChecked []string `json:"counter_controls_checked,omitempty"`
}

func missionModeOf(p Plan) string {
	if p.Mission == nil {
		return ""
	}
	return p.Mission.Mode
}

func missionSpecialtyOf(p Plan) string {
	if p.Mission == nil {
		return ""
	}
	return p.Mission.Specialty
}

func missionRequireVerifier(p Plan) bool {
	return p.Mission != nil && p.Mission.RequireVerifier
}

func isVerifierSpecialistName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(lower, "verif") || strings.Contains(lower, "review")
}

func (r run) verifierCanAct() bool {
	d := r.activeDelegation()
	return d != nil && isVerifierSpecialistName(d.Specialist) && len(r.ModelFindings) > 0
}

func verifierGuidance(r run) string {
	if !r.verifierCanAct() {
		return ""
	}
	return "You are an independent adversarial verifier. Do NOT trust prior worker summaries blindly: inspect raw code hooks/filters and dynamic negative-control responses, then call act with tool verify_finding and arguments {finding_id, question_key, verdict (confirmed|downgraded|refuted|needs_recheck), adjusted_severity (required if downgraded), basis, counter_controls_checked} plus citations to your delivered evidence. "
}

func (s *Service) admitFindingVerification(ctx context.Context, r *run, d *Delegation, proposal Round, step agentruntime.ResearchStepValue) (FindingVerification, error) {
	if d == nil || !isVerifierSpecialistName(d.Specialist) {
		return FindingVerification{}, platform.Reason(platform.ErrForbidden, "verify_finding_requires_independent_verifier")
	}
	rawArgs, err := json.Marshal(step.Action.Arguments)
	if err != nil {
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_arguments_invalid")
	}
	var args verifyFindingArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_arguments_invalid")
	}
	args.Verdict = strings.ToLower(strings.TrimSpace(args.Verdict))
	args.Basis = strings.TrimSpace(args.Basis)
	args.AdjustedSeverity = strings.ToLower(strings.TrimSpace(args.AdjustedSeverity))
	switch args.Verdict {
	case "confirmed", "downgraded", "refuted", "needs_recheck":
	default:
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_verdict_invalid")
	}
	if args.Basis == "" || utf8.RuneCountInString(args.Basis) > 1200 {
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_basis_invalid")
	}
	if args.Verdict == "downgraded" {
		switch args.AdjustedSeverity {
		case "informational", "low", "medium", "high", "critical", "unknown":
		default:
			return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_adjusted_severity_invalid")
		}
	}
	var target *ModelFinding
	for i := range r.ModelFindings {
		mf := &r.ModelFindings[i]
		if (args.FindingID > 0 && mf.Record.FindingID == args.FindingID) ||
			(args.QuestionKey != "" && mf.Assessment.QuestionKey == args.QuestionKey) {
			target = mf
			break
		}
	}
	if target == nil {
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_target_not_found")
	}
	if len(step.Citations) == 0 {
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_citations_required")
	}
	sources, err := s.delegationSources(ctx, *r, proposal, step.Citations)
	if err != nil {
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_evidence_not_delivered")
	}
	if len(args.CounterControlsChecked) > 16 {
		return FindingVerification{}, platform.Reason(platform.ErrInvalid, "verify_finding_counter_controls_too_many")
	}
	ver := FindingVerification{
		Contract:               VerifierContract,
		FindingID:              target.Record.FindingID,
		QuestionKey:            target.Assessment.QuestionKey,
		Verdict:                args.Verdict,
		AdjustedSeverity:       args.AdjustedSeverity,
		Basis:                  args.Basis,
		CounterControlsChecked: args.CounterControlsChecked,
		VerifierSpecialist:     d.Specialist,
		DelegationOrdinal:      d.Ordinal,
		InvocationID:           proposal.ID,
		SnapshotID:             proposal.Snapshot,
		Evidence:               sources,
	}
	r.Verifications = append(r.Verifications, ver)
	return ver, nil
}

func (r run) latestVerificationFor(findingID int64, questionKey string) *FindingVerification {
	for i := len(r.Verifications) - 1; i >= 0; i-- {
		v := &r.Verifications[i]
		if (findingID > 0 && v.FindingID == findingID) || (questionKey != "" && v.QuestionKey == questionKey) {
			return v
		}
	}
	return nil
}

func (r run) verificationSummaryLine(findingID int64, questionKey string) string {
	v := r.latestVerificationFor(findingID, questionKey)
	if v == nil {
		return "unverified"
	}
	if v.AdjustedSeverity != "" {
		return fmt.Sprintf("%s (adjusted_severity=%s, by=%s)", v.Verdict, v.AdjustedSeverity, v.VerifierSpecialist)
	}
	return fmt.Sprintf("%s (by=%s)", v.Verdict, v.VerifierSpecialist)
}
