package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type researchActionReview struct {
	Status        string `json:"status"`
	ModelAction   string `json:"model_action"`
	Rationale     string `json:"rationale"`
	SourceIndices []int  `json:"source_indices"`
}

func reviewResearchAction(result json.RawMessage, draft string, sourceCount int) *researchActionReview {
	var pin agentruntime.ContractPin
	if json.Unmarshal(result, &pin) != nil || !agentruntime.IsFixedResearchResult(pin.Key) {
		return nil
	}
	expected, _, ok := agentruntime.ResultContract(pin.Key)
	if !ok || pin != expected {
		return nil
	}
	decision, ok := agentruntime.DecodeFixedResearchDecision(json.RawMessage(draft), sourceCount, pin.Key)
	if !ok || decision.Action != "request_evidence" {
		return nil
	}
	return &researchActionReview{Status: "pending", ModelAction: decision.Action,
		Rationale: decision.Rationale, SourceIndices: decision.References}
}

func privateConversation(ctx context.Context, tx *sql.Tx, project, conversation int64) error {
	if err := platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return err
	}
	var id int64
	return tx.QueryRowContext(ctx, `SELECT c.id FROM coreb_conversations c JOIN project_member_epochs e
 ON (e.project_id,e.actor,e.generation)=(c.project_id,c.actor,c.actor_generation) AND e.present
 WHERE c.project_id=$1 AND c.id=$2 AND c.actor=$3`, project, conversation, platform.Actor(ctx)).Scan(&id)
}

