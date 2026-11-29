package coreb

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const signedSettlementWindow = 2 * time.Minute

type signedResultDecision struct {
	state, validation, reason string
	draft                     json.RawMessage
}

func classifySignedResponse(r agentruntime.SignedHTTPReceipt) signedResultDecision {
	if r.ErrorClass == "transport_unknown" {
		return signedResultDecision{state: "unknown", validation: "not_run", reason: "transport_unknown"}
	}
	if r.StatusCode != http.StatusOK {
		return signedResultDecision{state: "provider_error", validation: "not_run", reason: "provider_http_error"}
	}
	if r.BodyStatus == "receive_limit" {
		return signedResultDecision{state: "invalid_output", validation: "not_run", reason: "receive_limit"}
	}
	if r.BodyStatus != "complete" {
		terminal := "provider_error"
		if r.ErrorClass == "timed_out" || r.ErrorClass == "cancelled" {
			terminal = r.ErrorClass
		}
		return signedResultDecision{state: terminal, validation: "not_run", reason: "transport_incomplete"}
	}
	return signedResultDecision{}
}

// Bounded local retries share the same Invocation owner as normal recovery.
// While audit or storage is unavailable no terminal write can be claimed.
func (s Store) settleSignedResult(conn *sql.Conn, p pending) {
	var retryAt time.Time
	// The first settlement statement can wait on a Conversation lock. Read the
	// committed receipt timestamp without that lock so all attempts still have
	// a deadline even when none can reach the receipt query inside T2.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	var capturedAt time.Time
	if err := conn.QueryRowContext(ctx, `SELECT signed_captured_at FROM corec2_invocation_outputs
		WHERE project_id=$1 AND invocation_id=$2 AND signed_captured_at IS NOT NULL`, p.project, p.invocation).Scan(&capturedAt); err == nil {
		retryAt = capturedAt.Add(signedSettlementWindow)
	}
	cancel()
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithTimeout(platform.WithActor(context.Background(), p.actor), 10*time.Second)
		deadline, err := s.settleSignedResultTx(ctx, conn, p)
		cancel()
		if err == nil {
			return
		}
		if !deadline.IsZero() {
			retryAt = deadline
		}
		if attempt < 2 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if delay := time.Until(retryAt); !retryAt.IsZero() && delay <= signedSettlementWindow {
		// One final local pass after expiry can release the slot. This path
		// cannot reach Provider dispatch, even if a bad record changes state.
		s.laterSignedLocal(p, max(delay, 0)+time.Second, func(conn *sql.Conn) {
			ctx, cancel := context.WithTimeout(platform.WithActor(context.Background(), p.actor), 10*time.Second)
			defer cancel()
			_, _ = s.settleSignedResultTx(ctx, conn, p)
		})
	}
}

func (s Store) laterSignedLocal(p pending, delay time.Duration, work func(*sql.Conn)) {
	time.AfterFunc(delay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, release := s.invocationOwner(ctx, p.invocation)
		if conn != nil {
			defer release()
			work(conn)
		}
	})
}

