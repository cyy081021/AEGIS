package coreb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type pending struct {
	project, conversation, invocation int64
	actor                             string
}

func (s Store) dispatch(project, conversation, invocation int64, actor string) {
	// Cancellation owns both admission and the provider exchange. A long
	// response must not outlive cancellation or extend the admission window.
	ctx, cancel := context.WithCancel(context.Background())
	ctx, trace := startDispatchTrace(ctx, pending{project, conversation, invocation, actor})
	trace.stage = "scheduled"
	trace.write("queued", nil)
	if s.cancels != nil {
		s.cancels.Store(invocation, cancel)
	}
	go func() {
		defer cancel()
		if s.cancels != nil {
			defer s.cancels.Delete(invocation)
		}
		s.invoke(ctx, pending{project, conversation, invocation, actor})
	}()
}

// Resume retries only accepted invocations, whose persisted checkpoint proves
// that no provider request was dispatched. Running invocations are reconciled
// under the same process-owned advisory lock and never replayed. The marked
// signed path may settle a committed receipt locally instead of going unknown.
func (s Store) Resume(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT i.project_id,i.conversation_id,i.id,c.actor FROM coreb_invocations i JOIN coreb_conversations c ON(c.project_id,c.id)=(i.project_id,i.conversation_id) WHERE i.state IN ('accepted','running') ORDER BY i.id`)
	if err != nil {
		return err
	}
	var items []pending
	for rows.Next() {
		var p pending
		if err = rows.Scan(&p.project, &p.conversation, &p.invocation, &p.actor); err != nil {
			rows.Close()
			return err
		}
		items = append(items, p)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, p := range items {
		s.dispatch(p.project, p.conversation, p.invocation, p.actor)
	}
	return nil
}

func (s Store) invocationOwner(ctx context.Context, invocation int64) (*sql.Conn, func()) {
	dispatchStage(ctx, "db_connection")
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		dispatchFailure(ctx, err)
		return nil, nil
	}
	var locked bool
	dispatchStage(ctx, "owner_lock")
	if err = conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended('coreb:invocation:'||$1::text,0))`, invocation).Scan(&locked); err != nil || !locked {
		if err != nil {
			dispatchFailure(ctx, err)
		} else {
			dispatchOutcome(ctx, "owner_busy")
		}
		_ = conn.Close()
		return nil, nil
	}
	return conn, func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock(hashtextextended('coreb:invocation:'||$1::text,0))`, invocation)
		_ = conn.Close()
	}
}

// New, explicitly longer cloud timeouts take effect only after dispatch
// commits. An expired admission must never start a fresh provider call.
func exchangeContext(owner, admission context.Context, cloud *agentruntime.CloudDeployment, until time.Time) (context.Context, context.CancelFunc) {
	ctx := admission
	if cloud != nil && cloud.TimeoutSeconds > agentruntime.StandardCloudTimeoutSeconds && admission.Err() == nil {
		ctx = owner
		limit := time.Now().Add(time.Duration(cloud.TimeoutSeconds) * time.Second)
		if until.IsZero() || limit.Before(until) {
			until = limit
		}
	}
	if !until.IsZero() {
		return context.WithDeadline(ctx, until)
	}
	return ctx, func() {}
}

func (s Store) invoke(owner context.Context, p pending) {
	owner = platform.WithActor(owner, p.actor)
	owner, trace := startDispatchTrace(owner, p)
	ctx, cancelAdmission := context.WithTimeout(owner, 120*time.Second)
	defer cancelAdmission()
	var err error
	defer func() { trace.finish(ctx, err) }()
	conn, release := s.invocationOwner(ctx, p.invocation)
	if conn == nil {
		return
	}
	defer release()
	dispatchStage(ctx, "begin_tx")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	var convState, state, provider, model, prompt, effective, expectedHash, capability, resultUse string
	var rawAssembly []byte
	var assembly *agentconfig.Assembly
	var capGen, modelGen, actorGen int64
	var count int
	var metered bool
	dispatchStage(ctx, "conversation_lock")
	if err = tx.QueryRowContext(ctx, `SELECT state FROM coreb_conversations WHERE project_id=$1 AND id=$2 AND actor=$3 FOR UPDATE`, p.project, p.conversation, p.actor).Scan(&convState); err != nil {
		return
	}
	dispatchStage(ctx, "invocation_lock")
	if err = tx.QueryRowContext(ctx, `SELECT state,provider,model,prompt,effective_messages,input_sha256,source_count,actor_generation,model_generation,grant_generation,capacity_status IS NOT NULL,coalesce(result_use_contract,'') FROM coreb_invocations WHERE project_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, p.project, p.conversation, p.invocation).Scan(&state, &provider, &model, &prompt, &effective, &expectedHash, &count, &actorGen, &modelGen, &capGen, &metered, &resultUse); err != nil {
		return
	}
	if state == "running" {
		dispatchOutcome(ctx, "running_recovery")
		if resultUse == signedResultUse {
			_ = tx.Rollback()
			s.settleSignedResult(conn, p)
			return
		}
		if _, err = tx.ExecContext(ctx, `UPDATE coreb_invocations SET state='unknown',finished_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='running'`, p.project, p.invocation); err != nil {
			return
		}
		if err = platform.Audit(ctx, tx, p.project, "coreb.invocation.unknown", p.invocation); err != nil {
			return
		}
		err = tx.Commit()
		return
	}
	if state != "accepted" {
		dispatchOutcome(ctx, "already_terminal")
		return
	}
	if convState != "open" {
		dispatchOutcome(ctx, "conversation_closed")
		if _, err = tx.ExecContext(ctx, `UPDATE coreb_invocations SET state='cancelled',finished_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='accepted'`, p.project, p.invocation); err == nil {
			err = tx.Commit()
		}
		return
	}
	// Resume uses this path too: an expired admission must not gain a fresh
	// dispatch window merely because the process restarted.
	dispatchStage(ctx, "accepted_expiry")
	if expired, expiryErr := settleAcceptedTimeout(ctx, tx, p.project, p.invocation); expiryErr != nil {
		dispatchFailure(ctx, expiryErr)
		return
	} else if expired {
		dispatchOutcome(ctx, "accepted_expired")
		if err = tx.Commit(); err != nil {
			dispatchFailure(ctx, err)
		}
		return
	}
	dispatchStage(ctx, "manifest")
	if err = tx.QueryRowContext(ctx, `SELECT m.snapshot->'config'->>'capability',coalesce(m.snapshot->'assembly','null'::jsonb)
		FROM coreb_manifests m JOIN coreb_conversations c ON(c.project_id,c.manifest_id)=(m.project_id,m.id) WHERE c.project_id=$1 AND c.id=$2`, p.project, p.conversation).Scan(&capability, &rawAssembly); err != nil {
		return
	}
	dispatchStage(ctx, "assembly_decode")
	if err = json.Unmarshal(rawAssembly, &assembly); err != nil {
		return
	}
	dispatchStage(ctx, "model_grant")
	modelNow, e := agentcap.GrantEpoch(ctx, tx, p.project, agentcap.ModelInvokeKey)
	if e != nil && !errors.Is(e, platform.ErrForbidden) {
		dispatchFailure(ctx, e)
		return
	}
	dispatchStage(ctx, "capability_grant")
	capNow, capErr := agentcap.GrantEpoch(ctx, tx, p.project, capability)
	if capErr != nil && !errors.Is(capErr, platform.ErrForbidden) {
		dispatchFailure(ctx, capErr)
		return
	}
	dispatchStage(ctx, "actor_epoch")
	var actorNow int64
	actorErr := tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, p.project, p.actor).Scan(&actorNow)
	dispatchFailure(ctx, actorErr)
	dispatchStage(ctx, "history_access")
	historyErr := CheckInvocationHistoryAccess(ctx, tx, p.project, p.invocation)
	if historyErr != nil && !errors.Is(historyErr, platform.ErrForbidden) {
		dispatchFailure(ctx, historyErr)
		return
	}
	dispatchStage(ctx, "assembly_check")
	assemblyErr := agentconfig.CheckAssembly(ctx, tx, p.project, assembly)
	if assemblyErr != nil && !errors.Is(assemblyErr, platform.ErrConflict) {
		dispatchFailure(ctx, assemblyErr)
		return
	}
	if assemblyErr != nil || historyErr != nil || errors.Is(e, platform.ErrForbidden) || errors.Is(capErr, platform.ErrForbidden) || actorErr != nil || modelNow != modelGen || capNow != capGen || actorNow != actorGen {
		dispatchOutcome(ctx, "authority_revoked")
		if _, err = tx.ExecContext(ctx, `UPDATE coreb_invocations SET state='revoked',finished_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='accepted'`, p.project, p.invocation); err == nil {
			if err = platform.Audit(ctx, tx, p.project, "coreb.invocation.revoked", p.invocation); err == nil {
				err = tx.Commit()
			}
		}
		return
	}
	dispatchStage(ctx, "feedback_expiry")
	deadline, err := feedbackExpiry(ctx, tx, p.project, p.conversation)
	if err != nil {
		return
	}
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		dispatchOutcome(ctx, "budget_exceeded")
		err = rejectPrepared(ctx, tx, p, "budget_exceeded")
		dispatchFailure(ctx, err)
		return
	}
	dispatchStage(ctx, "input_integrity")
	raw := []byte(effective)
	sum := sha256.Sum256(raw)
	var messages []agentruntime.Message
	if hex.EncodeToString(sum[:]) != expectedHash || json.Unmarshal(raw, &messages) != nil || len(messages) < 2 || messages[0].Role != "system" || messages[0].Content != prompt {
		dispatchOutcome(ctx, "input_integrity_rejected")
		if metered {
			err = rejectPrepared(ctx, tx, p, "input_changed")
			dispatchFailure(ctx, err)
		}
		return
	}
	if !deadline.IsZero() {
		dispatchStage(ctx, "feedback_sources")
		reason, e := s.verifyFixedTurnSources(ctx, tx, p, messages, count, true)
		if e != nil {
			dispatchFailure(ctx, e)
			return
		}
		if reason != "" {
			dispatchOutcome(ctx, "input_rejected")
			err = rejectPrepared(ctx, tx, p, reason)
			dispatchFailure(ctx, err)
			return
		}
	}
	dispatchStage(ctx, "workflow_fence")
	linked, active, err := lockWorkflowStepFence(ctx, tx, p)
	if err != nil {
		return
	}
	if linked && !active {
		dispatchOutcome(ctx, "workflow_inactive")
		err = failStaleWorkflowInvocation(ctx, tx, p, "accepted", "cancelled")
		return
	}
	if linked {
		dispatchStage(ctx, "workflow_sources")
		reason, err := s.verifyFixedTurnSources(ctx, tx, p, messages, count, false)
		if err != nil {
			dispatchFailure(ctx, err)
			return
		}
		if reason != "" {
			dispatchOutcome(ctx, "input_rejected")
			err = rejectPrepared(ctx, tx, p, reason)
			dispatchFailure(ctx, err)
			return
		}
	}
	dispatchStage(ctx, "preflight")
	dispatch, reason, err := s.preflight(ctx, tx, p, raw, provider, model, count)
	if err != nil {
		return
	}
	if reason != "" {
		dispatchOutcome(ctx, "input_rejected")
		err = rejectPrepared(ctx, tx, p, reason)
		dispatchFailure(ctx, err)
		return
	}
	var signedProvider agentruntime.SignedReceiptProvider
	if dispatch.signedReference && resultUse != signedResultUse {
		// An earlier signed experiment may have an unmarked accepted row.
		// Preserve its pre-dispatch rejection without upgrading or sending it.
		err = rejectPrepared(ctx, tx, p, "unsupported_result_contract")
		dispatchFailure(ctx, err)
		return
	}
	if resultUse == signedResultUse {
		signedProvider, _ = dispatch.provider.(agentruntime.SignedReceiptProvider)
		if !dispatch.signedReference || signedProvider == nil || linked {
			err = rejectPrepared(ctx, tx, p, "unsupported_result_contract")
			dispatchFailure(ctx, err)
			return
		}
	}
	if dispatch.signedReference {
		dispatchStage(ctx, "signed_sources")
		sources, err := s.verifySignedInputs(ctx, tx, p, messages, count)
		if err != nil {
			dispatchFailure(ctx, err)
			rejectSignedInputs(ctx, tx, p, err)
			return
		}
		// Do not keep a timestamp decision made before waiting for the
		// project's audit cursor. The following check uses the current clock.
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", p.project); err != nil {
			dispatchFailure(ctx, err)
			return
		}
		if err = contextmanager.CheckSignedReferencesCurrent(ctx, tx, p.project, sources); err != nil {
			dispatchFailure(ctx, err)
			rejectSignedInputs(ctx, tx, p, err)
			return
		}
	}
	dispatchStage(ctx, "dispatch_record")
	if dispatch.metered {
		var selectorWire any
		if dispatch.selectionJSONObject {
			selectorWire = dispatch.payload
		}
		if dispatch.cloud != nil {
			if err = recordCloudDispatch(ctx, tx, p, *dispatch.cloud, dispatch.payload); err != nil {
				return
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE coreb_invocations SET capacity_status='verified',wire_request_sha256=$3,selector_wire_request=$4 WHERE project_id=$1 AND id=$2`, p.project, p.invocation, requestHash(dispatch.payload), selectorWire); err != nil {
			return
		}
	}
	dispatchStage(ctx, "running_update")
	if _, err = tx.ExecContext(ctx, `UPDATE coreb_invocations SET state='running' WHERE project_id=$1 AND id=$2 AND state='accepted'`, p.project, p.invocation); err != nil {
		return
	}
	dispatchStage(ctx, "dispatch_audit")
	if err = platform.Audit(ctx, tx, p.project, "coreb.invocation.dispatch", p.invocation); err != nil {
		return
	}
	dispatchStage(ctx, "dispatch_commit")
	if err = tx.Commit(); err != nil {
		return
	}
	dispatchOutcome(ctx, "dispatch_committed")
	trace.finish(ctx, nil)
	ctx, cancelExchange := exchangeContext(owner, ctx, dispatch.cloud, deadline)
	defer cancelExchange()
	if signedProvider != nil {
		reply, _ := signedProvider.ExchangeSignedReference(ctx, p.invocation, dispatch.payload, dispatch.pin, count, s.Blobs.MaxBlobBytes)
		request := requestHash(dispatch.payload)
		if s.captureSignedExchange(conn, p, request, reply) {
			s.settleSignedResult(conn, p)
		} else {
			// A lost COMMIT acknowledgement can also make the owning connection
			// unusable. Recheck the same local receipt once on a new connection.
			s.laterSignedLocal(p, time.Second, func(conn *sql.Conn) {
				if s.captureSignedExchange(conn, p, request, reply) {
					s.settleSignedResult(conn, p)
				}
			})
		}
		return
	}
	prov := s.Providers[provider]
	var draft agentruntime.Draft
	var callErr error
	var reply agentruntime.ContractReply
	providerUnavailable := prov == nil || prov.Identity() != model
	if dispatch.selectionJSONObject {
		reply, callErr = dispatch.provider.ExchangeSelectionJSONObject(ctx, p.invocation, dispatch.payload, dispatch.pin, count, s.Blobs.MaxBlobBytes)
	} else if dispatch.metered {
		reply, callErr = dispatch.provider.Exchange(ctx, p.invocation, dispatch.payload, dispatch.pin, count, s.Blobs.MaxBlobBytes)
	} else if providerUnavailable {
		callErr = errors.New("pinned provider unavailable")
	} else {
		draft, callErr = prov.Invoke(ctx, messages, count)
	}
	finishCtx, finishCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer finishCancel()
	finishCtx = platform.WithActor(finishCtx, p.actor)
	finish, err := conn.BeginTx(finishCtx, nil)
	if err != nil {
		return
	}
	defer finish.Rollback()
	if err = finish.QueryRowContext(finishCtx, `SELECT state FROM coreb_conversations WHERE project_id=$1 AND id=$2 AND actor=$3 FOR UPDATE`, p.project, p.conversation, p.actor).Scan(&convState); err != nil {
		return
	}
	if err = finish.QueryRowContext(finishCtx, `SELECT state FROM coreb_invocations WHERE project_id=$1 AND id=$2 FOR UPDATE`, p.project, p.invocation).Scan(&state); err != nil || state != "running" {
		return
	}
	if convState != "open" {
		if _, err = finish.ExecContext(finishCtx, `UPDATE coreb_invocations SET state='unknown',finished_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='running'`, p.project, p.invocation); err == nil {
			if err = platform.Audit(finishCtx, finish, p.project, "coreb.invocation.unknown", p.invocation); err == nil {
				_ = finish.Commit()
			}
		}
		return
	}
	modelNow, e = agentcap.GrantEpoch(finishCtx, finish, p.project, agentcap.ModelInvokeKey)
	if e != nil && !errors.Is(e, platform.ErrForbidden) {
		return
	}
	capNow, capErr = agentcap.GrantEpoch(finishCtx, finish, p.project, capability)
	if capErr != nil && !errors.Is(capErr, platform.ErrForbidden) {
		return
	}
	actorErr = finish.QueryRowContext(finishCtx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, p.project, p.actor).Scan(&actorNow)
	historyErr = CheckInvocationHistoryAccess(finishCtx, finish, p.project, p.invocation)
	if historyErr != nil && !errors.Is(historyErr, platform.ErrForbidden) {
		return
	}
	assemblyErr = agentconfig.CheckAssembly(finishCtx, finish, p.project, assembly)
	if assemblyErr != nil && !errors.Is(assemblyErr, platform.ErrConflict) {
		return
	}
	if assemblyErr != nil || historyErr != nil || errors.Is(e, platform.ErrForbidden) || errors.Is(capErr, platform.ErrForbidden) || actorErr != nil || modelNow != modelGen || capNow != capGen || actorNow != actorGen {
		if _, err = finish.ExecContext(finishCtx, `UPDATE coreb_invocations SET state='revoked',finished_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='running'`, p.project, p.invocation); err == nil {
			if err = platform.Audit(finishCtx, finish, p.project, "coreb.invocation.revoked", p.invocation); err == nil {
				_ = finish.Commit()
			}
		}
		return
	}
	linked, active, err = lockWorkflowStepFence(finishCtx, finish, p)
	if err != nil {
		return
	}
	if linked && !active {
		if dispatch.metered {
			if _, err = s.recordResponse(finishCtx, finish, p, reply); err != nil {
				return
			}
		}
		terminal := "cancelled"
		if agentruntime.IsTransportUnknown(callErr) {
			terminal = "unknown"
		}
		_ = failStaleWorkflowInvocation(finishCtx, finish, p, "running", terminal)
		return
	}
	final := "succeeded"
	var output []byte
	archiveFailed := false
	if dispatch.metered {
		if archiveFailed, err = s.recordResponse(finishCtx, finish, p, reply); err != nil {
			return
		}
	}
	if archiveFailed && callErr == nil {
		final = "provider_error"
	} else if callErr != nil {
		final = failedInvocationState(callErr, dispatch.metered, providerUnavailable)
		if final == "invalid_output" && dispatch.metered {
			logInvalidOutputDiagnosis(p, reply, count)
		}
	} else if dispatch.metered {
		if reply.PromptTokens != nil && *reply.PromptTokens != dispatch.expectedTokens {
			final = "provider_error"
		} else {
			output = reply.Draft
		}
	} else if !ValidDraft(draft, count) {
		final = "invalid_output"
	} else {
		output, err = json.Marshal(draft)
		if err != nil {
			return
		}
	}
	if final == "succeeded" {
		var next int64
		if err = finish.QueryRowContext(finishCtx, `SELECT next_seq FROM coreb_conversations WHERE project_id=$1 AND id=$2`, p.project, p.conversation).Scan(&next); err != nil {
			return
		}
		if _, err = finish.ExecContext(finishCtx, `INSERT INTO coreb_messages(project_id,conversation_id,seq,role,content) VALUES($1,$2,$3,'assistant',$4)`, p.project, p.conversation, next, string(output)); err != nil {
			return
		}
		if linked {
			if _, err = finish.ExecContext(finishCtx, `INSERT INTO workflow_step_results(project_id,invocation_id,conversation_id,message_seq,content_sha256)
				VALUES($1,$2,$3,$4,$5)`, p.project, p.invocation, p.conversation, next, requestHash(output)); err != nil {
				return
			}
		}
		if _, err = finish.ExecContext(finishCtx, `UPDATE coreb_conversations SET revision=revision+1,next_seq=next_seq+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='open'`, p.project, p.conversation); err != nil {
			return
		}
	}
	if _, err = finish.ExecContext(finishCtx, `UPDATE coreb_invocations SET state=$3,finished_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND state='running'`, p.project, p.invocation, final); err != nil {
		return
	}
	if err = platform.Audit(finishCtx, finish, p.project, "coreb.invocation."+final, p.invocation); err != nil {
		return
	}
	_ = finish.Commit()
}

func failedInvocationState(err error, metered, providerUnavailable bool) string {
	var timeout net.Error
	switch {
	case agentruntime.IsTransportUnknown(err):
		// The bridge explicitly reports that upstream acceptance cannot be
		// determined. This is terminal and must never be replayed automatically.
		return "unknown"
	case agentruntime.IsProviderInputRejected(err):
		return "input_rejected"
	case metered && (errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout()):
		return "timed_out"
	case agentruntime.IsRefused(err):
		return "refused"
	case providerUnavailable || agentruntime.IsServiceError(err):
		return "provider_error"
	case agentruntime.IsInvalidOutput(err):
		return "invalid_output"
	default:
		// An error outside the known classes leaves the invocation unknown, which is
		// correct but undiagnosable on its own; keep the cause in the local log.
		log.Printf("coreb: unrecognised provider outcome, recording unknown: %v", err)
		return "unknown"
	}
}

// logInvalidOutputDiagnosis emits one concise, secret-free diagnostic line
// describing why a metered provider reply failed research-step@1 validation.
func logInvalidOutputDiagnosis(p pending, reply agentruntime.ContractReply, sourceCount int) {
	if reply.Receipt != "complete" || len(reply.Envelope) == 0 {
		log.Printf("coreb: invalid_output project=%d invocation=%d receipt=%q finish=%q bytes=%d",
			p.project, p.invocation, reply.Receipt, reply.ModelFinish, len(reply.Envelope))
		return
	}
	var env struct {
		Model   string `json:"model"`
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string            `json:"content"`
				ToolCalls []json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(reply.Envelope, &env); err != nil || len(env.Choices) != 1 {
		log.Printf("coreb: invalid_output project=%d invocation=%d envelope_unusable finish=%q bytes=%d",
			p.project, p.invocation, reply.ModelFinish, len(reply.Envelope))
		return
	}
	c := env.Choices[0]
	diag := "non_stop_or_tool_calls"
	if c.Finish == "stop" && len(c.Message.ToolCalls) == 0 {
		if issue := agentruntime.DiagnoseResearchStep(json.RawMessage(c.Message.Content), sourceCount); issue != nil {
			diag = issue.Error()
		} else {
			diag = "contract_or_model_mismatch"
		}
	}
	log.Printf("coreb: invalid_output project=%d invocation=%d finish=%q tool_calls=%d content_bytes=%d diag=%s",
		p.project, p.invocation, c.Finish, len(c.Message.ToolCalls), len(c.Message.Content), diag)
}
