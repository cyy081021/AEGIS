// Package question holds the research question ledger: what counts as a
// question, what evidence may close it, and what must be recorded when it moves.
//
// It is deliberately storage-free. Persisting the ledger is a later step; the
// rules below are the part that must not vary between callers.
package question

import (
	"fmt"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// State is where a question stands. Three of them are conclusions; the other two
// record that no conclusion was reached, which is not the same thing.
type State string

const (
	Open         State = "open"
	Answered     State = "answered"     // supported under the stated conditions
	Refuted      State = "refuted"      // contradicted by evidence
	Unanswerable State = "unanswerable" // missing material, capability or permission
	Unresolved   State = "unresolved"   // budget or deadline ended the work
)

// Origin records who put the question on the table. A ledger that cannot tell an
// agent's question from a script's cannot show that the agent found anything.
type Origin string

const (
	OriginAgent  Origin = "agent"
	OriginHuman  Origin = "human"
	OriginScript Origin = "script"
)

func validOrigin(origin Origin) bool {
	return origin == OriginAgent || origin == OriginHuman || origin == OriginScript
}

// CheckKind names one mechanical check a question must survive before it can be
// answered. A question that declares none cannot be closed at all.
type CheckKind string

const (
	CheckReproduce CheckKind = "reproduce" // the same result from a rebuilt environment
	CheckAttribute CheckKind = "attribute" // the difference follows the declared variable
	CheckExclude   CheckKind = "exclude"   // competing explanations are ruled out
	CheckMechanism CheckKind = "mechanism" // the cause is located, not just observed
	CheckReplay    CheckKind = "replay"    // a third party can reproduce the claim
)

// checkOrder is the canonical order; it exists so a ledger dump is stable.
var checkOrder = []CheckKind{CheckReproduce, CheckAttribute, CheckExclude, CheckMechanism, CheckReplay}

func validKind(kind CheckKind) bool {
	for _, known := range checkOrder {
		if kind == known {
			return true
		}
	}
	return false
}

// Outcome is what one check's evidence did to the question. It is not "did the
// check pass": the same observation can support or contradict a question
// depending on the premise it is read against.
type Outcome string

const (
	Supports     Outcome = "supports"     // evidence for the question
	Contradicts  Outcome = "contradicts"  // evidence against the question
	Inconclusive Outcome = "inconclusive" // the check ran but decided nothing
)

func validOutcome(outcome Outcome) bool {
	return outcome == Supports || outcome == Contradicts || outcome == Inconclusive
}

// Check is one required piece of confirmation. Evidence must be an artifact a
// third party can replay; a prose claim is not evidence.
//
// Basis is the premise the outcome rests on, and is mandatory unless the outcome
// is inconclusive. "Anonymous access also returns the body" is not by itself for
// or against over-permission: it contradicts the question when the material is
// public, and supports it when the material is supposed to be private.
type Check struct {
	Kind     CheckKind    `json:"kind"`
	Evidence string       `json:"evidence,omitempty"`
	Ref      *EvidenceRef `json:"ref,omitempty"`
	Outcome  Outcome      `json:"outcome,omitempty"`
	Basis    string       `json:"basis,omitempty"`
}

func (c Check) done() bool { return strings.TrimSpace(c.Evidence) != "" }

// Question is one research question. RaisedBy is the observation that produced
// it: a question invented without an observation is not admitted.
type Question struct {
	Key       string       `json:"key"`
	Statement string       `json:"statement"`
	Lenses    []string     `json:"lenses,omitempty"`
	Origin    Origin       `json:"origin"`
	RaisedBy  string       `json:"raised_by"`
	RaisedRef *EvidenceRef `json:"raised_ref,omitempty"`
	Checks    []Check      `json:"checks"`
	State     State        `json:"state"`
	Reason    string       `json:"reason,omitempty"`
}

// EventKind names what happened to a question.
type EventKind string

const (
	EventRaised       EventKind = "raised"
	EventChecked      EventKind = "checked"
	EventAnswered     EventKind = "answered"
	EventRefuted      EventKind = "refuted"
	EventUnanswerable EventKind = "unanswerable"
	EventUnresolved   EventKind = "unresolved"
	EventReopened     EventKind = "reopened"
	EventCorrected    EventKind = "corrected"
)

// Event is append-only. CausedBy records the observation behind the change, so
// "the agent changed its mind" is always traceable to evidence.
type Event struct {
	Seq         int          `json:"seq"`
	Kind        EventKind    `json:"kind"`
	QuestionKey string       `json:"question_key"`
	CausedBy    string       `json:"caused_by,omitempty"`
	Check       CheckKind    `json:"check,omitempty"`
	Outcome     Outcome      `json:"outcome,omitempty"`
	Reason      string       `json:"reason,omitempty"`
	EvidenceRef *EvidenceRef `json:"evidence_ref,omitempty"`
}

// Ledger holds questions and their history. It is not safe for concurrent use.
type Ledger struct {
	questions map[string]*Question
	events    []Event
	seq       int
}

func NewLedger() *Ledger { return &Ledger{questions: map[string]*Question{}} }

// Raise admits a question. Rules that make it a research question rather than a
// wish: it cites the observation that raised it, it says who raised it, and it
// names at least one mechanical check that could settle it. A question with no
// check is a capability gap and belongs in that list instead.
func (l *Ledger) Raise(q Question) (Event, error) {
	if strings.TrimSpace(q.Key) == "" || strings.TrimSpace(q.Statement) == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_key_and_statement_required")
	}
	if !validOrigin(q.Origin) {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_origin_required")
	}
	if strings.TrimSpace(q.RaisedBy) == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_requires_source_observation")
	}
	if q.RaisedRef != nil {
		if err := q.RaisedRef.Validate(); err != nil {
			return Event{}, err
		}
	}
	if len(q.Checks) == 0 {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_requires_a_mechanical_check")
	}
	for _, check := range q.Checks {
		if !validKind(check.Kind) {
			return Event{}, platform.Reason(platform.ErrInvalid, "question_check_unknown")
		}
		if check.done() || check.Ref != nil {
			return Event{}, platform.Reason(platform.ErrInvalid, "question_cannot_arrive_with_evidence")
		}
	}
	if _, exists := l.questions[q.Key]; exists {
		return Event{}, platform.Reason(platform.ErrConflict, "question_already_raised")
	}
	if err := l.checkCapacity(); err != nil {
		return Event{}, err
	}
	admitted := q
	admitted.Lenses = append([]string(nil), q.Lenses...)
	admitted.RaisedRef = cloneRef(q.RaisedRef)
	admitted.Checks = cloneChecks(q.Checks)
	admitted.State = Open
	admitted.Reason = ""
	l.questions[q.Key] = &admitted
	return l.append(Event{Kind: EventRaised, QuestionKey: q.Key, CausedBy: q.RaisedBy, EvidenceRef: cloneRef(q.RaisedRef)}), nil
}

