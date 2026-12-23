package research

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	GraphAsset       = "asset"
	GraphExploration = "exploration"

	maxGraphKeyBytes   = 200
	maxGraphLabelBytes = 1000
)

// GraphNode represents the latest (or requested) immutable version of a row in
// 003b_graph.sql (graph_nodes + graph_node_versions).
type GraphNode struct {
	ID              int64     `json:"id"`
	ProjectID       int64     `json:"project_id"`
	Graph           string    `json:"graph"`
	Kind            string    `json:"kind"`
	Key             string    `json:"key"`
	Version         int64     `json:"version"`
	Label           string    `json:"label"`
	ArtifactID      int64     `json:"artifact_id"`
	ArtifactVersion int64     `json:"artifact_version"`
	Archived        bool      `json:"archived"`
	CreatedAt       time.Time `json:"created_at,omitempty"`
}

// GraphEdge represents an immutable pinned edge in 003b_graph.sql (graph_edges).
type GraphEdge struct {
	ID          int64     `json:"id"`
	ProjectID   int64     `json:"project_id"`
	Graph       string    `json:"graph"`
	FromNodeID  int64     `json:"from_node_id"`
	FromVersion int64     `json:"from_version"`
	ToNodeID    int64     `json:"to_node_id"`
	ToVersion   int64     `json:"to_version"`
	Kind        string    `json:"kind"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
}

// GraphSummary reports counts across both descriptive project graph namespaces.
type GraphSummary struct {
	AssetNodes       int `json:"asset_nodes"`
	AssetEdges       int `json:"asset_edges"`
	ExplorationNodes int `json:"exploration_nodes"`
	ExplorationEdges int `json:"exploration_edges"`
}

// ProjectGraphs holds a bounded read-only snapshot of a project's asset and
// exploration graphs.
type ProjectGraphs struct {
	AssetNodes       []GraphNode  `json:"asset_nodes,omitempty"`
	AssetEdges       []GraphEdge  `json:"asset_edges,omitempty"`
	ExplorationNodes []GraphNode  `json:"exploration_nodes,omitempty"`
	ExplorationEdges []GraphEdge  `json:"exploration_edges,omitempty"`
	Summary          GraphSummary `json:"summary"`
}

// ValidGraphKind matches the CHECK constraint on graph_nodes in 003b_graph.sql.
func ValidGraphKind(graph, kind string) bool {
	switch graph {
	case GraphAsset:
		return kind == "component" || kind == "document"
	case GraphExploration:
		return kind == "goal" || kind == "observation" || kind == "fact" || kind == "hypothesis" || kind == "conclusion"
	default:
		return false
	}
}

// ValidGraphEdgeKind matches the CHECK constraint on graph_edges in 003b_graph.sql.
func ValidGraphEdgeKind(graph, kind string) bool {
	switch graph {
	case GraphAsset:
		return kind == "depends_on" || kind == "contains" || kind == "documents"
	case GraphExploration:
		return kind == "supports" || kind == "contradicts" || kind == "derives_from" || kind == "references" || kind == "addresses"
	default:
		return false
	}
}

// NormalizeGraphKey produces a deterministic, non-empty, valid UTF-8 node_key
// within 003b_graph.sql's 200-byte limit. Overlong keys preserve a readable
// prefix plus a 16-hex SHA-256 suffix to prevent collisions.
func NormalizeGraphKey(raw string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\x00", ""), "\r", ""))
	clean = strings.ReplaceAll(clean, "\n", " ")
	if clean == "" {
		return ""
	}
	if len(clean) <= maxGraphKeyBytes && utf8.ValidString(clean) {
		return clean
	}
	sum := sha256.Sum256([]byte(clean))
	suffix := "#" + hex.EncodeToString(sum[:8]) // 17 bytes
	prefix := truncateUTF8Bytes(clean, maxGraphKeyBytes-len(suffix))
	return strings.TrimSpace(prefix) + suffix
}

// NormalizeGraphLabel trims control characters and bounds labels to 1000 UTF-8
// bytes so graph_node_versions CHECK constraints always hold.
func NormalizeGraphLabel(raw string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(raw, "\x00", ""))
	if clean == "" {
		return ""
	}
	return strings.TrimSpace(truncateUTF8Bytes(clean, maxGraphLabelBytes))
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(min(len(s), maxBytes))
	for _, r := range s {
		if r == utf8.RuneError {
			continue
		}
		n := utf8.RuneLen(r)
		if n < 0 || b.Len()+n > maxBytes {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ArtifactVersionExistsTx reports whether (project, artifact_id, version) exists
// in artifact_versions and can satisfy graph_node_versions's foreign key.
func ArtifactVersionExistsTx(ctx context.Context, tx *sql.Tx, project, artifactID, artifactVersion int64) (bool, error) {
	if tx == nil || project <= 0 || artifactID <= 0 || artifactVersion <= 0 {
		return false, nil
	}
	var ok bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM artifact_versions WHERE project_id=$1 AND artifact_id=$2 AND version=$3)`,
		project, artifactID, artifactVersion).Scan(&ok)
	return ok, err
}

