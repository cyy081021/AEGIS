package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
)

func readQuestionRef(raw []byte, project, runID int64) (*question.EvidenceRef, error) {
	if raw == nil {
		return nil, nil
	}
	var ref question.EvidenceRef
	if json.Unmarshal(raw, &ref) != nil || ref.Validate() != nil || ref.ProjectID != project || ref.RunID != runID {
		return nil, platform.Reason(platform.ErrConflict, "stored_question_evidence_invalid")
	}
	return &ref, nil
}

func questionRefValue(ref *question.EvidenceRef, project, runID int64) (any, error) {
	if ref == nil {
		return nil, nil
	}
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	if ref.ProjectID != project || ref.RunID != runID {
		return nil, platform.ErrForbidden
	}
	raw, err := json.Marshal(ref)
	return string(raw), err
}

// loadLedger rebuilds the research ledger for one project. It is read inside the
// caller's transaction so a run sees a consistent picture with the actions it is
// about to take.
func loadLedger(ctx context.Context, tx *sql.Tx, project, runID int64) (*question.Ledger, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT key, statement, lenses, origin, raised_by, checks, state, reason, raised_ref
		FROM r1_questions WHERE project=$1 AND run_id=$2 ORDER BY key`, project, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var questions []question.Question
	for rows.Next() {
		var (
			q                      question.Question
			lenses, checks, raised []byte
			origin, state          string
		)
		if err = rows.Scan(&q.Key, &q.Statement, &lenses, &origin, &q.RaisedBy, &checks, &state, &q.Reason, &raised); err != nil {
			return nil, err
		}
		if q.RaisedRef, err = readQuestionRef(raised, project, runID); err != nil {
			return nil, err
		}
		q.Origin, q.State = question.Origin(origin), question.State(state)
		if err = json.Unmarshal(lenses, &q.Lenses); err != nil {
			return nil, platform.Reason(platform.ErrInvalid, "stored_lenses_are_malformed")
		}
		if q.Checks, err = question.DecodeChecks(checks); err != nil {
			return nil, err
		}
		questions = append(questions, q)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(questions) == 0 {
		return question.NewLedger(), nil
	}
	events, err := loadEvents(ctx, tx, project, runID)
	if err != nil {
		return nil, err
	}
	return question.Restore(questions, events)
}

func loadEvents(ctx context.Context, tx *sql.Tx, project, runID int64) ([]question.Event, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT seq, kind, question_key, caused_by, check_kind, outcome, reason, evidence_ref
		FROM r1_question_events WHERE project=$1 AND run_id=$2 ORDER BY seq`, project, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []question.Event
	for rows.Next() {
		var (
			e                        question.Event
			kind, check, outcomeText string
			ref                      []byte
		)
		if err = rows.Scan(&e.Seq, &kind, &e.QuestionKey, &e.CausedBy, &check, &outcomeText, &e.Reason, &ref); err != nil {
			return nil, err
		}
		if e.EvidenceRef, err = readQuestionRef(ref, project, runID); err != nil {
			return nil, err
		}
		e.Kind = question.EventKind(kind)
		e.Check = question.CheckKind(check)
		e.Outcome = question.Outcome(outcomeText)
		events = append(events, e)
	}
	return events, rows.Err()
}

