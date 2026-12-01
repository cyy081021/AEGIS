package question

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// Restore rebuilds a ledger from persisted rows. Events are replayed as history,
// not as instructions: the question rows already hold the current state, and an
// event that names an unknown question means the two tables disagree.
func Restore(questions []Question, events []Event) (*Ledger, error) {
	ledger := NewLedger()
	for _, q := range questions {
		copied := q
		copied.Lenses = append([]string(nil), q.Lenses...)
		if q.RaisedRef != nil {
			if err := q.RaisedRef.Validate(); err != nil {
				return nil, err
			}
		}
		copied.RaisedRef = cloneRef(q.RaisedRef)
		copied.Checks = cloneChecks(q.Checks)
		for _, check := range copied.Checks {
			if copied.RaisedRef != nil && check.done() != (check.Ref != nil) {
				return nil, platform.Reason(platform.ErrConflict, "stored_check_evidence_incomplete")
			}
			if check.Ref != nil {
				if err := check.Ref.Validate(); err != nil {
					return nil, err
				}
				if copied.RaisedRef == nil || !sameBatch(*copied.RaisedRef, *check.Ref) {
					return nil, platform.Reason(platform.ErrConflict, "stored_check_outside_question_snapshot")
				}
			}
		}
		if _, exists := ledger.questions[copied.Key]; exists {
			return nil, platform.Reason(platform.ErrConflict, "restored_question_is_duplicated")
		}
		ledger.questions[copied.Key] = &copied
	}
	ordered := append([]Event(nil), events...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })
	for _, event := range ordered {
		if event.Seq <= ledger.seq {
			return nil, platform.Reason(platform.ErrConflict, "restored_events_are_out_of_order")
		}
		q, exists := ledger.questions[event.QuestionKey]
		if !exists {
			return nil, platform.Reason(platform.ErrConflict, "restored_event_has_no_question")
		}
		if q.RaisedRef != nil && (event.Kind == EventRaised || event.Kind == EventChecked) && event.EvidenceRef == nil {
			return nil, platform.Reason(platform.ErrConflict, "stored_event_evidence_missing")
		}
		if event.EvidenceRef != nil {
			if err := event.EvidenceRef.Validate(); err != nil {
				return nil, err
			}
			origin := q.RaisedRef
			if origin == nil || !sameBatch(*origin, *event.EvidenceRef) ||
				(event.Kind == EventRaised && *origin != *event.EvidenceRef) {
				return nil, platform.Reason(platform.ErrConflict, "stored_event_outside_question_snapshot")
			}
		}
		ledger.seq = event.Seq
		event.EvidenceRef = cloneRef(event.EvidenceRef)
		ledger.events = append(ledger.events, event)
	}
	return ledger, nil
}

// EncodeChecks and DecodeChecks are the storage form of the check list. Keeping
// them here means the database never has to know what a check means.
func EncodeChecks(checks []Check) ([]byte, error) {
	if checks == nil {
		checks = []Check{}
	}
	for _, check := range checks {
		if check.Ref != nil {
			if err := check.Ref.Validate(); err != nil {
				return nil, platform.Reason(platform.ErrInvalid, "stored_checks_are_malformed")
			}
		}
	}
	return json.Marshal(checks)
}

func DecodeChecks(raw []byte) ([]Check, error) {
	var checks []Check
	if err := json.Unmarshal(raw, &checks); err != nil {
		return nil, platform.Reason(platform.ErrInvalid, "stored_checks_are_malformed")
	}
	if checks == nil {
		checks = []Check{}
	}
	return checks, nil
}

// All returns every question in key order, for persistence.
func (l *Ledger) All() []Question {
	keys := make([]string, 0, len(l.questions))
	for key := range l.questions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]Question, 0, len(keys))
	for _, key := range keys {
		q, _ := l.Get(key)
		out = append(out, q)
	}
	return out
}

// MaxQuestions bounds one run's ledger. An agent that keeps asking without ever
// settling anything is not making progress, and an unbounded ledger turns into a
// place to hide that.
const MaxQuestions = 64

// derivedKey names a question after the observation that raised it plus a counter,
// so the second question from the same observation does not collide with the first.
func (l *Ledger) derivedKey(raisedBy string) string {
	base := raisedBy
	for n := 2; ; n++ {
		if _, taken := l.questions[base]; !taken {
			return base
		}
		base = fmt.Sprintf("%s#%d", raisedBy, n)
	}
}

// sameStatement reports the key of an existing question that says the same thing.
// Comparison ignores case, spacing and trailing punctuation: "the VPN session has
// an IdP record." and "The VPN session has an IdP record" are the same doubt.
func (l *Ledger) sameStatement(statement string) string {
	want := normalizeStatement(statement)
	keys := make([]string, 0, len(l.questions))
	for key := range l.questions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if normalizeStatement(l.questions[key].Statement) == want {
			return key
		}
	}
	return ""
}

func normalizeStatement(s string) string {
	fields := strings.Fields(strings.ToLower(s))
	return strings.TrimRight(strings.Join(fields, " "), " .;:!?")
}

func (l *Ledger) checkCapacity() error {
	if len(l.questions) >= MaxQuestions {
		return platform.Reason(platform.ErrConflict, "question_ledger_full")
	}
	return nil
}
