package exportcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	VerifierContract          = "finding-verification@1"
	VerifyFindingControl      = "verify_finding"
	maxVerifyFindingBasisRune = 2400
	maxVerifyFindingBatch     = 4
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

func decodeSingleVerifyFindingRaw(rawArgs []byte) (verifyFindingArgs, error) {
	var wire struct {
		FindingID              json.RawMessage `json:"finding_id"`
		QuestionKey            string          `json:"question_key"`
		Verdict                string          `json:"verdict"`
		AdjustedSeverity       string          `json:"adjusted_severity,omitempty"`
		Basis                  string          `json:"basis"`
		CounterControlsChecked json.RawMessage `json:"counter_controls_checked,omitempty"`
	}
	if err := json.Unmarshal(rawArgs, &wire); err != nil {
		return verifyFindingArgs{}, err
	}
	out := verifyFindingArgs{
		QuestionKey:      strings.TrimSpace(wire.QuestionKey),
		Verdict:          wire.Verdict,
		AdjustedSeverity: wire.AdjustedSeverity,
		Basis:            wire.Basis,
	}
	if len(wire.FindingID) > 0 && string(wire.FindingID) != "null" {
		var num int64
		if err := json.Unmarshal(wire.FindingID, &num); err == nil {
			out.FindingID = num
		} else {
			var str string
			if err2 := json.Unmarshal(wire.FindingID, &str); err2 != nil {
				return verifyFindingArgs{}, fmt.Errorf("finding_id must be integer or numeric string: %w", err)
			}
			clean := strings.TrimSpace(str)
			clean = strings.TrimPrefix(clean, "finding:")
			clean = strings.TrimPrefix(clean, "#")
			if parsed, err3 := strconv.ParseInt(clean, 10, 64); err3 == nil {
				out.FindingID = parsed
			} else if out.QuestionKey == "" {
				return verifyFindingArgs{}, fmt.Errorf("finding_id %q is not an integer", str)
			}
		}
	}
	if len(wire.CounterControlsChecked) > 0 && string(wire.CounterControlsChecked) != "null" {
		var list []string
		if err := json.Unmarshal(wire.CounterControlsChecked, &list); err == nil {
			out.CounterControlsChecked = list
		} else {
			var single string
			if err2 := json.Unmarshal(wire.CounterControlsChecked, &single); err2 != nil {
				return verifyFindingArgs{}, fmt.Errorf("counter_controls_checked must be string array: %w", err)
			}
			if trimmed := strings.TrimSpace(single); trimmed != "" {
				out.CounterControlsChecked = []string{trimmed}
			}
		}
	}
	return out, nil
}

func decodeVerifyFindingArgs(arguments map[string]json.RawMessage) (verifyFindingArgs, error) {
	rawArgs, err := json.Marshal(arguments)
	if err != nil {
		return verifyFindingArgs{}, err
	}
	return decodeSingleVerifyFindingRaw(rawArgs)
}

func decodeVerifyFindingBatchArgs(arguments map[string]json.RawMessage) ([]verifyFindingArgs, error) {
	if rawList, ok := arguments["verifications"]; ok {
		var items []json.RawMessage
		if err := json.Unmarshal(rawList, &items); err != nil {
			return nil, fmt.Errorf("verifications must be an array: %w", err)
		}
		if len(items) == 0 || len(items) > maxVerifyFindingBatch {
			return nil, fmt.Errorf("verifications count %d outside 1..%d", len(items), maxVerifyFindingBatch)
		}
		out := make([]verifyFindingArgs, 0, len(items))
		for i, raw := range items {
			one, err := decodeSingleVerifyFindingRaw(raw)
			if err != nil {
				return nil, fmt.Errorf("verifications[%d]: %w", i, err)
			}
			out = append(out, one)
		}
		return out, nil
	}
	one, err := decodeVerifyFindingArgs(arguments)
	if err != nil {
		return nil, err
	}
	return []verifyFindingArgs{one}, nil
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
	if r.verifierCanAct() {
		return "You are an independent adversarial verifier. Do NOT trust prior worker summaries blindly: verify against raw code/disassembly and negative-control responses. If the delivered fixed observations (obs:N) already contain sufficient raw code and negative-control evidence, cite them directly without re-running duplicate probes (run a fresh probe only when a critical counter-control is missing). Call act with action.tool EXACTLY \"verify_finding\" (never \"finding-verification@1\"), submitting either one verdict {finding_id, question_key, verdict (confirmed|downgraded|refuted|needs_recheck), adjusted_severity (required if downgraded), basis (keep concise <=600 chars), counter_controls_checked} OR batch 1-4 verdicts in one turn via {\"verifications\":[{...}, ...]} — ALWAYS include non-empty top-level \"citations\":[<citation_index>, ...] alongside \"action\" (never omit citations or nest inside arguments). "
	}
	if r.activeDelegation() == nil && missionRequireVerifier(r.plan) {
		remaining := r.plan.MaxCalls - len(r.Invocations)
		if len(r.ModelFindings) > 0 {
			unverified := 0
			for _, mf := range r.ModelFindings {
				if r.latestVerificationFor(mf.Record.FindingID, mf.Assessment.QuestionKey) == nil {
					unverified++
				}
			}
			if unverified > 0 {
				batchHint := fmt.Sprintf("VERIFIER BATCH GUIDANCE: %d recorded finding(s) await independent verification. Prefer ONE sequential delegation to the independent verifier (asking it to batch-verify all %d finding(s) via {\"verifications\":[...]} with top-level citations) rather than splitting across multiple parallel verifier slots. ", unverified, unverified)
				reserve := max(6, 2*unverified)
				if remaining <= reserve {
					return fmt.Sprintf("URGENT VERIFIER BUDGET RESERVE: %d recorded finding(s) remain unverified with only %d model calls remaining. Immediately delegate once to the independent verifier to batch-verify all unverified findings before finishing. ", unverified, remaining)
				}
				return batchHint
			}
		} else if remaining <= 7 {
			return fmt.Sprintf("VERIFIER BUDGET RESERVE NOTICE: require_verifier=true and only %d model calls remain. If evidence already proves a defect, settle_and_record_finding now so at least 3-4 calls remain for independent verification; if no defect is proven, finish cleanly. ", remaining)
		}
	}
	return ""
}

