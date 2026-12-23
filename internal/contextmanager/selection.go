package contextmanager

import (
	"slices"
	"sort"
	"strings"
)

// AudienceRole describes the default information preference of the recipient.
// Roles never grant or revoke read permissions and never permanently ban a
// recipient from requesting an original source.
type AudienceRole string

const (
	RoleCoordinator   AudienceRole = "coordinator"
	RoleStaticWorker  AudienceRole = "static_worker"
	RoleDynamicWorker AudienceRole = "dynamic_worker"
	RoleDocsWorker    AudienceRole = "docs_worker"
	RoleDocumentChat  AudienceRole = "document_chat"
	RoleReviewer      AudienceRole = "reviewer"
)

const (
	RepFull     = "original_excerpt"
	RepSummary  = "summary"
	RepMetadata = "metadata"
	RepOmit     = "omit"
)

const (
	BudgetBasisExactTokens          = "exact_tokens"
	BudgetBasisProfileBytesFallback = "profile_bytes_fallback"
)

// TaskFocus captures the active task's explicit needs, references, and
// protected contradictions independently of the recipient's default role bias.
type TaskFocus struct {
	TaskID                string
	Goal                  string
	FocusTokens           []string
	ExplicitRequestKeys   []string
	ActiveDisagreementIDs []string
}

// SelectionCandidate is one already-authorized source or history unit eligible
// for inclusion in this turn's working context.
type SelectionCandidate struct {
	Key            string
	Kind           string // material, artifact, execution_output, observation, summary, directory
	Category       string // objective, static_source, dynamic_output, observation, delegation_summary, history_item, directory
	Version        int64
	Digest         string
	FullCost       int
	SummaryCost    int
	MetadataCost   int
	Sequence       int
	LinkedTasks    []string
	Tags           []string
	Required       bool
	RequiredReason string
	AllowOmit      bool
}

// SelectionBudget governs watermark-driven deterministic contraction. It works
// with exact token counts when available and falls back explicitly to profile
// byte limits for cloud deployments without a local tokenizer.
type SelectionBudget struct {
	BudgetBasis       string
	Available         int
	FixedOverhead     int
	HighWatermarkPct  int
	LowWatermarkPct   int
	MaxFullByCategory map[string]int
	MaxDirectoryCost  int
}

type SelectionRequest struct {
	Role       AudienceRole
	Focus      TaskFocus
	Budget     SelectionBudget
	Candidates []SelectionCandidate
}

type SelectedItem struct {
	Key            string
	Kind           string
	Category       string
	Version        int64
	Digest         string
	Representation string
	Tier           string
	Cost           int
	Reason         string
}

// SelectionPlan is the deterministic, inspectable result of SelectContext.
// DroppedFullCost records lossy selection reduction and is never reported as
// lossless representation compression.
type SelectionPlan struct {
	Role                  AudienceRole
	BudgetBasis           string
	AvailableBudget       int
	HighWatermark         int
	LowWatermark          int
	FixedOverhead         int
	RequiredCost          int
	TotalCost             int
	DirectoryCost         int
	RequiredExceedsBudget bool
	MissingRequired       []string
	TriggeredShrinkage    bool
	Items                 []SelectedItem
	ByKey                 map[string]SelectedItem
	FullCount             int
	SummaryCount          int
	MetadataCount         int
	OmittedCount          int
	DroppedFullCost       int
}

func defaultRoleCategoryCaps(role AudienceRole) map[string]int {
	switch role {
	case RoleCoordinator:
		return map[string]int{
			"static_source":  2,
			"dynamic_output": 3,
			"history_item":   4,
		}
	case RoleStaticWorker:
		return map[string]int{
			"static_source":  10,
			"dynamic_output": 2,
			"history_item":   4,
		}
	case RoleDynamicWorker:
		return map[string]int{
			"static_source":  2,
			"dynamic_output": 8,
			"history_item":   4,
		}
	case RoleDocsWorker:
		return map[string]int{
			"static_source":  8,
			"dynamic_output": 1,
			"history_item":   4,
		}
	case RoleReviewer:
		return map[string]int{
			"static_source":  6,
			"dynamic_output": 6,
			"history_item":   4,
		}
	default: // RoleDocumentChat or unspecified
		return map[string]int{
			"static_source":  6,
			"dynamic_output": 4,
			"history_item":   6,
		}
	}
}

