package exportcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

const RedTeamReportContract = "aegis-redteam-report@1"

// RedTeamReport is the structured + Markdown deliverable for AEGIS Phase 4
// red-team research, specialized audit, and comprehensive assessment runs.
type RedTeamReport struct {
	Contract        string                   `json:"contract"`
	RunID           int64                    `json:"run_id"`
	ProjectID       int64                    `json:"project_id"`
	State           string                   `json:"state"`
	Reason          string                   `json:"reason,omitempty"`
	Goal            string                   `json:"goal"`
	Mission         *MissionProfile          `json:"mission,omitempty"`
	StatusSemantics RedTeamStatusSemantics   `json:"status_semantics"`
	Observability   *RedTeamObservability    `json:"observability,omitempty"`
	Summary         RedTeamExecutiveSummary  `json:"executive_summary"`
	AttackSurface   RedTeamSurfaceSummary    `json:"attack_surface"`
	Findings        []RedTeamFindingEntry    `json:"findings"`
	KnownUnknowns   []string                 `json:"known_unknowns"`
	ReportMarkdown  string                   `json:"report_markdown"`
}

// RedTeamStatusSemantics separates execution state, evidence completeness,
// deliverable completeness, automated model verification, and formal human
// signoff into independent status lines (INV-07 / A03 / B03).
type RedTeamStatusSemantics struct {
	RunState          string `json:"run_state"`
	StopReason        string `json:"stop_reason,omitempty"`
	EvidenceStatus    string `json:"evidence_status"`
	DeliveryStatus    string `json:"delivery_status"`
	ModelVerification string `json:"model_verification_status"`
	FormalSignoff     string `json:"formal_signoff_status"`
}

// RedTeamObservability summarizes provider-ledger token usage, KV cache hit
// rates, cold-start miss share, and compaction epoch directly from persisted
// provider receipts. Unknown or missing usage is counted explicitly and never
// coerced to zero.
type RedTeamObservability struct {
	ReportedCalls           int      `json:"reported_calls"`
	MissingUsageCalls       int      `json:"missing_usage_calls"`
	InvalidUsageCalls       int      `json:"invalid_usage_calls"`
	TotalInputTokens        *int64   `json:"total_input_tokens,omitempty"`
	CacheHitInputTokens     *int64   `json:"cache_hit_input_tokens,omitempty"`
	UncachedInputTokens     *int64   `json:"uncached_input_tokens,omitempty"`
	CacheHitRatePct         *float64 `json:"cache_hit_rate_pct,omitempty"`
	TotalOutputTokens       *int64   `json:"total_output_tokens,omitempty"`
	ReasoningTokens         *int64   `json:"reasoning_tokens,omitempty"`
	ColdStartCalls          int      `json:"cold_start_calls"`
	ColdStartInputTokens    *int64   `json:"cold_start_input_tokens,omitempty"`
	ColdStartCacheHitTokens *int64   `json:"cold_start_cache_hit_tokens,omitempty"`
	ColdStartMissSharePct   *float64 `json:"cold_start_miss_share_pct,omitempty"`
	CompactionEpoch         int      `json:"compaction_epoch"`
}

type RedTeamExecutiveSummary struct {
	TotalFindings      int `json:"total_findings"`
	ConfirmedFindings  int `json:"confirmed_findings"`
	DowngradedFindings int `json:"downgraded_findings"`
	RefutedFindings    int `json:"refuted_findings"`
	UnverifiedFindings int `json:"unverified_findings"`
	SettledQuestions   int `json:"settled_questions"`
	OpenQuestions      int `json:"open_questions"`
	Disagreements      int `json:"disagreements"`
	ModelCalls         int `json:"model_calls"`
	ToolExecutions     int `json:"tool_executions"`
	CompactionEpoch    int `json:"compaction_epoch"`
}

type RedTeamSurfaceSummary struct {
	AssetNodes        int            `json:"asset_nodes"`
	AssetEdges        int            `json:"asset_edges"`
	ExplorationNodes  int            `json:"exploration_nodes"`
	ExplorationEdges  int            `json:"exploration_edges"`
	StatusCounts      map[string]int `json:"status_counts"`
	UncoveredSurfaces []string       `json:"uncovered_surfaces,omitempty"`
}

