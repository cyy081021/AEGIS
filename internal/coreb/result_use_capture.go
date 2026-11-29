package coreb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const signedResultUse = "signed-result-use@1"
const signedReceiptConflictEvent = "coreb.invocation.result_use_receipt_conflict"

var errSignedReceiptIntegrity = errors.New("signed response receipt identity or integrity mismatch")

type signedStoredResponse struct {
	request, kind, storage, key string
	storedBytes                 int64
	capturedAt                  time.Time
	sha, raw, inline            []byte
	meta                        agentruntime.SignedHTTPReceipt
}

func loadSignedResponse(ctx context.Context, tx *sql.Tx, p pending) (signedStoredResponse, error) {
	var response signedStoredResponse
	err := tx.QueryRowContext(ctx, `SELECT o.signed_request_sha256,o.receipt,o.storage,coalesce(o.storage_key,''),
		o.signed_body_bytes,o.signed_captured_at,o.sha256,o.signed_http,i.raw_result
		FROM corec2_invocation_outputs o JOIN coreb_invocations i ON (o.project_id,o.invocation_id)=(i.project_id,i.id)
		WHERE o.project_id=$1 AND o.invocation_id=$2`, p.project, p.invocation).
		Scan(&response.request, &response.kind, &response.storage, &response.key, &response.storedBytes,
			&response.capturedAt, &response.sha, &response.raw, &response.inline)
	return response, err
}

// Only headers and bytes actually obtained from this exchange may form T1.
func signedCaptureKind(r agentruntime.SignedHTTPReceipt) (string, error) {
	const receive = agentruntime.MaxResponseBytes
	if r.StatusCode < 100 || r.StatusCode > 599 || r.BodyBytes < 0 || r.BytesSeen < r.BodyBytes ||
		r.BodyBytes != int64(len(r.Body)) || r.BodyBytes > receive || r.BytesSeen > receive+1 {
		return "", errSignedReceiptIntegrity
	}
	if r.BodyStatus == "not_read" {
		if r.BodyBytes == 0 && r.BytesSeen == 0 && r.SHA256 == "" && r.StatusCode != http.StatusOK {
			return "http_status_only", nil
		}
		return "", errSignedReceiptIntegrity
	}
	if requestHash(r.Body) != r.SHA256 {
		return "", errSignedReceiptIntegrity
	}
	switch r.BodyStatus {
	case "complete", "transport_incomplete":
		if r.BytesSeen == r.BodyBytes {
			return r.BodyStatus, nil
		}
	case "receive_limit":
		if r.BytesSeen == r.BodyBytes+1 {
			return r.BodyStatus, nil
		}
	}
	return "", errSignedReceiptIntegrity
}

func (s Store) captureSignedExchange(conn *sql.Conn, p pending, request string, reply agentruntime.ContractReply) bool {
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithTimeout(platform.WithActor(context.Background(), p.actor), 10*time.Second)
		err := s.captureSignedResponse(ctx, conn, p, request, reply)
		cancel()
		if err == nil {
			return true
		}
		if errors.Is(err, errSignedReceiptIntegrity) {
			return false
		}
	}
	return false
}

