package coreb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// RejectedOutput returns a verified rejected draft from either inline storage
// or SHA-256 blob storage (for large reasoning envelopes).
func (s Store) RejectedOutput(ctx context.Context, tx *sql.Tx, project, invocation int64) ([]byte, bool, error) {
	return readRejectedReceiptWithBlobs(ctx, tx, project, invocation, false, s.Blobs.BlobStore)
}

// RejectedOutput returns a draft only when the invocation has a complete,
// inline receipt whose bytes and provider envelope can be verified in place.
// Callers must already hold the run fence; access and consent are rechecked here.
func RejectedOutput(ctx context.Context, tx *sql.Tx, project, invocation int64) ([]byte, bool, error) {
	return readRejectedOutput(ctx, tx, project, invocation)
}

// RejectedDSML returns verified public text for a format-only re-ask. It never
// decodes tags, arguments or citations and is not an executable draft.
func RejectedDSML(ctx context.Context, tx *sql.Tx, project, invocation int64) ([]byte, bool, error) {
	return readRejectedReceipt(ctx, tx, project, invocation, true)
}

// RejectedIncompleteOutput checks whether an invalid_output invocation ended
// with a verified provider envelope that was truncated (finish_reason="length")
// or returned blank public content (finish_reason="stop" with whitespace-only
// content). It returns the verified SHA-256 hex digest and kind ("truncated" or
// "blank"), never decoding partial output or reasoning into a draft.
func (s Store) RejectedIncompleteOutput(ctx context.Context, tx *sql.Tx, project, invocation int64) (string, string, bool, error) {
	if err := platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return "", "", false, err
	}
	var state, owner, model, provider, resultUse string
	var frozenDeployment sql.NullString
	var ownerGeneration, invocationGeneration int64
	var raw sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT i.state,c.actor,c.actor_generation,i.actor_generation,i.model,i.provider,
		coalesce(i.result_use_contract,''),d.deployment::text,i.raw_result
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		LEFT JOIN coreb_provider_dispatches d ON (d.project_id,d.invocation_id)=(i.project_id,i.id)
		WHERE i.project_id=$1 AND i.id=$2 AND c.actor=$3`, project, invocation, platform.Actor(ctx)).Scan(
		&state, &owner, &ownerGeneration, &invocationGeneration, &model, &provider, &resultUse, &frozenDeployment, &raw)
	if err == sql.ErrNoRows {
		return "", "", false, platform.Reason(platform.ErrConflict, "invocation_unknown")
	}
	if err != nil {
		return "", "", false, err
	}
	var currentGeneration int64
	err = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, project, owner).Scan(&currentGeneration)
	if err == sql.ErrNoRows {
		return "", "", false, platform.ErrForbidden
	}
	if err != nil {
		return "", "", false, err
	}
	if owner != platform.Actor(ctx) || ownerGeneration != currentGeneration || invocationGeneration != currentGeneration {
		return "", "", false, platform.ErrForbidden
	}
	if err = CheckInvocationHistoryAccess(ctx, tx, project, invocation); err != nil {
		return "", "", false, err
	}
	var receipt, storage string
	var finish, storageKey, signedHTTP sql.NullString
	var bytesSeen int64
	var digest []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt,storage,bytes_seen,sha256,storage_key,model_finish,signed_http::text
		FROM corec2_invocation_outputs WHERE project_id=$1 AND invocation_id=$2`, project, invocation).Scan(
		&receipt, &storage, &bytesSeen, &digest, &storageKey, &finish, &signedHTTP)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	if state != "invalid_output" || receipt != "complete" || signedHTTP.Valid || resultUse != "" ||
		(finish.String != "length" && finish.String != "stop") || len(digest) != sha256.Size {
		return "", "", false, nil
	}
	var envelopeBytes []byte
	switch storage {
	case "inline":
		if !raw.Valid {
			return "", "", false, nil
		}
		envelopeBytes = []byte(raw.String)
	case "file_sha256":
		if !storageKey.Valid || s.Blobs.BlobStore == nil || bytesSeen <= agentruntime.InlineResponseBytes || bytesSeen > agentruntime.MaxResponseBytes {
			return "", "", false, nil
		}
		var buf bytes.Buffer
		if err := s.Blobs.BlobStore.ReadTo(ctx, storageKey.String, bytesSeen, digest, &buf); err != nil {
			return "", "", false, nil
		}
		envelopeBytes = buf.Bytes()
	default:
		return "", "", false, nil
	}
	kind, ok := verifiedIncompleteEnvelope(envelopeBytes, provider, model, []byte(frozenDeployment.String), frozenDeployment.Valid, bytesSeen, digest, finish.String)
	if !ok {
		return "", "", false, nil
	}
	return hex.EncodeToString(digest), kind, true, nil
}

