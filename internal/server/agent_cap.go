package server

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type capabilityGrant struct {
	Actor      string    `json:"actor"`
	Key        string    `json:"key"`
	Enabled    bool      `json:"enabled"`
	Generation int64     `json:"generation"`
	ChangedBy  string    `json:"changed_by"`
	ChangedAt  time.Time `json:"changed_at"`
}

// registerAgentCaps exposes declarative registry readback and a separate
// owner-only authorization operation. It never accepts code or commands.
func registerAgentCaps(add routeAdder, db *sql.DB, cloud []agentruntime.ProviderStatus) {
	const root = "/v1/projects/{project}"
	add("GET "+root+"/agent-capabilities", 200, func(r *http.Request) (any, error) {
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, pathID(r, "project"), "viewer"); err != nil {
			return nil, err
		}
		caps, err := agentcap.ReadRegistryTx(r.Context(), tx)
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"capabilities": caps}, nil
	})
	add("GET "+root+"/agent-capabilities/health", 200, func(r *http.Request) (any, error) {
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, pathID(r, "project"), "viewer"); err != nil {
			return nil, err
		}
		caps, err := agentcap.ReadRegistryTx(r.Context(), tx)
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		check, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		out := make([]map[string]any, 0, len(caps))
		for _, c := range caps {
			row := map[string]any{"key": c.Key, "installation_status": "embedded", "configuration_status": "enabled",
				"connection_status": "not_probed", "resource_status": "not_applicable",
				"verification_scope": "deterministic_fixture", "probe_stage": "not_probed"}
			state := "unavailable"
			switch {
			case !c.Enabled:
				state = "disabled"
				row["configuration_status"] = "disabled"
			case c.Key == agentcap.SkillReferenceModelUseKey:
				state = "ready"
				row["connection_status"] = "not_applicable"
				row["verification_scope"] = "authorization_only"
				row["probe_stage"] = "registry_definition_verified"
			case c.Key == agentcap.ModelInvokeKey:
				local := agentcap.ProbeModel(check)
				state = "ready" // the built-in deterministic mock provider is available
				row["default_mock"], row["local_provider"], row["verification_scope"] = "ready", local, "mock_only"
				row["probe_stage"] = "configured_model_health"
				switch local {
				case "ready":
					row["connection_status"] = "verified"
				case "disabled":
					row["connection_status"] = "not_applicable"
				default:
					row["connection_status"] = "not_verified"
				}
			default:
				probe := agentcap.InspectMCP(check, c.Key)
				row["connection_status"], row["probe_stage"], row["resource_status"] = probe.Connection, probe.Stage, probe.Resource
				if probe.Healthy {
					state = "ready"
				}
			}
			row["state"], row["health_status"], row["checked_at"] = state, state, time.Now().UTC()
			out = append(out, row)
		}
		result := map[string]any{"capabilities": out}
		if len(cloud) > 0 {
			result["deployment_providers"] = cloud
		}
		return result, nil
	})
	add("GET "+root+"/agent-capability-grants", 200, func(r *http.Request) (any, error) {
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		p := pathID(r, "project")
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		var role string
		if err = tx.QueryRowContext(r.Context(), "SELECT role FROM members WHERE project_id=$1 AND actor=$2 FOR SHARE", p, platform.Actor(r.Context())).Scan(&role); err != nil {
			return nil, err
		}
		query := `SELECT actor,capability_key,enabled,generation,changed_by,changed_at FROM agent_capability_grants WHERE project_id=$1`
		args := []any{p}
		if role != "owner" {
			query += " AND actor=$2"
			args = append(args, platform.Actor(r.Context()))
		}
		query += " ORDER BY actor,capability_key"
		rows, err := tx.QueryContext(r.Context(), query, args...)
		if err != nil {
			return nil, err
		}
		grants := make([]capabilityGrant, 0)
		for rows.Next() {
			var g capabilityGrant
			if err = rows.Scan(&g.Actor, &g.Key, &g.Enabled, &g.Generation, &g.ChangedBy, &g.ChangedAt); err != nil {
				rows.Close()
				return nil, err
			}
			grants = append(grants, g)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"grants": grants}, nil
	})
	add("PUT "+root+"/agent-capability-grants", 204, func(r *http.Request) (any, error) {
		var v struct {
			Actor   string `json:"actor"`
			Key     string `json:"key"`
			Enabled *bool  `json:"enabled"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if v.Enabled == nil {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		event, err := agentcap.PutGrant(r.Context(), tx, pathID(r, "project"), v.Actor, v.Key, *v.Enabled)
		if err != nil {
			return nil, err
		}
		if event != 0 {
			action := "agent.capability.revoke"
			if *v.Enabled {
				action = "agent.capability.grant"
			}
			if err = platform.Audit(r.Context(), tx, pathID(r, "project"), action, event); err != nil {
				return nil, err
			}
		}
		return nil, tx.Commit()
	})
	registerCapabilityManagement(add, db)
}
