package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/componentgraph"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// registerAgentConfigs registers profile CRUD, immutable history and snapshot APIs.
func registerAgentConfigs(add routeAdder, db *sql.DB) {
	const root = "/v1/projects/{project}/agent-configs"
	const components = root + "/components/{kind}/{key}"
	add("POST "+root+"/components/seed-redteam", 200, func(r *http.Request) (any, error) {
		p := pathID(r, "project")
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "owner"); err != nil {
			return nil, err
		}
		items, err := agentconfig.SeedRedTeamCatalogTx(r.Context(), tx, p, platform.Actor(r.Context()))
		if err != nil {
			return nil, err
		}
		if err = platform.Audit(r.Context(), tx, p, "agent_config.seed_redteam", p); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"contract_version": 1, "components": items}, nil
	})
	add("PUT "+components, 200, func(r *http.Request) (any, error) {
		kind, key := r.PathValue("kind"), r.PathValue("key")
		if !agentconfig.ValidComponentKind(kind) || !validProfileName(key) {
			return nil, platform.ErrInvalid
		}
		var v struct {
			Revision int64                     `json:"revision"`
			Value    json.RawMessage           `json:"value"`
			Rules    agentconfig.AssemblyRules `json:"assembly_rules"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if len(v.Value) == 0 || !json.Valid(v.Value) || v.Revision < 0 {
			return nil, platform.ErrInvalid
		}
		p := pathID(r, "project")
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "owner"); err != nil {
			return nil, err
		}
		var current int64
		err = tx.QueryRowContext(r.Context(), `SELECT current_version FROM agent_config_components WHERE project_id=$1 AND kind=$2 AND component_key=$3 FOR UPDATE`, p, kind, key).Scan(&current)
		if err == sql.ErrNoRows {
			current = 0
		} else if err != nil {
			return nil, err
		}
		if err = agentconfig.CheckRevision(current, v.Revision); err != nil {
			return nil, err
		}
		next := current + 1
		ref := componentgraph.Ref{Identity: componentgraph.Identity{Kind: kind, Key: key}, Version: next}
		if err = v.Rules.Validate(ref); err != nil {
			return nil, err
		}
		rules, err := json.Marshal(v.Rules)
		if err != nil {
			return nil, err
		}
		actor := platform.Actor(r.Context())
		if current == 0 {
			if _, err = tx.ExecContext(r.Context(), `INSERT INTO agent_config_components(project_id,kind,component_key,current_version,created_by) VALUES($1,$2,$3,$4,$5)`, p, kind, key, next, actor); err != nil {
				return nil, err
			}
		} else if _, err = tx.ExecContext(r.Context(), `UPDATE agent_config_components SET current_version=$4 WHERE project_id=$1 AND kind=$2 AND component_key=$3`, p, kind, key, next); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(r.Context(), `INSERT INTO agent_config_component_versions(project_id,kind,component_key,version,value,created_by,assembly_rules) VALUES($1,$2,$3,$4,$5,$6,$7)`, p, kind, key, next, v.Value, actor, rules); err != nil {
			return nil, err
		}
		if err = platform.Audit(r.Context(), tx, p, "agent_config.component", p); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"kind": kind, "key": key, "version": next, "value": v.Value}, nil
	})
	add("GET "+components, 200, func(r *http.Request) (any, error) {
		p := pathID(r, "project")
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		v := queryInt(r, "version", 0)
		query := `SELECT version,value,created_by,created_at,assembly_rules FROM agent_config_component_versions WHERE project_id=$1 AND kind=$2 AND component_key=$3 AND ($4=0 OR version=$4)`
		var version int64
		var value json.RawMessage
		var rules json.RawMessage
		var actor string
		var at any
		err = tx.QueryRowContext(r.Context(), query, p, r.PathValue("kind"), r.PathValue("key"), v).Scan(&version, &value, &actor, &at, &rules)
		if err != nil {
			return nil, platform.ErrInvalid
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		out := map[string]any{"kind": r.PathValue("kind"), "key": r.PathValue("key"), "version": version, "value": value, "created_by": actor, "created_at": at}
		if string(rules) != "{}" {
			out["assembly_rules"] = rules
		}
		return out, nil
	})
	add("GET "+root, 200, func(r *http.Request) (any, error) {
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, pathID(r, "project"), "viewer"); err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0)
		builtins := agentconfig.Builtins()
		names := make([]string, 0, len(builtins))
		for name := range builtins {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			c := builtins[name]
			out = append(out, map[string]any{"profile": name, "version": 1, "builtin": true, "config": c})
		}
		rows, err := tx.QueryContext(r.Context(), `SELECT p.profile,p.current_version,v.config FROM agent_profiles p JOIN agent_profile_versions v ON(v.project_id,v.profile,v.version)=(p.project_id,p.profile,p.current_version) WHERE p.project_id=$1 ORDER BY p.profile`, pathID(r, "project"))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var version int64
			var raw []byte
			if err = rows.Scan(&name, &version, &raw); err != nil {
				return nil, err
			}
			var c agentconfig.Config
			if err = json.Unmarshal(raw, &c); err != nil {
				return nil, err
			}
			out = append(out, map[string]any{"profile": name, "version": version, "builtin": false, "config": c})
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if err = rows.Close(); err != nil {
			return nil, err
		}
		return out, tx.Commit()
	})
	add("POST "+root, 201, func(r *http.Request) (any, error) {
		var v struct {
			Profile string             `json:"profile"`
			Config  agentconfig.Config `json:"config"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		v.Profile = strings.TrimSpace(v.Profile)
		if !validProfileName(v.Profile) || agentconfig.IsBuiltin(v.Profile) || agentconfig.Validate(v.Config) != nil {
			return nil, platform.ErrInvalid
		}
		p := pathID(r, "project")
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "owner"); err != nil {
			return nil, err
		}
		b, _ := json.Marshal(v.Config)
		actor := platform.Actor(r.Context())
		if _, err = tx.ExecContext(r.Context(), `INSERT INTO agent_profiles(project_id,profile,builtin,current_version,created_by) VALUES($1,$2,false,1,$3)`, p, v.Profile, actor); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(r.Context(), `INSERT INTO agent_profile_versions(project_id,profile,version,config,created_by) VALUES($1,$2,1,$3,$4)`, p, v.Profile, b, actor); err != nil {
			return nil, err
		}
		if err = platform.Audit(r.Context(), tx, p, "agent_config.create", p); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"profile": v.Profile, "version": 1, "config": v.Config}, nil
	})
	const item = root + "/{profile}"
	add("GET "+item, 200, func(r *http.Request) (any, error) {
		name := r.PathValue("profile")
		version, err := queryVersion(r)
		if err != nil {
			return nil, err
		}
		c, v, err := configAt(r.Context(), db, pathID(r, "project"), name, version)
		if err != nil {
			return nil, err
		}
		return map[string]any{"profile": name, "version": v, "builtin": agentconfig.IsBuiltin(name), "config": c}, nil
	})
	add("PUT "+item, 200, func(r *http.Request) (any, error) {
		var v struct {
			Revision int64              `json:"revision"`
			Config   agentconfig.Config `json:"config"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		name := r.PathValue("profile")
		if agentconfig.IsBuiltin(name) || !validProfileName(name) || v.Revision <= 0 || agentconfig.Validate(v.Config) != nil {
			return nil, platform.ErrInvalid
		}
		p := pathID(r, "project")
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "owner"); err != nil {
			return nil, err
		}
		var current int64
		err = tx.QueryRowContext(r.Context(), `SELECT current_version FROM agent_profiles WHERE project_id=$1 AND profile=$2 AND builtin=false FOR UPDATE`, p, name).Scan(&current)
		if err == sql.ErrNoRows {
			return nil, platform.ErrInvalid
		}
		if err != nil {
			return nil, err
		}
		if err = agentconfig.CheckRevision(current, v.Revision); err != nil {
			return nil, err
		}
		b, _ := json.Marshal(v.Config)
		next := current + 1
		actor := platform.Actor(r.Context())
		if _, err = tx.ExecContext(r.Context(), `INSERT INTO agent_profile_versions(project_id,profile,version,config,created_by) VALUES($1,$2,$3,$4,$5)`, p, name, next, b, actor); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(r.Context(), `UPDATE agent_profiles SET current_version=$3 WHERE project_id=$1 AND profile=$2`, p, name, next); err != nil {
			return nil, err
		}
		if err = platform.Audit(r.Context(), tx, p, "agent_config.update", p); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"profile": name, "version": next, "config": v.Config}, nil
	})
	add("GET "+item+"/history", 200, func(r *http.Request) (any, error) {
		p := pathID(r, "project")
		after, limit := queryInt(r, "after", 0), queryInt(r, "limit", 50)
		if after < 0 || limit < 1 || limit > 100 {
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
		rows, err := tx.QueryContext(r.Context(), `SELECT version,config,created_by,created_at FROM agent_profile_versions WHERE project_id=$1 AND profile=$2 AND version>$3 ORDER BY version LIMIT $4`, p, r.PathValue("profile"), after, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		type entry struct {
			Version   int64           `json:"version"`
			Config    json.RawMessage `json:"config"`
			CreatedBy string          `json:"created_by"`
			CreatedAt any             `json:"created_at"`
		}
		out := []entry{}
		for rows.Next() {
			var x entry
			if err = rows.Scan(&x.Version, &x.Config, &x.CreatedBy, &x.CreatedAt); err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if err = rows.Close(); err != nil {
			return nil, err
		}
		return map[string]any{"items": out}, tx.Commit()
	})
	add("GET "+item+"/diff", 200, func(r *http.Request) (any, error) {
		p := pathID(r, "project")
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		a, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		b, _ := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
		if a <= 0 || b <= 0 {
			return nil, platform.ErrInvalid
		}
		ca, _, err := agentconfig.Load(r.Context(), tx, p, agentconfig.Selector{Profile: r.PathValue("profile"), Version: a})
		if err != nil {
			return nil, err
		}
		cb, _, err := agentconfig.Load(r.Context(), tx, p, agentconfig.Selector{Profile: r.PathValue("profile"), Version: b})
		if err != nil {
			return nil, err
		}
		ma, _ := asMap(ca)
		mb, _ := asMap(cb)
		changes := map[string]any{}
		for k, v := range mb {
			if !jsonEqual(ma[k], v) {
				changes[k] = map[string]any{"from": ma[k], "to": v}
			}
		}
		return map[string]any{"from": a, "to": b, "changes": changes}, tx.Commit()
	})
	add("POST "+item+"/snapshot", 200, func(r *http.Request) (any, error) {
		var v struct {
			Version int64             `json:"version"`
			Refs    []agentconfig.Ref `json:"refs"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		tx, err := db.BeginTx(r.Context(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		s, err := agentconfig.Build(r.Context(), tx, pathID(r, "project"), agentconfig.Selector{Profile: r.PathValue("profile"), Version: v.Version}, v.Refs)
		if err != nil {
			return nil, err
		}
		return s, tx.Commit()
	})
}

func authorize(ctx context.Context, db *sql.DB, p int64, role string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, role); err != nil {
		return err
	}
	return tx.Commit()
}
func configAt(ctx context.Context, db *sql.DB, p int64, name string, version int64) (agentconfig.Config, int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return agentconfig.Config{}, 0, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return agentconfig.Config{}, 0, err
	}
	sel := agentconfig.Selector{Profile: name, Version: version}
	c, v, err := agentconfig.Load(ctx, tx, p, sel)
	if err != nil {
		return c, 0, err
	}
	return c, v, tx.Commit()
}
func validProfileName(v string) bool {
	if len(v) < 1 || len(v) > 100 {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
func queryVersion(r *http.Request) (int64, error) {
	if r.URL.Query().Get("version") == "" {
		return 0, nil
	}
	n, e := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if e != nil || n <= 0 {
		return 0, platform.ErrInvalid
	}
	return n, nil
}
func queryInt(r *http.Request, k string, d int64) int64 {
	if r.URL.Query().Get(k) == "" {
		return d
	}
	n, e := strconv.ParseInt(r.URL.Query().Get(k), 10, 64)
	if e != nil {
		return -1
	}
	return n
}
func asMap(c agentconfig.Config) (map[string]any, error) {
	b, e := json.Marshal(c)
	if e != nil {
		return nil, e
	}
	var m map[string]any
	e = json.Unmarshal(b, &m)
	return m, e
}
func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
