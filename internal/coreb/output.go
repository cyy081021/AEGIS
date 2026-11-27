package coreb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// recordResponse is called only after the post-dispatch actor, grant and
// imported-history checks. Manifest, draft, terminal state and audit commit together.
func (s Store) recordResponse(ctx context.Context, tx *sql.Tx, p pending, reply agentruntime.ContractReply) (bool, error) {
	if err := recordCloudResponse(ctx, tx, p, reply.Cloud); err != nil {
		return false, err
	}
	var inline any
	var digest []byte
	var key *string
	storage, reason := "unavailable", reply.Receipt
	if reply.Receipt == "complete" {
		h := sha256.Sum256(reply.Envelope)
		digest, reason = h[:], ""
		switch {
		case len(reply.Envelope) <= agentruntime.InlineResponseBytes:
			inline, storage = reply.Envelope, "inline"
		case s.Blobs.BlobStore == nil:
			reason = "store_unavailable"
		default:
			obj, err := s.Blobs.PutBlobTx(ctx, tx, p.project, bytes.NewReader(reply.Envelope), reply.BytesSeen)
			switch {
			case errors.Is(err, platform.ErrInvalid):
				reason = "storage_limit"
			case err != nil:
				reason = "archive_failed"
			case !bytes.Equal(obj.SHA256, digest) || obj.ByteLength != reply.BytesSeen:
				return false, errors.New("invocation output: storage digest mismatch")
			default:
				key, storage = &obj.Key, "file_sha256"
			}
		}
	}
	if reply.Receipt != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO corec2_invocation_outputs(project_id,invocation_id,receipt,storage,bytes_seen,sha256,storage_key,reason,model_finish)
          VALUES($1,$2,$3,$4,$5,NULLIF($6::bytea,''::bytea),$7,$8,$9)`, p.project, p.invocation, reply.Receipt, storage, reply.BytesSeen, digest, key, reason, reply.ModelFinish); err != nil {
			return false, err
		}
	}
	var selectionValidation any
	if reply.SelectionValidation != nil {
		data, err := json.Marshal(reply.SelectionValidation)
		if err != nil {
			return false, err
		}
		selectionValidation = string(data)
	}
	_, err := tx.ExecContext(ctx, `UPDATE coreb_invocations SET raw_result=$3,provider_prompt_tokens=$4,selector_wire_result=$5::jsonb WHERE project_id=$1 AND id=$2`,
		p.project, p.invocation, inline, reply.PromptTokens, selectionValidation)
	return reply.Receipt == "complete" && storage == "unavailable", err
}
