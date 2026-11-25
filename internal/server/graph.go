package server

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/lib/pq"
)

// registerGraphs adds descriptive, project-scoped graph endpoints. Graph data
// is never interpreted as a command or passed to an executor.
func registerGraphs(add func(string, int, endpoint), db *sql.DB) {
	const base = "/v1/projects/{project}/graphs/{graph}"
	add("POST "+base+"/nodes", http.StatusCreated, func(r *http.Request) (any, error) {
		var v struct {
			Kind            string `json:"kind"`
			Key             string `json:"key"`
			Label           string `json:"label"`
			ArtifactID      int64  `json:"artifact_id"`
			ArtifactVersion int64  `json:"artifact_version"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if !validGraph(r.PathValue("graph"), v.Kind) || !validGraphText(v.Key, 200) || !validGraphText(v.Label, 1000) || v.ArtifactID <= 0 || v.ArtifactVersion <= 0 {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		p := pathID(r, "project")
		if err = platform.Authorize(r.Context(), tx, p, "editor"); err != nil {
			return nil, err
		}
		var id int64
		err = tx.QueryRowContext(r.Context(), `INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES($1,$2,$3,$4) RETURNING id`, p, r.PathValue("graph"), v.Kind, strings.TrimSpace(v.Key)).Scan(&id)
		if err != nil {
			return nil, graphWriteError(err)
		}
		if _, err = tx.ExecContext(r.Context(), `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES($1,$2,1,$3,$4,$5,$6)`, p, id, r.PathValue("graph"), strings.TrimSpace(v.Label), v.ArtifactID, v.ArtifactVersion); err != nil {
			return nil, graphWriteError(err)
		}
		if err = platform.Audit(r.Context(), tx, p, "graph.node.create", id); err != nil {
			return nil, err
		}
		node, err := readGraphNodeTx(r.Context(), tx, p, id, 1)
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return node, nil
	})
	add("GET "+base+"/nodes", http.StatusOK, func(r *http.Request) (any, error) {
		limit, after, err := graphPage(r)
		if err != nil {
			return nil, err
		}
		p, graph := pathID(r, "project"), r.PathValue("graph")
		if graph != "asset" && graph != "exploration" {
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
		rows, err := tx.QueryContext(r.Context(), `SELECT n.id,n.node_key,n.graph,n.kind,n.archived_at,v.version,v.label,v.artifact_id,v.artifact_version,v.created_at FROM graph_nodes n JOIN LATERAL (SELECT * FROM graph_node_versions x WHERE x.project_id=n.project_id AND x.node_id=n.id ORDER BY version DESC LIMIT 1) v ON true WHERE n.project_id=$1 AND n.graph=$2 AND n.archived_at IS NULL AND n.id>$3 ORDER BY n.id LIMIT $4`, p, graph, after, limit+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []graphNode{}
		for rows.Next() {
			var n graphNode
			var archived sql.NullTime
			if err = rows.Scan(&n.ID, &n.Key, &n.Graph, &n.Kind, &archived, &n.Version, &n.Label, &n.ArtifactID, &n.ArtifactVersion, &n.CreatedAt); err != nil {
				return nil, err
			}
			n.ProjectID = p
			n.Archived = archived.Valid
			items = append(items, n)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		var next any
		if len(items) > limit {
			items = items[:limit]
			next = items[len(items)-1].ID
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"items": items, "next_after": next}, nil
	})
	add("GET "+base+"/nodes/{node}", http.StatusOK, func(r *http.Request) (any, error) {
		p, id := pathID(r, "project"), graphPathID(r, "node")
		version, err := optionalPositive(r, "version")
		if err != nil {
			return nil, err
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		var n graphNode
		if version > 0 {
			n, err = scanGraphNode(tx.QueryRowContext(r.Context(), `SELECT n.id,n.node_key,n.graph,n.kind,n.archived_at,v.version,v.label,v.artifact_id,v.artifact_version,v.created_at FROM graph_nodes n JOIN graph_node_versions v ON v.project_id=n.project_id AND v.node_id=n.id WHERE n.project_id=$1 AND n.id=$2 AND n.graph=$3 AND v.version=$4`, p, id, r.PathValue("graph"), version))
		} else {
			n, err = scanGraphNode(tx.QueryRowContext(r.Context(), `SELECT n.id,n.node_key,n.graph,n.kind,n.archived_at,v.version,v.label,v.artifact_id,v.artifact_version,v.created_at FROM graph_nodes n JOIN LATERAL (SELECT * FROM graph_node_versions x WHERE x.project_id=n.project_id AND x.node_id=n.id ORDER BY version DESC LIMIT 1) v ON true WHERE n.project_id=$1 AND n.id=$2 AND n.graph=$3`, p, id, r.PathValue("graph")))
		}
		if err != nil {
			return nil, err
		}
		n.ProjectID = p
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return n, nil
	})
	add("PUT "+base+"/nodes/{node}", http.StatusOK, func(r *http.Request) (any, error) {
		var v struct {
			Revision        int64  `json:"revision"`
			Label           string `json:"label"`
			ArtifactID      int64  `json:"artifact_id"`
			ArtifactVersion int64  `json:"artifact_version"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if v.Revision <= 0 || !validGraphText(v.Label, 1000) || v.ArtifactID <= 0 || v.ArtifactVersion <= 0 {
			return nil, platform.ErrInvalid
		}
		ctx := r.Context()
		p, id := pathID(r, "project"), graphPathID(r, "node")
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
			return nil, err
		}
		var graph, kind string
		var current int64
		var archived sql.NullTime
		err = tx.QueryRowContext(ctx, `SELECT graph,kind,archived_at FROM graph_nodes WHERE project_id=$1 AND id=$2 FOR UPDATE`, p, id).Scan(&graph, &kind, &archived)
		if err != nil {
			return nil, err
		}
		if graph != r.PathValue("graph") {
			return nil, sql.ErrNoRows
		}
		if archived.Valid {
			return nil, platform.ErrConflict
		}
		if err = tx.QueryRowContext(ctx, `SELECT coalesce(max(version),0) FROM graph_node_versions WHERE project_id=$1 AND node_id=$2`, p, id).Scan(&current); err != nil {
			return nil, err
		}
		if current != v.Revision {
			return nil, platform.ErrConflict
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES($1,$2,$3,$4,$5,$6,$7)`, p, id, current+1, graph, strings.TrimSpace(v.Label), v.ArtifactID, v.ArtifactVersion); err != nil {
			return nil, graphWriteError(err)
		}
		if err = platform.Audit(ctx, tx, p, "graph.node.update", id); err != nil {
			return nil, err
		}
		node, err := readGraphNodeTx(ctx, tx, p, id, current+1)
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return node, nil
	})
	add("DELETE "+base+"/nodes/{node}", http.StatusNoContent, func(r *http.Request) (any, error) {
		var v struct {
			Revision int64 `json:"revision"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if v.Revision <= 0 {
			return nil, platform.ErrInvalid
		}
		ctx := r.Context()
		p, id := pathID(r, "project"), graphPathID(r, "node")
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
			return nil, err
		}
		var graph string
		var archived sql.NullTime
		err = tx.QueryRowContext(ctx, `SELECT graph,archived_at FROM graph_nodes WHERE project_id=$1 AND id=$2 FOR UPDATE`, p, id).Scan(&graph, &archived)
		if err != nil {
			return nil, err
		}
		if graph != r.PathValue("graph") {
			return nil, sql.ErrNoRows
		}
		var current int64
		if err = tx.QueryRowContext(ctx, `SELECT max(version) FROM graph_node_versions WHERE project_id=$1 AND node_id=$2`, p, id).Scan(&current); err != nil {
			return nil, err
		}
		if archived.Valid || current != v.Revision {
			return nil, platform.ErrConflict
		}
		res, err := tx.ExecContext(ctx, `UPDATE graph_nodes SET archived_at=clock_timestamp() WHERE project_id=$1 AND id=$2 AND archived_at IS NULL`, p, id)
		if err != nil {
			return nil, err
		}
		count, _ := res.RowsAffected()
		if count == 0 {
			return nil, platform.ErrConflict
		}
		if err = platform.Audit(ctx, tx, p, "graph.node.archive", id); err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	})
	add("POST "+base+"/nodes/{node}/edges", http.StatusCreated, func(r *http.Request) (any, error) {
		var v struct {
			FromVersion int64  `json:"from_version"`
			ToNodeID    int64  `json:"to_node_id"`
			ToVersion   int64  `json:"to_version"`
			Kind        string `json:"kind"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if v.FromVersion <= 0 || v.ToNodeID <= 0 || v.ToVersion <= 0 || !validEdgeKind(r.PathValue("graph"), v.Kind) {
			return nil, platform.ErrInvalid
		}
		ctx := r.Context()
		p, from := pathID(r, "project"), graphPathID(r, "node")
		graph := r.PathValue("graph")
		if graph != "asset" && graph != "exploration" {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
			return nil, err
		}
		locked := map[int64]sql.NullTime{}
		locks, lockErr := tx.QueryContext(ctx, `SELECT id,archived_at FROM graph_nodes WHERE project_id=$1 AND id IN ($2,$3) AND graph=$4 ORDER BY id FOR SHARE`, p, from, v.ToNodeID, graph)
		if lockErr != nil {
			return nil, lockErr
		}
		for locks.Next() {
			var lockedID int64
			var archived sql.NullTime
			if lockErr = locks.Scan(&lockedID, &archived); lockErr != nil {
				locks.Close()
				return nil, lockErr
			}
			locked[lockedID] = archived
		}
		lockErr = locks.Err()
		locks.Close()
		if lockErr != nil {
			return nil, lockErr
		}
		if _, ok := locked[from]; !ok {
			return nil, sql.ErrNoRows
		}
		if _, ok := locked[v.ToNodeID]; !ok {
			return nil, platform.ErrInvalid
		}
		if locked[from].Valid || locked[v.ToNodeID].Valid {
			return nil, platform.ErrConflict
		}
		var curr int64
		if err = tx.QueryRowContext(ctx, `SELECT max(version) FROM graph_node_versions WHERE project_id=$1 AND node_id=$2`, p, from).Scan(&curr); err != nil {
			return nil, err
		}
		if curr != v.FromVersion {
			return nil, platform.ErrConflict
		}
		var targetVersionExists bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM graph_node_versions WHERE project_id=$1 AND node_id=$2 AND version=$3)`, p, v.ToNodeID, v.ToVersion).Scan(&targetVersionExists); err != nil {
			return nil, err
		}
		if !targetVersionExists {
			return nil, platform.ErrInvalid
		}
		var e graphEdge
		e.ProjectID = p
		e.Graph = graph
		e.FromNodeID = from
		e.FromVersion = v.FromVersion
		e.ToNodeID = v.ToNodeID
		e.ToVersion = v.ToVersion
		e.Kind = strings.TrimSpace(v.Kind)
		err = tx.QueryRowContext(ctx, `INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id,created_at`, p, graph, from, v.FromVersion, v.ToNodeID, v.ToVersion, e.Kind).Scan(&e.ID, &e.CreatedAt)
		if err != nil {
			return nil, graphWriteError(err)
		}
		if err = platform.Audit(ctx, tx, p, "graph.edge.create", e.ID); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return e, nil
	})
	add("GET "+base+"/nodes/{node}/edges", http.StatusOK, func(r *http.Request) (any, error) {
		limit, after, err := graphPage(r)
		if err != nil {
			return nil, err
		}
		direction := r.URL.Query().Get("direction")
		if direction == "" {
			direction = "both"
		}
		if direction != "in" && direction != "out" && direction != "both" {
			return nil, platform.ErrInvalid
		}
		ctx := r.Context()
		p, id := pathID(r, "project"), graphPathID(r, "node")
		graph := r.PathValue("graph")
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
			return nil, err
		}
		query := `SELECT id,project_id,graph,from_node_id,from_version,to_node_id,to_version,kind,created_at FROM graph_edges WHERE project_id=$1 AND graph=$2 AND id>$3 AND `
		switch direction {
		case "out":
			query += `from_node_id=$4`
		case "in":
			query += `to_node_id=$4`
		default:
			query += `(from_node_id=$4 OR to_node_id=$4)`
		}
		query += ` ORDER BY id LIMIT $5`
		rows, err := tx.QueryContext(ctx, query, p, graph, after, id, limit+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []graphEdge{}
		for rows.Next() {
			var e graphEdge
			if err = rows.Scan(&e.ID, &e.ProjectID, &e.Graph, &e.FromNodeID, &e.FromVersion, &e.ToNodeID, &e.ToVersion, &e.Kind, &e.CreatedAt); err != nil {
				return nil, err
			}
			items = append(items, e)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		var next any
		if len(items) > limit {
			items = items[:limit]
			next = items[len(items)-1].ID
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"items": items, "next_after": next}, nil
	})
}

type graphNode struct {
	ProjectID       int64     `json:"project_id"`
	ID              int64     `json:"id"`
	Graph           string    `json:"graph"`
	Kind            string    `json:"kind"`
	Key             string    `json:"key"`
	Archived        bool      `json:"archived"`
	Version         int64     `json:"version"`
	Label           string    `json:"label"`
	ArtifactID      int64     `json:"artifact_id"`
	ArtifactVersion int64     `json:"artifact_version"`
	CreatedAt       time.Time `json:"created_at"`
}
type graphEdge struct {
	ID          int64     `json:"id"`
	ProjectID   int64     `json:"project_id"`
	Graph       string    `json:"graph"`
	FromNodeID  int64     `json:"from_node_id"`
	FromVersion int64     `json:"from_version"`
	ToNodeID    int64     `json:"to_node_id"`
	ToVersion   int64     `json:"to_version"`
	Kind        string    `json:"kind"`
	CreatedAt   time.Time `json:"created_at"`
}
type graphScanner interface{ Scan(...any) error }

func scanGraphNode(s graphScanner) (graphNode, error) {
	var n graphNode
	var a sql.NullTime
	err := s.Scan(&n.ID, &n.Key, &n.Graph, &n.Kind, &a, &n.Version, &n.Label, &n.ArtifactID, &n.ArtifactVersion, &n.CreatedAt)
	n.Archived = a.Valid
	return n, err
}

type graphQueryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readGraphNodeTx(ctx context.Context, q graphQueryRower, p, id, version int64) (graphNode, error) {
	n, err := scanGraphNode(q.QueryRowContext(ctx, `SELECT n.id,n.node_key,n.graph,n.kind,n.archived_at,v.version,v.label,v.artifact_id,v.artifact_version,v.created_at FROM graph_nodes n JOIN graph_node_versions v ON v.project_id=n.project_id AND v.node_id=n.id AND v.version=$3 WHERE n.project_id=$1 AND n.id=$2`, p, id, version))
	n.ProjectID = p
	return n, err
}
func validGraph(g, k string) bool {
	if g == "asset" {
		return k == "component" || k == "document"
	}
	if g == "exploration" {
		switch k {
		case "goal", "observation", "fact", "hypothesis", "conclusion":
			return true
		}
	}
	return false
}

func validEdgeKind(graph, kind string) bool {
	if !validGraphText(kind, 100) {
		return false
	}
	if graph == "asset" {
		switch strings.TrimSpace(kind) {
		case "depends_on", "contains", "documents":
			return true
		}
	}
	if graph == "exploration" {
		switch strings.TrimSpace(kind) {
		case "supports", "contradicts", "derives_from", "references", "addresses":
			return true
		}
	}
	return false
}
func validGraphText(s string, max int) bool {
	s = strings.TrimSpace(s)
	return len(s) > 0 && len(s) <= max
}
func graphPathID(r *http.Request, key string) int64 {
	n, e := strconv.ParseInt(r.PathValue(key), 10, 64)
	if e != nil || n <= 0 {
		return 0
	}
	return n
}
func optionalPositive(r *http.Request, key string) (int64, error) {
	s := r.URL.Query().Get(key)
	if s == "" {
		return 0, nil
	}
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n <= 0 {
		return 0, platform.ErrInvalid
	}
	return n, nil
}
func graphPage(r *http.Request) (int, int64, error) {
	limit := 50
	if s := r.URL.Query().Get("limit"); s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 || n > 100 {
			return 0, 0, platform.ErrInvalid
		}
		limit = n
	}
	after := int64(0)
	if s := r.URL.Query().Get("after"); s != "" {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 0 {
			return 0, 0, platform.ErrInvalid
		}
		after = n
	}
	return limit, after, nil
}
func graphWriteError(err error) error {
	if e, ok := err.(*pq.Error); ok {
		switch e.Code {
		case "23505":
			return platform.ErrConflict
		case "23503", "23514":
			return platform.ErrInvalid
		}
	}
	return err
}