// InterruptedRequest verifies the saved request in the owner's review snapshot.
// Return only input identities, never their content, the rejected output or
// usable evidence handles. A request record alone doesn't establish transport.
func (s Store) InterruptedRequest(ctx context.Context, tx *sql.Tx, project, conversation, invocation, snapshot int64, state string) ([]contextmanager.FixedSourceV2, int, error) {
	switch state {
	case "invalid_output", "provider_error", "refused", "timed_out", "unknown":
	default:
		return nil, 0, platform.ErrInvalid
	}
	sources, err := s.deliveredFixedCitations(ctx, tx, project, conversation, invocation, snapshot, state)
	if err != nil {
		return nil, 0, err
	}
	pins := make([]contextmanager.FixedSourceV2, len(sources))
	for i, source := range sources {
		// Preserve the full source count for diagnostics. Only a complete
		// required artifact can identify an original for the reading report.
		ref := source.Source
		if ref.Kind == "artifact" && !ref.Optional && ref.Range != nil && ref.Range.Start == 0 &&
			ref.ByteLength > 0 && ref.Range.End == ref.ByteLength && int64(len(ref.Content)) == ref.ByteLength {
			pins[i] = ref.FixedSourceV2
		}
	}
	if state != "invalid_output" {
		return pins, 0, nil
	}
	index, err := rejectedFinishIndex(ctx, tx, project, conversation, invocation, len(pins))
	return pins, index, err
}

// A truncated or malformed reply cannot support a specific rejection diagnosis.
func rejectedFinishIndex(ctx context.Context, tx *sql.Tx, project, conversation, invocation int64, delivered int) (int, error) {
	raw, complete, err := readRejectedOutput(ctx, tx, project, invocation)
	if err != nil || !complete {
		return 0, err
	}
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil || step.Kind != agentruntime.StepFinish {
		return 0, nil
	}
	var pinBytes []byte
	var count int
	err = tx.QueryRowContext(ctx, `SELECT m.contracts->'result_schema_ref',i.source_count
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests m ON (m.project_id,m.id,m.profile_version)=(c.project_id,c.manifest_id,c.manifest_version)
		WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND c.actor=$4`,
		project, invocation, conversation, platform.Actor(ctx)).Scan(&pinBytes, &count)
	if err != nil {
		return 0, err
	}
	var pin agentruntime.ContractPin
	expected, _, ok := agentruntime.ResultContract(agentruntime.ResearchStep)
	if !ok || json.Unmarshal(pinBytes, &pin) != nil || pin != expected || count < 1 || count > agentruntime.MaxSourceCount || count != delivered {
		return 0, nil
	}
	return step.FirstExcessCitation(count), nil
}

func readRejectedOutput(ctx context.Context, tx *sql.Tx, project, invocation int64) ([]byte, bool, error) {
	return readRejectedReceipt(ctx, tx, project, invocation, false)
}

type blobReader interface {
	ReadTo(ctx context.Context, key string, expectedBytes int64, expectedSHA []byte, dst io.Writer) error
}

func readRejectedReceipt(ctx context.Context, tx *sql.Tx, project, invocation int64, dsml bool) ([]byte, bool, error) {
	return readRejectedReceiptWithBlobs(ctx, tx, project, invocation, dsml, nil)
}