// UpsertGraphNodeTx creates or appends an immutable revision to a node in
// 003b_graph.sql inside the caller's transaction. Repeated calls with identical
// (label, artifact_id, artifact_version) are idempotent no-ops. Archived nodes
// are returned untouched without mutation.
func UpsertGraphNodeTx(ctx context.Context, tx *sql.Tx, project int64, graph, kind, key, label string, artifactID, artifactVersion int64) (GraphNode, error) {
	normKey := NormalizeGraphKey(key)
	normLabel := NormalizeGraphLabel(label)
	if tx == nil || project <= 0 || !ValidGraphKind(graph, kind) || normKey == "" || normLabel == "" || artifactID <= 0 || artifactVersion <= 0 {
		return GraphNode{}, platform.ErrInvalid
	}
	ok, err := ArtifactVersionExistsTx(ctx, tx, project, artifactID, artifactVersion)
	if err != nil {
		return GraphNode{}, err
	}
	if !ok {
		return GraphNode{}, platform.ErrInvalid
	}
	lockKey := "aegis:graph-node:" + strconv.FormatInt(project, 10) + ":" + graph + ":" + kind + ":" + normKey
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lockKey); err != nil {
		return GraphNode{}, err
	}

	var existing GraphNode
	var archived sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT n.id, n.node_key, n.graph, n.kind, n.archived_at, v.version, v.label, v.artifact_id, v.artifact_version, v.created_at
		FROM graph_nodes n
		JOIN LATERAL (
			SELECT version, label, artifact_id, artifact_version, created_at
			FROM graph_node_versions x
			WHERE x.project_id=n.project_id AND x.node_id=n.id
			ORDER BY version DESC LIMIT 1
		) v ON true
		WHERE n.project_id=$1 AND n.graph=$2 AND n.kind=$3 AND n.node_key=$4`,
		project, graph, kind, normKey).Scan(
		&existing.ID, &existing.Key, &existing.Graph, &existing.Kind, &archived,
		&existing.Version, &existing.Label, &existing.ArtifactID, &existing.ArtifactVersion, &existing.CreatedAt,
	)
	if err != nil && err != sql.ErrNoRows {
		return GraphNode{}, err
	}
	if err == nil {
		existing.ProjectID = project
		existing.Archived = archived.Valid
		if existing.Archived || (existing.Label == normLabel && existing.ArtifactID == artifactID && existing.ArtifactVersion == artifactVersion) {
			return existing, nil
		}
		nextVersion := existing.Version + 1
		var createdAt time.Time
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
			VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`,
			project, existing.ID, nextVersion, graph, normLabel, artifactID, artifactVersion).Scan(&createdAt); err != nil {
			return GraphNode{}, err
		}
		if err := platform.Audit(ctx, tx, project, "graph.node.update", existing.ID); err != nil {
			return GraphNode{}, err
		}
		existing.Version = nextVersion
		existing.Label = normLabel
		existing.ArtifactID = artifactID
		existing.ArtifactVersion = artifactVersion
		existing.CreatedAt = createdAt
		return existing, nil
	}

	var id int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO graph_nodes(project_id,graph,kind,node_key)
		VALUES($1,$2,$3,$4) RETURNING id`,
		project, graph, kind, normKey).Scan(&id); err != nil {
		return GraphNode{}, err
	}
	var createdAt time.Time
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
		VALUES($1,$2,1,$3,$4,$5,$6) RETURNING created_at`,
		project, id, graph, normLabel, artifactID, artifactVersion).Scan(&createdAt); err != nil {
		return GraphNode{}, err
	}
	if err := platform.Audit(ctx, tx, project, "graph.node.create", id); err != nil {
		return GraphNode{}, err
	}
	return GraphNode{
		ID: id, ProjectID: project, Graph: graph, Kind: kind, Key: normKey,
		Version: 1, Label: normLabel, ArtifactID: artifactID, ArtifactVersion: artifactVersion,
		CreatedAt: createdAt,
	}, nil
}

