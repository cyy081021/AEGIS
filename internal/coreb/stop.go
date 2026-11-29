package coreb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func (s Store) Stop(ctx context.Context, p, id, revision int64, key string) error {
	if p <= 0 || id <= 0 || revision <= 0 || !validKey(key) {
		return platform.ErrInvalid
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "editor"); e != nil {
		return e
	}
	var current, storedActorGeneration, currentActorGeneration int64
	var state, oldKey, oldFP string
	e = tx.QueryRowContext(ctx, `SELECT revision,state,coalesce(stop_request_key,''),coalesce(stop_fingerprint,''),actor_generation FROM coreb_conversations WHERE project_id=$1 AND id=$2 AND actor=$3 FOR UPDATE`, p, id, platform.Actor(ctx)).Scan(&current, &state, &oldKey, &oldFP, &storedActorGeneration)
	if e != nil {
		return e
	}
	if e = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present`, p, platform.Actor(ctx)).Scan(&currentActorGeneration); e != nil {
		return e
	}
	if currentActorGeneration != storedActorGeneration {
		return platform.ErrForbidden
	}
	raw, _ := json.Marshal(struct {
		Action   string
		Revision int64
	}{"stop", revision})
	sum := sha256.Sum256(raw)
	fp := hex.EncodeToString(sum[:])
	if state == "closed" && oldKey == key && oldFP == fp && current == revision+1 {
		return tx.Commit()
	}
	if current != revision || state != "open" {
		return platform.ErrConflict
	}
	if _, e = tx.ExecContext(ctx, `UPDATE coreb_conversations SET state='closed',revision=revision+1,stop_request_key=$3,stop_fingerprint=$4,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, id, key, fp); e != nil {
		return e
	}
	rows, e := tx.QueryContext(ctx, `SELECT i.id,i.state,EXISTS(SELECT FROM corec2_invocation_outputs o
		WHERE (o.project_id,o.invocation_id)=(i.project_id,i.id) AND o.signed_http IS NOT NULL)
		FROM coreb_invocations i WHERE i.project_id=$1 AND i.conversation_id=$2 AND i.state IN ('accepted','running') FOR UPDATE OF i`, p, id)
	if e != nil {
		return e
	}
	type invState struct {
		id      int64
		state   string
		receipt bool
	}
	var affected []invState
	for rows.Next() {
		var v invState
		if e = rows.Scan(&v.id, &v.state, &v.receipt); e != nil {
			rows.Close()
			return e
		}
		affected = append(affected, v)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return e
	}
	rows.Close()
	for _, v := range affected {
		next := "cancelled"
		if v.state == "running" && !v.receipt {
			next = "unknown"
		}
		if _, e = tx.ExecContext(ctx, `UPDATE coreb_invocations SET state=$3,finished_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, v.id, next); e != nil {
			return e
		}
		if e = platform.Audit(ctx, tx, p, "coreb.invocation."+next, v.id); e != nil {
			return e
		}
	}
	if e = platform.Audit(ctx, tx, p, "coreb.conversation.stop", id); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	for _, v := range affected {
		if v.state == "running" && s.cancels != nil {
			if cancel, ok := s.cancels.Load(v.id); ok {
				cancel.(context.CancelFunc)()
			}
		}
	}
	return nil
}
