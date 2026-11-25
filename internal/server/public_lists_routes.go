package server

import (
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

type publicProject struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	MyRole string `json:"my_role"`
}
type publicMaterial struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Body      string `json:"body"`
}
type publicMaterialListItem struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
}
type publicJob struct {
	ID         int64     `json:"id"`
	MaterialID int64     `json:"material_id"`
	State      string    `json:"state"`
	Attempt    int64     `json:"attempt"`
	Revision   int64     `json:"revision"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
type publicAgentSession struct {
	ID        int64     `json:"id"`
	Actor     string    `json:"actor"`
	WorkUnit  int64     `json:"work_unit_id"`
	State     string    `json:"state"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
}
type publicExecution struct {
	ID          int64     `json:"id"`
	ArtifactID  int64     `json:"artifact_id"`
	Version     int64     `json:"artifact_version"`
	State       string    `json:"state"`
	SubmittedAt time.Time `json:"submitted_at"`
}

func registerPublicLists(add routeAdder, db *sql.DB) {
	add("GET /v1/projects", 200, func(r *http.Request) (any, error) {
		page, err := parseListPage(r, "my_role")
		if err != nil {
			return nil, err
		}
		role := page.Filters["my_role"]
		if role != "" && role != "owner" && role != "editor" && role != "viewer" {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		base := "SELECT p.id,p.name,m.role FROM projects p JOIN members m ON m.project_id=p.id AND m.actor=$1"
		where := ""
		args := []any{platform.Actor(r.Context())}
		if role != "" {
			args = append(args, role)
			where = " WHERE m.role=$" + strconv.Itoa(len(args))
		}
		if page.HasAfter {
			op := ">"
			if page.Desc {
				op = "<"
			}
			args = append(args, page.After)
			if where == "" {
				where = " WHERE "
			} else {
				where += " AND "
			}
			where += "p.id" + op + "$" + strconv.Itoa(len(args))
		}
		order := " ASC"
		if page.Desc {
			order = " DESC"
		}
		args = append(args, page.Limit+1)
		rows, err := tx.QueryContext(r.Context(), base+where+" ORDER BY p.id"+order+" LIMIT $"+strconv.Itoa(len(args))+" FOR SHARE OF m", args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out, err := readListPage(rows, page, func(rows *sql.Rows) (publicProject, int64, error) {
			var v publicProject
			err := rows.Scan(&v.ID, &v.Name, &v.MyRole)
			return v, v.ID, err
		})
		if err != nil {
			return nil, err
		}
		return out, tx.Commit()
	})
	add("GET /v1/projects/{project}/materials", 200, func(r *http.Request) (any, error) {
		return readProjectPage(r, db, []string{"name"}, func(tx *sql.Tx, p int64, page listPage) (any, error) {
			filters := map[string]any{}
			if name, ok := page.Filters["name"]; ok {
				if len(name) > 200 {
					return nil, platform.ErrInvalid
				}
				filters["name"] = name
			}
			query, args := listSQL("SELECT id,project_id,name FROM materials", page, p, filters)
			rows, err := tx.QueryContext(r.Context(), query, args...)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			return readListPage(rows, page, func(rows *sql.Rows) (publicMaterialListItem, int64, error) {
				var v publicMaterialListItem
				err := rows.Scan(&v.ID, &v.ProjectID, &v.Name)
				return v, v.ID, err
			})
		})
	})
	add("GET /v1/projects/{project}/materials/{material}", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		p := pathID(r, "project")
		id := pathID(r, "material")
		if id <= 0 {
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
		var v publicMaterial
		err = tx.QueryRowContext(r.Context(), "SELECT id,project_id,name,body FROM materials WHERE project_id=$1 AND id=$2", p, id).Scan(&v.ID, &v.ProjectID, &v.Name, &v.Body)
		if err != nil {
			return nil, err
		}
		return v, tx.Commit()
	})
	add("GET /v1/projects/{project}/jobs", 200, func(r *http.Request) (any, error) {
		return readProjectPage(r, db, []string{"state", "material_id"}, func(tx *sql.Tx, p int64, page listPage) (any, error) {
			filters := map[string]any{}
			if state, ok := page.Filters["state"]; ok {
				if state != "queued" && state != "running" && state != "succeeded" && state != "failed" && state != "cancelled" && state != "blocked" {
					return nil, platform.ErrInvalid
				}
				filters["state"] = state
			}
			if raw, ok := page.Filters["material_id"]; ok {
				id, err := positiveFilterID(raw)
				if err != nil {
					return nil, err
				}
				filters["material_id"] = id
			}
			query, args := listSQL("SELECT id,material_id,state,attempt,revision,created_at,updated_at FROM jobs", page, p, filters)
			rows, err := tx.QueryContext(r.Context(), query, args...)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			return readListPage(rows, page, func(rows *sql.Rows) (publicJob, int64, error) {
				var v publicJob
				err := rows.Scan(&v.ID, &v.MaterialID, &v.State, &v.Attempt, &v.Revision, &v.CreatedAt, &v.UpdatedAt)
				return v, v.ID, err
			})
		})
	})
	add("GET /v1/projects/{project}/agent-sessions", 200, func(r *http.Request) (any, error) {
		return readProjectPage(r, db, []string{"state", "work_unit_id"}, func(tx *sql.Tx, p int64, page listPage) (any, error) {
			filters := map[string]any{}
			if state, ok := page.Filters["state"]; ok {
				if !validSessionState(state) {
					return nil, platform.ErrInvalid
				}
				filters["state"] = state
			}
			if raw, ok := page.Filters["work_unit_id"]; ok {
				id, err := positiveFilterID(raw)
				if err != nil {
					return nil, err
				}
				filters["work_unit_id"] = id
			}
			query, args := listSQL("SELECT id,actor,work_unit_id,state,revision,created_at FROM agent_sessions", page, p, filters)
			rows, err := tx.QueryContext(r.Context(), query, args...)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			return readListPage(rows, page, func(rows *sql.Rows) (publicAgentSession, int64, error) {
				var v publicAgentSession
				err := rows.Scan(&v.ID, &v.Actor, &v.WorkUnit, &v.State, &v.Revision, &v.CreatedAt)
				return v, v.ID, err
			})
		})
	})
	add("GET /v1/projects/{project}/executions", 200, func(r *http.Request) (any, error) {
		return readProjectPage(r, db, []string{"state", "artifact_id"}, func(tx *sql.Tx, p int64, page listPage) (any, error) {
			filters := map[string]any{}
			if state, ok := page.Filters["state"]; ok {
				if !validExecutionState(state) {
					return nil, platform.ErrInvalid
				}
				filters["state"] = state
			}
			if raw, ok := page.Filters["artifact_id"]; ok {
				id, err := positiveFilterID(raw)
				if err != nil {
					return nil, err
				}
				filters["artifact_id"] = id
			}
			query, args := listSQL("SELECT id,artifact_id,artifact_version,state,submitted_at FROM executions", page, p, filters)
			rows, err := tx.QueryContext(r.Context(), query, args...)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			return readListPage(rows, page, func(rows *sql.Rows) (publicExecution, int64, error) {
				var v publicExecution
				err := rows.Scan(&v.ID, &v.ArtifactID, &v.Version, &v.State, &v.SubmittedAt)
				return v, v.ID, err
			})
		})
	})
}

func positiveFilterID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, platform.ErrInvalid
	}
	return id, nil
}

func validSessionState(state string) bool {
	switch state {
	case "running", "cancel_requested", "succeeded", "model_error", "tool_error", "invalid_output", "refused", "timed_out", "cancelled", "revoked", "interrupted":
		return true
	}
	return false
}

func validExecutionState(state string) bool {
	switch state {
	case "running", "cancel_requested", "succeeded", "failed", "timed_out", "cancelled", "revoked", "interrupted":
		return true
	}
	return false
}

type projectPageReader func(*sql.Tx, int64, listPage) (any, error)

func readProjectPage(r *http.Request, db *sql.DB, allowedFilters []string, read projectPageReader) (any, error) {
	page, err := parseListPage(r, allowedFilters...)
	if err != nil {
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
	out, err := read(tx, p, page)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}
