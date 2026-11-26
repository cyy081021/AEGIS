package contextmanager

import (
	"context"
	"database/sql"
)

// Review provenance keeps each explicit link-edge tuple, including multiple
// directions for the same evidence and the legacy single-link review. Empty
// evidence stays empty. Numeric IDs follow the existing fixed-source codec.
type ReviewEvidence struct {
	Evidence           int64  `json:"evidence_id,string"`
	Material           int64  `json:"material_id,string"`
	Link               int64  `json:"link_id,string"`
	Edge               *int64 `json:"edge_id,string,omitempty"`
	Relation           string `json:"relation,omitempty"`
	Observation        int64  `json:"observation_id,string"`
	ObservationVersion int64  `json:"observation_version"`
	Artifact           int64  `json:"artifact_id,string"`
	ArtifactVersion    int64  `json:"artifact_version"`
	ArtifactSHA        string `json:"artifact_sha256"`
}

type FixedReview struct {
	Actor       string           `json:"actor"`
	Status      string           `json:"status"`
	Finding     int64            `json:"finding_id,string"`
	EvidenceSet *int64           `json:"evidence_set_version,omitempty"`
	Evidence    []ReviewEvidence `json:"evidence"`
}

func readFixedReview(ctx context.Context, tx *sql.Tx, p, id, version int64) (*FixedReview, string, error) {
	var review FixedReview
	var rationale string
	var link, edge *int64
	err := tx.QueryRowContext(ctx, `SELECT actor,status,finding_id,evidence_set_version,link_id,edge_id,rationale
        FROM finding_reviews WHERE project_id=$1 AND id=$2 AND revision=$3`, p, id, version).
		Scan(&review.Actor, &review.Status, &review.Finding, &review.EvidenceSet, &link, &edge, &rationale)
	if err != nil {
		return nil, "", err
	}
	rows, err := tx.QueryContext(ctx, `WITH members(link_id,edge_id) AS (
        SELECT i.link_id,i.edge_id FROM finding_evidence_set_items i WHERE i.project_id=$1 AND i.finding_id=$2 AND i.version=$3
        UNION ALL SELECT $4::bigint,$5::bigint WHERE $3::bigint IS NULL AND $4::bigint IS NOT NULL
    ) SELECT l.evidence_id,e.material_id,l.id,m.edge_id,coalesce(g.kind,''),l.observation_id,l.observation_version,
        n.artifact_id,n.artifact_version,encode(a.sha256,'hex')
      FROM members m JOIN observation_evidence l ON (l.project_id,l.id)=($1,m.link_id)
      JOIN evidence e ON (e.project_id,e.id)=(l.project_id,l.evidence_id)
      JOIN graph_node_versions n ON (n.project_id,n.node_id,n.version)=(l.project_id,l.observation_id,l.observation_version)
      JOIN artifact_versions a ON (a.project_id,a.artifact_id,a.version)=(n.project_id,n.artifact_id,n.artifact_version)
      LEFT JOIN graph_edges g ON (g.project_id,g.id)=($1,m.edge_id)
      ORDER BY l.id,m.edge_id`, p, review.Finding, review.EvidenceSet, link, edge)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	review.Evidence = []ReviewEvidence{}
	for rows.Next() {
		var r ReviewEvidence
		if err := rows.Scan(&r.Evidence, &r.Material, &r.Link, &r.Edge, &r.Relation, &r.Observation, &r.ObservationVersion, &r.Artifact, &r.ArtifactVersion, &r.ArtifactSHA); err != nil {
			return nil, "", err
		}
		review.Evidence = append(review.Evidence, r)
	}
	return &review, rationale, rows.Err()
}