// saveLedger writes the whole ledger. Question rows are upserted; events are
// insert-once by sequence, so a retry after a failed transaction cannot duplicate
// history. Nothing is deleted: a question that was answered and later reopened
// keeps both facts.
func saveLedger(ctx context.Context, tx *sql.Tx, project, runID int64, ledger *question.Ledger) error {
	if ledger == nil {
		return nil
	}
	events := ledger.Events()
	for _, q := range ledger.All() {
		raised, err := questionRefValue(q.RaisedRef, project, runID)
		if err != nil {
			return err
		}
		lenses, err := json.Marshal(q.Lenses)
		if err != nil {
			return err
		}
		if q.Lenses == nil {
			lenses = []byte("[]")
		}
		checks, err := question.EncodeChecks(q.Checks)
		if err != nil {
			return err
		}
		// Read the current row under a row lock: two saves of the same ledger must
		// not interleave, or the older transaction could clear fresh evidence.
		var stored []byte
		var storedState, storedReason string
		switch err := tx.QueryRowContext(ctx,
			`SELECT checks, state, reason FROM r1_questions WHERE project=$1 AND run_id=$2 AND key=$3 FOR UPDATE`,
			project, runID, q.Key).Scan(&stored, &storedState, &storedReason); {
		case err == nil:
			// Read the event frontier only after acquiring the question row lock.
			// A writer that waited behind another reopen must not treat that
			// already-committed reopen as fresh authority for a stale snapshot.
			var lastSeq int
			if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(seq),0) FROM r1_question_events WHERE project=$1 AND run_id=$2", project, runID).Scan(&lastSeq); err != nil {
				return err
			}
			var updates []question.Event
			for _, event := range events {
				if event.Seq > lastSeq && event.QuestionKey == q.Key &&
					(event.Kind == question.EventChecked || event.Kind == question.EventReopened ||
						event.Kind == question.EventCorrected) {
					updates = append(updates, event)
				}
			}
			if checks, err = mergeChecks(stored, checks, updates...); err != nil {
				return err
			}
			// Only a newly appended reopen or correction may change a settled
			// question. Historical events cannot authorize a stale snapshot.
			if storedState != string(question.Open) && string(q.State) != storedState {
				if !hasReopenAfter(ledger, q.Key, lastSeq) && !hasCorrectionAfter(ledger, q.Key, lastSeq) {
					q.State = question.State(storedState)
					q.Reason = storedReason
					if frozen, freezeErr := question.DecodeChecks(stored); freezeErr == nil {
						if checks, freezeErr = question.EncodeChecks(frozen); freezeErr != nil {
							return freezeErr
						}
					}
				}
			}
			// A stale concluded snapshot cannot close a question that has already
			// been reopened. Only a conclusion event appended after the database's
			// current event sequence may close that open row.
			if storedState == string(question.Open) && q.State != question.Open && !hasConclusionAfter(ledger, q.Key, lastSeq) {
				q.State = question.Open
				q.Reason = storedReason
				if frozen, freezeErr := question.DecodeChecks(stored); freezeErr == nil {
					if checks, freezeErr = question.EncodeChecks(frozen); freezeErr != nil {
						return freezeErr
					}
				}
			}
		case errors.Is(err, sql.ErrNoRows):
			if q.RaisedRef == nil {
				return platform.Reason(platform.ErrInvalid, "new_question_requires_fixed_evidence")
			}
		default:
			return err
		}
		row, err := tx.ExecContext(ctx, `
			INSERT INTO r1_questions (project, run_id, key, statement, lenses, origin, raised_by, checks, state, reason, raised_ref)
			VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7,$8::jsonb,$9,$10,$11::jsonb)
			ON CONFLICT (project, run_id, key) DO UPDATE SET
				statement=EXCLUDED.statement, lenses=EXCLUDED.lenses, origin=EXCLUDED.origin,
				raised_by=EXCLUDED.raised_by, checks=EXCLUDED.checks, state=EXCLUDED.state,
				reason=EXCLUDED.reason, revision=r1_questions.revision+1, updated_at=now()
			WHERE r1_questions.raised_ref IS NOT DISTINCT FROM EXCLUDED.raised_ref
			  AND r1_questions.raised_by=EXCLUDED.raised_by`,
			project, runID, q.Key, q.Statement, string(lenses), string(q.Origin), q.RaisedBy,
			string(checks), string(q.State), q.Reason, raised)
		if err != nil {
			return err
		}
		if n, err := row.RowsAffected(); err != nil || n != 1 {
			return platform.Reason(platform.ErrConflict, "question_origin_changed")
		}
	}
	for _, e := range events {
		ref, err := questionRefValue(e.EvidenceRef, project, runID)
		if err != nil {
			return err
		}
		// A conflict here means two different histories claimed the same number.
		// Ignoring it would drop an event silently, so it is an error instead.
		result, err := tx.ExecContext(ctx, `
			INSERT INTO r1_question_events (project, run_id, seq, kind, question_key, caused_by, check_kind, outcome, reason,evidence_ref)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb) ON CONFLICT (project, run_id, seq) DO NOTHING`,
			project, runID, e.Seq, string(e.Kind), e.QuestionKey, e.CausedBy,
			string(e.Check), string(e.Outcome), e.Reason, ref)
		if err != nil {
			return err
		}
		written, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if written == 1 {
			continue
		}
		// The row already exists. Re-saving the same history is normal (the whole
		// ledger is written each round), so an identical event is accepted; only a
		// different event claiming the same number is a real conflict.
		var kind, key, causedBy, check, outcome, reason string
		var sameRef bool
		if err = tx.QueryRowContext(ctx, `
			SELECT kind, question_key, caused_by, check_kind, outcome, reason, evidence_ref IS NOT DISTINCT FROM $4::jsonb
			FROM r1_question_events WHERE project=$1 AND run_id=$2 AND seq=$3`,
			project, runID, e.Seq, ref).Scan(&kind, &key, &causedBy, &check, &outcome, &reason, &sameRef); err != nil {
			return err
		}
		if !sameRef || kind != string(e.Kind) || key != e.QuestionKey || causedBy != e.CausedBy ||
			check != string(e.Check) || outcome != string(e.Outcome) || reason != e.Reason {
			return platform.Reason(platform.ErrConflict, "question_event_sequence_conflict")
		}
	}
	return nil
}

