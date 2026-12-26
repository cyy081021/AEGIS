package question

import (
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// Proposal is what a model hands in when it thinks something is worth checking.
// It is untrusted input: Admit decides whether the ledger accepts it.
type Proposal struct {
	Key       string       `json:"key"`
	Statement string       `json:"statement"`
	Lenses    []string     `json:"lenses,omitempty"`
	RaisedBy  string       `json:"raised_by"`
	RaisedRef *EvidenceRef `json:"raised_ref,omitempty"`
	Checks    []CheckKind  `json:"checks"`
	Rationale string       `json:"rationale,omitempty"`
}

const (
	maxStatementRunes = 2000
	maxLenses         = 3
	maxChecks         = 5
)

// Admit validates a model proposal against what the run actually observed and, if
// it holds up, records it with OriginAgent.
//
// observed is the set of observation identifiers produced in this run. A proposal
// may only cite one of them: provenance the platform cannot resolve is treated as
// invention, not as evidence.
func Admit(ledger *Ledger, p Proposal, observed []EvidenceRef) (Event, error) {
	if ledger == nil {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_without_ledger")
	}
	statement := strings.TrimSpace(p.Statement)
	if statement == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_requires_a_statement")
	}
	if utf8.RuneCountInString(statement) > maxStatementRunes {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_statement_too_long")
	}
	if len(p.Lenses) > maxLenses {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_too_many_lenses")
	}
	raised := strings.TrimSpace(p.RaisedBy)
	if raised == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_requires_an_observation")
	}
	if p.RaisedRef == nil {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_requires_bound_evidence")
	}
	if err := validateBatch(*p.RaisedRef, observed); err != nil {
		return Event{}, err
	}
	if len(p.Checks) == 0 {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_requires_a_mechanical_check")
	}
	if len(p.Checks) > maxChecks {
		return Event{}, platform.Reason(platform.ErrInvalid, "proposal_too_many_checks")
	}
	seen := map[CheckKind]bool{}
	checks := make([]Check, 0, len(p.Checks))
	for _, kind := range p.Checks {
		if !validKind(kind) {
			return Event{}, platform.Reason(platform.ErrInvalid, "proposal_declares_an_unknown_check")
		}
		if seen[kind] {
			return Event{}, platform.Reason(platform.ErrInvalid, "proposal_repeats_a_check")
		}
		seen[kind] = true
		checks = append(checks, Check{Kind: kind})
	}
	// One observation can raise more than one question, so a key derived only from
	// the observation would collide on the second. The key is a label; identity
	// lives in the statement.
	key := strings.TrimSpace(p.Key)
	if key == "" {
		key = ledger.derivedKey(raised)
	}
	if duplicate := ledger.sameStatement(statement); duplicate != "" {
		// Re-asking what is already on the record is churn, not research. If new
		// evidence changed the picture, the question should be reopened instead.
		return Event{}, platform.Reason(platform.ErrConflict, "question_already_asked:"+duplicate)
	}
	if err := ledger.checkCapacity(); err != nil {
		return Event{}, err
	}
	// The origin is forced: a proposal that arrives through this door was proposed
	// by the agent, whatever it says about itself.
	return ledger.Raise(Question{
		Key:       key,
		Statement: statement,
		Lenses:    append([]string(nil), p.Lenses...),
		Origin:    OriginAgent,
		RaisedBy:  raised,
		RaisedRef: cloneRef(p.RaisedRef),
		Checks:    checks,
	})
}
