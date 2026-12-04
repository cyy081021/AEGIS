package coreb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// AcceptedTimeout bounds admission-to-dispatch, independently of provider I/O.
const AcceptedTimeout = 120 * time.Second

// ExpireAccepted settles an abandoned pre-dispatch invocation without sending or
// replaying anything. The same advisory lock as invoke excludes a live owner;
// the row state is rechecked under lock before the audit and update commit.
func (s Store) ExpireAccepted(ctx context.Context, project, conversation, invocation int64) (bool, error) {
	if project <= 0 || conversation <= 0 || invocation <= 0 {
		return false, platform.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return false, err
	}
	// Do not contend for ownership of fresh admissions: dispatch uses a try-lock
	// and would otherwise abandon a healthy request if this poll won the race.
	var expired bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM coreb_invocations
		WHERE project_id=$1 AND conversation_id=$2 AND id=$3 AND state='accepted'
		AND created_at <= clock_timestamp()-($4 * interval '1 second'))`,
		project, conversation, invocation, int64(AcceptedTimeout/time.Second)).Scan(&expired); err != nil {
		return false, err
	}
	if !expired {
		return false, nil
	}
	var owned bool
	if err = tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('coreb:invocation:'||$1::text,0))`, invocation).Scan(&owned); err != nil {
		return false, err
	}
	if !owned {
		return false, nil
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT c.id FROM coreb_conversations c
		JOIN project_member_epochs e ON e.project_id=c.project_id AND e.actor=c.actor
		WHERE c.project_id=$1 AND c.id=$2 AND c.actor=$3 AND c.state='open'
		AND e.present AND e.generation=c.actor_generation FOR UPDATE OF c SKIP LOCKED`,
		project, conversation, platform.Actor(ctx)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM coreb_invocations
		WHERE project_id=$1 AND conversation_id=$2 AND id=$3 AND state='accepted'
		AND created_at <= clock_timestamp()-($4 * interval '1 second')
		FOR UPDATE SKIP LOCKED`, project, conversation, invocation, int64(AcceptedTimeout/time.Second)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = settleAcceptedTimeout(ctx, tx, project, invocation); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// Call only while holding the invocation owner lock and its conversation row.
func settleAcceptedTimeout(ctx context.Context, tx *sql.Tx, project, invocation int64) (bool, error) {
	result, err := tx.ExecContext(ctx, `UPDATE coreb_invocations SET state='timed_out',finished_at=clock_timestamp()
		WHERE project_id=$1 AND id=$2 AND state='accepted'
		AND created_at <= clock_timestamp()-($3 * interval '1 second')`, project, invocation, int64(AcceptedTimeout/time.Second))
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if err = platform.Audit(ctx, tx, project, "coreb.invocation.accepted_timeout", invocation); err != nil {
		return false, err
	}
	return true, nil
}