type RedTeamFindingEntry struct {
	FindingID          int64    `json:"finding_id"`
	QuestionKey        string   `json:"question_key"`
	Title              string   `json:"title"`
	OriginalSeverity   string   `json:"original_severity"`
	EffectiveSeverity  string   `json:"effective_severity"`
	VerificationStatus string   `json:"verification_status"`
	VerifierSpecialist string   `json:"verifier_specialist,omitempty"`
	VerifierBasis      string   `json:"verifier_basis,omitempty"`
	CounterControls    []string `json:"counter_controls_checked,omitempty"`
	Impact             string   `json:"impact"`
	Conditions         []string `json:"conditions"`
	Reproduction       []string `json:"reproduction"`
	Remediation        string   `json:"remediation"`
	EvidenceSHA256     []string `json:"evidence_sha256"`
}

// ReadRedTeamReport assembles an authorized structured Red-Team Assessment
// Report combining persisted findings, independent verifier verdicts, dual
// graph attack-surface coverage, explicit known unknowns, four independent
// status lines, and SQL-ledger provider observability.
func (s *Service) ReadRedTeamReport(ctx context.Context, project, id int64) (RedTeamReport, error) {
	board, err := s.ReadBlackboard(ctx, project, id)
	if err != nil {
		return RedTeamReport{}, err
	}
	r, err := s.loadRunForRead(ctx, project, id)
	if err != nil {
		return RedTeamReport{}, err
	}
	// Hydrate persisted invocation receipts through the single authoritative
	// Service.Read projection when authorized for this actor.
	if view, readErr := s.Read(ctx, project, id); readErr == nil && len(view.Invocations) == len(r.Invocations) {
		r.Invocations = view.Invocations
	}
	return BuildRedTeamReport(r, board), nil
}

func (s *Service) loadRunForRead(ctx context.Context, project, id int64) (run, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return run{}, err
	}
	defer tx.Rollback()
	r, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+fields+" FROM export_check_runs WHERE project_id=$1 AND id=$2", project, id))
	if err != nil {
		return run{}, err
	}
	return r, nil
}

func roundPct(num, den int64) *float64 {
	if den <= 0 {
		return nil
	}
	v := math.Round(float64(num)*10000.0/float64(den)) / 100.0
	return &v
}

func addOptInt64(dst **int64, val *int64) {
	if val == nil {
		return
	}
	if *dst == nil {
		*dst = new(int64)
	}
	**dst += *val
}

func buildRedTeamObservability(r run) *RedTeamObservability {
	if len(r.Invocations) == 0 {
		return nil
	}
	obs := &RedTeamObservability{CompactionEpoch: r.CompactionEpoch}
	seenConv := make(map[int64]bool)
	var totalUncached int64
	var hasTotalUncached bool
	var coldUncached int64
	var hasColdUncached bool

	for _, round := range r.Invocations {
		convID := round.conversation(r.ConversationID)
		isCold := false
		if convID > 0 && !seenConv[convID] {
			seenConv[convID] = true
			isCold = true
			obs.ColdStartCalls++
		}
		if len(round.Receipt) == 0 || string(round.Receipt) == "null" {
			obs.MissingUsageCalls++
			continue
		}
		var receipt agentruntime.CloudReceipt
		if json.Unmarshal(round.Receipt, &receipt) != nil {
			obs.InvalidUsageCalls++
			continue
		}
		switch receipt.UsageState {
		case "reported":
			if receipt.Usage == nil || (receipt.Usage.Input == nil && receipt.Usage.Output == nil) {
				obs.InvalidUsageCalls++
				continue
			}
			obs.ReportedCalls++
			u := receipt.Usage
			addOptInt64(&obs.TotalInputTokens, u.Input)
			addOptInt64(&obs.CacheHitInputTokens, u.CacheHit)
			addOptInt64(&obs.UncachedInputTokens, u.Uncached)
			addOptInt64(&obs.TotalOutputTokens, u.Output)
			addOptInt64(&obs.ReasoningTokens, u.Reasoning)
			var roundUncached *int64
			if u.Uncached != nil {
				v := *u.Uncached
				roundUncached = &v
			} else if u.Input != nil && u.CacheHit != nil && *u.Input >= *u.CacheHit {
				v := *u.Input - *u.CacheHit
				roundUncached = &v
			}
			if roundUncached != nil {
				totalUncached += *roundUncached
				hasTotalUncached = true
			}
			if isCold {
				addOptInt64(&obs.ColdStartInputTokens, u.Input)
				addOptInt64(&obs.ColdStartCacheHitTokens, u.CacheHit)
				if roundUncached != nil {
					coldUncached += *roundUncached
					hasColdUncached = true
				}
			}
		case "", "missing":
			obs.MissingUsageCalls++
		default:
			obs.InvalidUsageCalls++
		}
	}
	if obs.TotalInputTokens != nil && obs.CacheHitInputTokens != nil && *obs.TotalInputTokens > 0 {
		obs.CacheHitRatePct = roundPct(*obs.CacheHitInputTokens, *obs.TotalInputTokens)
	}
	if hasTotalUncached && hasColdUncached && totalUncached > 0 {
		obs.ColdStartMissSharePct = roundPct(coldUncached, totalUncached)
	}
	return obs
}

