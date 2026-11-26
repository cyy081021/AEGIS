package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// The document contract pins one material. A reviewer can attach a named
// review only when every item it reviewed is covered by this proposal.
func documentEvidence(ctx context.Context, tx *sql.Tx, project, material int64) (json.RawMessage, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `WITH links AS MATERIALIZED (
		SELECT l.id, l.evidence_id, l.observation_id, l.observation_version
		FROM observation_evidence l
		JOIN evidence e ON (e.project_id,e.id)=(l.project_id,l.evidence_id)
		JOIN graph_nodes n ON (n.project_id,n.id)=(l.project_id,l.observation_id)
		WHERE l.project_id=$1 AND e.material_id=$2 AND n.graph='exploration' AND n.kind='observation'
		ORDER BY l.id LIMIT 51
	), shown AS (SELECT * FROM links ORDER BY id LIMIT 50),
	reviews AS (
		SELECT r.id AS review_id, f.id AS finding_id, f.revision AS finding_revision,
			f.goal_id, f.goal_version, f.conclusion_id, f.conclusion_version, r.evidence_set_version
		FROM finding_reviews r
		JOIN findings f ON (f.project_id,f.id,f.revision)=(r.project_id,r.finding_id,r.revision)
		CROSS JOIN LATERAL (
			SELECT r.link_id,r.edge_id WHERE r.evidence_set_version IS NULL AND r.link_id IS NOT NULL
			UNION ALL
			SELECT i.link_id,i.edge_id FROM finding_evidence_set_items i
			WHERE (i.project_id,i.finding_id,i.version)=(r.project_id,r.finding_id,r.evidence_set_version)
		) item
		LEFT JOIN shown l ON l.id=item.link_id
		LEFT JOIN graph_edges e ON (e.project_id,e.id)=(r.project_id,item.edge_id)
		WHERE r.project_id=$1 AND NOT f.archived AND f.evidence_set_version IS NOT DISTINCT FROM r.evidence_set_version
		GROUP BY r.id,f.id
		HAVING bool_and(coalesce(l.id IS NOT NULL AND e.graph='exploration' AND e.kind IN ('supports','contradicts')
			AND (e.from_node_id,e.from_version)=(l.observation_id,l.observation_version)
			AND (e.to_node_id,e.to_version)=(f.conclusion_id,f.conclusion_version),false))
		ORDER BY r.id LIMIT 51
	)
	SELECT jsonb_build_object(
		'observation_links',coalesce((SELECT jsonb_agg(jsonb_build_object('link_id',id::text,'evidence_id',evidence_id::text,
			'observation_id',observation_id::text,'observation_version',observation_version) ORDER BY id) FROM shown),'[]'::jsonb),
		'review_candidates',coalesce((SELECT jsonb_agg(jsonb_build_object('review_id',review_id::text,'finding_id',finding_id::text,
			'finding_revision',finding_revision,'goal_id',goal_id::text,'goal_version',goal_version,
			'conclusion_id',conclusion_id::text,'conclusion_version',conclusion_version,'evidence_set_version',evidence_set_version)
			ORDER BY review_id) FROM (SELECT * FROM reviews ORDER BY review_id LIMIT 50) saved),'[]'::jsonb),
		'links_truncated',(SELECT count(*)>50 FROM links),'reviews_truncated',(SELECT count(*)>50 FROM reviews))`, project, material).Scan(&raw)
	return json.RawMessage(raw), err
}

// Recheck the frozen proposal and lock the active finding before the decision.
// This transaction only reads the research record.
func checkGateReview(ctx context.Context, tx *sql.Tx, project, run int64, step string, review int64) error {
	var matched int64
	err := tx.QueryRowContext(ctx, `SELECT f.id FROM workflow_steps s
		CROSS JOIN LATERAL jsonb_array_elements(s.needs) dep
		JOIN workflow_checkpoints cp ON (cp.project_id,cp.run_id,cp.step_key)=(s.project_id,s.run_id,dep->>'step')
		CROSS JOIN LATERAL jsonb_array_elements(cp.outputs->'evidence_proposal'->'sources'->'review_candidates') pin
		JOIN finding_reviews r ON r.project_id=$1 AND r.id=$4 AND r.id::text=pin->>'review_id'
		JOIN findings f ON (f.project_id,f.id,f.revision)=(r.project_id,r.finding_id,r.revision)
		WHERE s.project_id=$1 AND s.run_id=$2 AND s.step_key=$3 AND dep->>'port'='evidence_proposal'
		  AND NOT f.archived AND f.id::text=pin->>'finding_id' AND f.revision=(pin->>'finding_revision')::bigint
		  AND f.goal_id::text=pin->>'goal_id' AND f.goal_version=(pin->>'goal_version')::bigint
		  AND f.conclusion_id::text=pin->>'conclusion_id' AND f.conclusion_version=(pin->>'conclusion_version')::bigint
		  AND f.evidence_set_version IS NOT DISTINCT FROM (pin->>'evidence_set_version')::bigint
		LIMIT 1 FOR SHARE OF f`, project, run, step, review).Scan(&matched)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.Reason(platform.ErrConflict, "review_target_unbound")
	}
	return err
}