// Record attaches the result of one declared check. Evidence is mandatory, and a
// decisive outcome must state the premise it rests on.
func (l *Ledger) Record(key string, check Check, observed ...EvidenceRef) (Event, error) {
	return l.record(key, check, false, observed...)
}

// Supplement records an unfinished declared check after a counterexample has
// refuted the question. It preserves that conclusion and every completed check;
// revising an existing check still requires Correct or Reopen.
func (l *Ledger) Supplement(key string, check Check, observed ...EvidenceRef) (Event, error) {
	return l.record(key, check, true, observed...)
}

func (l *Ledger) record(key string, check Check, supplement bool, observed ...EvidenceRef) (Event, error) {
	q, ok := l.questions[key]
	if !ok {
		return Event{}, platform.Reason(platform.ErrConflict, "question_unknown")
	}
	if supplement {
		boundCounterexample := false
		for _, previous := range q.Checks {
			boundCounterexample = boundCounterexample || (previous.Outcome == Contradicts && previous.done() && previous.Ref != nil)
		}
		if q.State != Refuted || !boundCounterexample {
			return Event{}, platform.Reason(platform.ErrConflict, "question_supplement_requires_refutation")
		}
		for _, existing := range q.Checks {
			if existing.Kind == check.Kind && (existing.Evidence != "" || existing.Ref != nil) {
				return Event{}, platform.Reason(platform.ErrConflict, "question_supplement_check_completed")
			}
		}
	} else if q.State != Open {
		return Event{}, platform.Reason(platform.ErrConflict, "question_is_closed")
	}
	if !validKind(check.Kind) {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_check_unknown")
	}
	if !check.done() {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_check_requires_evidence")
	}
	if check.Ref == nil || q.RaisedRef == nil {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_check_requires_bound_evidence")
	}
	if err := validateBatch(*check.Ref, observed); err != nil {
		return Event{}, err
	}
	if !sameRun(*q.RaisedRef, *check.Ref) {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_check_batch_mismatch")
	}
	if !validOutcome(check.Outcome) {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_check_requires_an_outcome")
	}
	if check.Outcome != Inconclusive && strings.TrimSpace(check.Basis) == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_decisive_check_requires_a_basis")
	}
	if !supplement {
		// Re-recording a check with the same evidence and the same outcome
		// changes nothing, and the round would report success while the state
		// stayed the same. transfer-split-001 did exactly that nine times and
		// spent eight of twelve calls on it. A genuine update is still allowed:
		// new evidence or a different outcome both pass here, and the
		// supplement path above refuses its own duplicate outright.
		for _, existing := range q.Checks {
			if existing.Kind != check.Kind || existing.Ref == nil || existing.Outcome != check.Outcome {
				continue
			}
			// A later invocation/snapshot is a new delivery, not new evidence.
			// Delivery and run scope were already validated above; compare the
			// immutable source range while retaining the first recorded receipt.
			if sameSourceRange(*existing.Ref, *check.Ref) {
				return Event{}, platform.Reason(platform.ErrConflict, "question_check_already_completed")
			}
		}
	}
	replaced := false
	for i := range q.Checks {
		if q.Checks[i].Kind != check.Kind {
			continue
		}
		q.Checks[i] = cloneCheck(check)
		replaced = true
		break
	}
	if !replaced {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_check_was_not_declared")
	}
	return l.append(Event{Kind: EventChecked, QuestionKey: key, CausedBy: check.Evidence, Check: check.Kind, Outcome: check.Outcome, Reason: check.Basis, EvidenceRef: cloneRef(check.Ref)}), nil
}