func conversationHistory(db *sql.DB, messages bool) endpoint {
	return func(r *http.Request) (any, error) {
		after, limit, err := pageArgs(r)
		if err != nil {
			return nil, err
		}
		project, id := pathID(r, "project"), pathID(r, "conversation")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		ctx := r.Context()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = privateConversation(ctx, tx, project, id); err != nil {
			return nil, err
		}
		query := `SELECT id,user_seq,json_build_object('id',id,'user_seq',user_seq,'state',state,'provider',provider,'model',model,'input_sha256',input_sha256,'finished_at',finished_at)
   FROM coreb_invocations WHERE project_id=$1 AND conversation_id=$2 AND id>$3 ORDER BY id LIMIT $4`
		if messages {
			query = `SELECT msg.seq,msg.seq,json_build_object('seq',msg.seq,'role',msg.role,'content',msg.content,'created_at',msg.created_at)
    FROM coreb_messages msg WHERE msg.project_id=$1 AND msg.conversation_id=$2 AND msg.seq>$3
    AND (msg.role <> 'assistant' OR NOT EXISTS (SELECT FROM coreb_invocations i
       WHERE (i.project_id,i.conversation_id,i.user_seq)=(msg.project_id,msg.conversation_id,msg.seq-1)
       AND i.result_use_contract IS NOT NULL AND NOT EXISTS (` + signedPublishedMessage + `)))
    ORDER BY msg.seq LIMIT $4`
		}
		rows, err := tx.QueryContext(ctx, query, project, id, after, limit+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []json.RawMessage{}
		var last, through int64
		var next any
		for rows.Next() {
			var cursor, seq int64
			var item json.RawMessage
			if err = rows.Scan(&cursor, &seq, &item); err != nil {
				return nil, err
			}
			if len(items) == limit {
				next = last
				break
			}
			items = append(items, item)
			last, through = cursor, seq
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if err = rows.Close(); err != nil {
			return nil, err
		}
		// Prefixes preceding the first imported source remain independently readable.
		// Use the same snapshot for authorization and the selected message page.
		if through > 0 {
			if err = coreb.CheckConversationHistoryAccess(ctx, tx, project, id, through); err != nil {
				return nil, err
			}
		}
		return map[string]any{"contract_version": 1, "items": items, "next_after": next}, tx.Commit()
	}
}

func registerConversationLedger(add routeAdder, db *sql.DB) {
	const pRoot = "/v1/projects/{project}"
	add("GET "+pRoot+"/conversations/{conversation}/messages", 200, conversationHistory(db, true))
	add("GET "+pRoot+"/conversations/{conversation}/invocations", 200, conversationHistory(db, false))
	add("GET "+pRoot+"/conversations", 200, func(r *http.Request) (any, error) {
		after, limit, err := pageArgs(r)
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
		rows, err := tx.QueryContext(ctx, `SELECT c.id,c.revision,c.state,c.manifest_id,c.manifest_version FROM coreb_conversations c
   JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(c.project_id,c.actor,c.actor_generation) AND e.present
   WHERE c.project_id=$1 AND c.actor=$2 AND c.id>$3 ORDER BY c.id LIMIT $4`, p, platform.Actor(ctx), after, limit+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		type item struct {
			ID       int64  `json:"id"`
			Revision int64  `json:"revision"`
			State    string `json:"state"`
			Manifest int64  `json:"manifest_id"`
			Version  int64  `json:"manifest_version"`
		}
		items := []item{}
		for rows.Next() {
			var it item
			if err = rows.Scan(&it.ID, &it.Revision, &it.State, &it.Manifest, &it.Version); err != nil {
				return nil, err
			}
			items = append(items, it)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		var next any
		if len(items) > limit {
			items = items[:limit]
			next = items[limit-1].ID
		}
		return map[string]any{"contract_version": 1, "items": items, "next_after": next}, tx.Commit()
	})
	add("GET "+pRoot+"/invocations/{invocation}", 200, func(r *http.Request) (any, error) {
		ctx, p, id := r.Context(), pathID(r, "project"), pathID(r, "invocation")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
			return nil, err
		}
		var messages string
		var refs json.RawMessage
		var hash, state, provider, model, sourceDigest, signedContract string
		var conv, seq int64
		var dispatched bool
		var snapshotID sql.NullInt64
		var snapshotDigest sql.NullString
		err = tx.QueryRowContext(ctx, `SELECT c.id,i.user_seq,i.state,i.input_sha256,i.effective_messages,i.source_refs,i.provider,i.model,i.context_digest,s.id,s.digest,coalesce(i.result_use_contract,''),
    EXISTS(SELECT FROM audit_events a WHERE a.project_id=i.project_id AND a.object_id=i.id AND a.action='coreb.invocation.dispatch')
  FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
  JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(c.project_id,c.actor,i.actor_generation) AND e.present
  LEFT JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
  LEFT JOIN fixed_context_snapshots s ON (s.project_id,s.id,s.actor,s.generation)=(b.project_id,b.snapshot_id,c.actor,i.actor_generation)
  WHERE i.project_id=$1 AND i.id=$2 AND c.actor=$3`, p, id, platform.Actor(ctx)).Scan(&conv, &seq, &state, &hash, &messages, &refs, &provider, &model, &sourceDigest, &snapshotID, &snapshotDigest, &signedContract, &dispatched)
		if err != nil {
			return nil, err
		}
		if err = coreb.CheckInvocationHistoryAccess(ctx, tx, p, id); err != nil {
			return nil, err
		}
		out := map[string]any{"contract_version": 1, "id": id, "conversation_id": conv, "user_seq": seq, "state": state, "input_sha256": hash,
			"effective_messages": json.RawMessage(messages), "effective_messages_utf8": messages, "source_refs": refs, "provider": provider, "model": model, "context_digest": sourceDigest}
		if !json.Valid([]byte(messages)) {
			// Keep the exact persisted evidence readable even when recovery has
			// isolated a damaged message ledger.
			out["effective_messages"] = nil
			out["effective_messages_status"] = "invalid_json"
		}
		stage := "prepared"
		if dispatched {
			stage = "dispatch_checkpoint"
		}
		if signedContract == "" && (state == "succeeded" || state == "refused" || state == "invalid_output") {
			stage = "response_recorded"
		}
		out["input_evidence"] = stage
		if snapshotID.Valid {
			out["context_snapshot_id"] = snapshotID.Int64
			out["context_snapshot_digest"] = snapshotDigest.String
		}
		formal := state == "succeeded"
		if signedContract != "" {
			var view map[string]any
			view, formal, err = signedResultPublication(ctx, tx, p, id)
			if err != nil {
				return nil, err
			}
			out["signed_result_use"] = view
		}
		var contractVersion, sourceCount int
		var bindings, capacity, plan, raw, selectorRequest, selectorResult []byte
		var capacityStatus, wireHash sql.NullString
		var reported sql.NullInt64
		if err = tx.QueryRowContext(ctx, `SELECT m.contract_version,m.contracts,i.capacity,i.capacity_status,i.budget_plan,i.wire_request_sha256,i.provider_prompt_tokens,i.raw_result,i.selector_wire_request,i.selector_wire_result,i.source_count
            FROM coreb_invocations i JOIN coreb_conversations c ON(c.project_id,c.id)=(i.project_id,i.conversation_id)
            JOIN coreb_manifests m ON(m.project_id,m.id)=(c.project_id,c.manifest_id)
            WHERE i.project_id=$1 AND i.id=$2 AND c.actor=$3`, p, id, platform.Actor(ctx)).Scan(&contractVersion, &bindings, &capacity, &capacityStatus, &plan, &wireHash, &reported, &raw, &selectorRequest, &selectorResult, &sourceCount); err != nil {
			return nil, err
		}
		if capacityStatus.Valid || contractVersion == 2 {
			out["capacity"] = json.RawMessage(capacity)
			out["capacity_status"] = capacityStatus.String
			out["budget_plan"] = json.RawMessage(plan)
			out["provider_prompt_tokens"] = nil
			if reported.Valid {
				out["provider_prompt_tokens"] = reported.Int64
			}
			if wireHash.Valid {
				out["wire_request_sha256"] = wireHash.String
			}
			if raw != nil {
				out["raw_result"] = string(raw)
				out["raw_result_sha256"] = fmt.Sprintf("%x", sha256.Sum256(raw))
				out["input_evidence"] = "response_recorded"
			}
		}
		if selectorRequest != nil {
			out["selector_wire_request"] = string(selectorRequest)
		}
		if selectorResult != nil {
			out["selector_wire_result"] = json.RawMessage(selectorResult)
		}
		if contractVersion == 2 {
			out["contract_version"] = 2
			out["contracts"] = json.RawMessage(bindings)
			var contract struct {
				Result json.RawMessage `json:"result_schema_ref"`
			}
			if err = json.Unmarshal(bindings, &contract); err != nil {
				return nil, err
			}
			out["result_schema_ref"] = contract.Result
			if dispatched && (formal || state == "refused" || state == "invalid_output" || state == "timed_out" || state == "provider_error" || state == "unknown") {
				outcome := map[string]any{"invocation_id": strconv.FormatInt(id, 10), "status": state, "result_schema_ref": contract.Result}
				if formal {
					var draft string
					if err = tx.QueryRowContext(ctx, `SELECT content FROM coreb_messages
                        WHERE project_id=$1 AND conversation_id=$2 AND seq=$3 AND role='assistant'`, p, conv, seq+1).Scan(&draft); err != nil {
						return nil, err
					}
					if !json.Valid([]byte(draft)) {
						return nil, errors.New("invalid stored conversation draft")
					}
					outcome["draft"] = json.RawMessage(draft)
					if review := reviewResearchAction(contract.Result, draft, sourceCount); review != nil {
						out["action_review"] = review
					}
				}
				out["provider_outcome"] = outcome
			}
		}
		var receipt []byte
		if agentruntime.IsCloudProvider(provider) {
			var deployment, requestBody []byte
			var digest string
			err := tx.QueryRowContext(ctx, `SELECT deployment,request_body,request_sha256,receipt FROM coreb_provider_dispatches
				WHERE project_id=$1 AND invocation_id=$2`, p, id).Scan(&deployment, &requestBody, &digest, &receipt)
			if err == nil {
				out["provider_dispatch"] = map[string]any{"contract_version": 1, "deployment": json.RawMessage(deployment),
					"request_sha256": digest, "request_body_utf8": string(requestBody), "receipt": json.RawMessage(receipt)}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		history, err := coreb.HistoryLedger(ctx, tx, p, conv, id)
		if err != nil {
			return nil, err
		}
		if history != nil {
			out["history_compression"] = history
		}
		// Opt in on the private read only. Existing receipt exports and stored
		// evidence stay byte-for-byte independent of today's display defaults.
		if r.URL.Query().Get("context_meter") == "1" {
			var promptTokens *int64
			if reported.Valid {
				promptTokens = &reported.Int64
			} else if len(receipt) != 0 {
				var providerReceipt agentruntime.CloudReceipt
				if json.Unmarshal(receipt, &providerReceipt) == nil && providerReceipt.UsageState == "reported" && providerReceipt.Usage != nil {
					promptTokens = providerReceipt.Usage.Input
				}
			}
			meter := modelcapacity.ReadTokenMeter(capacity, promptTokens)
			if comparison, ok := history.(json.RawMessage); ok {
				meter.Compression = modelcapacity.HistoryTokens(comparison)
			}
			out["context_meter"] = meter
		}
		if err = describeLifecycleOutput(ctx, tx, p, id, out); err != nil {
			return nil, err
		}
		grants, err := coreb.HistoryReferences(ctx, tx, p, id)
		if err != nil {
			return nil, err
		}
		if len(grants) > 0 {
			out["history_grants"] = grants
		}
		return out, tx.Commit()
	})
}

// The private ledger and transcript share this check. A state or original
// response alone is insufficient to expose a new signed result as a draft.
const signedPublishedMessage = `SELECT FROM coreb_signed_result_publications s
	JOIN corec2_invocation_outputs o ON (o.project_id,o.invocation_id)=(s.project_id,s.invocation_id)
	JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
	JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
	WHERE (s.project_id,s.invocation_id)=(i.project_id,i.id) AND s.contract_version=1
	AND i.result_use_contract='signed-result-use@1' AND i.state='succeeded' AND s.decision='published' AND s.validation='valid'
	AND s.request_sha256=i.wire_request_sha256 AND s.request_sha256=o.signed_request_sha256 AND s.input_sha256=i.input_sha256
	AND s.receipt_sha256=encode(o.sha256,'hex') AND o.receipt='complete' AND o.signed_http->>'http_status'='200'
	AND s.result_schema=m.contracts->'result_schema_ref'
	AND (s.conversation_id,s.message_seq)=(msg.conversation_id,msg.seq)
	AND msg.role='assistant' AND s.result_sha256=encode(sha256(convert_to(msg.content,'UTF8')),'hex')`

func signedResultPublication(ctx context.Context, tx *sql.Tx, project, invocation int64) (map[string]any, bool, error) {
	view := map[string]any{"contract_version": 1}
	var validation, decision, reason string
	var decidedAt time.Time
	var formal bool
	err := tx.QueryRowContext(ctx, `SELECT s.validation,s.decision,s.reason,s.decided_at,
		EXISTS(SELECT FROM coreb_messages msg WHERE (msg.project_id,msg.conversation_id,msg.seq)=(i.project_id,i.conversation_id,i.user_seq+1)
			AND EXISTS (`+signedPublishedMessage+`))
		FROM coreb_signed_result_publications s JOIN coreb_invocations i ON (s.project_id,s.invocation_id)=(i.project_id,i.id)
		JOIN corec2_invocation_outputs o ON (s.project_id,s.invocation_id)=(o.project_id,o.invocation_id)
		WHERE (s.project_id,s.invocation_id)=($1,$2) AND s.contract_version=1 AND i.result_use_contract='signed-result-use@1'
		AND s.request_sha256=i.wire_request_sha256 AND s.request_sha256=o.signed_request_sha256 AND s.input_sha256=i.input_sha256
		AND s.receipt_sha256 IS NOT DISTINCT FROM encode(o.sha256,'hex')`, project, invocation).Scan(&validation, &decision, &reason, &decidedAt, &formal)
	if errors.Is(err, sql.ErrNoRows) {
		return view, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if decision == "published" && !formal {
		view["reason"] = "publication_identity_unverified"
		return view, false, nil
	}
	view["validation"], view["decision"], view["reason"], view["decided_at"] = validation, decision, reason, decidedAt
	return view, formal, nil
}
