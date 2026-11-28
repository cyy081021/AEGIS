package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func registerCoreWorkflow(add routeAdder, db *sql.DB, blobs artifact.Store) {
	core := workflow.NewCore(db, blobs)
	const p = "/v1/projects/{project}"
	add("POST "+p+"/workflow-definitions", 201, func(r *http.Request) (any, error) {
		return publishCoreDefinition(r, core, false)
	})
	add("POST "+p+"/workflow-definitions/{definition}/versions", 201, func(r *http.Request) (any, error) {
		return publishCoreDefinition(r, core, true)
	})
	add("GET "+p+"/workflow-definitions", 200, func(r *http.Request) (any, error) {
		after, limit, e := pageArgs(r)
		if e != nil {
			return nil, e
		}
		return listCoreDefinitions(r.Context(), db, pathID(r, "project"), after, limit)
	})
	add("GET "+p+"/workflow-definitions/{definition}/versions/{version}", 200, func(r *http.Request) (any, error) {
		return getCoreDefinition(r.Context(), db, pathID(r, "project"), pathID(r, "definition"), pathID(r, "version"))
	})
	add("POST "+p+"/workflow-runs", 202, func(r *http.Request) (any, error) {
		var v struct {
			Contract     int                `json:"contract_version"`
			DefinitionID platform.DecimalID `json:"definition_id"`
			Version      int64              `json:"version"`
			MaterialID   platform.DecimalID `json:"material_id"`
			SnapshotID   platform.DecimalID `json:"context_snapshot_id"`
			RequestKey   string             `json:"request_key"`
			Inputs       json.RawMessage    `json:"input_bindings"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		if v.Contract == 3 && v.MaterialID == 0 && v.Inputs == nil {
			return core.StartContextRun(r.Context(), pathID(r, "project"), int64(v.DefinitionID), v.Version, int64(v.SnapshotID), v.RequestKey)
		}
		if v.Contract == 4 && v.MaterialID == 0 && v.SnapshotID > 0 {
			var bindings map[string][]int
			if e := json.Unmarshal(v.Inputs, &bindings); e != nil || len(bindings) == 0 {
				return nil, platform.ErrInvalid
			}
			return core.StartTypedRun(r.Context(), pathID(r, "project"), int64(v.DefinitionID), v.Version, int64(v.SnapshotID), v.RequestKey, bindings)
		}
		if v.SnapshotID != 0 {
			return nil, platform.ErrInvalid
		}
		if v.Contract == 2 && v.MaterialID == 0 {
			var members []struct {
				Kind    string             `json:"kind"`
				Role    string             `json:"role"`
				ID      platform.DecimalID `json:"id"`
				Version int64              `json:"version"`
				SHA256  string             `json:"sha256"`
			}
			dec := json.NewDecoder(bytes.NewReader(v.Inputs))
			dec.DisallowUnknownFields()
			if e := dec.Decode(&members); e != nil {
				return nil, platform.ErrInvalid
			}
			inputs := make([]workflow.ArtifactBinding, len(members))
			for i, member := range members {
				inputs[i] = workflow.ArtifactBinding{Kind: member.Kind, Role: member.Role, ID: int64(member.ID), Version: member.Version, SHA256: member.SHA256}
			}
			return core.StartBoundRun(r.Context(), pathID(r, "project"), int64(v.DefinitionID), v.Version, v.RequestKey, inputs)
		}
		if v.Inputs != nil {
			return nil, platform.ErrInvalid
		}
		return core.StartRun(r.Context(), pathID(r, "project"), v.Contract, int64(v.DefinitionID), v.Version, int64(v.MaterialID), v.RequestKey)
	})
	add("GET "+p+"/workflow-runs", 200, func(r *http.Request) (any, error) {
		after, limit, e := pageArgs(r)
		if e != nil {
			return nil, e
		}
		return listCoreRuns(r.Context(), db, pathID(r, "project"), after, limit)
	})
	add("GET "+p+"/workflow-runs/{run}", 200, func(r *http.Request) (any, error) {
		return getCoreRun(r.Context(), db, pathID(r, "project"), pathID(r, "run"))
	})
	add("GET "+p+"/workflow-runs/{run}/steps", 200, func(r *http.Request) (any, error) {
		after, limit, e := pageStepArgs(r)
		if e != nil {
			return nil, e
		}
		return listCoreSteps(r.Context(), db, pathID(r, "project"), pathID(r, "run"), after, limit)
	})
	add("POST "+p+"/workflow-runs/{run}/actions", 200, func(r *http.Request) (any, error) {
		var v struct {
			Action     string `json:"action"`
			Expected   int64  `json:"expected_revision"`
			RequestKey string `json:"request_key"`
			Reason     string `json:"reason"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		return core.ActOnRun(r.Context(), pathID(r, "project"), pathID(r, "run"), v.Action, v.Expected, v.RequestKey, v.Reason)
	})
	add("POST "+p+"/workflow-runs/{run}/steps/{step}/decisions", 201, func(r *http.Request) (any, error) {
		var v struct {
			Decision   string             `json:"decision"`
			Expected   int64              `json:"expected_revision"`
			RequestKey string             `json:"request_key"`
			Rationale  string             `json:"rationale"`
			ReviewID   platform.DecimalID `json:"review_id,omitempty"`
		}
		if e := decode(r, &v); e != nil {
			return nil, e
		}
		return core.DecideGate(r.Context(), pathID(r, "project"), pathID(r, "run"), r.PathValue("step"), v.Decision, v.Expected, v.RequestKey, v.Rationale, int64(v.ReviewID))
	})
}

func definitionMatches(ctx context.Context, db *sql.DB, p, id int64, key string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "owner"); err != nil {
		return err
	}
	var existing string
	if err = tx.QueryRowContext(ctx, "SELECT key FROM workflow_definitions WHERE project_id=$1 AND id=$2", p, id).Scan(&existing); err != nil {
		return err
	}
	if existing != key {
		return platform.ErrConflict
	}
	return tx.Commit()
}

