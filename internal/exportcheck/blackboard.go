package exportcheck

import (
	"context"
	"database/sql"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

// ResearchBlackboard is a read-only projection of the task's shared working
// memory. It derives goals, Worker assignments, questions, checks, evidence,
// disagreements, active working set, and attack-surface coverage directly from
// the existing research run, r1_questions ledger, and 003b_graph.sql tables; it
// never writes a parallel copy of those facts.
type ResearchBlackboard struct {
	ContractVersion int                      `json:"contract_version"`
	Run             RunSummary               `json:"run"`
	Workers         []BlackboardWorker       `json:"workers"`
	Questions       []BlackboardQuestion     `json:"questions"`
	Evidence        []BlackboardEvidence     `json:"evidence,omitempty"`
	Disagreements   []BlackboardDisagreement `json:"disagreements,omitempty"`
	Unresolved      []BlackboardUnresolved   `json:"unresolved,omitempty"`
	WorkingSet      *BlackboardWorkingSet    `json:"working_set,omitempty"`
	SurfaceCoverage []SurfaceCoverageItem    `json:"surface_coverage,omitempty"`
	GraphSummary    *research.GraphSummary   `json:"graph_summary,omitempty"`
}

// BlackboardWorkingSet captures the current active research focus and active
// specialist claim lease without duplicating durable facts.
type BlackboardWorkingSet struct {
	ActiveFocus         string            `json:"active_focus,omitempty"`
	ActiveClaim         *BlackboardLease  `json:"active_claim,omitempty"`
	ActiveClaims        []BlackboardLease `json:"active_claims,omitempty"`
	OpenQuestions       []string          `json:"open_questions,omitempty"`
	ActiveDisagreements []string          `json:"active_disagreements,omitempty"`
	RecordedFindings    int               `json:"recorded_findings"`
	SharedNotes         []BlackboardNote  `json:"shared_notes,omitempty"`
}

// BlackboardLease represents the live specialist ownership claim for the
// active slice of work.
type BlackboardLease struct {
	Ordinal     int    `json:"ordinal,omitempty"`
	Depth       int    `json:"depth,omitempty"`
	SliceKey    string `json:"slice_key,omitempty"`
	Specialist  string `json:"specialist"`
	Status      string `json:"status"` // in_progress, verified, blocked
	QuestionKey string `json:"question_key,omitempty"`
	Scope       string `json:"scope,omitempty"`
}

// SurfaceCoverageItem projects one discovered asset (route, endpoint, file,
// directory, or document) together with its static/dynamic coverage and derived
// claim lease status ("unclaimed", "in_progress", "verified", "blocked").
type SurfaceCoverageItem struct {
	Key           string `json:"key"`
	SurfaceType   string `json:"surface_type"`
	Label         string `json:"label"`
	Status        string `json:"status"`
	StaticSeen    bool   `json:"static_seen"`
	DynamicTested bool   `json:"dynamic_tested"`
	ClaimedBy     string `json:"claimed_by,omitempty"`
	QuestionKey   string `json:"question_key,omitempty"`
	FindingID     int64  `json:"finding_id,omitempty"`
}

// ModelWorkingSetBrief is the bounded, token-capped shared blackboard working
// set recall delivered to SpecialistDelegationContract models in roundMessage.
type ModelWorkingSetBrief struct {
	ActiveFocus      string              `json:"active_focus,omitempty"`
	AssetCount       int                 `json:"asset_count"`
	ExplorationCount int                 `json:"exploration_count"`
	UncoveredCount   int                 `json:"uncovered_count"`
	ProbedCount      int                 `json:"probed_count,omitempty"`
	VerifiedCount    int                 `json:"verified_count"`
	Surface          []ModelSurfaceEntry `json:"surface,omitempty"`
	SharedNotes      []BlackboardNote    `json:"shared_notes,omitempty"`
}

type ModelSurfaceEntry struct {
	Key           string `json:"key"`
	Status        string `json:"status"`
	StaticSeen    bool   `json:"static_seen,omitempty"`
	DynamicTested bool   `json:"dynamic_tested,omitempty"`
	ClaimedBy     string `json:"claimed_by,omitempty"`
	QuestionKey   string `json:"question_key,omitempty"`
	FindingID     int64  `json:"finding_id,omitempty"`
}

type BlackboardWorker struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	State       string                 `json:"state"`
	Assignments []BlackboardAssignment `json:"assignments,omitempty"`
}

