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

const Schema = `CREATE TABLE IF NOT EXISTS audit_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL REFERENCES projects(id), actor text NOT NULL,
 action text NOT NULL, object_id bigint NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS audit_project_idx ON audit_events(project_id,id);`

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

func Events(ctx context.Context, db *sql.DB, project, after int64) ([]Event, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = Authorize(ctx, tx, project, "viewer"); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,actor,action,object_id,recorded_at FROM audit_events WHERE project_id=$1 AND id>$2 ORDER BY id LIMIT 100", project, after)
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