func rolePrefersCategory(role AudienceRole, category string) bool {
	switch role {
	case RoleCoordinator:
		return category == "objective" || category == "observation" || category == "delegation_summary"
	case RoleStaticWorker:
		return category == "objective" || category == "static_source" || category == "observation"
	case RoleDynamicWorker:
		return category == "objective" || category == "dynamic_output" || category == "observation"
	case RoleDocsWorker:
		return category == "objective" || category == "static_source" || category == "directory"
	case RoleReviewer:
		return category == "objective" || category == "observation" || category == "static_source" || category == "dynamic_output"
	default:
		return category == "objective" || category == "static_source" || category == "observation"
	}
}

func matchesTaskFocus(c SelectionCandidate, focus TaskFocus) (bool, string) {
	if focus.TaskID != "" && slices.Contains(c.LinkedTasks, focus.TaskID) {
		return true, "linked_to_active_task"
	}
	if len(focus.FocusTokens) == 0 || len(c.Tags) == 0 {
		return false, ""
	}
	for _, rawTok := range focus.FocusTokens {
		tok := strings.ToLower(strings.TrimSpace(rawTok))
		if len(tok) < 3 {
			continue
		}
		for _, rawTag := range c.Tags {
			tag := strings.ToLower(strings.TrimSpace(rawTag))
			if tag != "" && (strings.Contains(tag, tok) || strings.Contains(tok, tag)) {
				return true, "matched_task_focus:" + tok
			}
		}
	}
	return false, ""
}

