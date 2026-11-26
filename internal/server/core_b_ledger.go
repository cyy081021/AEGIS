package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/platform"
)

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
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = privateConversation(ctx, tx, project, id); err != nil {
			return nil, err
		}
		query := `SELECT id,json_build_object('id',id,'user_seq',user_seq,'state',state,'provider',provider,'model',model,'input_sha256',input_sha256,'finished_at',finished_at)
   FROM coreb_invocations WHERE project_id=$1 AND conversation_id=$2 AND id>$3 ORDER BY id LIMIT $4`
		if messages {
			query = `SELECT seq,json_build_object('seq',seq,'role',role,'content',content,'created_at',created_at)
    FROM coreb_messages WHERE project_id=$1 AND conversation_id=$2 AND seq>$3 ORDER BY seq LIMIT $4`
		}
		rows, err := tx.QueryContext(ctx, query, project, id, after, limit+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []json.RawMessage{}
		var last int64
		var next any
		for rows.Next() {
			var cursor int64
			var item json.RawMessage
			if err = rows.Scan(&cursor, &item); err != nil {
				return nil, err
			}
			if len(items) == limit {
				next = last
				break
			}
			items = append(items, item)
			last = cursor
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if err = rows.Close(); err != nil {
			return nil, err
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
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
			return nil, err
		}
		var messages string
		var refs json.RawMessage
		var hash, state, provider, model, sourceDigest string
		var conv, seq int64
		var dispatched bool
		var snapshotID sql.NullInt64
		var snapshotDigest sql.NullString
		err = tx.QueryRowContext(ctx, `SELECT c.id,i.user_seq,i.state,i.input_sha256,i.effective_messages,i.source_refs,i.provider,i.model,i.context_digest,s.id,s.digest,
    EXISTS(SELECT FROM audit_events a WHERE a.project_id=i.project_id AND a.object_id=i.id AND a.action='coreb.invocation.dispatch')
  FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
  JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(c.project_id,c.actor,i.actor_generation) AND e.present
  LEFT JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
  LEFT JOIN fixed_context_snapshots s ON (s.project_id,s.id,s.actor,s.generation)=(b.project_id,b.snapshot_id,c.actor,i.actor_generation)
  WHERE i.project_id=$1 AND i.id=$2 AND c.actor=$3`, p, id, platform.Actor(ctx)).Scan(&conv, &seq, &state, &hash, &messages, &refs, &provider, &model, &sourceDigest, &snapshotID, &snapshotDigest, &dispatched)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"contract_version": 1, "id": id, "conversation_id": conv, "user_seq": seq, "state": state, "input_sha256": hash,
			"effective_messages": json.RawMessage(messages), "effective_messages_utf8": messages, "source_refs": refs, "provider": provider, "model": model, "context_digest": sourceDigest}
		stage := "prepared"
		if dispatched {
			stage = "dispatch_checkpoint"
		}
		if state == "succeeded" || state == "refused" || state == "invalid_output" {
			stage = "response_recorded"
		}
		out["input_evidence"] = stage
		if snapshotID.Valid {
			out["context_snapshot_id"] = snapshotID.Int64
			out["context_snapshot_digest"] = snapshotDigest.String
		}
		return out, tx.Commit()
	})
}
