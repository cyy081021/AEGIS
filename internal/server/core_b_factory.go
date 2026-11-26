package server

import (
	"database/sql"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// A materialized manifest is identified by its immutable row ID and pinned
// profile version. Multiple publications of a profile form a version history.
func registerFactoryViews(add routeAdder, db *sql.DB) {
	const base = "/v1/projects/{project}/agent-manifests"
	type summary struct {
		ID      int64  `json:"id"`
		Version int64  `json:"version"`
		Profile string `json:"profile"`
		Digest  string `json:"digest"`
	}
	list := func(history bool) endpoint {
		return func(r *http.Request) (any, error) {
			ctx, p := r.Context(), pathID(r, "project")
			after, limit, err := pageArgs(r)
			if err != nil {
				return nil, err
			}
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return nil, err
			}
			defer tx.Rollback()
			if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
				return nil, err
			}
			var profile string
			if history {
				id := pathID(r, "manifest")
				if id <= 0 {
					return nil, platform.ErrInvalid
				}
				if err = tx.QueryRowContext(ctx, "SELECT profile FROM coreb_manifests WHERE project_id=$1 AND id=$2", p, id).Scan(&profile); err != nil {
					return nil, err
				}
			}
			rows, err := tx.QueryContext(ctx, `SELECT id,profile_version,profile,digest FROM coreb_manifests WHERE project_id=$1 AND id>$2 AND ($3='' OR profile=$3) ORDER BY id LIMIT $4`, p, after, profile, limit+1)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			items := []summary{}
			for rows.Next() {
				var m summary
				if err = rows.Scan(&m.ID, &m.Version, &m.Profile, &m.Digest); err != nil {
					return nil, err
				}
				items = append(items, m)
			}
			if err = rows.Err(); err != nil {
				return nil, err
			}
			var next any
			if len(items) > limit {
				items = items[:limit]
				next = items[limit-1].ID
			}
			return map[string]any{"items": items, "next_after": next, "contract_version": 1}, tx.Commit()
		}
	}
	add("GET "+base, 200, list(false))
	add("GET "+base+"/{manifest}/versions", 200, list(true))
	add("POST "+base+"/preview", 200, func(r *http.Request) (any, error) {
		var sel agentconfig.Selector
		if decode(r, &sel) != nil || sel.Version <= 0 {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		snap, err := agentconfig.Build(r.Context(), tx, pathID(r, "project"), sel, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contract_version": 1, "effective": snap, "grants_issued": 0}, tx.Commit()
	})
}