// captureSignedResponse is Tx 1. It cannot write a model result, even when a
// late response arrives after Stop chose an authoritative terminal state.
func (s Store) captureSignedResponse(ctx context.Context, conn *sql.Conn, p pending, request string, reply agentruntime.ContractReply) error {
	if reply.SignedHTTP == nil || reply.SignedHTTP.StatusCode == 0 {
		return nil
	}
	capture := *reply.SignedHTTP
	kind, err := signedCaptureKind(capture)
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var pinned string
	var dispatched bool
	err = tx.QueryRowContext(ctx, `SELECT coalesce(i.wire_request_sha256,''),EXISTS (
		SELECT FROM audit_events a WHERE a.project_id=i.project_id AND a.object_id=i.id AND a.action='coreb.invocation.dispatch')
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		WHERE (i.project_id,i.id,i.conversation_id,c.actor,i.result_use_contract)=($1,$2,$3,$4,$5)
		FOR UPDATE OF i`, p.project, p.invocation, p.conversation, p.actor, signedResultUse).Scan(&pinned, &dispatched)
	if err != nil {
		return err
	}
	if !dispatched || pinned == "" {
		return errSignedReceiptIntegrity
	}
	if pinned != request {
		if err = auditSignedReceiptConflict(ctx, tx, p); err != nil {
			return err
		}
		return tx.Commit()
	}
	prior, err := loadSignedResponse(ctx, tx, p)
	if err == nil {
		if err = json.Unmarshal(prior.raw, &prior.meta); err == nil &&
			prior.request == request && prior.meta.StatusCode == capture.StatusCode &&
			prior.meta.BodyStatus == capture.BodyStatus && prior.meta.ErrorClass == capture.ErrorClass &&
			prior.meta.BytesSeen == capture.BytesSeen && prior.meta.BodyBytes == capture.BodyBytes && prior.meta.SHA256 == capture.SHA256 {
			return tx.Commit()
		}
		if err = auditSignedReceiptConflict(ctx, tx, p); err != nil {
			return err
		}
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	metadata, err := json.Marshal(capture)
	if err != nil {
		return err
	}
	storage, why, key, saved := "unavailable", "body_not_read", "", int64(0)
	var sha, inline []byte
	if kind != "http_status_only" {
		h := sha256.Sum256(capture.Body)
		sha, saved = h[:], capture.BodyBytes
		switch {
		case capture.BodyBytes <= agentruntime.InlineResponseBytes:
			inline, storage, why = append([]byte{}, capture.Body...), "inline", ""
		case s.Blobs.BlobStore == nil:
			why, saved = "store_unavailable", 0
		default:
			obj, putErr := s.Blobs.PutBlobTx(ctx, tx, p.project, bytes.NewReader(capture.Body), capture.BodyBytes)
			switch {
			case errors.Is(putErr, platform.ErrInvalid):
				why, saved = "storage_limit", 0
			case putErr != nil:
				why, saved = "archive_failed", 0
			case obj.ByteLength != capture.BodyBytes || !bytes.Equal(obj.SHA256, sha):
				return errSignedReceiptIntegrity
			default:
				key, storage, why = obj.Key, "file_sha256", ""
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO corec2_invocation_outputs(project_id,invocation_id,receipt,storage,
		bytes_seen,sha256,storage_key,reason,model_finish,signed_request_sha256,signed_http,signed_body_bytes,signed_captured_at)
		VALUES($1,$2,$3,$4,$5,NULLIF($6::bytea,''::bytea),NULLIF($7,''),$8,$9,$10,$11::jsonb,$12,clock_timestamp())`,
		p.project, p.invocation, kind, storage, capture.BytesSeen, sha, key, why, reply.ModelFinish, request, string(metadata), saved); err != nil {
		return err
	}
	if inline != nil {
		if _, err = tx.ExecContext(ctx, `UPDATE coreb_invocations SET raw_result=$3 WHERE project_id=$1 AND id=$2`, p.project, p.invocation, inline); err != nil {
			return err
		}
	}
	if err = platform.Audit(ctx, tx, p.project, "coreb.invocation.result_use_receipt", p.invocation); err != nil {
		return err
	}
	return tx.Commit()
}

func auditSignedReceiptConflict(ctx context.Context, tx *sql.Tx, p pending) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM audit_events WHERE project_id=$1 AND object_id=$2 AND action=$3)`,
		p.project, p.invocation, signedReceiptConflictEvent).Scan(&exists); err != nil || exists {
		return err
	}
	return platform.Audit(ctx, tx, p.project, signedReceiptConflictEvent, p.invocation)
}

func (s Store) restoreSignedResponse(ctx context.Context, r *signedStoredResponse) error {
	if err := json.Unmarshal(r.raw, &r.meta); err != nil {
		return errSignedReceiptIntegrity
	}
	switch r.storage {
	case "inline":
		r.meta.Body = r.inline
	case "file_sha256":
		if s.Blobs.BlobStore == nil || r.storedBytes > agentruntime.MaxResponseBytes || r.storedBytes <= agentruntime.InlineResponseBytes {
			return errSignedReceiptIntegrity
		}
		var body bytes.Buffer
		if err := s.Blobs.BlobStore.ReadTo(ctx, r.key, r.storedBytes, r.sha, &body); err != nil {
			return err
		}
		r.meta.Body = body.Bytes()
	case "unavailable":
		if r.kind == "http_status_only" && r.meta.BodyStatus == "not_read" && r.storedBytes == 0 && len(r.sha) == 0 {
			_, err := signedCaptureKind(r.meta)
			return err
		}
		return errSignedReceiptIntegrity
	default:
		return errSignedReceiptIntegrity
	}
	kind, err := signedCaptureKind(r.meta)
	if err != nil || kind != r.kind || r.storedBytes != r.meta.BodyBytes || hex.EncodeToString(r.sha) != r.meta.SHA256 {
		return errSignedReceiptIntegrity
	}
	return nil
}
