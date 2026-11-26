package platform

import (
	"context"
	"database/sql"
	"errors"
)

// MemberEpoch locks the same membership row as a role change before reading its generation.
func MemberEpoch(ctx context.Context, tx *sql.Tx, project int64, actor, minRole string) (int64, error) {
	if err := Authorize(WithActor(ctx, actor), tx, project, minRole); err != nil {
		return 0, err
	}
	var generation int64
	err := tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present FOR SHARE`, project, actor).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrForbidden
	}
	return generation, err
}

type reasonError struct {
	base error
	code string
}

func (e reasonError) Error() string      { return e.base.Error() + ": " + e.code }
func (e reasonError) Unwrap() error      { return e.base }
func (e reasonError) SafeReason() string { return e.code }

// Reason attaches a public, constant contract identifier to a classified failure.
func Reason(base error, code string) error { return reasonError{base, code} }