func readRejectedReceiptWithBlobs(ctx context.Context, tx *sql.Tx, project, invocation int64, dsml bool, blobs blobReader) ([]byte, bool, error) {
	if err := platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return nil, false, err
	}
	var state, owner, model, provider, resultUse string
	var frozenDeployment sql.NullString
	var ownerGeneration, invocationGeneration int64
	var raw sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT i.state,c.actor,c.actor_generation,i.actor_generation,i.model,i.provider,
		coalesce(i.result_use_contract,''),d.deployment::text,i.raw_result
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		LEFT JOIN coreb_provider_dispatches d ON (d.project_id,d.invocation_id)=(i.project_id,i.id)
		WHERE i.project_id=$1 AND i.id=$2 AND c.actor=$3`, project, invocation, platform.Actor(ctx)).Scan(
		&state, &owner, &ownerGeneration, &invocationGeneration, &model, &provider, &resultUse, &frozenDeployment, &raw)
	if err == sql.ErrNoRows {
		return nil, false, platform.Reason(platform.ErrConflict, "invocation_unknown")
	}
	if err != nil {
		return nil, false, err
	}
	var currentGeneration int64
	err = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, project, owner).Scan(&currentGeneration)
	if err == sql.ErrNoRows {
		return nil, false, platform.ErrForbidden
	}
	if err != nil {
		return nil, false, err
	}
	if owner != platform.Actor(ctx) || ownerGeneration != currentGeneration || invocationGeneration != currentGeneration {
		return nil, false, platform.ErrForbidden
	}
	if err = CheckInvocationHistoryAccess(ctx, tx, project, invocation); err != nil {
		return nil, false, err
	}
	var receipt, storage string
	var finish, storageKey, signedHTTP sql.NullString
	var bytesSeen int64
	var digest []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt,storage,bytes_seen,sha256,storage_key,model_finish,signed_http::text
		FROM corec2_invocation_outputs WHERE project_id=$1 AND invocation_id=$2`, project, invocation).Scan(
		&receipt, &storage, &bytesSeen, &digest, &storageKey, &finish, &signedHTTP)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if state != "invalid_output" || receipt != "complete" || finish.String != "stop" || signedHTTP.Valid || resultUse != "" || len(digest) != sha256.Size {
		return nil, false, nil
	}
	var envelopeBytes []byte
	switch storage {
	case "inline":
		if !raw.Valid {
			return nil, false, nil
		}
		envelopeBytes = []byte(raw.String)
	case "file_sha256":
		if blobs == nil || !storageKey.Valid || bytesSeen <= agentruntime.InlineResponseBytes || bytesSeen > agentruntime.MaxResponseBytes {
			return nil, false, nil
		}
		var buf bytes.Buffer
		if err := blobs.ReadTo(ctx, storageKey.String, bytesSeen, digest, &buf); err != nil {
			return nil, false, nil
		}
		envelopeBytes = buf.Bytes()
	default:
		return nil, false, nil
	}
	content, complete, err := verifiedRejectedContent(envelopeBytes, provider, model, []byte(frozenDeployment.String), frozenDeployment.Valid, bytesSeen, digest)
	if err != nil || !complete {
		return nil, false, err
	}
	if dsml {
		if rejectedDSML(content) {
			return content, true, nil
		}
		return nil, false, nil
	}
	if agentruntime.ValidateUniqueJSON(content) != nil {
		return nil, false, nil
	}
	return content, true, nil
}

func completeRejectedReceipt(state, receipt, storage, finish string, signedPath, rawPresent bool) bool {
	return state == "invalid_output" && receipt == "complete" && storage == "inline" && finish == "stop" && !signedPath && rawPresent
}