func coreQuery(r *http.Request) (url.Values, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, platform.ErrInvalid
	}
	for k, v := range q {
		if (k != "after" && k != "limit") || len(v) != 1 || v[0] == "" {
			return nil, platform.ErrInvalid
		}
	}
	return q, nil
}
func pageStepArgs(r *http.Request) (string, int, error) {
	q, err := coreQuery(r)
	if err != nil {
		return "", 0, err
	}
	after := q.Get("after")
	if after != "" && !workflow.IsStepKey(after) {
		return "", 0, platform.ErrInvalid
	}
	limit := 50
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return "", 0, platform.ErrInvalid
		}
	}
	return after, limit, nil
}
func pageArgs(r *http.Request) (int64, int, error) {
	if _, err := coreQuery(r); err != nil {
		return 0, 0, err
	}
	p, err := parseListPage(r)
	return p.After, p.Limit, err
}

func listCoreDefinitions(ctx context.Context, db *sql.DB, p, after int64, limit int) (any, error) {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,key,revision,active,(SELECT max(version) FROM workflow_definition_versions v WHERE v.project_id=d.project_id AND v.definition_id=d.id) FROM workflow_definitions d WHERE project_id=$1 AND id>$2 ORDER BY id LIMIT $3`, p, after, limit+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, rev, version int64
		var key string
		var active bool
		if e = rows.Scan(&id, &key, &rev, &active, &version); e != nil {
			return nil, e
		}
		items = append(items, map[string]any{"id": strconv.FormatInt(id, 10), "key": key, "revision": rev, "active": active, "latest_version": version})
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	var next any
	if len(items) > limit {
		next = items[limit-1]["id"]
		items = items[:limit]
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"items": items, "next_after": next}, nil
}
func getCoreDefinition(ctx context.Context, db *sql.DB, p, id, v int64) (any, error) {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	var key, digest string
	var rev int64
	var contract int
	var active bool
	var steps json.RawMessage
	e = tx.QueryRowContext(ctx, `SELECT d.key,d.revision,d.active,v.digest,v.steps,v.contract_version FROM workflow_definitions d JOIN workflow_definition_versions v ON (v.project_id,v.definition_id)=(d.project_id,d.id) WHERE d.project_id=$1 AND d.id=$2 AND v.version=$3`, p, id, v).Scan(&key, &rev, &active, &digest, &steps, &contract)
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	out := map[string]any{"id": strconv.FormatInt(id, 10), "version": v, "revision": rev, "key": key, "active": active, "digest": digest, "steps": steps, "contract_version": contract}
	if contract == 4 {
		var def workflow.TypedDefinition
		if err := json.Unmarshal(steps, &def); err != nil {
			return nil, err
		}
		out["steps"], out["profile_ref"], out["input_slots"], out["choices"], out["exports"] = def.Steps, def.ProfileRef, def.InputSlots, def.Choices, def.Exports
	}
	return out, nil
}

func listCoreRuns(ctx context.Context, db *sql.DB, p, after int64, limit int) (any, error) {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT r.id,r.state,r.revision,r.definition_id,r.definition_version,r.actor,r.request_key,r.created_at,v.contract_version
		FROM workflow_runs r JOIN workflow_definition_versions v ON (v.project_id,v.definition_id,v.version)=(r.project_id,r.definition_id,r.definition_version)
		WHERE r.project_id=$1 AND r.id>$2 ORDER BY r.id LIMIT $3`, p, after, limit+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, rev, d, v int64
		var state, actor, key string
		var created any
		var contract int
		if e = rows.Scan(&id, &state, &rev, &d, &v, &actor, &key, &created, &contract); e != nil {
			return nil, e
		}
		items = append(items, map[string]any{"id": strconv.FormatInt(id, 10), "state": state, "revision": rev, "definition_id": d, "definition_version": v, "actor": actor, "request_key": key, "created_at": created, "contract_version": contract})
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	var next any
	if len(items) > limit {
		next = items[limit-1]["id"]
		items = items[:limit]
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"items": items, "next_after": next}, nil
}
func getCoreRun(ctx context.Context, db *sql.DB, p, id int64) (any, error) {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	var state, actor, key, digest, sha, cause string
	var rev, d, v, m int64
	var contract int
	e = tx.QueryRowContext(ctx, `SELECT r.state,r.revision,r.definition_id,r.definition_version,r.actor,r.request_key,r.fingerprint,coalesce(r.material_id,0),coalesce(r.material_sha256,''),coalesce(r.block_reason,''),v.contract_version
		FROM workflow_runs r JOIN workflow_definition_versions v ON (v.project_id,v.definition_id,v.version)=(r.project_id,r.definition_id,r.definition_version)
		WHERE r.project_id=$1 AND r.id=$2`, p, id).Scan(&state, &rev, &d, &v, &actor, &key, &digest, &m, &sha, &cause, &contract)
	if e != nil {
		return nil, e
	}
	if contract == 4 {
		var choices json.RawMessage
		e = tx.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('choice',choice_key,'case',case_key,'step',predicate_step,'attempt',predicate_attempt,'port',predicate_port) ORDER BY choice_key),'[]')
			FROM workflow_choice_decisions WHERE project_id=$1 AND run_id=$2`, p, id).Scan(&choices)
		if e != nil {
			return nil, e
		}
		return map[string]any{"id": strconv.FormatInt(id, 10), "state": state, "revision": rev, "definition_id": d, "definition_version": v,
			"actor": actor, "request_key": key, "fingerprint": digest, "contract_version": 4, "block_reason": cause, "choice_decisions": choices}, tx.Commit()
	}
	if m == 0 {
		var isContext bool
		if e = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM workflow_context_runs WHERE project_id=$1 AND run_id=$2)`, p, id).Scan(&isContext); e != nil {
			return nil, e
		}
		if isContext {
			return map[string]any{"id": strconv.FormatInt(id, 10), "state": state, "revision": rev, "definition_id": d, "definition_version": v,
				"actor": actor, "request_key": key, "fingerprint": digest, "contract_version": 3, "block_reason": cause}, tx.Commit()
		}
		inputs, e := workflow.LoadBindings(ctx, tx, p, id)
		if e != nil {
			return nil, e
		}
		return map[string]any{"id": strconv.FormatInt(id, 10), "state": state, "revision": rev, "definition_id": d, "definition_version": v, "actor": actor, "request_key": key, "fingerprint": digest, "contract_version": 2, "input_bindings": inputs, "block_reason": cause}, tx.Commit()
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"id": strconv.FormatInt(id, 10), "state": state, "revision": rev, "definition_id": d, "definition_version": v, "actor": actor, "request_key": key, "fingerprint": digest, "material_id": m, "material_sha256": sha, "block_reason": cause}, nil
}
func listCoreSteps(ctx context.Context, db *sql.DB, p, id int64, after string, limit int) (any, error) {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT s.step_key,s.kind,s.state,s.revision,s.current_attempt,coalesce(s.block_reason,''),s.needs,
	 (SELECT count(*) FROM workflow_step_attempts a WHERE a.project_id=s.project_id AND a.run_id=s.run_id AND a.step_key=s.step_key),
	 (SELECT CASE WHEN v.contract_version=4 THEN jsonb_build_object('attempt',c.attempt,'schema_version',c.schema_version,'created_at',c.created_at)
	  ELSE jsonb_build_object('attempt',c.attempt,'schema_version',c.schema_version,'input_digest',c.input_digest,'output_digest',c.output_digest,'outputs',c.outputs,'created_at',c.created_at)
	  END FROM workflow_checkpoints c WHERE c.project_id=s.project_id AND c.run_id=s.run_id AND c.step_key=s.step_key
	  AND (v.contract_version<>4 OR (c.attempt=s.current_attempt AND s.state='succeeded')) ORDER BY c.attempt DESC LIMIT 1),
	 COALESCE((SELECT jsonb_agg(jsonb_build_object('attempt',a.attempt,'state',a.state,'job_id',a.job_id,'job_attempt',a.job_attempt,'error_code',a.error_code,'started_at',a.started_at,'finished_at',a.finished_at) ORDER BY a.attempt) FROM workflow_step_attempts a WHERE a.project_id=s.project_id AND a.run_id=s.run_id AND a.step_key=s.step_key),'[]'::jsonb)
	,coalesce((SELECT jsonb_agg(jsonb_build_object('id',d.id::text,'actor',d.actor,'decision',d.decision,'rationale',d.rationale,'review_id',d.review_id::text,'expected_revision',d.expected_revision,'recorded_at',d.created_at) ORDER BY d.id)
			 FROM workflow_gate_decisions d WHERE d.project_id=s.project_id AND d.run_id=s.run_id AND d.step_key=s.step_key),'[]'::jsonb)
	 ,v.contract_version,s.outputs
	 FROM workflow_steps s JOIN workflow_definition_versions v ON (v.project_id,v.definition_id,v.version)=(s.project_id,s.definition_id,s.definition_version)
	 WHERE s.project_id=$1 AND s.run_id=$2 AND s.step_key>$3 ORDER BY s.step_key LIMIT $4`, p, id, after, limit+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var key, kind, state, reason string
		var rev, attempt int64
		var needs, checkpoint, attempts, decisions []byte
		var count int64
		var contract int
		var outTypes json.RawMessage
		if e = rows.Scan(&key, &kind, &state, &rev, &attempt, &reason, &needs, &count, &checkpoint, &attempts, &decisions, &contract, &outTypes); e != nil {
			return nil, e
		}
		item := map[string]any{"step_key": key, "kind": kind, "state": state, "revision": rev, "attempt": attempt, "attempt_count": count, "needs": json.RawMessage(needs), "attempts": json.RawMessage(attempts), "decisions": json.RawMessage(decisions), "block_reason": reason, "checkpoint": json.RawMessage(checkpoint)}
		if contract == 4 {
			item["contract_version"], item["output_types"] = 4, outTypes
		}
		items = append(items, item)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	var next any
	if len(items) > limit {
		next = items[limit-1]["step_key"]
		items = items[:limit]
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"items": items, "next_after": next}, nil
}
