package server

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// This route supplies the verified artifact bytes to the existing read-only
// Lines capability. Its request provides no free-form tool or content inputs.
func skillLineAnalysis(db *sql.DB, blobs artifact.Store) func(*http.Request) (any, error) {
	// Each analysis holds one transaction through the bounded local call.
	// Leave room in the service's shared connection pool for other requests.
	slots := make(chan struct{}, 4)
	return func(r *http.Request) (any, error) {
		var request struct {
			Revision int64 `json:"revision"`
		}
		p, id := pathID(r, "project"), pathID(r, "release")
		if p <= 0 || id <= 0 || r.URL.RawQuery != "" || decode(r, &request) != nil || request.Revision <= 0 {
			return nil, platform.ErrInvalid
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			return nil, platform.Reason(errSystemUnavailable, "skill_analysis_busy")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		actor := platform.Actor(ctx)
		member, err := platform.MemberEpoch(ctx, tx, p, actor, "editor")
		if err != nil {
			return nil, err
		}
		grant, err := agentcap.GrantEpoch(ctx, tx, p, agentcap.LinesKey)
		if err != nil {
			return nil, err
		}
		document, err := agentcap.ReadSkillDocument(ctx, tx, blobs, p, id, false)
		if err != nil {
			return nil, err
		}
		if document.Release.Revision != request.Revision {
			return nil, platform.Reason(platform.ErrConflict, "skill_revision_changed")
		}
		if len(document.Content) > agentcap.MaxInputBytes {
			return nil, platform.Reason(platform.ErrInvalid, "skill_analysis_input_limit")
		}
		result, err := agentcap.Run(ctx, agentcap.LinesKey, string(document.Content))
		if err != nil {
			return nil, platform.Reason(errSystemUnavailable, "skill_analysis_unavailable")
		}
		const action = "skill_release.lines_analyzed"
		if err = platform.Audit(ctx, tx, p, action, id); err != nil {
			return nil, err
		}
		// Audit keeps the project event sequence locked until commit.
		var auditID int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM audit_events WHERE project_id=$1 AND actor=$2
			AND action=$3 AND object_id=$4 ORDER BY id DESC LIMIT 1`, p, actor, action, id).Scan(&auditID)
		if err != nil {
			return nil, err
		}
		// The row locks serialize revocation and withdrawal. Time-based expiry
		// can still pass while the worker or audit write is pending.
		keyState := document.KeyState()
		if !document.Available(keyState) {
			return nil, platform.Reason(platform.ErrConflict, "skill_release_unavailable")
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{
			"contract_version": 1, "release": document.Release, "source_representation": "original",
			"verification": "signature_verified", "key_state": keyState, "actor": actor,
			"member_generation": member, "grant_generation": grant, "capability": agentcap.LinesKey,
			"result": result, "audit_event_id": auditID,
		}, nil
	}
}