// Close moves a question to a conclusion. Each conclusion has its own bar:
//
//	answered     every declared check supports the question with evidence
//	refuted      at least one check contradicts it, with evidence and a basis
//	unanswerable a reason is recorded (missing material, capability or permission)
//	unresolved   a reason is recorded (budget or deadline)
func (l *Ledger) Close(key string, state State, reason string) (Event, error) {
	q, ok := l.questions[key]
	if !ok {
		return Event{}, platform.Reason(platform.ErrConflict, "question_unknown")
	}
	if q.State != Open {
		return Event{}, platform.Reason(platform.ErrConflict, "question_is_closed")
	}
	reason = strings.TrimSpace(reason)
	switch state {
	case Answered:
		if q.RaisedRef == nil {
			return Event{}, platform.Reason(platform.ErrConflict, "question_evidence_unbound")
		}
		for _, check := range q.Checks {
			if !check.done() || check.Ref == nil {
				return Event{}, platform.Reason(platform.ErrConflict, "question_checks_incomplete")
			}
			if check.Outcome == Contradicts {
				return Event{}, platform.Reason(platform.ErrConflict, "question_has_a_contradicting_check")
			}
			if check.Outcome != Supports {
				return Event{}, platform.Reason(platform.ErrConflict, "question_checks_inconclusive")
			}
		}
	case Refuted:
		if q.RaisedRef == nil {
			return Event{}, platform.Reason(platform.ErrConflict, "question_evidence_unbound")
		}
		for _, check := range q.Checks {
			if check.Outcome == Contradicts && check.Ref == nil {
				return Event{}, platform.Reason(platform.ErrConflict, "question_evidence_unbound")
			}
		}
		if !anyContradiction(q.Checks) {
			return Event{}, platform.Reason(platform.ErrConflict, "question_refutation_needs_a_contradicting_check")
		}
	case Unanswerable, Unresolved:
		if reason == "" {
			return Event{}, platform.Reason(platform.ErrInvalid, "question_conclusion_requires_a_reason")
		}
	default:
		return Event{}, platform.Reason(platform.ErrInvalid, "question_conclusion_unknown")
	}
	q.State = state
	q.Reason = reason
	kind := map[State]EventKind{
		Answered: EventAnswered, Refuted: EventRefuted,
		Unanswerable: EventUnanswerable, Unresolved: EventUnresolved,
	}[state]
	return l.append(Event{Kind: kind, QuestionKey: key, Reason: reason}), nil
}