func (s Store) settleSignedResultTx(ctx context.Context, conn *sql.Conn, p pending) (time.Time, error) {
	var deadline time.Time
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return deadline, err
	}
	defer tx.Rollback()
	var convState string
	var manifestID, manifestVersion, next int64
	if err = tx.QueryRowContext(ctx, `SELECT state,manifest_id,manifest_version,next_seq FROM coreb_conversations
		WHERE (project_id,id,actor)=($1,$2,$3) FOR UPDATE`, p.project, p.conversation, p.actor).
		Scan(&convState, &manifestID, &manifestVersion, &next); err != nil {
		return deadline, err
	}
	var state, input, inputSHA, wireSHA string
	var userSeq, actorGen, modelGen, capGen int64
	var ledger []byte
	var count, expectedTokens int
	if err = tx.QueryRowContext(ctx, `SELECT state,effective_messages,input_sha256,coalesce(wire_request_sha256,''),
		user_seq,actor_generation,model_generation,grant_generation,source_refs,source_count,coalesce((capacity->>'input_tokens')::int,-1) FROM coreb_invocations
		WHERE (project_id,id,conversation_id,result_use_contract)=($1,$2,$3,$4) FOR UPDATE`, p.project, p.invocation, p.conversation, signedResultUse).
		Scan(&state, &input, &inputSHA, &wireSHA, &userSeq, &actorGen, &modelGen, &capGen, &ledger, &count, &expectedTokens); err != nil {
		return deadline, err
	}
	if state != "running" {
		return deadline, tx.Commit()
	}
	r, err := loadSignedResponse(ctx, tx, p)
	if errors.Is(err, sql.ErrNoRows) {
		if err = terminalSignedResult(ctx, tx, p, "unknown"); err != nil {
			return deadline, err
		}
		return deadline, tx.Commit()
	}
	if err != nil {
		return deadline, err
	}
	deadline = r.capturedAt.Add(signedSettlementWindow)
	if r.request != wireSHA || requestHash([]byte(input)) != inputSHA || wireSHA == "" {
		// A decision cannot be made against contradictory durable identities.
		// Record the integrity failure without forging a matching publication.
		if err = auditSignedReceiptConflict(ctx, tx, p); err != nil {
			return deadline, err
		}
		if err = terminalSignedResult(ctx, tx, p, "provider_error"); err != nil {
			return deadline, err
		}
		return deadline, tx.Commit()
	}
	m, err := readManifest(ctx, tx, p.project, manifestID)
	if err != nil {
		return deadline, err
	}
	var pin agentruntime.ContractPin
	if m.Version != manifestVersion || m.Contracts == nil || m.Contracts.Protocol != signedReferenceProtocol() ||
		m.Contracts.SignedReferenceGrant != agentcap.SkillReferenceModelUseKey || m.Snapshot.Config.Provider != "local" {
		// The held record is not safe to interpret as a signed publication.
		if err = terminalSignedResult(ctx, tx, p, "provider_error"); err != nil {
			return deadline, err
		}
		return deadline, tx.Commit()
	}
	pin = m.Contracts.Result
	decision := signedResultDecision{}
	var conflict bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM audit_events WHERE project_id=$1 AND object_id=$2 AND action=$3)`,
		p.project, p.invocation, signedReceiptConflictEvent).Scan(&conflict); err != nil {
		return deadline, err
	}
	switch {
	case conflict:
		decision = signedResultDecision{state: "provider_error", validation: "not_run", reason: "receipt_identity_conflict"}
	case convState != "open":
		decision = signedResultDecision{state: "cancelled", validation: "not_run", reason: "conversation_closed"}
	default:
		err = s.restoreSignedResponse(ctx, &r)
		switch {
		case err == nil:
			decision = classifySignedResponse(r.meta)
		case errors.Is(err, errSignedReceiptIntegrity), errors.Is(err, artifact.ErrIntegrity), errors.Is(err, fs.ErrNotExist):
			decision = signedResultDecision{state: "provider_error", validation: "not_run", reason: "receipt_unavailable"}
		default:
			var now time.Time
			if timeErr := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&now); timeErr != nil || now.Before(deadline) {
				return deadline, err
			}
			decision = signedResultDecision{state: "provider_error", validation: "not_run", reason: "settlement_window_elapsed"}
		}
	}
	if decision.state == "" {
		deployment := s.Providers["local"]
		provider, ok := deployment.(agentruntime.SignedReceiptProvider)
		if !ok || deployment.Identity() != m.Snapshot.Config.Model || s.Capacity == nil || s.Capacity.Digest() != m.CapacitySHA {
			decision = signedResultDecision{state: "provider_error", validation: "not_run", reason: "deployment_changed"}
		} else {
			reply, err := provider.RevalidateSignedResponse(pin, count, r.meta)
			switch {
			case agentruntime.IsRefused(err):
				decision = signedResultDecision{state: "refused", validation: "not_run", reason: "provider_refused"}
			case err != nil:
				decision = signedResultDecision{state: "invalid_output", validation: "invalid", reason: "structure_invalid"}
			case reply.PromptTokens != nil && *reply.PromptTokens != expectedTokens:
				decision = signedResultDecision{state: "provider_error", validation: "valid", reason: "provider_usage_mismatch"}
			default:
				decision = signedResultDecision{state: "succeeded", validation: "valid", reason: "qualified", draft: reply.Draft}
				if reply.PromptTokens != nil {
					if _, err = tx.ExecContext(ctx, `UPDATE coreb_invocations SET provider_prompt_tokens=$3 WHERE project_id=$1 AND id=$2`, p.project, p.invocation, *reply.PromptTokens); err != nil {
						return deadline, err
					}
				}
			}
		}
	}
	var at time.Time
	if decision.state == "succeeded" {
		at, err = signedQualification(ctx, tx, p, m, ledger, count, actorGen, modelGen, capGen, &decision)
		if err != nil {
			return deadline, err
		}
	}
	if at.IsZero() {
		if at, err = signedDecisionTime(ctx, tx, p.project); err != nil {
			return deadline, err
		}
	}
	if decision.state == "succeeded" && !at.Before(deadline) {
		decision = signedResultDecision{state: "provider_error", validation: "valid", reason: "settlement_window_elapsed"}
	}
	if decision.state == "succeeded" && next != userSeq+1 {
		decision = signedResultDecision{state: "provider_error", validation: "valid", reason: "conversation_result_mismatch"}
	}
	if err = persistSignedDecision(ctx, tx, p, pin, inputSHA, wireSHA, hex.EncodeToString(r.sha), at, next, decision); err != nil {
		return deadline, err
	}
	return deadline, tx.Commit()
}

func signedDecisionTime(ctx context.Context, tx *sql.Tx, project int64) (time.Time, error) {
	var at time.Time
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", project); err != nil {
		return at, err
	}
	err := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&at)
	return at, err
}

func signedQualification(ctx context.Context, tx *sql.Tx, p pending, m Manifest, ledger []byte, count int, actorGen, modelGen, capGen int64, decision *signedResultDecision) (time.Time, error) {
	member, model, cap, err := currentEpochs(ctx, tx, p.project, p.actor, m.Snapshot.Config.Capability)
	switch {
	case errors.Is(err, platform.ErrForbidden), errors.Is(err, sql.ErrNoRows):
		*decision = signedResultDecision{state: "revoked", validation: "valid", reason: "original_grant_changed"}
		return time.Time{}, nil
	case err != nil:
		return time.Time{}, err
	case member != actorGen || model != modelGen || cap != capGen:
		*decision = signedResultDecision{state: "revoked", validation: "valid", reason: "original_grant_changed"}
		return time.Time{}, nil
	}
	if err = CheckInvocationHistoryAccess(ctx, tx, p.project, p.invocation); err != nil {
		if !errors.Is(err, platform.ErrForbidden) {
			return time.Time{}, err
		}
		*decision = signedResultDecision{state: "revoked", validation: "valid", reason: "history_access_changed"}
		return time.Time{}, nil
	}
	if err = agentconfig.CheckAssembly(ctx, tx, p.project, m.Snapshot.Assembly); err != nil {
		if !errors.Is(err, platform.ErrConflict) {
			return time.Time{}, err
		}
		*decision = signedResultDecision{state: "revoked", validation: "valid", reason: "assembly_changed"}
		return time.Time{}, nil
	}
	at, err := signedResultQualification(ctx, tx, p, ledger, count)
	switch {
	case err == nil:
		return at, nil
	case at.IsZero() && errors.Is(err, platform.ErrConflict):
		*decision = signedResultDecision{state: "provider_error", validation: "valid", reason: "source_ledger_invalid"}
		return at, nil
	case at.IsZero():
		return at, err
	case errors.Is(err, platform.ErrForbidden):
		*decision = signedResultDecision{state: "revoked", validation: "valid", reason: "signed_reference_grant_changed"}
	case errors.Is(err, platform.ErrConflict):
		reason := "signed_reference_input_changed"
		var safe interface{ SafeReason() string }
		if errors.As(err, &safe) {
			reason = safe.SafeReason()
		}
		*decision = signedResultDecision{state: "completed", validation: "valid", reason: reason}
	default:
		return at, err
	}
	return at, nil
}

func terminalSignedResult(ctx context.Context, tx *sql.Tx, p pending, state string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE coreb_invocations SET state=$3,finished_at=clock_timestamp()
		WHERE project_id=$1 AND id=$2 AND state='running' AND result_use_contract=$4`, p.project, p.invocation, state, signedResultUse); err != nil {
		return err
	}
	return platform.Audit(ctx, tx, p.project, "coreb.invocation."+state, p.invocation)
}