type BlackboardAssignment struct {
	State              string `json:"state"`
	QuestionKey        string `json:"question_key,omitempty"`
	Scope              string `json:"scope,omitempty"`
	Purpose            string `json:"purpose,omitempty"`
	Summary            string `json:"summary,omitempty"`
	Citations          []int  `json:"citations,omitempty"`
	ConversationID     int64  `json:"conversation_id,omitempty"`
	ResultInvocationID int64  `json:"result_invocation_id,omitempty"`
}

type BlackboardQuestion struct {
	Key       string            `json:"key"`
	Statement string            `json:"statement"`
	State     string            `json:"state"`
	RaisedBy  string            `json:"raised_by,omitempty"`
	Reason    string            `json:"reason,omitempty"`
	Checks    []BlackboardCheck `json:"checks"`
}

type BlackboardCheck struct {
	Check    string `json:"check"`
	Outcome  string `json:"outcome,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Basis    string `json:"basis,omitempty"`
	Worker   string `json:"worker,omitempty"`
	Pending  bool   `json:"pending,omitempty"`
}

type BlackboardEvidence struct {
	ObservationID int64  `json:"observation_id"`
	Control       string `json:"control"`
	Worker        string `json:"worker,omitempty"`
	Label         string `json:"label,omitempty"`
	Digest        string `json:"digest,omitempty"`
}

type BlackboardDisagreement struct {
	QuestionKey string            `json:"question_key"`
	Statement   string            `json:"statement"`
	State       string            `json:"state"`
	Checks      []BlackboardCheck `json:"checks"`
}

type BlackboardUnresolved struct {
	QuestionKey string   `json:"question_key"`
	Statement   string   `json:"statement"`
	State       string   `json:"state"`
	Pending     []string `json:"pending_checks,omitempty"`
	Reason      string   `json:"reason,omitempty"`
}

// ReadBlackboard returns the task's shared memory at one readable point. The
// caller's existing run ownership rules apply, just as they do for the review
// brief and run view.
func (s *Service) ReadBlackboard(ctx context.Context, project, id int64) (ResearchBlackboard, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ResearchBlackboard{}, err
	}
	defer tx.Rollback()
	r, err := readOwnedRun(ctx, tx, project, id)
	if err != nil {
		return ResearchBlackboard{}, err
	}
	if r.plan.resultProfile() == agentruntime.ResearchStep {
		r.ledger, err = loadLedger(ctx, tx, r.project, r.id)
		if err != nil {
			return ResearchBlackboard{}, err
		}
	}
	graphs, err := research.ReadProjectGraphsTx(ctx, tx, r.project, 200)
	if err != nil {
		return ResearchBlackboard{}, err
	}
	return buildBlackboardWithGraphs(r, &graphs), tx.Commit()
}

func (s *Service) projectGraphsFor(ctx context.Context, project int64) (*research.ProjectGraphs, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	graphs, err := research.ReadProjectGraphsTx(ctx, tx, project, 200)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &graphs, nil
}

func (r run) workerNames() (byInvocation map[int64]string, byOrdinal map[int]string) {
	byInvocation = map[int64]string{}
	byOrdinal = map[int]string{}
	for _, delegation := range r.Delegations {
		byOrdinal[delegation.Ordinal] = delegation.Specialist
	}
	for _, round := range r.Invocations {
		if round.Delegation > 0 {
			if name, ok := byOrdinal[round.Delegation]; ok {
				byInvocation[round.ID] = name
				continue
			}
		}
		byInvocation[round.ID] = "coordinator"
	}
	return byInvocation, byOrdinal
}

func buildBlackboard(r run) ResearchBlackboard {
	return buildBlackboardWithGraphs(r, r.graphs)
}

func buildBlackboardWithGraphs(r run, graphs *research.ProjectGraphs) ResearchBlackboard {
	byInvocation, byOrdinal := r.workerNames()
	out := ResearchBlackboard{
		ContractVersion: 1,
		Run:             r.summary(),
		Workers:         make([]BlackboardWorker, 0, len(r.plan.Specialists)),
		Questions:       make([]BlackboardQuestion, 0),
		Evidence:        make([]BlackboardEvidence, 0),
		Disagreements:   make([]BlackboardDisagreement, 0),
		Unresolved:      make([]BlackboardUnresolved, 0),
	}
	for _, specialist := range r.plan.Specialists {
		worker := BlackboardWorker{Name: specialist.Name, Description: specialist.Description, State: "idle"}
		for _, d := range r.Delegations {
			if d.Specialist != specialist.Name {
				continue
			}
			worker.Assignments = append(worker.Assignments, BlackboardAssignment{
				State: d.State, QuestionKey: d.QuestionKey, Scope: d.Scope, Purpose: d.Purpose,
				Summary: d.Summary, Citations: append([]int(nil), d.Citations...),
				ConversationID: d.ConversationID, ResultInvocationID: d.ResultInvocationID,
			})
			switch d.State {
			case "active":
				worker.State = "active"
			case "returned", "budget_exhausted", "failed", "cancelled":
				if worker.State != "active" {
					worker.State = d.State
				}
			}
		}
		out.Workers = append(out.Workers, worker)
	}
	for _, action := range r.Actions {
		if action.Observation == nil || action.Observation.ObservationID <= 0 {
			continue
		}
		worker := "coordinator"
		if action.Delegation > 0 {
			if name, ok := byOrdinal[action.Delegation]; ok {
				worker = name
			}
		}
		out.Evidence = append(out.Evidence, BlackboardEvidence{
			ObservationID: action.Observation.ObservationID, Control: action.Control, Worker: worker,
			Label: action.Observation.Label, Digest: action.Observation.SHA256,
		})
	}
	if r.ledger != nil {
		for _, q := range r.ledger.All() {
			item := BlackboardQuestion{
				Key: q.Key, Statement: q.Statement, State: string(q.State),
				RaisedBy: q.RaisedBy, Reason: q.Reason, Checks: make([]BlackboardCheck, 0, len(q.Checks)),
			}
			supports, contradicts := 0, 0
			pending := make([]string, 0)
			for _, check := range q.Checks {
				view := BlackboardCheck{
					Check: string(check.Kind), Outcome: string(check.Outcome), Evidence: check.Evidence,
					Basis: check.Basis, Pending: check.Evidence == "",
				}
				if check.Ref != nil {
					view.Worker = byInvocation[check.Ref.InvocationID]
				}
				if view.Pending {
					pending = append(pending, view.Check)
				} else {
					switch check.Outcome {
					case question.Supports:
						supports++
					case question.Contradicts:
						contradicts++
					}
				}
				item.Checks = append(item.Checks, view)
			}
			out.Questions = append(out.Questions, item)
			if supports > 0 && contradicts > 0 {
				checks := make([]BlackboardCheck, 0)
				for _, check := range item.Checks {
					if !check.Pending {
						checks = append(checks, check)
					}
				}
				out.Disagreements = append(out.Disagreements, BlackboardDisagreement{
					QuestionKey: q.Key, Statement: q.Statement, State: string(q.State), Checks: checks,
				})
			}
			if q.State == question.Open || q.State == question.Unresolved || q.State == question.Unanswerable {
				sort.Strings(pending)
				out.Unresolved = append(out.Unresolved, BlackboardUnresolved{
					QuestionKey: q.Key, Statement: q.Statement, State: string(q.State), Pending: pending, Reason: q.Reason,
				})
			}
		}
	}

	out.WorkingSet = buildWorkingSet(r, out)
	if graphs != nil {
		summary := graphs.Summary
		if summary.AssetNodes > 0 || summary.AssetEdges > 0 || summary.ExplorationNodes > 0 || summary.ExplorationEdges > 0 {
			out.GraphSummary = &summary
		}
		out.SurfaceCoverage = deriveSurfaceCoverage(r, graphs)
	}
	return out
}

func buildWorkingSet(r run, board ResearchBlackboard) *BlackboardWorkingSet {
	ws := &BlackboardWorkingSet{
		ActiveFocus:      r.BlackboardFocus,
		RecordedFindings: len(r.ModelFindings),
		SharedNotes:      recentBlackboardNotes(r.BlackboardNotes, maxBlackboardNotes),
	}
	if active := r.activeDelegations(); len(active) > 0 {
		for _, d := range active {
			lease := BlackboardLease{
				Ordinal: d.Ordinal, Depth: d.Depth, SliceKey: d.SliceKey,
				Specialist: d.Specialist, Status: "in_progress",
				QuestionKey: d.QuestionKey, Scope: d.Scope,
			}
			ws.ActiveClaims = append(ws.ActiveClaims, lease)
		}
		first := ws.ActiveClaims[0]
		ws.ActiveClaim = &first
		if ws.ActiveFocus == "" {
			if first.QuestionKey != "" {
				ws.ActiveFocus = first.QuestionKey
			} else if first.Scope != "" {
				ws.ActiveFocus = first.Scope
			}
		}
	}
	for _, u := range board.Unresolved {
		ws.OpenQuestions = append(ws.OpenQuestions, u.QuestionKey)
		if ws.ActiveFocus == "" {
			ws.ActiveFocus = u.QuestionKey
		}
	}
	for _, d := range board.Disagreements {
		ws.ActiveDisagreements = append(ws.ActiveDisagreements, d.QuestionKey)
	}
	if ws.ActiveFocus == "" && strings.TrimSpace(r.GoalLabel) != "" {
		ws.ActiveFocus = strings.TrimSpace(r.GoalLabel)
	}
	return ws
}

func surfaceTypeForAssetKey(key, kind string) string {
	switch {
	case strings.HasPrefix(key, "route:"):
		return "route"
	case strings.HasPrefix(key, "endpoint:"):
		return "endpoint"
	case strings.HasPrefix(key, "file:"):
		return "file"
	case strings.HasPrefix(key, "dir:"):
		return "dir"
	case strings.HasPrefix(key, "binary:"):
		return "binary"
	case strings.HasPrefix(key, "func:"):
		return "function"
	case strings.HasPrefix(key, "sink:"):
		return "sink"
	case strings.HasPrefix(key, "replay:"):
		return "replay"
	case kind == "document" || strings.HasPrefix(key, "doc:"):
		return "document"
	default:
		return kind
	}
}

func assetMatchNeedle(key string) string {
	needle := key
	if strings.HasPrefix(needle, "func:") || strings.HasPrefix(needle, "sink:") {
		// Format: func:<path>:<symbol> or sink:<path>:<symbol> -> match on symbol name.
		if idx := strings.LastIndexByte(needle, ':'); idx >= 0 && idx+1 < len(needle) {
			return strings.ToLower(strings.TrimSpace(needle[idx+1:]))
		}
	}
	if strings.HasPrefix(needle, "replay:") {
		// Format: replay:<path>:<state>:<exit>:<argv> -> match on CLI flag/arg or binary path.
		parts := strings.SplitN(needle, ":", 5)
		if len(parts) == 5 {
			argFields := strings.Fields(parts[4])
			if len(argFields) > 0 && len(argFields[0]) >= 4 {
				return strings.ToLower(argFields[0])
			}
			if strings.TrimSpace(parts[1]) != "" {
				return strings.ToLower(strings.TrimSpace(parts[1]))
			}
		}
	}
	for _, prefix := range []string{"route:", "endpoint:", "file:", "dir:", "doc:", "binary:"} {
		if strings.HasPrefix(needle, prefix) {
			needle = strings.TrimPrefix(needle, prefix)
			break
		}
	}
	for _, symPrefix := range []string{"add_action:", "register_rest_route:", "route:"} {
		if strings.HasPrefix(needle, symPrefix) {
			needle = strings.TrimPrefix(needle, symPrefix)
			break
		}
	}
	// Strip HTTP method prefix from "POST /wp-admin/admin-ajax.php?action=..."
	if sp := strings.IndexByte(needle, ' '); sp > 0 && sp < 8 {
		needle = strings.TrimSpace(needle[sp+1:])
	}
	// For query-routed AJAX/action endpoints (e.g. admin-ajax.php?action=foo),
	// match on the action slug so it links with wp_ajax_foo routes and questions.
	if idx := strings.Index(needle, "action="); idx >= 0 {
		slug := needle[idx+len("action="):]
		if amp := strings.IndexByte(slug, '&'); amp >= 0 {
			slug = slug[:amp]
		}
		if strings.TrimSpace(slug) != "" {
			needle = slug
		}
	}
	// Normalize wp_ajax_<name> to <name> so static route matches dynamic ?action=<name>
	needle = strings.TrimPrefix(needle, "wp_ajax_nopriv_")
	needle = strings.TrimPrefix(needle, "wp_ajax_")
	return strings.ToLower(strings.Trim(needle, "/"))
}

func deriveSurfaceCoverage(r run, graphs *research.ProjectGraphs) []SurfaceCoverageItem {
	if graphs == nil || len(graphs.AssetNodes) == 0 {
		return nil
	}
	findingByQuestion := map[string]int64{}
	for _, mf := range r.ModelFindings {
		findingByQuestion[mf.Assessment.QuestionKey] = mf.Record.FindingID
	}

	// Collect dynamic endpoint/replay needles so static routes & binary surfaces see dynamic hits.
	dynamicNeedles := make([]string, 0)
	for _, n := range graphs.AssetNodes {
		if strings.HasPrefix(n.Key, "endpoint:") || strings.HasPrefix(n.Key, "replay:") || strings.Contains(n.Label, "[dynamic:") {
			if nd := assetMatchNeedle(n.Key); len(nd) >= 4 {
				dynamicNeedles = append(dynamicNeedles, nd)
			}
			if strings.HasPrefix(n.Key, "replay:") {
				parts := strings.SplitN(n.Key, ":", 5)
				if len(parts) >= 2 && len(parts[1]) >= 4 {
					dynamicNeedles = append(dynamicNeedles, strings.ToLower(parts[1]))
				}
			}
		}
	}

	items := make([]SurfaceCoverageItem, 0, len(graphs.AssetNodes))
	for _, n := range graphs.AssetNodes {
		st := surfaceTypeForAssetKey(n.Key, n.Kind)
		needle := assetMatchNeedle(n.Key)
		item := SurfaceCoverageItem{
			Key:         n.Key,
			SurfaceType: st,
			Label:       n.Label,
			Status:      "unclaimed",
		}
		if st == "endpoint" || st == "replay" || strings.Contains(n.Label, "[dynamic:") {
			item.DynamicTested = true
		}
		if st == "route" || st == "file" || st == "dir" || st == "document" || st == "binary" || st == "function" || st == "sink" || strings.Contains(n.Label, "[static:") {
			item.StaticSeen = true
		}
		if !item.DynamicTested && len(needle) >= 4 {
			for _, dn := range dynamicNeedles {
				if strings.Contains(dn, needle) || strings.Contains(needle, dn) {
					item.DynamicTested = true
					break
				}
			}
		}

		// Match against questions & findings.
		if r.ledger != nil && len(needle) >= 4 {
			for _, q := range r.ledger.All() {
				if strings.Contains(strings.ToLower(q.Statement), needle) {
					item.QuestionKey = q.Key
					if fid, ok := findingByQuestion[q.Key]; ok {
						item.FindingID = fid
						item.Status = "verified"
					} else if q.State == question.Answered || q.State == question.Refuted {
						item.Status = "verified"
					}
					break
				}
			}
		}
		// An execution receipt / dynamic probe alone is NOT a verified judgment.
		// Only a settled question (answered/refuted) or persisted finding marks
		// a surface "verified"; dynamic-only observations stay "probed".
		if item.DynamicTested && item.Status == "unclaimed" {
			item.Status = "probed"
		}

		// Match against specialist delegation claim leases (most recent wins).
		for _, d := range r.Delegations {
			matches := (item.QuestionKey != "" && d.QuestionKey == item.QuestionKey) ||
				(len(needle) >= 4 && strings.Contains(strings.ToLower(d.Scope+" "+d.Purpose), needle))
			if !matches {
				continue
			}
			item.ClaimedBy = d.Specialist
			switch d.State {
			case "active":
				item.Status = "in_progress"
			case "returned":
				// A subsequent successful specialist pass clears a stale blocked status.
				if item.Status == "blocked" {
					if item.DynamicTested {
						item.Status = "probed"
					} else {
						item.Status = "unclaimed"
					}
				}
			case "failed", "budget_exhausted", "invalid_output":
				if item.Status != "verified" {
					item.Status = "blocked"
				}
			}
		}

		items = append(items, item)
	}
	return items
}

func isLowSignalCoreSurface(key string) bool {
	lower := strings.ToLower(key)
	for _, noise := range []string{
		"admin_head", "admin_notices", "admin_enqueue_scripts", "wp_head", "wp_footer",
		"wp_ajax_nopriv_heartbeat", "wp_ajax_heartbeat", "wp_ajax_check_plugin_dependencies",
		"wp_ajax_nopriv_generate-password", "themes/twenty", "doc:license.txt", "doc:readme.html",
		"file:wp-content/plugins/hello.php",
	} {
		if strings.Contains(lower, noise) {
			return true
		}
	}
	return false
}

func surfacePriority(item SurfaceCoverageItem) int {
	// Highest priority for model recall: active/probed endpoints and custom routes
	// first; demote low-signal framework boilerplate hooks so custom surfaces win.
	noisePenalty := 0
	if isLowSignalCoreSurface(item.Key) {
		noisePenalty = 50
	}
	typeScore := 4
	switch item.SurfaceType {
	case "endpoint":
		typeScore = 0
	case "route":
		typeScore = 1
	case "file":
		typeScore = 2
	case "dir":
		typeScore = 3
	}
	statusScore := 3
	switch item.Status {
	case "in_progress":
		statusScore = 0
	case "probed":
		statusScore = 1
	case "unclaimed":
		statusScore = 2
	case "blocked":
		statusScore = 3
	case "verified":
		statusScore = 4
	}
	return noisePenalty + statusScore*10 + typeScore
}

// buildModelWorkingSetBrief projects a compact, bounded working-set digest
// (max 16 surface entries + latest 8 shared notes) for multi-agent runs so
// Coordinator and Workers recall high-signal routes/endpoints, coverage, and
// explicit shared clues even after older source queries fold to metadata.
func buildModelWorkingSetBrief(r run, graphs *research.ProjectGraphs) *ModelWorkingSetBrief {
	if r.plan.DelegationContract != SpecialistDelegationContract {
		return nil
	}
	notes := recentBlackboardNotes(r.BlackboardNotes, maxBlackboardModelNotes)
	hasGraph := graphs != nil && len(graphs.AssetNodes) > 0
	if !hasGraph && r.BlackboardFocus == "" && len(notes) == 0 {
		return nil
	}
	var coverage []SurfaceCoverageItem
	if hasGraph {
		coverage = deriveSurfaceCoverage(r, graphs)
	}
	uncovered, probed, verified := 0, 0, 0
	for _, c := range coverage {
		switch c.Status {
		case "verified":
			verified++
		case "probed":
			probed++
			uncovered++
		case "unclaimed", "in_progress", "blocked":
			uncovered++
		}
	}
	ranked := append([]SurfaceCoverageItem(nil), coverage...)
	sort.SliceStable(ranked, func(i, j int) bool {
		pi, pj := surfacePriority(ranked[i]), surfacePriority(ranked[j])
		if pi != pj {
			return pi < pj
		}
		return ranked[i].Key < ranked[j].Key
	})
	if len(ranked) > 16 {
		ranked = ranked[:16]
	}
	surface := make([]ModelSurfaceEntry, 0, len(ranked))
	for _, c := range ranked {
		surface = append(surface, ModelSurfaceEntry{
			Key:           c.Key,
			Status:        c.Status,
			StaticSeen:    c.StaticSeen,
			DynamicTested: c.DynamicTested,
			ClaimedBy:     c.ClaimedBy,
			QuestionKey:   c.QuestionKey,
			FindingID:     c.FindingID,
		})
	}
	activeFocus := r.BlackboardFocus
	if activeFocus == "" {
		if d := r.activeDelegation(); d != nil {
			if d.QuestionKey != "" {
				activeFocus = d.QuestionKey
			} else {
				activeFocus = d.Specialist
			}
		}
	}
	assetCount, explorationCount := 0, 0
	if graphs != nil {
		assetCount = graphs.Summary.AssetNodes
		explorationCount = graphs.Summary.ExplorationNodes
	}
	return &ModelWorkingSetBrief{
		ActiveFocus:      activeFocus,
		AssetCount:       assetCount,
		ExplorationCount: explorationCount,
		UncoveredCount:   uncovered,
		ProbedCount:      probed,
		VerifiedCount:    verified,
		Surface:          surface,
		SharedNotes:      notes,
	}
}
