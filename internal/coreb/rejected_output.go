package coreb

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// RejectedOutput returns the raw provider reply of an invocation that was refused,
// together with the fact that the reply was stored whole.
//
// A correction turn may only be offered when the original reply is still readable
// byte for byte: a truncated or absent receipt is a different failure, and echoing
// a guess back to the model would be worse than stopping. Callers must already be
// inside a transaction that holds the run's fence; the history access check is
// repeated here so a read cannot be widened by the caller's context.
func RejectedOutput(ctx context.Context, tx *sql.Tx, project, invocation int64) ([]byte, bool, error) {
	var raw sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT raw_result FROM coreb_invocations WHERE project_id=$1 AND id=$2`,
		project, invocation).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, false, platform.Reason(platform.ErrConflict, "invocation_unknown")
	}
	if err != nil {
		return nil, false, err
	}
	if err := CheckInvocationHistoryAccess(ctx, tx, project, invocation); err != nil {
		return nil, false, err
	}
	if !raw.Valid || raw.String == "" {
		return nil, false, nil
	}
	// raw_result keeps the provider envelope. A correction may only quote the
	// draft itself, so an envelope we cannot read is reported as incomplete rather
	// than echoed back whole.
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(raw.String), &envelope); err != nil || len(envelope.Choices) != 1 ||
		envelope.Choices[0].Message.Content == "" {
		return nil, false, nil
	}
	return []byte(envelope.Choices[0].Message.Content), true, nil
}