// mergeChecks keeps every recorded check and lets a newer save only add evidence,
// never remove it. Without this, re-saving a stale snapshot would blank a check
// that had already been answered while the event history still claimed otherwise.
func mergeChecks(stored, incoming []byte, newEvents ...question.Event) ([]byte, error) {
	if len(stored) == 0 {
		return incoming, nil
	}
	previous, err := question.DecodeChecks(stored)
	if err != nil {
		return nil, err
	}
	next, err := question.DecodeChecks(incoming)
	if err != nil {
		return nil, err
	}
	reopened := false
	for _, event := range newEvents {
		if event.Kind == question.EventReopened {
			reopened = true
			break
		}
	}
	byKind := map[question.CheckKind]question.Check{}
	for _, check := range previous {
		byKind[check.Kind] = check
	}
	for i := range next {
		old, known := byKind[next[i].Kind]
		delete(byKind, next[i].Kind)
		if !known {
			if (next[i].Evidence != "" || next[i].Ref != nil) && !hasCheckEvent(newEvents, next[i]) {
				return nil, platform.Reason(platform.ErrConflict, "question_check_declared_without_event")
			}
			continue
		}
		if old.Evidence == "" {
			if next[i].Evidence != "" && !hasCheckEvent(newEvents, next[i]) {
				next[i] = old
			}
			continue
		}
		if next[i].Evidence == "" {
			if !reopened {
				next[i] = old
			}
		} else if !reflect.DeepEqual(next[i], old) {
			if !hasCheckEvent(newEvents, next[i]) {
				return nil, platform.Reason(platform.ErrConflict, "question_check_evidence_changed")
			}
		}
	}
	for _, missing := range byKind {
		if missing.Evidence != "" || missing.Ref != nil {
			return nil, platform.Reason(platform.ErrConflict, "question_check_evidence_removed")
		}
	}
	return question.EncodeChecks(next)
}

func hasCheckEvent(events []question.Event, check question.Check) bool {
	for _, event := range events {
		// A correction is the authorisation for a changed check on the same evidence.
		if event.EvidenceRef == nil || check.Ref == nil || *event.EvidenceRef != *check.Ref ||
			event.Check != check.Kind || event.Outcome != check.Outcome || event.CausedBy != check.Evidence {
			continue
		}
		// A checked event states the basis it rested on; a corrected event states
		// why the earlier reading changed, which is a different sentence.
		if event.Kind == question.EventChecked && event.Reason == check.Basis {
			return true
		}
		if event.Kind == question.EventCorrected {
			return true
		}
	}
	return false
}

// hasReopenAfter reports whether this save carries a newly appended reopen
// event. An older event already persisted must not authorize a stale snapshot.
func hasReopenAfter(ledger *question.Ledger, key string, lastSeq int) bool {
	for _, event := range ledger.Events() {
		if event.Seq > lastSeq && event.QuestionKey == key && event.Kind == question.EventReopened {
			return true
		}
	}
	return false
}

func hasCorrectionAfter(ledger *question.Ledger, key string, lastSeq int) bool {
	for _, event := range ledger.Events() {
		if event.Seq > lastSeq && event.QuestionKey == key && event.Kind == question.EventCorrected {
			return true
		}
	}
	return false
}

func hasConclusionAfter(ledger *question.Ledger, key string, lastSeq int) bool {
	for _, event := range ledger.Events() {
		if event.Seq <= lastSeq || event.QuestionKey != key {
			continue
		}
		switch event.Kind {
		case question.EventAnswered, question.EventRefuted, question.EventUnanswerable, question.EventUnresolved:
			return true
		}
	}
	return false
}