// Correct replaces the outcome of a check whose evidence was read wrongly.
//
// Reopening cannot express this: it insists on an observation that was not cited
// before, while a misreading is about the very observation already in hand. The
// earlier events stay, so the record keeps the mistake beside its correction, and
// the question is re-settled from the corrected checks by the same bar Close uses.
func (l *Ledger) Correct(key, reason string, check Check) (Event, error) {
	q, ok := l.questions[key]
	if !ok {
		return Event{}, platform.Reason(platform.ErrConflict, "question_unknown")
	}
	if q.State == Open {
		return Event{}, platform.Reason(platform.ErrConflict, "question_is_open")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_correction_requires_a_reason")
	}
	if !validKind(check.Kind) || !validOutcome(check.Outcome) {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_correction_unknown_outcome")
	}
	if check.Outcome != Inconclusive && strings.TrimSpace(check.Basis) == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_correction_requires_a_basis")
	}
	replaced := false
	for i := range q.Checks {
		if q.Checks[i].Kind != check.Kind {
			continue
		}
		if q.Checks[i].Ref == nil {
			return Event{}, platform.Reason(platform.ErrConflict, "question_correction_requires_bound_evidence")
		}
		check.Ref = cloneRef(q.Checks[i].Ref)
		check.Evidence = q.Checks[i].Evidence
		q.Checks[i] = cloneCheck(check)
		replaced = true
		break
	}
	if !replaced {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_check_was_not_declared")
	}
	switch {
	case anyContradiction(q.Checks):
		q.State = Refuted
	case allSupport(q.Checks):
		q.State = Answered
	default:
		// Neither bar is met now, so the question is open again rather than
		// left standing on a conclusion its checks no longer support.
		q.State = Open
	}
	q.Reason = reason
	return l.append(Event{Kind: EventCorrected, QuestionKey: key, CausedBy: check.Evidence,
		Check: check.Kind, Outcome: check.Outcome, Reason: reason, EvidenceRef: cloneRef(check.Ref)}), nil
}

func allSupport(checks []Check) bool {
	if len(checks) == 0 {
		return false
	}
	for _, check := range checks {
		if !check.done() || check.Outcome != Supports {
			return false
		}
	}
	return true
}

// Reopen returns a concluded question to open research. It requires an
// observation that was not already cited, otherwise nothing new was learned and
// reopening is just churn.
func (l *Ledger) Reopen(key, observation string) (Event, error) {
	q, ok := l.questions[key]
	if !ok {
		return Event{}, platform.Reason(platform.ErrConflict, "question_unknown")
	}
	if q.State == Open {
		return Event{}, platform.Reason(platform.ErrConflict, "question_is_open")
	}
	observation = strings.TrimSpace(observation)
	if observation == "" {
		return Event{}, platform.Reason(platform.ErrInvalid, "question_reopen_requires_an_observation")
	}
	if q.State == Unanswerable && !capabilityArrived(observation) {
		return Event{}, platform.Reason(platform.ErrConflict, "question_capability_still_missing")
	}
	for _, check := range q.Checks {
		if check.Evidence == observation {
			return Event{}, platform.Reason(platform.ErrConflict, "question_reopen_without_new_evidence")
		}
	}
	if q.RaisedBy == observation {
		return Event{}, platform.Reason(platform.ErrConflict, "question_reopen_without_new_evidence")
	}
	q.State = Open
	q.Reason = ""
	return l.append(Event{Kind: EventReopened, QuestionKey: key, CausedBy: observation}), nil
}