func isActiveRunState(state string) bool {
	switch state {
	case "created", "queued", "running", "awaiting_model", "pending_work":
		return true
	default:
		return false
	}
}

func deriveRedTeamStatusSemantics(r run, rep RedTeamReport) RedTeamStatusSemantics {
	sem := RedTeamStatusSemantics{
		RunState:   rep.State,
		StopReason: rep.Reason,
	}

	// 1. Evidence status (0-finding reports NEVER emit "complete").
	if len(rep.Findings) == 0 {
		if rep.State == "finished" {
			sem.EvidenceStatus = "none_recorded"
		} else {
			sem.EvidenceStatus = "unknown"
		}
	} else {
		allWithSHA := true
		for _, f := range rep.Findings {
			if len(f.EvidenceSHA256) == 0 {
				allWithSHA = false
				break
			}
		}
		if allWithSHA {
			sem.EvidenceStatus = "complete"
		} else {
			sem.EvidenceStatus = "partial"
		}
	}

	// 2. Automated model verification status (independent from formal human signoff).
	if len(rep.Findings) == 0 {
		sem.ModelVerification = "not_applicable"
	} else if rep.Summary.UnverifiedFindings == 0 {
		sem.ModelVerification = "verified"
	} else if rep.Summary.ConfirmedFindings+rep.Summary.DowngradedFindings+rep.Summary.RefutedFindings > 0 {
		sem.ModelVerification = "partial"
	} else {
		sem.ModelVerification = "unverified"
	}

	// 3. Formal human signoff status (automated Verifier NEVER grants formal signoff).
	if len(rep.Findings) == 0 {
		sem.FormalSignoff = "not_applicable"
	} else {
		sem.FormalSignoff = "pending_human_review"
	}

	// 4. Deliverable completeness status (preserves partial findings on blocked/interrupted runs).
	switch {
	case isActiveRunState(rep.State):
		sem.DeliveryStatus = "in_progress"
	case rep.State == "finished":
		mandatoryPending := missionRequireVerifier(r.plan) && rep.Summary.UnverifiedFindings > 0
		if !mandatoryPending && rep.Summary.OpenQuestions == 0 {
			sem.DeliveryStatus = "complete"
		} else if len(rep.Findings) > 0 {
			sem.DeliveryStatus = "partial_with_findings"
		} else {
			sem.DeliveryStatus = "partial_no_findings"
		}
	default:
		if len(rep.Findings) > 0 {
			sem.DeliveryStatus = "partial_with_findings"
		} else {
			sem.DeliveryStatus = "partial_no_findings"
		}
	}
	return sem
}