// LookupGraphNodeTx returns the latest unarchived version of a node by
// (project, graph, kind, key).
func LookupGraphNodeTx(ctx context.Context, tx *sql.Tx, project int64, graph, kind, key string) (GraphNode, bool, error) {
	normKey := NormalizeGraphKey(key)
	if tx == nil || project <= 0 || !ValidGraphKind(graph, kind) || normKey == "" {
		return GraphNode{}, false, nil
	}
	var n GraphNode
	var archived sql.NullTime
	err := tx.QueryRowContext(ctx, `
		SELECT n.id, n.node_key, n.graph, n.kind, n.archived_at, v.version, v.label, v.artifact_id, v.artifact_version, v.created_at
		FROM graph_nodes n
		JOIN LATERAL (
			SELECT version, label, artifact_id, artifact_version, created_at
			FROM graph_node_versions x
			WHERE x.project_id=n.project_id AND x.node_id=n.id
			ORDER BY version DESC LIMIT 1
		) v ON true
		WHERE n.project_id=$1 AND n.graph=$2 AND n.kind=$3 AND n.node_key=$4 AND n.archived_at IS NULL`,
		project, graph, kind, normKey).Scan(
		&n.ID, &n.Key, &n.Graph, &n.Kind, &archived,
		&n.Version, &n.Label, &n.ArtifactID, &n.ArtifactVersion, &n.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return GraphNode{}, false, nil
	}
	if err != nil {
		return GraphNode{}, false, err
	}
	n.ProjectID = project
	n.Archived = archived.Valid
	return n, true, nil
}

