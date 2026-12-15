package exportcheck

import (
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/question"
)

// ReviewQuestion is one line of a ledger-based draft: what was asked, where it
// ended, and the evidence that settled it. It exists so a reviewer can check the
// conclusion against the original bytes instead of trusting a summary.
type ReviewQuestion struct {
	Key       string            `json:"key"`
	Statement string            `json:"statement"`
	State     string            `json:"state"`
	Reason    string            `json:"reason,omitempty"`
	Checks    []ReviewCheckItem `json:"checks"`
	// Pending checks have not been answered yet; they are not evidence either way.
	PendingChecks []string `json:"pending_checks,omitempty"`
	// LegacyLabelOnly marks a question recorded before evidence binding existed:
	// its provenance is a label a reader cannot turn back into bytes.
	LegacyLabelOnly bool `json:"legacy_label_only,omitempty"`
	// LabelOnlyChecks are verdicts whose evidence is a label rather than a bound
	// source version. The verdict may still be right; it is not checkable.
	LabelOnlyChecks []string `json:"label_only_checks,omitempty"`
}

// ReviewCheckItem carries the verdict and the premise it rested on, plus the
// bound source so the reviewer can open the same bytes.
type ReviewCheckItem struct {
	Kind     string                `json:"kind"`
	Outcome  string                `json:"outcome"`
	Basis    string                `json:"basis,omitempty"`
	Evidence *question.EvidenceRef `json:"evidence,omitempty"`
}

// draftFromLedger renders a finished research-step run for review.
//
// The draft is derived from the record, not from the model's closing prose: a
// conclusion a reviewer cannot trace back to bytes is not a draft, it is a claim.
func (r run) draftFromLedger(summary string) *ReviewDraft {
	draft := &ReviewDraft{
		ResultSchema: agentruntime.ContractPin{Key: agentruntime.ResearchStep, Version: 1},
		// Research-step has no scalar judgment. Only Run.State records completion.
		Summary: summary,
	}
	if r.ledger == nil {
		draft.Unresolved = []string{"the run finished without a question record"}
		return draft
	}
	draft.Questions = reviewQuestions(r.ledger)
	for _, q := range draft.Questions {
		switch question.State(q.State) {
		case question.Open:
			draft.Unresolved = append(draft.Unresolved, q.Statement)
		case question.Unanswerable, question.Unresolved:
			draft.Unresolved = append(draft.Unresolved, q.Statement+" ("+q.State+")")
		}
	}
	// A material commission can return a document answer directly. Its
	// delivery already records the absence of formal questions. Keep real
	// open questions above and the empty-run marker for other profiles.
	if len(draft.Questions) == 0 && (!r.plan.isMaterialCommission() || strings.TrimSpace(summary) == "") {
		draft.Unresolved = append(draft.Unresolved, "the agent proposed no question")
	}
	return draft
}

func reviewQuestions(ledger *question.Ledger) []ReviewQuestion {
	var items []ReviewQuestion
	questions := ledger.All()
	sort.Slice(questions, func(i, j int) bool { return questions[i].Key < questions[j].Key })
	for _, q := range questions {
		item := ReviewQuestion{Key: q.Key, Statement: q.Statement, State: string(q.State), Reason: q.Reason}
		item.LegacyLabelOnly = q.RaisedRef == nil
		for _, check := range q.Checks {
			entry := ReviewCheckItem{Kind: string(check.Kind), Outcome: string(check.Outcome), Basis: check.Basis}
			switch {
			case check.Ref != nil:
				ref := *check.Ref
				entry.Evidence = &ref
			case check.Evidence != "" || check.Outcome != "":
				// A verdict recorded without a bound source: show it, flag it.
				item.LabelOnlyChecks = append(item.LabelOnlyChecks, string(check.Kind))
			default:
				item.PendingChecks = append(item.PendingChecks, string(check.Kind))
			}
			item.Checks = append(item.Checks, entry)
		}
		items = append(items, item)
	}
	return items
}