// ReopenWithEvidence reopens a concluded question only when a newly delivered
// observation from the same project and run is explicitly supplied. A source
// object/version/range already used by the question cannot be made new by
// changing its invocation or snapshot identity.
func (l *Ledger) ReopenWithEvidence(key, reason string, ref EvidenceRef, observed ...EvidenceRef) error {
	q, ok := l.questions[key]
	if !ok {
		return platform.Reason(platform.ErrConflict, "question_unknown")
	}
	if q.State == Open {
		return platform.Reason(platform.ErrConflict, "question_is_open")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return platform.Reason(platform.ErrInvalid, "question_reopen_requires_a_reason")
	}
	if ref.Kind != "observation" {
		return platform.Reason(platform.ErrInvalid, "question_reopen_requires_an_observation")
	}
	if q.RaisedRef == nil {
		return platform.Reason(platform.ErrConflict, "question_reopen_evidence_unbound")
	}
	if err := validateBatch(ref, observed); err != nil {
		return err
	}
	if !sameRun(*q.RaisedRef, ref) {
		return platform.Reason(platform.ErrInvalid, "question_reopen_batch_mismatch")
	}
	if sameSourceRange(*q.RaisedRef, ref) {
		return platform.Reason(platform.ErrConflict, "question_reopen_without_new_evidence")
	}
	for _, check := range q.Checks {
		if check.Ref != nil && sameSourceRange(*check.Ref, ref) {
			return platform.Reason(platform.ErrConflict, "question_reopen_without_new_evidence")
		}
	}
	for _, event := range l.events {
		if event.QuestionKey != key {
			continue
		}
		if (event.Kind == EventChecked || event.Kind == EventReopened) && event.EvidenceRef != nil && sameSourceRange(*event.EvidenceRef, ref) {
			return platform.Reason(platform.ErrConflict, "question_reopen_without_new_evidence")
		}
		// Legacy reopen events do not carry a typed EvidenceRef. Still prevent
		// the common observation label from being reused under a new invocation.
		if event.Kind == EventReopened && event.CausedBy == "obs:"+fmt.Sprint(ref.ID) {
			return platform.Reason(platform.ErrConflict, "question_reopen_without_new_evidence")
		}
	}
	for i := range q.Checks {
		q.Checks[i] = Check{Kind: q.Checks[i].Kind}
	}
	q.State = Open
	q.Reason = ""
	l.append(Event{
		Kind: EventReopened, QuestionKey: key,
		CausedBy: "obs:" + fmt.Sprint(ref.ID), Reason: reason, EvidenceRef: cloneRef(&ref),
	})
	return nil
}

// sameSourceRange deliberately ignores delivery identity. A source excerpt
// remains the same evidence when it is delivered again in another invocation.
func sameSourceRange(a, b EvidenceRef) bool {
	return a.Kind == b.Kind && a.ID == b.ID && a.Version == b.Version &&
		a.Offset == b.Offset && a.Length == b.Length && a.SHA256 == b.SHA256 &&
		a.ExcerptSHA256 == b.ExcerptSHA256
}

// capabilityArrived reports whether an observation is a capability notice. A
// question suspended for a missing capability may only come back once one exists.
func capabilityArrived(observation string) bool {
	return strings.HasPrefix(observation, "capability:")
}

func anyContradiction(checks []Check) bool {
	for _, check := range checks {
		if check.Outcome == Contradicts && check.done() && check.Ref != nil && strings.TrimSpace(check.Basis) != "" {
			return true
		}
	}
	return false
}

func (l *Ledger) append(e Event) Event {
	l.seq++
	e.Seq = l.seq
	stored := e
	stored.EvidenceRef = cloneRef(e.EvidenceRef)
	l.events = append(l.events, stored)
	e.EvidenceRef = cloneRef(stored.EvidenceRef)
	return e
}

// Get returns a copy so a caller cannot mutate the ledger behind its back.
func (l *Ledger) Get(key string) (Question, bool) {
	q, ok := l.questions[key]
	if !ok {
		return Question{}, false
	}
	out := *q
	out.Lenses = append([]string(nil), q.Lenses...)
	out.Checks = cloneChecks(q.Checks)
	out.RaisedRef = cloneRef(q.RaisedRef)
	return out, true
}

// OpenKeys lists the questions still under research, in stable order.
func (l *Ledger) OpenKeys() []string {
	keys := make([]string, 0, len(l.questions))
	for key, q := range l.questions {
		if q.State == Open {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// Events returns the append-only history.
func (l *Ledger) Events() []Event {
	out := append([]Event(nil), l.events...)
	for i := range out {
		out[i].EvidenceRef = cloneRef(out[i].EvidenceRef)
	}
	return out
}

// CapabilityGap is what a question becomes when nothing on the platform could
// settle it. It is recorded rather than queued, so the ledger never fills with
// questions that can only be answered by wishful thinking.
type CapabilityGap struct {
	Key       string `json:"key"`
	Statement string `json:"statement"`
	Missing   string `json:"missing"`
}

func (g CapabilityGap) Validate() error {
	if strings.TrimSpace(g.Key) == "" || strings.TrimSpace(g.Statement) == "" || strings.TrimSpace(g.Missing) == "" {
		return platform.Reason(platform.ErrInvalid, "capability_gap_incomplete")
	}
	return nil
}

func (g CapabilityGap) String() string {
	return fmt.Sprintf("%s: %s (missing %s)", g.Key, g.Statement, g.Missing)
}