func (s *Service) admitFindingVerification(ctx context.Context, r *run, d *Delegation, proposal Round, step agentruntime.ResearchStepValue) (FindingVerification, error) {
	vers, err := s.admitFindingVerifications(ctx, r, d, proposal, step)
	if err != nil {
		return FindingVerification{}, err
	}
	return vers[0], nil
}

func (s *Service) admitFindingVerifications(ctx context.Context, r *run, d *Delegation, proposal Round, step agentruntime.ResearchStepValue) ([]FindingVerification, error) {
	if d == nil || !isVerifierSpecialistName(d.Specialist) {
		return nil, platform.Reason(platform.ErrForbidden, "verify_finding_requires_independent_verifier")
	}
	batchArgs, err := decodeVerifyFindingBatchArgs(step.Action.Arguments)
	if err != nil {
		log.Printf("research run %d: verify_finding arguments invalid (%v)", r.id, err)
		return nil, platform.Reason(platform.ErrInvalid, "verify_finding_arguments_invalid")
	}
	if len(step.Citations) == 0 {
		return nil, platform.Reason(platform.ErrInvalid, "verify_finding_citations_required")
	}
	sources, err := s.delegationSources(ctx, *r, proposal, step.Citations)
	if err != nil {
		return nil, platform.Reason(platform.ErrInvalid, "verify_finding_evidence_not_delivered")
	}
	staged := make([]FindingVerification, 0, len(batchArgs))
	seenTargets := map[int64]bool{}
	for _, args := range batchArgs {
		args.Verdict = strings.ToLower(strings.TrimSpace(args.Verdict))
		args.Basis = strings.TrimSpace(args.Basis)
		args.AdjustedSeverity = strings.ToLower(strings.TrimSpace(args.AdjustedSeverity))
		switch args.Verdict {
		case "confirmed", "downgraded", "refuted", "needs_recheck":
		default:
			return nil, platform.Reason(platform.ErrInvalid, "verify_finding_verdict_invalid")
		}
		if args.Basis == "" || utf8.RuneCountInString(args.Basis) > maxVerifyFindingBasisRune {
			log.Printf("research run %d: verify_finding basis invalid (runes=%d limit=%d)", r.id, utf8.RuneCountInString(args.Basis), maxVerifyFindingBasisRune)
			return nil, platform.Reason(platform.ErrInvalid, "verify_finding_basis_invalid")
		}
		if args.Verdict == "downgraded" {
			switch args.AdjustedSeverity {
			case "informational", "low", "medium", "high", "critical", "unknown":
			default:
				return nil, platform.Reason(platform.ErrInvalid, "verify_finding_adjusted_severity_invalid")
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
			return nil, platform.Reason(platform.ErrInvalid, "verify_finding_target_not_found")
		}
		if seenTargets[target.Record.FindingID] {
			return nil, platform.Reason(platform.ErrInvalid, "verify_finding_duplicate_target")
		}
		seenTargets[target.Record.FindingID] = true
		if len(args.CounterControlsChecked) > 16 {
			return nil, platform.Reason(platform.ErrInvalid, "verify_finding_counter_controls_too_many")
		}
		staged = append(staged, FindingVerification{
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
		})
	}
	r.Verifications = append(r.Verifications, staged...)
	return staged, nil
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
