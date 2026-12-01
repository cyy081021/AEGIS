package coreb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// RejectedOutput returns a draft only when the invocation has a complete,
// inline receipt whose bytes and provider envelope can be verified in place.
// Callers must already hold the run fence; access and consent are rechecked here.
func RejectedOutput(ctx context.Context, tx *sql.Tx, project, invocation int64) ([]byte, bool, error) {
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
	var finish sql.NullString
	var bytesSeen int64
	var digest []byte
	var signedHTTP sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT receipt,storage,bytes_seen,sha256,model_finish,signed_http::text
		FROM corec2_invocation_outputs WHERE project_id=$1 AND invocation_id=$2`, project, invocation).Scan(
		&receipt, &storage, &bytesSeen, &digest, &finish, &signedHTTP)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !completeRejectedReceipt(state, receipt, storage, finish.String, signedHTTP.Valid || resultUse != "", raw.Valid) {
		return nil, false, nil
	}
	return verifiedRejectedDraft([]byte(raw.String), provider, model, []byte(frozenDeployment.String), frozenDeployment.Valid, bytesSeen, digest)
}

func completeRejectedReceipt(state, receipt, storage, finish string, signedPath, rawPresent bool) bool {
	return state == "invalid_output" && receipt == "complete" && storage == "inline" && finish == "stop" && !signedPath && rawPresent
}

func verifiedRejectedDraft(raw []byte, provider, expectedModel string, deployment []byte, deploymentPresent bool, bytesSeen int64, digest []byte) ([]byte, bool, error) {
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
		envelope.Model == "" || !responseModelMatches(provider, expectedModel, deployment, deploymentPresent, envelope.Model) || choice.Message.Content == "" ||
		agentruntime.ValidateUniqueJSON([]byte(choice.Message.Content)) != nil {
		return nil, false, nil
	}
	return []byte(choice.Message.Content), true, nil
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