func verifiedRejectedDraft(raw []byte, provider, expectedModel string, deployment []byte, deploymentPresent bool, bytesSeen int64, digest []byte) ([]byte, bool, error) {
	content, complete, err := verifiedRejectedContent(raw, provider, expectedModel, deployment, deploymentPresent, bytesSeen, digest)
	if err != nil || !complete || agentruntime.ValidateUniqueJSON(content) != nil {
		return nil, false, err
	}
	return content, true, nil
}

// This is only a format signature. Even incomplete or ambiguous tags may be
// re-asked, but none of their contents acquires action or evidence authority.
func rejectedDSML(content []byte) bool {
	return len(content) > 0 && len(content) <= 64000 && utf8.Valid(content) &&
		!json.Valid(content) && strings.Contains(string(content), "<｜｜DSML｜｜")
}

func verifiedRejectedContent(raw []byte, provider, expectedModel string, deployment []byte, deploymentPresent bool, bytesSeen int64, digest []byte) ([]byte, bool, error) {
	if expectedModel == "" || len(raw) == 0 || !utf8.Valid(raw) || bytesSeen != int64(len(raw)) || len(digest) != sha256.Size {
		return nil, false, nil
	}
	sum := sha256.Sum256(raw)
	if !bytes.Equal(sum[:], digest) {
		return nil, false, nil
	}
	if agentruntime.ValidateUniqueJSON(raw) != nil {
		return nil, false, nil
	}
	var envelope struct {
		Model   string `json:"model"`
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string            `json:"content"`
				Refusal   string            `json:"refusal"`
				ToolCalls []json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || len(envelope.Choices) != 1 {
		return nil, false, nil
	}
	choice := envelope.Choices[0]
	if choice.Finish != "stop" || choice.Message.Refusal != "" || len(choice.Message.ToolCalls) != 0 ||
		envelope.Model == "" || !responseModelMatches(provider, expectedModel, deployment, deploymentPresent, envelope.Model) || choice.Message.Content == "" {
		return nil, false, nil
	}
	return []byte(choice.Message.Content), true, nil
}

func verifiedIncompleteEnvelope(raw []byte, provider, expectedModel string, deployment []byte, deploymentPresent bool, bytesSeen int64, digest []byte, recordedFinish string) (string, bool) {
	if expectedModel == "" || len(raw) == 0 || !utf8.Valid(raw) || bytesSeen != int64(len(raw)) || len(digest) != sha256.Size {
		return "", false
	}
	sum := sha256.Sum256(raw)
	if !bytes.Equal(sum[:], digest) {
		return "", false
	}
	if agentruntime.ValidateUniqueJSON(raw) != nil {
		return "", false
	}
	var envelope struct {
		Model   string `json:"model"`
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string            `json:"content"`
				Refusal   string            `json:"refusal"`
				ToolCalls []json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || len(envelope.Choices) != 1 {
		return "", false
	}
	choice := envelope.Choices[0]
	if choice.Message.Refusal != "" || len(choice.Message.ToolCalls) != 0 ||
		envelope.Model == "" || !responseModelMatches(provider, expectedModel, deployment, deploymentPresent, envelope.Model) {
		return "", false
	}
	if recordedFinish == "length" && choice.Finish == "length" {
		return "truncated", true
	}
	if recordedFinish == "stop" && choice.Finish == "stop" {
		if strings.TrimSpace(choice.Message.Content) == "" {
			return "blank", true
		}
		if !json.Valid([]byte(choice.Message.Content)) && !rejectedDSML([]byte(choice.Message.Content)) {
			return "invalid_json", true
		}
	}
	return "", false
}

func responseModelMatches(provider, expected string, deployment []byte, deploymentPresent bool, response string) bool {
	if expected == "" {
		return false
	}
	if !agentruntime.IsCloudProvider(provider) {
		return !deploymentPresent && response == expected
	}
	if !deploymentPresent {
		return false
	}
	var frozen agentruntime.CloudDeployment
	if json.Unmarshal(deployment, &frozen) != nil || frozen.Provider != provider || frozen.Model != expected {
		return false
	}
	return frozen.ResponseModelMatches(response)
}
