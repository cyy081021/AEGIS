package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Only authenticated conversation/invocation ledger readers call this helper.
func describeLifecycleOutput(ctx context.Context, tx *sql.Tx, p, id int64, out map[string]any) error {
	var receipt, storage, reason, finish string
	var total int64
	var digest, signedHTTP []byte
	var signedBytes sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT receipt,storage,bytes_seen,sha256,reason,model_finish,signed_http,signed_body_bytes
		FROM corec2_invocation_outputs WHERE project_id=$1 AND invocation_id=$2`, p, id).
		Scan(&receipt, &storage, &total, &digest, &reason, &finish, &signedHTTP, &signedBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	meta := map[string]any{"version": 1, "representation": "raw_provider_envelope", "receipt": receipt, "storage": storage, "bytes_seen": total, "reason": reason, "model_finish": finish}
	if receipt == "complete" {
		meta["byte_length"] = total
		meta["sha256"] = hex.EncodeToString(digest)
	}
	if signedHTTP != nil {
		meta["signed_http"] = json.RawMessage(signedHTTP)
		meta["stored_byte_length"] = signedBytes.Int64
		if storage != "unavailable" {
			meta["byte_length"] = signedBytes.Int64
			meta["sha256"] = hex.EncodeToString(digest)
		}
	}
	if storage != "unavailable" {
		meta["range_path"] = fmt.Sprintf("/v1/projects/%d/invocations/%d/output", p, id)
		out["input_evidence"] = "response_recorded"
	} else {
		out["input_evidence"] = "dispatch_checkpoint"
	}
	if signedHTTP != nil {
		out["input_evidence"] = "response_recorded"
	}
	out["output_receipt"] = meta
	return nil
}

type outputWindow struct {
	start  int64
	limit  int
	read   int64
	buffer bytes.Buffer
	digest hash.Hash
}

func (w *outputWindow) Write(p []byte) (int, error) {
	lo := max(int64(0), w.start-w.read)
	hi := min(int64(len(p)), w.start+int64(w.limit)-w.read)
	if hi > lo {
		w.buffer.Write(p[lo:hi])
	}
	w.digest.Write(p)
	w.read += int64(len(p))
	return len(p), nil
}
func requestedOutput(r *http.Request) (*outputWindow, error) {
	w := &outputWindow{limit: 4096, digest: sha256.New()}
	for k, v := range r.URL.Query() {
		if len(v) != 1 {
			return nil, platform.ErrInvalid
		}
		n, e := strconv.ParseInt(v[0], 10, 64)
		if e != nil || n < 0 {
			return nil, platform.ErrInvalid
		}
		switch k {
		case "limit":
			if n < 1 || n > 65536 {
				return nil, platform.ErrInvalid
			}
			w.limit = int(n)
		case "offset":
			if n > 1<<60 {
				return nil, platform.ErrInvalid
			}
			w.start = n
		default:
			return nil, platform.ErrInvalid
		}
	}
	return w, nil
}

func registerLifecycleOutputs(add routeAdder, db *sql.DB, blobs artifact.Store) {
	const root = "/v1/projects/{project}"
	add("GET "+root+"/invocations/{invocation}/output", 200, outputRange(db, blobs, true))
	add("GET "+root+"/artifacts/{artifact}/versions/{version}/range", 200, outputRange(db, blobs, false))
}

func outputRange(db *sql.DB, blobs artifact.Store, private bool) endpoint {
	return func(r *http.Request) (any, error) {
		w, err := requestedOutput(r)
		if err != nil {
			return nil, err
		}
		ctx, p := r.Context(), pathID(r, "project")
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
			return nil, err
		}
		result := map[string]any{"project_id": p, "integrity_basis": "registered_sha256"}
		var length int64
		var expected string
		if private {
			id := pathID(r, "invocation")
			var conversation int64
			err = tx.QueryRowContext(ctx, `SELECT c.id FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
               JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(c.project_id,c.actor,c.actor_generation)
               WHERE i.project_id=$1 AND i.id=$2 AND c.actor=$3 AND e.present AND i.actor_generation=e.generation`, p, id, platform.Actor(ctx)).Scan(&conversation)
			if err != nil {
				return nil, err
			}
			if err = coreb.CheckInvocationHistoryAccess(ctx, tx, p, id); err != nil {
				return nil, err
			}
			ref, err := readPrivateOutput(ctx, tx, blobs, p, id, w)
			if err != nil {
				return nil, err
			}
			length, expected = ref.length, ref.digest
			if ref.legacy {
				result["integrity_basis"] = "legacy_read_time_sha256"
			}
			result["invocation_id"], result["conversation_id"], result["version"] = id, conversation, 1
			result["source_kind"] = "provider_envelope"
			result["source_representation"] = "raw_provider_envelope"
		} else {
			id, v := pathID(r, "artifact"), pathID(r, "version")
			meta, e := blobs.StreamToTx(ctx, tx, p, id, v, w)
			if e != nil {
				return nil, e
			}
			parent, lineage, e := contextmanager.FixedOutputParents(ctx, tx, p, id, v)
			if e != nil {
				return nil, e
			}
			result["artifact_id"], result["version"], result["source_kind"] = id, v, "artifact"
			result["source_representation"] = "original_bytes"
			if parent != nil {
				result["execution_output"], result["parents"] = parent, lineage
				result["source_kind"] = "execution_output"
				if parent.Role == "parsed" {
					result["source_representation"] = "converted_text"
				}
			}
			length, expected = int64(meta.ByteLength), meta.SHA256
		}
		if length != w.read || hex.EncodeToString(w.digest.Sum(nil)) != expected {
			return nil, errors.New("output integrity mismatch")
		}
		if w.start > length {
			return nil, platform.Reason(platform.ErrInvalid, "invalid_offset")
		}
		data := w.buffer.Bytes()
		result["representation"] = "excerpt"
		if w.start == 0 && int64(len(data)) == length {
			result["representation"] = "original"
		}
		result["offset"], result["end"], result["byte_length"] = w.start, w.start+int64(len(data)), length
		result["sha256"], result["excerpt_sha256"] = expected, fmt.Sprintf("%x", sha256.Sum256(data))
		if data == nil {
			data = []byte{}
		}
		result["content_base64"] = data
		return result, tx.Commit()
	}
}

type outputIntegrity struct {
	length int64
	digest string
	legacy bool
}

func readPrivateOutput(ctx context.Context, tx *sql.Tx, blobs artifact.Store, p, id int64, w io.Writer) (outputIntegrity, error) {
	var storage string
	var length int64
	var sha, inline []byte
	var key sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT coalesce(o.storage,'legacy'),coalesce(o.signed_body_bytes,o.bytes_seen,octet_length(i.raw_result),0),
        o.sha256,o.storage_key,i.raw_result FROM coreb_invocations i LEFT JOIN corec2_invocation_outputs o ON(o.project_id,o.invocation_id)=(i.project_id,i.id)
        WHERE i.project_id=$1 AND i.id=$2`, p, id).Scan(&storage, &length, &sha, &key, &inline)
	if err != nil {
		return outputIntegrity{}, err
	}
	switch storage {
	case "legacy":
		if inline == nil {
			return outputIntegrity{}, sql.ErrNoRows
		}
		d := sha256.Sum256(inline)
		sha = d[:]
		fallthrough
	case "inline":
		_, err = w.Write(inline)
	case "file_sha256":
		if blobs.BlobStore == nil {
			return outputIntegrity{}, errors.New("output store unavailable")
		}
		err = blobs.BlobStore.ReadTo(ctx, key.String, length, sha, w)
	default:
		return outputIntegrity{}, platform.Reason(platform.ErrConflict, "output_unavailable")
	}
	return outputIntegrity{length: length, digest: hex.EncodeToString(sha), legacy: storage == "legacy"}, err
}