// BuildRedTeamReport is a pure deterministic builder so unit tests and the HTTP
// endpoint produce identical structured and Markdown deliverables.
func BuildRedTeamReport(r run, board ResearchBlackboard) RedTeamReport {
	rep := RedTeamReport{
		Contract:  RedTeamReportContract,
		RunID:     r.id,
		ProjectID: r.project,
		State:     r.state,
		Reason:    r.Reason,
		Goal:      r.GoalLabel,
		Mission:   r.plan.Mission,
		Summary: RedTeamExecutiveSummary{
			Disagreements:   len(board.Disagreements),
			ModelCalls:      len(r.Invocations),
			ToolExecutions:  len(r.Actions),
			CompactionEpoch: r.CompactionEpoch,
		},
		AttackSurface: RedTeamSurfaceSummary{
			StatusCounts: map[string]int{},
		},
		Findings:      []RedTeamFindingEntry{},
		KnownUnknowns: []string{},
	}
	if board.GraphSummary != nil {
		rep.AttackSurface.AssetNodes = board.GraphSummary.AssetNodes
		rep.AttackSurface.AssetEdges = board.GraphSummary.AssetEdges
		rep.AttackSurface.ExplorationNodes = board.GraphSummary.ExplorationNodes
		rep.AttackSurface.ExplorationEdges = board.GraphSummary.ExplorationEdges
	}

	for _, q := range board.Questions {
		if q.State == "open" {
			rep.Summary.OpenQuestions++
			rep.KnownUnknowns = append(rep.KnownUnknowns, fmt.Sprintf("Unsettled question %s: %s", q.Key, q.Statement))
		} else {
			rep.Summary.SettledQuestions++
		}
	}
	for _, sc := range board.SurfaceCoverage {
		rep.AttackSurface.StatusCounts[sc.Status]++
		if sc.Status == "unclaimed" || sc.Status == "blocked" {
			if len(rep.AttackSurface.UncoveredSurfaces) < 24 {
				rep.AttackSurface.UncoveredSurfaces = append(rep.AttackSurface.UncoveredSurfaces, fmt.Sprintf("%s (%s)", sc.Key, sc.Status))
			}
		}
	}
	if len(rep.AttackSurface.UncoveredSurfaces) > 0 {
		rep.KnownUnknowns = append(rep.KnownUnknowns, fmt.Sprintf("%d discovered attack-surface nodes remain unclaimed or blocked.", len(rep.AttackSurface.UncoveredSurfaces)))
	}

	for _, mf := range r.ModelFindings {
		rep.Summary.TotalFindings++
		entry := RedTeamFindingEntry{
			FindingID:          mf.Record.FindingID,
			QuestionKey:        mf.Assessment.QuestionKey,
			Title:              mf.Assessment.Title,
			OriginalSeverity:   mf.Assessment.Severity,
			EffectiveSeverity:  mf.Assessment.Severity,
			VerificationStatus: "unverified",
			Impact:             mf.Assessment.Impact,
			Conditions:         mf.Assessment.Conditions,
			Reproduction:       mf.Assessment.Reproduction,
			Remediation:        mf.Assessment.Remediation,
		}
		for _, ev := range mf.Evidence {
			if ev.SHA256 != "" {
				entry.EvidenceSHA256 = append(entry.EvidenceSHA256, fmt.Sprintf("%s:%d@v%d:%s", ev.Kind, ev.ID, ev.Version, ev.SHA256[:min(16, len(ev.SHA256))]))
			}
		}
		if v := r.latestVerificationFor(mf.Record.FindingID, mf.Assessment.QuestionKey); v != nil {
			entry.VerificationStatus = v.Verdict
			entry.VerifierSpecialist = v.VerifierSpecialist
			entry.VerifierBasis = v.Basis
			entry.CounterControls = v.CounterControlsChecked
			if v.AdjustedSeverity != "" {
				entry.EffectiveSeverity = v.AdjustedSeverity
			}
			switch v.Verdict {
			case "confirmed":
				rep.Summary.ConfirmedFindings++
			case "downgraded":
				rep.Summary.DowngradedFindings++
			case "refuted":
				rep.Summary.RefutedFindings++
			default:
				rep.Summary.UnverifiedFindings++
			}
		} else {
			rep.Summary.UnverifiedFindings++
			if missionRequireVerifier(r.plan) {
				rep.KnownUnknowns = append(rep.KnownUnknowns, fmt.Sprintf("Finding #%d (%s) has not yet completed mandatory independent verification.", mf.Record.FindingID, mf.Assessment.Title))
			}
		}
		rep.Findings = append(rep.Findings, entry)
	}

	rep.StatusSemantics = deriveRedTeamStatusSemantics(r, rep)
	rep.Observability = buildRedTeamObservability(r)
	rep.ReportMarkdown = renderRedTeamReportMarkdown(rep)
	return rep
}

