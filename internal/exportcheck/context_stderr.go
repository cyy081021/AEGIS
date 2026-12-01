package exportcheck

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const maxInlineStderrBytes = 4096

// Only a recorded, bounded text capture may be pinned for inline delivery.
// Other captures keep the existing verified locator or gap representation.
func observedStderrPin(ctx context.Context, tx *sql.Tx, project int64, action Action, blobs artifact.Store) (*contextmanager.FixedSourceV2, error) {
	var id, version, size int64
	var sha string
	err := tx.QueryRowContext(ctx, `SELECT m.artifact_id,m.artifact_version,coalesce(b.byte_length,octet_length(v.content)),encode(v.sha256,'hex')
		FROM execution_output_members m
		JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(m.project_id,m.artifact_id,m.artifact_version)
		LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
		WHERE (m.project_id,m.execution_id,m.role,m.ordinal)=($1,$2,'stderr',0)`, project, action.ExecutionID).Scan(&id, &version, &size, &sha)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil || size < 1 || size > maxInlineStderrBytes {
		return nil, err
	}
	var capture bytes.Buffer
	metadata, err := blobs.StreamToTx(ctx, tx, project, id, version, &capture)
	if errors.Is(err, artifact.ErrIntegrity) {
		return nil, platform.Reason(platform.ErrConflict, "stderr_artifact_integrity")
	}
	if err != nil {
		return nil, err
	}
	if metadata.SHA256 != sha || int64(capture.Len()) != size {
		return nil, platform.ErrConflict
	}
	if !utf8.Valid(capture.Bytes()) {
		return nil, nil
	}
	pin := sourcePin("execution_output", id, version, action.contextRole("stderr"), size, sha)
	return &pin, nil
}