// EnsureGraphEdgeTx idempotently inserts an immutable pinned edge in
// 003b_graph.sql. Self-loops and missing/archived endpoints are ignored safely
// rather than failing the surrounding research commit.
func EnsureGraphEdgeTx(ctx context.Context, tx *sql.Tx, project int64, graph string, fromID, fromVersion, toID, toVersion int64, kind string) error {
	if tx == nil || project <= 0 || !ValidGraphEdgeKind(graph, kind) ||
		fromID <= 0 || fromVersion <= 0 || toID <= 0 || toVersion <= 0 {
		return nil
	}
	if fromID == toID && fromVersion == toVersion {
		return nil
	}
	var endpointsOK bool
	if err := tx.QueryRowContext(ctx, `
		SELECT
			EXISTS(SELECT 1 FROM graph_nodes n JOIN graph_node_versions v ON (v.project_id,v.node_id,v.graph)=(n.project_id,n.id,n.graph)
				WHERE n.project_id=$1 AND n.id=$2 AND n.graph=$3 AND n.archived_at IS NULL AND v.version=$4)
			AND
			EXISTS(SELECT 1 FROM graph_nodes n JOIN graph_node_versions v ON (v.project_id,v.node_id,v.graph)=(n.project_id,n.id,n.graph)
				WHERE n.project_id=$1 AND n.id=$5 AND n.graph=$3 AND n.archived_at IS NULL AND v.version=$6)`,
		project, fromID, graph, fromVersion, toID, toVersion).Scan(&endpointsOK); err != nil {
		return err
	}
	if !endpointsOK {
		return nil
	}
	var edgeID int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) DO NOTHING
		RETURNING id`,
		project, graph, fromID, fromVersion, toID, toVersion, kind).Scan(&edgeID)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return platform.Audit(ctx, tx, project, "graph.edge.create", edgeID)
}

// ReadProjectGraphsTx loads bounded latest-version asset and exploration nodes
// and edges together with exact project graph totals.
func ReadProjectGraphsTx(ctx context.Context, tx *sql.Tx, project int64, limit int) (ProjectGraphs, error) {
	var out ProjectGraphs
	if tx == nil || project <= 0 {
		return out, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT
			(SELECT count(*) FROM graph_nodes WHERE project_id=$1 AND graph='asset' AND archived_at IS NULL),
			(SELECT count(*) FROM graph_edges WHERE project_id=$1 AND graph='asset'),
			(SELECT count(*) FROM graph_nodes WHERE project_id=$1 AND graph='exploration' AND archived_at IS NULL),
			(SELECT count(*) FROM graph_edges WHERE project_id=$1 AND graph='exploration')`,
		project).Scan(&out.Summary.AssetNodes, &out.Summary.AssetEdges, &out.Summary.ExplorationNodes, &out.Summary.ExplorationEdges); err != nil {
		return out, err
	}
	var err error
	if out.AssetNodes, err = readGraphNodesTx(ctx, tx, project, GraphAsset, limit); err != nil {
		return out, err
	}
	if out.AssetEdges, err = readGraphEdgesTx(ctx, tx, project, GraphAsset, limit); err != nil {
		return out, err
	}
	if out.ExplorationNodes, err = readGraphNodesTx(ctx, tx, project, GraphExploration, limit); err != nil {
		return out, err
	}
	if out.ExplorationEdges, err = readGraphEdgesTx(ctx, tx, project, GraphExploration, limit); err != nil {
		return out, err
	}
	return out, nil
}

func readGraphNodesTx(ctx context.Context, tx *sql.Tx, project int64, graph string, limit int) ([]GraphNode, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT n.id, n.node_key, n.graph, n.kind, v.version, v.label, v.artifact_id, v.artifact_version, v.created_at
		FROM graph_nodes n
		JOIN LATERAL (
			SELECT version, label, artifact_id, artifact_version, created_at
			FROM graph_node_versions x
			WHERE x.project_id=n.project_id AND x.node_id=n.id
			ORDER BY version DESC LIMIT 1
		) v ON true
		WHERE n.project_id=$1 AND n.graph=$2 AND n.archived_at IS NULL
		ORDER BY n.id ASC LIMIT $3`,
		project, graph, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []GraphNode
	for rows.Next() {
		var n GraphNode
		if err := rows.Scan(&n.ID, &n.Key, &n.Graph, &n.Kind, &n.Version, &n.Label, &n.ArtifactID, &n.ArtifactVersion, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.ProjectID = project
		nodes = append(nodes, n)
	}
	return nodes, rows.Err()
}

func readGraphEdgesTx(ctx context.Context, tx *sql.Tx, project int64, graph string, limit int) ([]GraphEdge, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, from_node_id, from_version, to_node_id, to_version, kind, created_at
		FROM graph_edges
		WHERE project_id=$1 AND graph=$2
		ORDER BY id ASC LIMIT $3`,
		project, graph, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var edges []GraphEdge
	for rows.Next() {
		var e GraphEdge
		if err := rows.Scan(&e.ID, &e.FromNodeID, &e.FromVersion, &e.ToNodeID, &e.ToVersion, &e.Kind, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.ProjectID = project
		e.Graph = graph
		edges = append(edges, e)
	}
	return edges, rows.Err()
}
