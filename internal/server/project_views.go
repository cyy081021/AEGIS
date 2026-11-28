package server

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerProjectViews(add routeAdder, db *sql.DB) {
	const project = "/v1/projects/{project}"
	add("GET "+project+"/events", 200, func(r *http.Request) (any, error) {
		return readProjectPage(r, db, []string{"action"}, func(tx *sql.Tx, p int64, page listPage) (any, error) {
			filters := map[string]any{}
			if action, ok := page.Filters["action"]; ok {
				if !actorPattern.MatchString(action) {
					return nil, platform.ErrInvalid
				}
				filters["action"] = action
			}
			query, args := listSQL("SELECT id,actor,action,object_id,recorded_at FROM ("+platform.ProjectEventProjection+") e", page, p, filters)
			rows, err := tx.QueryContext(r.Context(), query, args...)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			return readListPage(rows, page, func(rows *sql.Rows) (platform.Event, int64, error) {
				var e platform.Event
				err := rows.Scan(&e.ID, &e.Actor, &e.Action, &e.Object, &e.Time)
				return e, e.ID, err
			})
		})
	})
	add("GET "+project+"/events/head", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		p := pathID(r, "project")
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		var last int64
		if err = tx.QueryRowContext(r.Context(), "SELECT coalesce(max(id),0) FROM audit_events WHERE project_id=$1", p).Scan(&last); err != nil {
			return nil, err
		}
		return map[string]int64{"last_event_id": last}, tx.Commit()
	})
	add("GET "+project+"/agent-sessions/{session}/report", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		p, id := pathID(r, "project"), pathID(r, "session")
		if id < 1 {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		// Export pinned inputs and the actual invocation. Joining current findings or jobs
		// here would rewrite the meaning of a historical draft when those records changed.
		var report []byte
		err = tx.QueryRowContext(r.Context(), `SELECT CASE WHEN s.state='succeeded' THEN jsonb_build_object(
            'schema_version',1,'kind','archive_session_draft','project_id',s.project_id,'session_id',s.id,
            'session_revision',s.revision,'work_unit_id',s.work_unit_id,'finished_at',s.finished_at,
            'snapshot_sha256',s.snapshot->'digest','prompt_sha256',i.prompt_sha256,
            'profile',jsonb_build_object('key',s.snapshot->'profile','version',s.snapshot->'version'),
            'model',jsonb_build_object('provider',i.provider,'identity',i.model_identity),
            'draft',jsonb_build_object('summary',s.draft->'summary','citations',s.draft->'citations'),
            'source_refs',s.snapshot->'sources') END
            FROM agent_sessions s JOIN agent_model_invocations i ON i.session_id=s.id
            WHERE s.project_id=$1 AND s.id=$2`, p, id).Scan(&report)
		if err != nil {
			return nil, err
		}
		if report == nil {
			return nil, platform.ErrConflict
		}
		return json.RawMessage(report), tx.Commit()
	})
}