func persistSignedDecision(ctx context.Context, tx *sql.Tx, p pending, pin agentruntime.ContractPin, input, request, receipt string, at time.Time, next int64, d signedResultDecision) error {
	encodedPin, err := json.Marshal(pin)
	if err != nil {
		return err
	}
	value := "not_published"
	var conversation, message, digest any
	if d.state == "succeeded" {
		if len(d.draft) == 0 || !json.Valid(d.draft) {
			return errSignedReceiptIntegrity
		}
		value, conversation, message, digest = "published", p.conversation, next, requestHash(d.draft)
		if _, err = tx.ExecContext(ctx, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content)
			VALUES($1,$2,$3,'assistant',$4)`, p.project, p.conversation, next, string(d.draft)); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE coreb_conversations SET revision=revision+1,next_seq=next_seq+1,updated_at=clock_timestamp()
			WHERE project_id=$1 AND id=$2 AND state='open'`, p.project, p.conversation); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO coreb_signed_result_publications(project_id,invocation_id,contract_version,
		request_sha256,input_sha256,receipt_sha256,result_schema,validation,decision,reason,decided_at,conversation_id,message_seq,result_sha256)
		VALUES ($1,$2,1,$3,$4,NULLIF($5,''),$6::jsonb,$7,$8,$9,$10,$11,$12,$13)`, p.project, p.invocation, request,
		input, receipt, string(encodedPin), d.validation, value, d.reason, at, conversation, message, digest); err != nil {
		return err
	}
	return terminalSignedResult(ctx, tx, p, d.state)
}
