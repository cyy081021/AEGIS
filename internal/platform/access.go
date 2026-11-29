package platform

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type actorKey struct{}

func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}
func Actor(ctx context.Context) string { s, _ := ctx.Value(actorKey{}).(string); return s }

var (
	ErrForbidden = errors.New("access denied")
	ErrInvalid   = errors.New("invalid input")
	ErrConflict  = errors.New("state conflict")
)

func Authorize(ctx context.Context, tx *sql.Tx, project int64, minRole string) error {
	var role string
	err := tx.QueryRowContext(ctx, "SELECT role FROM members WHERE project_id=$1 AND actor=$2 FOR SHARE", project, Actor(ctx)).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	rank := map[string]int{"viewer": 1, "editor": 2, "owner": 3}
	if rank[minRole] == 0 || rank[role] < rank[minRole] {
		return ErrForbidden
	}
	return nil
}

func Audit(ctx context.Context, tx *sql.Tx, project int64, action string, object int64) error {
	if Actor(ctx) == "" {
		return ErrForbidden
	}
	// Allocate event IDs in commit order within one project's cursor.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", project); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO audit_events(project_id,actor,action,object_id) VALUES ($1,$2,$3,$4)", project, Actor(ctx), action, object)
	return err
}

type Event struct {
	ID     int64     `json:"id"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Object int64     `json:"object_id"`
	Time   time.Time `json:"recorded_at"`
}

// ProjectEventProjection preserves the audit cursor and public workflow
// events without making private resource IDs into navigable project objects.
// The durable audit rows and their object identities remain intact.
const ProjectEventProjection = `SELECT a.project_id,a.id,a.actor,
	CASE WHEN starts_with(a.action,'coreb.invocation.signed_reference_') THEN 'coreb.invocation.input_rejected'
		WHEN starts_with(a.action,'coreb.invocation.result_use_') THEN 'coreb.invocation.receipt'
		ELSE a.action END AS action,
	CASE WHEN a.action='context.freeze'
		OR (a.action LIKE 'coreb.invocation.%' AND EXISTS (
		    SELECT 1 FROM workflow_step_invocations l
		    WHERE (l.project_id,l.invocation_id)=(a.project_id,a.object_id)))
		OR ((a.action LIKE 'coreb.conversation.%' OR a.action='coreb.history.summary') AND EXISTS (
		    SELECT 1 FROM coreb_invocations i JOIN workflow_step_invocations l
		      ON (l.project_id,l.invocation_id)=(i.project_id,i.id)
		    WHERE (i.project_id,i.conversation_id)=(a.project_id,a.object_id)))
		OR (a.action LIKE 'coreb.invocation.%' AND EXISTS (
		    SELECT 1 FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		    JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
		    WHERE (i.project_id,i.id)=(a.project_id,a.object_id)
		      AND m.contracts->'provider_protocol_ref'->>'key'='local-chat-json-signed-reference'))
		OR (a.action LIKE 'coreb.conversation.%' AND EXISTS (
		    SELECT 1 FROM coreb_conversations c JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
		    WHERE (c.project_id,c.id)=(a.project_id,a.object_id)
		      AND m.contracts->'provider_protocol_ref'->>'key'='local-chat-json-signed-reference'))
		THEN 0 ELSE a.object_id END AS object_id,a.recorded_at FROM audit_events a`

func Events(ctx context.Context, db *sql.DB, project, after int64) ([]Event, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = Authorize(ctx, tx, project, "viewer"); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,actor,action,object_id,recorded_at FROM ("+ProjectEventProjection+") e WHERE project_id=$1 AND id>$2 ORDER BY id LIMIT 100", project, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err = rows.Scan(&e.ID, &e.Actor, &e.Action, &e.Object, &e.Time); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("audit read: %w", err)
	}
	return out, tx.Commit()
}