func mdInline(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func renderRedTeamReportMarkdown(rep RedTeamReport) string {
	var b strings.Builder
	b.WriteString("# AEGIS Red-Team Assessment Report\n\n")
	fmt.Fprintf(&b, "- **Run**: #%d (Project #%d) | **State**: `%s`", rep.RunID, rep.ProjectID, rep.State)
	if rep.Reason != "" {
		fmt.Fprintf(&b, " (`%s`)", rep.Reason)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "- **Status Semantics**: run=`%s`, evidence=`%s`, delivery=`%s`, model_verification=`%s`, formal_signoff=`%s`\n",
		rep.StatusSemantics.RunState, rep.StatusSemantics.EvidenceStatus, rep.StatusSemantics.DeliveryStatus,
		rep.StatusSemantics.ModelVerification, rep.StatusSemantics.FormalSignoff)
	if rep.Mission != nil {
		fmt.Fprintf(&b, "- **Mission Mode**: `%s`", rep.Mission.Mode)
		if rep.Mission.Specialty != "" {
			fmt.Fprintf(&b, " | **Specialty**: `%s`", rep.Mission.Specialty)
		}
		fmt.Fprintf(&b, " | **Independent Verifier Required**: `%t`\n", rep.Mission.RequireVerifier)
	}
	fmt.Fprintf(&b, "- **Objective**: %s\n\n", mdInline(rep.Goal))

	b.WriteString("## 1. Executive Summary\n\n")
	fmt.Fprintf(&b, "- Findings: **%d total** (`%d confirmed`, `%d downgraded`, `%d refuted`, `%d unverified`)\n",
		rep.Summary.TotalFindings, rep.Summary.ConfirmedFindings, rep.Summary.DowngradedFindings,
		rep.Summary.RefutedFindings, rep.Summary.UnverifiedFindings)
	fmt.Fprintf(&b, "- Questions: `%d settled`, `%d open`, `%d disagreements`\n",
		rep.Summary.SettledQuestions, rep.Summary.OpenQuestions, rep.Summary.Disagreements)
	fmt.Fprintf(&b, "- Execution: `%d model calls`, `%d tool executions`, `%d compaction epochs`\n",
		rep.Summary.ModelCalls, rep.Summary.ToolExecutions, rep.Summary.CompactionEpoch)
	if obs := rep.Observability; obs != nil {
		var parts []string
		parts = append(parts, fmt.Sprintf("reported=%d, missing_usage=%d", obs.ReportedCalls, obs.MissingUsageCalls))
		if obs.CacheHitRatePct != nil {
			parts = append(parts, fmt.Sprintf("cache_hit=%.2f%%", *obs.CacheHitRatePct))
		}
		if obs.ColdStartMissSharePct != nil {
			parts = append(parts, fmt.Sprintf("cold_start_miss_share=%.2f%% (%d cold starts)", *obs.ColdStartMissSharePct, obs.ColdStartCalls))
		}
		if obs.ReasoningTokens != nil {
			parts = append(parts, fmt.Sprintf("reasoning_tokens=%d", *obs.ReasoningTokens))
		}
		fmt.Fprintf(&b, "- Provider Observability: `%s`\n", strings.Join(parts, "; "))
	}
	b.WriteString("\n")

	b.WriteString("## 2. Attack-Surface Coverage\n\n")
	fmt.Fprintf(&b, "- Asset Graph: `%d nodes`, `%d edges` | Exploration Graph: `%d nodes`, `%d edges`\n",
		rep.AttackSurface.AssetNodes, rep.AttackSurface.AssetEdges,
		rep.AttackSurface.ExplorationNodes, rep.AttackSurface.ExplorationEdges)
	if len(rep.AttackSurface.StatusCounts) > 0 {
		fmt.Fprintf(&b, "- Coverage Breakdown: verified=%d, probed=%d, claimed=%d, blocked=%d, unclaimed=%d\n\n",
			rep.AttackSurface.StatusCounts["verified"], rep.AttackSurface.StatusCounts["probed"],
			rep.AttackSurface.StatusCounts["claimed"], rep.AttackSurface.StatusCounts["blocked"],
			rep.AttackSurface.StatusCounts["unclaimed"])
	}

	b.WriteString("## 3. Security Findings & Independent Verification\n\n")
	if len(rep.Findings) == 0 {
		b.WriteString("No candidate security findings were recorded.\n\n")
	}
	for _, f := range rep.Findings {
		fmt.Fprintf(&b, "### Finding #%d: %s\n\n", f.FindingID, mdInline(f.Title))
		fmt.Fprintf(&b, "- **Severity**: `%s` (original: `%s`) | **Verifier Verdict**: `%s`\n", f.EffectiveSeverity, f.OriginalSeverity, f.VerificationStatus)
		if f.VerifierSpecialist != "" {
			fmt.Fprintf(&b, "- **Independent Verifier (`%s`)**: %s\n", mdInline(f.VerifierSpecialist), mdInline(f.VerifierBasis))
		}
		if len(f.CounterControls) > 0 {
			fmt.Fprintf(&b, "- **Counter-Controls Checked**: %s\n", strings.Join(f.CounterControls, "; "))
		}
		fmt.Fprintf(&b, "- **Impact**: %s\n", mdInline(f.Impact))
		fmt.Fprintf(&b, "- **Remediation**: %s\n", mdInline(f.Remediation))
		if len(f.EvidenceSHA256) > 0 {
			fmt.Fprintf(&b, "- **SHA-256 Evidence Chain**: `%s`\n", strings.Join(f.EvidenceSHA256, "`, `"))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 4. Known Unknowns & Coverage Gaps\n\n")
	if len(rep.KnownUnknowns) == 0 {
		b.WriteString("No open questions or uncovered surfaces recorded.\n")
	} else {
		for _, gap := range rep.KnownUnknowns {
			fmt.Fprintf(&b, "- %s\n", mdInline(gap))
		}
	}
	return b.String()
}
