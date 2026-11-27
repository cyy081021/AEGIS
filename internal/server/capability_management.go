package server

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type capabilityGrantEvent struct {
	ID         int64     `json:"id"`
	Key        string    `json:"key"`
	Actor      string    `json:"actor"`
	Enabled    bool      `json:"enabled"`
	Generation int64     `json:"generation"`
	ChangedBy  string    `json:"changed_by"`
	RecordedAt time.Time `json:"recorded_at"`
	GrantState string    `json:"grant_state"`
}

func registerCapabilityManagement(add routeAdder, db *sql.DB) {
	const root = "/v1/projects/{project}/agent-capabilities"
	add("GET "+root+"/grant-history", 200, func(r *http.Request) (any, error) {
		return readCapabilityGrantHistory(r, db)
	})
	add("GET "+root+"/{capability}/skill", 200, func(r *http.Request) (any, error) {
		ctx, p := r.Context(), pathID(r, "project")
		before, err := authorizeSkill(ctx, db, p, r.PathValue("capability"))
		if err != nil {
			return nil, err
		}
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		resource, err := agentcap.ReadDigestSkill(probe)
		if err != nil {
			return nil, platform.Reason(errSystemUnavailable, "local_skill_unavailable")
		}
		after, err := authorizeSkill(ctx, db, p, r.PathValue("capability"))
		if err != nil {
			return nil, err
		}
		if after != before {
			return nil, platform.ErrForbidden
		}
		return resource, nil
	})
}

func authorizeSkill(ctx context.Context, db *sql.DB, project int64, key string) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return 0, err
	}
	if key != agentcap.DigestKey {
		return 0, sql.ErrNoRows
	}
	definitions, err := agentcap.ReadRegistryTx(ctx, tx)
	if err != nil {
		return 0, err
	}
	for _, c := range definitions {
		if c.Key != key {
			continue
		}
		if !c.Enabled {
			return 0, platform.Reason(platform.ErrConflict, "capability_disabled")
		}
		var generation int64
		err = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs
			WHERE project_id=$1 AND actor=$2 AND present`, project, platform.Actor(ctx)).Scan(&generation)
		if err != nil {
			return 0, err
		}
		return generation, tx.Commit()
	}
	return 0, sql.ErrNoRows
}

func readCapabilityGrantHistory(r *http.Request, db *sql.DB) (any, error) {
	page, err := parseListPage(r)
	if err != nil {
		return nil, err
	}
	ctx, project, actor := r.Context(), pathID(r, "project"), platform.Actor(r.Context())
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return nil, err
	}
	var role string
	if err = tx.QueryRowContext(ctx, "SELECT role FROM members WHERE project_id=$1 AND actor=$2", project, actor).Scan(&role); err != nil {
		return nil, err
	}
	order, cursor := "ASC", ">"
	if page.Desc {
		order, cursor = "DESC", "<"
	}
	rows, err := tx.QueryContext(ctx, `
		WITH visible_page AS (
			SELECT h.* FROM agent_capability_grant_events h
			WHERE h.project_id=$1 AND ($3 OR h.grantee=$2)
				AND (NOT $4 OR h.id`+cursor+`$5)
			ORDER BY h.id `+order+` LIMIT $6
		)
		SELECT h.id,h.capability_key,h.grantee,h.enabled,h.generation,h.changed_by,h.recorded_at,
			CASE WHEN NOT c.enabled THEN 'disabled'
				WHEN EXISTS (SELECT 1 FROM agent_capability_grant_events n
					WHERE n.project_id=h.project_id AND n.grantee=h.grantee AND n.capability_key=h.capability_key
						AND n.id>h.id) THEN 'superseded'
				WHEN h.enabled AND g.enabled AND g.generation=h.generation THEN 'active'
				ELSE 'revoked' END
		FROM visible_page h JOIN agent_capabilities c ON c.capability_key=h.capability_key
		LEFT JOIN agent_capability_grants g ON (g.project_id,g.actor,g.capability_key)=(h.project_id,h.grantee,h.capability_key)
		ORDER BY h.id `+order, project, actor, role == "owner", page.HasAfter, page.After, page.Limit+1)
	if err != nil {
		return nil, err
	}
	out, err := readListPage(rows, page, func(row *sql.Rows) (capabilityGrantEvent, int64, error) {
		var e capabilityGrantEvent
		err := row.Scan(&e.ID, &e.Key, &e.Actor, &e.Enabled, &e.Generation, &e.ChangedBy, &e.RecordedAt, &e.GrantState)
		return e, e.ID, err
	})
	rows.Close()
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}
