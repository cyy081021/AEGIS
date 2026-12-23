package exportcheck

import (
	"context"
	"fmt"
	"strings"
)

const RedTeamReportContract = "aegis-redteam-report@1"

// RedTeamReport is the structured + Markdown deliverable for AEGIS Phase 4
// red-team research, specialized audit, and comprehensive assessment runs.
type RedTeamReport struct {
	Contract          string                    `json:"contract"`
	RunID             int64                     `json:"run_id"`
	ProjectID         int64                     `json:"project_id"`
	State             string                    `json:"state"`
	Reason            string                    `json:"reason,omitempty"`
	Goal              string                    `json:"goal"`
	Mission           *MissionProfile           `json:"mission,omitempty"`
	Summary           RedTeamExecutiveSummary   `json:"executive_summary"`
	AttackSurface     RedTeamSurfaceSummary     `json:"attack_surface"`
	Findings          []RedTeamFindingEntry     `json:"findings"`
	KnownUnknowns     []string                  `json:"known_unknowns"`
	ReportMarkdown    string                    `json:"report_markdown"`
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
	FindingID           int64                `json:"finding_id"`
	QuestionKey         string               `json:"question_key"`
	Title               string               `json:"title"`
	OriginalSeverity    string               `json:"original_severity"`
	EffectiveSeverity   string               `json:"effective_severity"`
	VerificationStatus  string               `json:"verification_status"`
	VerifierSpecialist  string               `json:"verifier_specialist,omitempty"`
	VerifierBasis       string               `json:"verifier_basis,omitempty"`
	CounterControls     []string             `json:"counter_controls_checked,omitempty"`
	Impact              string               `json:"impact"`
	Conditions          []string             `json:"conditions"`
	Reproduction        []string             `json:"reproduction"`
	Remediation         string               `json:"remediation"`
	EvidenceSHA256      []string             `json:"evidence_sha256"`
}

// ReadRedTeamReport assembles an authorized structured Red-Team Assessment
// Report combining persisted findings, independent verifier verdicts, dual
// graph attack-surface coverage, and explicit known unknowns.
func (s *Service) ReadRedTeamReport(ctx context.Context, project, id int64) (RedTeamReport, error) {
	board, err := s.ReadBlackboard(ctx, project, id)
	if err != nil {
		return RedTeamReport{}, err
	}
	r, err := s.loadRunForRead(ctx, project, id)
	if err != nil {
		return RedTeamReport{}, err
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
	fmt.Fprintf(&b, "- Execution: `%d model calls`, `%d tool executions`, `%d compaction epochs`\n\n",
		rep.Summary.ModelCalls, rep.Summary.ToolExecutions, rep.Summary.CompactionEpoch)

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
