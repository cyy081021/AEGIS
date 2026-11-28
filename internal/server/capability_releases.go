package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/componentgraph"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerCapabilityReleases(add routeAdder, db *sql.DB) {
	const base = "/v1/projects/{project}/capability-releases"
	add("GET "+base, 200, func(r *http.Request) (any, error) {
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
		items, err := agentcap.ListReleases(ctx, tx, p, after, limit+1)
		if err != nil {
			return nil, err
		}
		var next any
		if len(items) > limit {
			items = items[:limit]
			next = items[limit-1].ID
		}
		return map[string]any{"contract_version": 1, "items": items, "next_after": next}, tx.Commit()
	})
	add("POST "+base, 201, func(r *http.Request) (any, error) {
		var req agentcap.ReleaseDefinition
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		ctx, p := r.Context(), pathID(r, "project")
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "owner"); err != nil {
			return nil, err
		}
		release, err := agentcap.PublishRelease(ctx, tx, p, req)
		if err != nil {
			return nil, err
		}
		return release, tx.Commit()
	})
	const version = base + "/{release}/versions/{version}"
	add("GET "+base+"/{release}", 200, readCapabilityRelease(db))
	add("GET "+version, 200, readCapabilityRelease(db))
	add("PUT "+version+"/state", 200, func(r *http.Request) (any, error) {
		ctx, p := r.Context(), pathID(r, "project")
		var req struct {
			Revision int64  `json:"revision"`
			State    string `json:"state"`
			Reason   string `json:"reason"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "owner"); err != nil {
			return nil, err
		}
		release, err := agentcap.ChangeRelease(ctx, tx, p, releaseRef(r), req.Revision, req.State, req.Reason)
		if err != nil {
			return nil, err
		}
		return release, tx.Commit()
	})
}

func readCapabilityRelease(db *sql.DB) endpoint {
	return func(r *http.Request) (any, error) {
		ctx, p := r.Context(), pathID(r, "project")
		ref := releaseRef(r)
		head := r.PathValue("version") == ""
		if !head && !ref.Valid() {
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
		if err = agentcap.LockReleases(ctx, tx, p, false); err != nil {
			return nil, err
		}
		if head {
			if err = tx.QueryRowContext(ctx, `SELECT version FROM agent_capability_releases
				WHERE project_id=$1 AND release_key=$2 ORDER BY version DESC LIMIT 1`, p, ref.Key).Scan(&ref.Version); err != nil {
				return nil, err
			}
		}
		release, err := agentcap.ReadReleaseTx(ctx, tx, p, ref)
		if err != nil {
			return nil, err
		}
		grant := "no_execution_binding"
		if release.ExecutionBinding != "" {
			grant = "not_granted"
			_, err = agentcap.GrantEpoch(ctx, tx, p, release.ExecutionBinding)
			if err == nil {
				grant = "granted"
			} else if !errors.Is(err, platform.ErrForbidden) {
				return nil, err
			}
		}
		var raw json.RawMessage
		err = tx.QueryRowContext(ctx, `SELECT jsonb_agg(jsonb_build_object('revision',revision,'state',state,'reason',reason,'actor',actor,'recorded_at',recorded_at) ORDER BY revision)
		   FROM (SELECT revision,state,reason,actor,recorded_at FROM agent_capability_release_events
		         WHERE project_id=$1 AND release_id=$2 ORDER BY revision DESC LIMIT 100) recent`, p, release.ID).Scan(&raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contract_version": 1, "release": release, "authorization": grant, "events": raw}, tx.Commit()
	}
}

func releaseRef(r *http.Request) componentgraph.Ref {
	return componentgraph.Ref{Identity: componentgraph.Identity{Kind: agentcap.ReleaseKind, Key: r.PathValue("release")}, Version: pathID(r, "version")}
}
