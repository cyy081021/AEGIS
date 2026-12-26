package coreb

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

const (
	compactThoughtRunes    = 140
	compactStatementRunes  = 180
	compactRationaleRunes  = 80
	compactBasisRunes      = 100
	compactSummaryRunes    = 160
	compactExploreRunes    = 160
	compactUserMaxRunes    = 420
	compactedLedgerMarker  = "[compacted_in_ledger]"
	compactedFindingMarker = "[compacted_in_findings_ledger]"
	compactedVerifyMarker  = "[compacted_in_verification_ledger]"
	compactedBoardMarker   = "[compacted_in_blackboard]"
)

// compactHistoricalResearchAssistant deterministically trims verbose free-text
// fields (thought, rationale, check.basis, finding prose) from an archived
// research-step@1 assistant message at or before the persisted epoch watermark.
// All structural identities (kind, citations, action.tool, question_key,
// evidence, outcome, finding_id, verdict) remain verbatim. Never inflates size.
func compactHistoricalResearchAssistant(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 220 || !strings.HasPrefix(trimmed, "{") {
		return raw
	}
	step, err := agentruntime.DecodeResearchStep(json.RawMessage(trimmed))
	if err != nil || step.SchemaVersion != 1 {
		return raw
	}
	changed := false
	if next, ok := trimCompactText(step.Thought, compactThoughtRunes); ok {
		step.Thought = next
		changed = true
	}
	switch step.Kind {
	case agentruntime.StepPropose:
		if step.Proposal != nil {
			if next, ok := trimCompactText(step.Proposal.Statement, compactStatementRunes); ok {
				step.Proposal.Statement = next
				changed = true
			}
			if utf8.RuneCountInString(step.Proposal.Rationale) > compactRationaleRunes {
				step.Proposal.Rationale = compactedLedgerMarker
				changed = true
			}
		}
	case agentruntime.StepCheck:
		if step.Check != nil && utf8.RuneCountInString(step.Check.Basis) > compactBasisRunes {
			step.Check.Basis = compactedLedgerMarker
			changed = true
		}
	case agentruntime.StepAct:
		if step.Action != nil && len(step.Action.Arguments) > 0 {
			if compactActionArguments(step.Action) {
				changed = true
			}
		}
	case agentruntime.StepFinish:
		if next, ok := trimCompactText(step.Summary, compactSummaryRunes); ok {
			step.Summary = next
			changed = true
		}
	}
	if step.BlackboardNote != nil && utf8.RuneCountInString(step.BlackboardNote.Note) > compactBasisRunes {
		step.BlackboardNote.Note = compactedBoardMarker
		changed = true
	}
	if !changed {
		return raw
	}
	encoded, err := json.Marshal(step)
	if err != nil || len(encoded) >= len(raw) {
		return raw
	}
	return string(encoded)
}

func compactActionArguments(action *agentruntime.ResearchActionBlock) bool {
	if action == nil || len(action.Arguments) == 0 {
		return false
	}
	changed := false
	replaceStr := func(key, marker string, minBytes int) {
		raw, ok := action.Arguments[key]
		if !ok || len(raw) <= minBytes {
			return
		}
		b, err := json.Marshal(marker)
		if err == nil && len(b) < len(raw) {
			action.Arguments[key] = b
			changed = true
		}
	}
	switch {
	case action.Tool == "record_finding":
		for _, k := range []string{"impact", "remediation", "conditions", "reproduction"} {
			replaceStr(k, compactedFindingMarker, 80)
		}
	case action.Tool == "verify_finding":
		replaceStr("basis", compactedVerifyMarker, 120)
	case action.Tool == "delegate_parallel":
		if tasksRaw, ok := action.Arguments["tasks"]; ok && len(tasksRaw) > 360 {
			var tasks []map[string]any
			if json.Unmarshal(tasksRaw, &tasks) == nil && len(tasks) > 0 {
				tChanged := false
				for i := range tasks {
					for _, k := range []string{"explore", "purpose"} {
						if s, ok := tasks[i][k].(string); ok {
							if next, trimmed := trimCompactText(s, compactExploreRunes); trimmed {
								tasks[i][k] = next
								tChanged = true
							}
						}
					}
				}
				if tChanged {
					if b, err := json.Marshal(tasks); err == nil && len(b) < len(tasksRaw) {
						action.Arguments["tasks"] = b
						changed = true
					}
				}
			}
		}
	case strings.HasPrefix(action.Tool, "delegate_"):
		for _, k := range []string{"explore", "purpose"} {
			if raw, ok := action.Arguments[k]; ok {
				var s string
				if json.Unmarshal(raw, &s) == nil {
					if next, trimmed := trimCompactText(s, compactExploreRunes); trimmed {
						if b, err := json.Marshal(next); err == nil && len(b) < len(raw) {
							action.Arguments[k] = b
							changed = true
						}
					}
				}
			}
		}
	}
	return changed
}

// compactHistoricalResearchUser deterministically trims verbose repeated turn
// scaffolding from a frozen historical user prompt at or before the epoch
// watermark while preserving its turn sequence header and citation remap.
func compactHistoricalResearchUser(content string) string {
	if utf8.RuneCountInString(content) <= compactUserMaxRunes {
		return content
	}
	lines := strings.Split(content, "\n")
	var kept []string
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "Historical user message ") ||
			strings.HasPrefix(t, "Citation mapping ") ||
			strings.Contains(t, "history_to_current_citations") ||
			strings.Contains(t, "refused") ||
			strings.Contains(t, "rejected") ||
			strings.Contains(t, "invalid_output") {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		kept = append(kept, trimRunes(strings.TrimSpace(lines[0]), 200))
	}
	kept = append(kept, "[historical_turn_prompt_compacted]")
	out := strings.Join(kept, "\n")
	if len(out) >= len(content) {
		return content
	}
	return out
}

func trimCompactText(s string, maxRunes int) (string, bool) {
	t := strings.TrimSpace(s)
	if utf8.RuneCountInString(t) <= maxRunes {
		return s, false
	}
	return trimRunes(t, maxRunes) + "…[compacted]", true
}

func trimRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}