// SelectContext chooses each authorized candidate's representation according to
// explicit requirements, active task focus, recipient role preference, and the
// active budget watermarks. Required items are never silently downgraded.
func SelectContext(req SelectionRequest) SelectionPlan {
	basis := req.Budget.BudgetBasis
	if basis == "" {
		basis = BudgetBasisProfileBytesFallback
	}
	highPct := req.Budget.HighWatermarkPct
	if highPct <= 0 || highPct > 100 {
		highPct = 85
	}
	lowPct := req.Budget.LowWatermarkPct
	if lowPct <= 0 || lowPct >= highPct {
		lowPct = 65
	}
	avail := max(0, req.Budget.Available)
	highMark := (avail * highPct) / 100
	lowMark := (avail * lowPct) / 100
	if avail > 0 && highMark == 0 {
		highMark = avail
	}

	caps := defaultRoleCategoryCaps(req.Role)
	for cat, v := range req.Budget.MaxFullByCategory {
		caps[cat] = v
	}

	explicit := make(map[string]bool, len(req.Focus.ExplicitRequestKeys))
	for _, k := range req.Focus.ExplicitRequestKeys {
		if k != "" {
			explicit[k] = true
		}
	}
	disagreements := make(map[string]bool, len(req.Focus.ActiveDisagreementIDs))
	for _, k := range req.Focus.ActiveDisagreementIDs {
		if k != "" {
			disagreements[k] = true
		}
	}

	type workingEntry struct {
		idx      int
		cand     SelectionCandidate
		tierRank int // 1=required, 2=direct_relevant, 3=role_preferred, 4=optional_history, 5=irrelevant
		item     SelectedItem
	}

	entries := make([]workingEntry, len(req.Candidates))
	for i, c := range req.Candidates {
		entry := workingEntry{
			idx:  i,
			cand: c,
			item: SelectedItem{
				Key:      c.Key,
				Kind:     c.Kind,
				Category: c.Category,
				Version:  c.Version,
				Digest:   c.Digest,
			},
		}
		switch {
		case c.Required:
			entry.tierRank = 1
			entry.item.Tier = "required"
			entry.item.Representation = RepFull
			entry.item.Cost = max(0, c.FullCost)
			if c.RequiredReason != "" {
				entry.item.Reason = "required:" + c.RequiredReason
			} else {
				entry.item.Reason = "required:contract"
			}
		case explicit[c.Key]:
			entry.tierRank = 1
			entry.item.Tier = "required"
			entry.item.Representation = RepFull
			entry.item.Cost = max(0, c.FullCost)
			entry.item.Reason = "required:explicit_request"
		case disagreements[c.Key]:
			entry.tierRank = 1
			entry.item.Tier = "required"
			entry.item.Representation = RepFull
			entry.item.Cost = max(0, c.FullCost)
			entry.item.Reason = "required:active_disagreement"
		default:
			if matched, why := matchesTaskFocus(c, req.Focus); matched {
				entry.tierRank = 2
				entry.item.Tier = "direct_relevant"
				entry.item.Representation = RepFull
				entry.item.Cost = max(0, c.FullCost)
				entry.item.Reason = why
			} else if rolePrefersCategory(req.Role, c.Category) {
				entry.tierRank = 3
				entry.item.Tier = "role_preferred"
				entry.item.Representation = RepFull
				entry.item.Cost = max(0, c.FullCost)
				entry.item.Reason = "role_preferred:" + string(req.Role)
			} else if c.Category == "static_source" || c.Category == "dynamic_output" || c.Category == "delegation_summary" {
				entry.tierRank = 4
				entry.item.Tier = "optional_history"
				entry.item.Representation = RepFull
				entry.item.Cost = max(0, c.FullCost)
				entry.item.Reason = "optional_cross_role"
			} else {
				entry.tierRank = 5
				entry.item.Tier = "irrelevant"
				if c.AllowOmit {
					entry.item.Representation = RepOmit
					entry.item.Cost = 0
					entry.item.Reason = "omitted:unrelated_optional"
				} else if c.MetadataCost < c.FullCost {
					entry.item.Representation = RepMetadata
					entry.item.Cost = max(0, c.MetadataCost)
					entry.item.Reason = "downgraded:unrelated_metadata"
				} else {
					entry.item.Representation = RepFull
					entry.item.Cost = max(0, c.FullCost)
					entry.item.Reason = "kept_full:metadata_not_smaller"
				}
			}
		}
		entries[i] = entry
	}

	// Enforce per-category role full-text caps: direct-relevant (tier 2) items
	// share the category's full-text working slots with tier>=3 items (without
	// ever being downgraded themselves), while contract-required (tier 1) items
	// are preserved independently on top of the working window.
	pinnedFullByCategory := map[string]int{}
	byCategory := map[string][]int{}
	for i := range entries {
		if entries[i].item.Representation != RepFull {
			continue
		}
		if entries[i].tierRank == 2 {
			pinnedFullByCategory[entries[i].cand.Category]++
		} else if entries[i].tierRank >= 3 {
			byCategory[entries[i].cand.Category] = append(byCategory[entries[i].cand.Category], i)
		}
	}
	for cat, idxs := range byCategory {
		capLimit, hasCap := caps[cat]
		if !hasCap {
			continue
		}
		remaining := max(0, capLimit-pinnedFullByCategory[cat])
		if len(idxs) <= remaining {
			continue
		}
		sort.SliceStable(idxs, func(a, b int) bool {
			if entries[idxs[a]].cand.Sequence != entries[idxs[b]].cand.Sequence {
				return entries[idxs[a]].cand.Sequence > entries[idxs[b]].cand.Sequence
			}
			return entries[idxs[a]].idx > entries[idxs[b]].idx
		})
		for _, pos := range idxs[remaining:] {
			c := entries[pos].cand
			if c.SummaryCost > 0 && c.SummaryCost < c.FullCost {
				entries[pos].item.Representation = RepSummary
				entries[pos].item.Cost = c.SummaryCost
				entries[pos].item.Reason = "summary:outside_role_window"
			} else if c.AllowOmit && entries[pos].tierRank >= 4 {
				entries[pos].item.Representation = RepOmit
				entries[pos].item.Cost = 0
				entries[pos].item.Reason = "omitted:outside_role_window"
			} else if c.MetadataCost < c.FullCost {
				entries[pos].item.Representation = RepMetadata
				entries[pos].item.Cost = max(0, c.MetadataCost)
				entries[pos].item.Reason = "metadata:outside_role_window"
			}
		}
	}

	// Enforce directory/summary catalog budget cap (T10: neither summaries nor
	// metadata may grow unbounded as archived history accumulates).
	if req.Budget.MaxDirectoryCost > 0 {
		dirIdxs := []int{}
		for i := range entries {
			if entries[i].tierRank > 1 &&
				(entries[i].cand.Category == "directory" ||
					entries[i].item.Representation == RepMetadata ||
					entries[i].item.Representation == RepSummary) {
				dirIdxs = append(dirIdxs, i)
			}
		}
		sort.SliceStable(dirIdxs, func(a, b int) bool {
			if entries[dirIdxs[a]].tierRank != entries[dirIdxs[b]].tierRank {
				return entries[dirIdxs[a]].tierRank < entries[dirIdxs[b]].tierRank
			}
			return entries[dirIdxs[a]].cand.Sequence > entries[dirIdxs[b]].cand.Sequence
		})
		dirUsed := 0
		for _, pos := range dirIdxs {
			e := &entries[pos]
			cost := e.item.Cost
			if dirUsed+cost <= req.Budget.MaxDirectoryCost {
				dirUsed += cost
				continue
			}
			// First try downgrading summary -> metadata if it strictly shrinks cost.
			if e.item.Representation == RepSummary && !e.cand.AllowOmit && max(0, e.cand.MetadataCost) < e.item.Cost {
				metaCost := max(0, e.cand.MetadataCost)
				e.item.Representation = RepMetadata
				e.item.Cost = metaCost
				e.item.Reason = "metadata:directory_budget_cap"
				dirUsed += metaCost
				continue
			}
			if e.item.Representation == RepSummary && e.cand.AllowOmit && max(0, e.cand.MetadataCost) < e.item.Cost {
				metaCost := max(0, e.cand.MetadataCost)
				if dirUsed+metaCost <= req.Budget.MaxDirectoryCost {
					e.item.Representation = RepMetadata
					e.item.Cost = metaCost
					e.item.Reason = "metadata:directory_budget_cap"
					dirUsed += metaCost
					continue
				}
			}
			if e.cand.AllowOmit {
				e.item.Representation = RepOmit
				e.item.Cost = 0
				e.item.Reason = "omitted:directory_budget_cap"
				continue
			}
			dirUsed += cost
		}
	}

	requiredCost := max(0, req.Budget.FixedOverhead)
	var missingRequired []string
	for _, e := range entries {
		if e.tierRank == 1 {
			requiredCost += e.item.Cost
		}
	}

	totalCost := func() int {
		sum := max(0, req.Budget.FixedOverhead)
		for _, e := range entries {
			sum += e.item.Cost
		}
		return sum
	}

	plan := SelectionPlan{
		Role:            req.Role,
		BudgetBasis:     basis,
		AvailableBudget: avail,
		HighWatermark:   highMark,
		LowWatermark:    lowMark,
		FixedOverhead:   max(0, req.Budget.FixedOverhead),
		RequiredCost:    requiredCost,
		ByKey:           make(map[string]SelectedItem, len(entries)),
	}

	if avail > 0 && requiredCost > avail {
		plan.RequiredExceedsBudget = true
		for _, e := range entries {
			if e.tierRank == 1 {
				missingRequired = append(missingRequired, e.item.Key)
			}
		}
		plan.MissingRequired = missingRequired
	}

	// Deterministic watermark contraction: when projected input exceeds the high
	// watermark (85%), shed lowest-priority optional content down toward the low
	// watermark (65%). Required items (tierRank == 1) are never downgraded.
	if avail > 0 && totalCost() > highMark {
		plan.TriggeredShrinkage = true
		target := min(lowMark, avail)
		// Sort shrinkable entries: higher tierRank first (5 -> 4 -> 3 -> 2), then oldest Sequence first.
		order := make([]int, 0, len(entries))
		for i := range entries {
			if entries[i].tierRank > 1 {
				order = append(order, i)
			}
		}
		sort.SliceStable(order, func(a, b int) bool {
			ea, eb := entries[order[a]], entries[order[b]]
			if ea.tierRank != eb.tierRank {
				return ea.tierRank > eb.tierRank
			}
			if ea.cand.Sequence != eb.cand.Sequence {
				return ea.cand.Sequence < eb.cand.Sequence
			}
			return ea.idx < eb.idx
		})

		// Pass 1: downgrade full -> summary (if available) or metadata.
		for _, pos := range order {
			if totalCost() <= target {
				break
			}
			e := &entries[pos]
			if e.item.Representation != RepFull {
				continue
			}
			if e.cand.SummaryCost > 0 && e.cand.SummaryCost < e.item.Cost {
				e.item.Representation = RepSummary
				e.item.Cost = e.cand.SummaryCost
				e.item.Reason = "summary:watermark_shrink"
			} else if max(0, e.cand.MetadataCost) < e.item.Cost {
				e.item.Representation = RepMetadata
				e.item.Cost = max(0, e.cand.MetadataCost)
				e.item.Reason = "metadata:watermark_shrink"
			}
		}
		// Pass 2: if still above target, downgrade summary -> metadata only if strictly smaller.
		for _, pos := range order {
			if totalCost() <= target {
				break
			}
			e := &entries[pos]
			if e.item.Representation != RepSummary {
				continue
			}
			if max(0, e.cand.MetadataCost) < e.item.Cost {
				e.item.Representation = RepMetadata
				e.item.Cost = max(0, e.cand.MetadataCost)
				e.item.Reason = "metadata:watermark_shrink"
			}
		}
		// Pass 3: if still above target, omit AllowOmit items.
		for _, pos := range order {
			if totalCost() <= target {
				break
			}
			e := &entries[pos]
			if !e.cand.AllowOmit || e.item.Representation == RepOmit {
				continue
			}
			e.item.Representation = RepOmit
			e.item.Cost = 0
			e.item.Reason = "omitted:watermark_shrink"
		}
	}

	plan.Items = make([]SelectedItem, len(entries))
	for i, e := range entries {
		plan.Items[i] = e.item
		plan.ByKey[e.item.Key] = e.item
		switch e.item.Representation {
		case RepFull:
			plan.FullCount++
		case RepSummary:
			plan.SummaryCount++
			if e.cand.FullCost > e.item.Cost {
				plan.DroppedFullCost += e.cand.FullCost - e.item.Cost
			}
		case RepMetadata:
			plan.MetadataCount++
			plan.DirectoryCost += e.item.Cost
			if e.cand.FullCost > e.item.Cost {
				plan.DroppedFullCost += e.cand.FullCost - e.item.Cost
			}
		case RepOmit:
			plan.OmittedCount++
			if e.cand.FullCost > 0 {
				plan.DroppedFullCost += e.cand.FullCost
			}
		}
	}
	plan.TotalCost = totalCost()
	if avail > 0 && plan.TotalCost > avail {
		plan.RequiredExceedsBudget = true
	}
	return plan
}
