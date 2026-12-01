// Package research records sourced observations, findings and human decisions.
package research

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

type Store struct{ DB *sql.DB }
type Finding struct {
	GoalID            int64 `json:"goal_id"`
	GoalVersion       int64 `json:"goal_version"`
	ConclusionID      int64 `json:"conclusion_id"`
	ConclusionVersion int64 `json:"conclusion_version"`
}
type Link struct {
	EvidenceID         int64 `json:"evidence_id"`
	ObservationID      int64 `json:"observation_id"`
	ObservationVersion int64 `json:"observation_version"`
}
type Review struct {
	Revision           int64  `json:"revision"`
	Status             string `json:"status"`
	LinkID             *int64 `json:"link_id"`
	EvidenceSetVersion *int64 `json:"evidence_set_version"`
	Rationale          string `json:"rationale"`
}
type EvidenceSetItem struct {
	LinkID int64 `json:"link_id"`
	EdgeID int64 `json:"edge_id"`
}
type EvidenceSetProposal struct {
	Revision int64             `json:"revision"`
	Items    []EvidenceSetItem `json:"items"`
}
type EvidenceSetResult struct {
	Version  int64 `json:"version"`
	Revision int64 `json:"revision"`
	Changed  bool  `json:"changed"`
}
type Decision struct {
	Revision  int64  `json:"revision"`
	ReviewID  int64  `json:"review_id"`
	Rationale string `json:"rationale"`
}

func inProject[T any](ctx context.Context, s Store, p int64, role string, fn func(*sql.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, role); err != nil {
		return zero, err
	}
	value, err := fn(tx)
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(); err != nil {
		return zero, err
	}
	return value, nil
}
func write(ctx context.Context, s Store, p int64, role, action string, fn func(*sql.Tx) (int64, error)) (int64, error) {
	return inProject(ctx, s, p, role, func(tx *sql.Tx) (int64, error) {
		id, err := fn(tx)
		if err != nil {
			return 0, err
		}
		return id, platform.Audit(ctx, tx, p, action, id)
	})
}

// The graph revision is immutable. This lock orders new bindings against archival.
func requireNode(ctx context.Context, tx *sql.Tx, p, id, version int64, kind string) error {
	var ok int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM graph_nodes n JOIN graph_node_versions v
 ON (v.project_id,v.node_id)=(n.project_id,n.id)
 WHERE n.project_id=$1 AND n.id=$2 AND v.version=$3 AND n.graph='exploration' AND n.kind=$4
 AND n.archived_at IS NULL FOR SHARE OF n`, p, id, version, kind).Scan(&ok)
	if err == sql.ErrNoRows {
		return platform.ErrInvalid
	}
	return err
}
func (s Store) NewFinding(ctx context.Context, p int64, f Finding) (int64, error) {
	return write(ctx, s, p, "editor", "finding.create", func(tx *sql.Tx) (int64, error) {
		if err := requireNode(ctx, tx, p, f.GoalID, f.GoalVersion, "goal"); err != nil {
			return 0, err
		}
		if err := requireNode(ctx, tx, p, f.ConclusionID, f.ConclusionVersion, "conclusion"); err != nil {
			return 0, err
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO findings(project_id,goal_id,goal_version,conclusion_id,conclusion_version)
 VALUES($1,$2,$3,$4,$5) RETURNING id`, p, f.GoalID, f.GoalVersion, f.ConclusionID, f.ConclusionVersion).Scan(&id)
		return id, err
	})
}
func (s Store) NewLink(ctx context.Context, p int64, l Link) (int64, error) {
	return write(ctx, s, p, "editor", "evidence.link", func(tx *sql.Tx) (int64, error) {
		if err := requireNode(ctx, tx, p, l.ObservationID, l.ObservationVersion, "observation"); err != nil {
			return 0, err
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO observation_evidence(project_id,evidence_id,observation_id,observation_version)
 SELECT e.project_id,e.id,v.node_id,v.version FROM evidence e JOIN artifacts a
 ON (a.project_id,a.material_id)=(e.project_id,e.material_id) JOIN graph_node_versions v
 ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
 WHERE e.project_id=$1 AND e.id=$2 AND v.node_id=$3 AND v.version=$4 RETURNING id`,
			p, l.EvidenceID, l.ObservationID, l.ObservationVersion).Scan(&id)
		if err == sql.ErrNoRows {
			return 0, platform.ErrInvalid
		}
		return id, err
	})
}
func lockFinding(ctx context.Context, tx *sql.Tx, p, id, revision int64) (string, error) {
	var cur int64
	var archived bool
	var state string
	err := tx.QueryRowContext(ctx, "SELECT revision,archived,status FROM findings WHERE project_id=$1 AND id=$2 FOR UPDATE", p, id).Scan(&cur, &archived, &state)
	if err != nil {
		return "", err
	}
	if archived || cur != revision {
		return "", platform.ErrConflict
	}
	return state, nil
}
func validRationale(s string) bool { return strings.TrimSpace(s) != "" && len(s) <= 4000 }

// ProposeEvidenceSet stores an immutable evidence-set version. Identical sets
// are an audited no-op; a changed set advances the finding CAS revision and
// returns it to candidate in the same transaction.
func (s Store) ProposeEvidenceSet(ctx context.Context, p, id int64, req EvidenceSetProposal) (EvidenceSetResult, error) {
	if req.Revision <= 0 || len(req.Items) > 100 {
		return EvidenceSetResult{}, platform.ErrInvalid
	}
	seen := make(map[[2]int64]bool, len(req.Items))
	items := append([]EvidenceSetItem(nil), req.Items...)
	for _, item := range items {
		key := [2]int64{item.LinkID, item.EdgeID}
		if item.LinkID <= 0 || item.EdgeID <= 0 || seen[key] {
			return EvidenceSetResult{}, platform.ErrInvalid
		}
		seen[key] = true
	}
	return inProject(ctx, s, p, "editor", func(tx *sql.Tx) (EvidenceSetResult, error) {
		if _, err := lockFinding(ctx, tx, p, id, req.Revision); err != nil {
			return EvidenceSetResult{}, err
		}
		var current sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT evidence_set_version FROM findings WHERE project_id=$1 AND id=$2`, p, id).Scan(&current); err != nil {
			return EvidenceSetResult{}, err
		}
		for _, item := range items {
			var ok bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM observation_evidence l JOIN findings f ON f.project_id=l.project_id
 JOIN graph_edges e ON e.project_id=l.project_id AND e.id=$3
 WHERE l.project_id=$1 AND l.id=$2 AND e.graph='exploration'
 AND (e.from_node_id,e.from_version)=(l.observation_id,l.observation_version)
 AND (e.to_node_id,e.to_version)=(f.conclusion_id,f.conclusion_version)
 AND e.kind IN ('supports','contradicts') AND f.id=$4)`, p, item.LinkID, item.EdgeID, id).Scan(&ok)
			if err != nil {
				return EvidenceSetResult{}, err
			}
			if !ok {
				return EvidenceSetResult{}, platform.ErrInvalid
			}
		}
		if current.Valid {
			var old []EvidenceSetItem
			rows, err := tx.QueryContext(ctx, `SELECT link_id,edge_id FROM finding_evidence_set_items
 WHERE project_id=$1 AND finding_id=$2 AND version=$3 ORDER BY link_id,edge_id`, p, id, current.Int64)
			if err != nil {
				return EvidenceSetResult{}, err
			}
			for rows.Next() {
				var item EvidenceSetItem
				if err = rows.Scan(&item.LinkID, &item.EdgeID); err != nil {
					rows.Close()
					return EvidenceSetResult{}, err
				}
				old = append(old, item)
			}
			if err = rows.Err(); err != nil {
				rows.Close()
				return EvidenceSetResult{}, err
			}
			rows.Close()
			if sameEvidenceSet(old, items) {
				return EvidenceSetResult{Version: current.Int64, Revision: req.Revision, Changed: false}, platform.Audit(ctx, tx, p, "finding.evidence_set.propose", id)
			}
		}
		version := int64(1)
		if current.Valid {
			version = current.Int64 + 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO finding_evidence_sets(project_id,finding_id,version,created_by) VALUES($1,$2,$3,$4)`, p, id, version, platform.Actor(ctx)); err != nil {
			return EvidenceSetResult{}, err
		}
		for _, item := range items {
			if _, err := tx.ExecContext(ctx, `INSERT INTO finding_evidence_set_items(project_id,finding_id,version,link_id,edge_id) VALUES($1,$2,$3,$4,$5)`, p, id, version, item.LinkID, item.EdgeID); err != nil {
				return EvidenceSetResult{}, err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE findings SET evidence_set_version=$3,status='candidate',revision=revision+1 WHERE project_id=$1 AND id=$2`, p, id, version); err != nil {
			return EvidenceSetResult{}, err
		}
		if err := platform.Audit(ctx, tx, p, "finding.evidence_set.propose", id); err != nil {
			return EvidenceSetResult{}, err
		}
		return EvidenceSetResult{Version: version, Revision: req.Revision + 1, Changed: true}, nil
	})
}

func sameEvidenceSet(a, b []EvidenceSetItem) bool {
	if len(a) != len(b) {
		return false
	}
	less := func(items []EvidenceSetItem) {
		sort.Slice(items, func(i, j int) bool {
			if items[i].LinkID == items[j].LinkID {
				return items[i].EdgeID < items[j].EdgeID
			}
			return items[i].LinkID < items[j].LinkID
		})
	}
	less(a)
	less(b)
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s Store) Review(ctx context.Context, p, id int64, r Review) (int64, error) {
	if !validRationale(r.Rationale) || (r.Status != "confirmed" && r.Status != "refuted" && r.Status != "insufficient") || (r.Status != "insufficient" && r.LinkID == nil && r.EvidenceSetVersion == nil) {
		return 0, platform.ErrInvalid
	}
	return write(ctx, s, p, "owner", "finding.review", func(tx *sql.Tx) (int64, error) {
		if _, err := lockFinding(ctx, tx, p, id, r.Revision); err != nil {
			return 0, err
		}
		var setVersion sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT evidence_set_version FROM findings WHERE project_id=$1 AND id=$2`, p, id).Scan(&setVersion); err != nil {
			return 0, err
		}
		var reviewedSet *int64
		if setVersion.Valid {
			if r.EvidenceSetVersion == nil || *r.EvidenceSetVersion != setVersion.Int64 || r.LinkID != nil {
				return 0, platform.ErrConflict
			}
			var supports, contradicts bool
			err := tx.QueryRowContext(ctx, `SELECT coalesce(bool_or(e.kind='supports'),false),coalesce(bool_or(e.kind='contradicts'),false)
 FROM finding_evidence_set_items i JOIN graph_edges e ON (e.project_id,e.id)=(i.project_id,i.edge_id)
 WHERE i.project_id=$1 AND i.finding_id=$2 AND i.version=$3`, p, id, setVersion.Int64).Scan(&supports, &contradicts)
			if err != nil {
				return 0, err
			}
			if (r.Status == "confirmed" && !supports) || (r.Status == "refuted" && !contradicts) {
				return 0, platform.ErrInvalid
			}
			v := setVersion.Int64
			reviewedSet = &v
		} else if r.EvidenceSetVersion != nil {
			return 0, platform.ErrConflict
		}
		var edgeID *int64
		if reviewedSet == nil && r.Status != "insufficient" {
			kind := "supports"
			if r.Status == "refuted" {
				kind = "contradicts"
			}
			var edge int64
			err := tx.QueryRowContext(ctx, `SELECT e.id FROM observation_evidence l
 JOIN findings f ON f.project_id=l.project_id
 JOIN graph_edges e ON e.project_id=l.project_id AND e.graph='exploration'
 AND (e.from_node_id,e.from_version)=(l.observation_id,l.observation_version)
 AND (e.to_node_id,e.to_version)=(f.conclusion_id,f.conclusion_version)
 WHERE l.project_id=$1 AND l.id=$2 AND f.id=$3 AND e.kind=$4`, p, *r.LinkID, id, kind).Scan(&edge)
			if err == sql.ErrNoRows {
				return 0, platform.ErrInvalid
			}
			if err != nil {
				return 0, err
			}
			edgeID = &edge
		}
		var key int64
		err := tx.QueryRowContext(ctx, `INSERT INTO finding_reviews(project_id,finding_id,revision,status,rationale,link_id,edge_id,actor,evidence_set_version)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, p, id, r.Revision+1, r.Status, r.Rationale, r.LinkID, edgeID, platform.Actor(ctx), reviewedSet).Scan(&key)
		if err != nil {
			return 0, err
		}
		_, err = tx.ExecContext(ctx, "UPDATE findings SET status=$3,revision=revision+1 WHERE project_id=$1 AND id=$2", p, id, r.Status)
		return key, err
	})
}
func (s Store) Accept(ctx context.Context, p, id int64, d Decision) (int64, error) {
	if !validRationale(d.Rationale) || d.ReviewID <= 0 {
		return 0, platform.ErrInvalid
	}
	return write(ctx, s, p, "owner", "goal.accept", func(tx *sql.Tx) (int64, error) {
		state, err := lockFinding(ctx, tx, p, id, d.Revision)
		if err != nil {
			return 0, err
		}
		if state != "confirmed" {
			return 0, platform.ErrConflict
		}
		var key int64
		err = tx.QueryRowContext(ctx, `INSERT INTO goal_acceptances(project_id,finding_id,review_id,actor,rationale)
 SELECT project_id,finding_id,id,$5,$6 FROM finding_reviews
 WHERE project_id=$1 AND finding_id=$2 AND id=$3 AND revision=$4 AND status='confirmed' RETURNING id`, p, id, d.ReviewID, d.Revision, platform.Actor(ctx), d.Rationale).Scan(&key)
		if err == sql.ErrNoRows {
			return 0, platform.ErrConflict
		}
		return key, err
	})
}
func (s Store) Archive(ctx context.Context, p, id, revision int64) error {
	_, err := write(ctx, s, p, "owner", "finding.archive", func(tx *sql.Tx) (int64, error) {
		if _, err := lockFinding(ctx, tx, p, id, revision); err != nil {
			return 0, err
		}
		_, err := tx.ExecContext(ctx, "UPDATE findings SET archived=true,revision=revision+1 WHERE project_id=$1 AND id=$2", p, id)
		return id, err
	})
	return err
}

func (s Store) Object(ctx context.Context, p, id int64, link bool) (json.RawMessage, error) {
	table := "findings"
	if link {
		table = "observation_evidence"
	}
	return inProject(ctx, s, p, "viewer", func(tx *sql.Tx) (json.RawMessage, error) {
		var obj json.RawMessage
		projection := "to_jsonb(t)"
		if !link {
			projection = "CASE WHEN evidence_set_version IS NULL THEN to_jsonb(t)-'evidence_set_version' ELSE to_jsonb(t) END"
		}
		err := tx.QueryRowContext(ctx, "SELECT "+projection+" FROM "+table+" t WHERE project_id=$1 AND id=$2", p, id).Scan(&obj)
		if err == nil && !link {
			return projectAgentAssessment(ctx, tx, p, id, obj)
		}
		return obj, err
	})
}

func (s Store) ListEvidenceSets(ctx context.Context, p, id, after int64, limit int) (Page, error) {
	return inProject(ctx, s, p, "viewer", func(tx *sql.Tx) (Page, error) {
		rows, err := tx.QueryContext(ctx, `SELECT s.version,
 jsonb_build_object('version',s.version,'created_by',s.created_by,'created_at',s.created_at,
 'current',f.evidence_set_version=s.version,'items',coalesce(jsonb_agg(jsonb_build_object('link_id',i.link_id,'edge_id',i.edge_id)
 ORDER BY i.link_id,i.edge_id) FILTER (WHERE i.link_id IS NOT NULL),'[]'::jsonb))
 FROM finding_evidence_sets s JOIN findings f ON (f.project_id,f.id)=(s.project_id,s.finding_id)
 LEFT JOIN finding_evidence_set_items i ON (i.project_id,i.finding_id,i.version)=(s.project_id,s.finding_id,s.version)
 WHERE s.project_id=$1 AND s.finding_id=$2 AND s.version>$3
 GROUP BY s.project_id,s.finding_id,s.version,s.created_by,s.created_at,f.evidence_set_version
 ORDER BY s.version LIMIT $4`, p, id, after, limit+1)
		if err != nil {
			return Page{}, err
		}
		defer rows.Close()
		page := Page{Items: []json.RawMessage{}}
		var last int64
		for rows.Next() {
			var version int64
			var obj json.RawMessage
			if err = rows.Scan(&version, &obj); err != nil {
				return Page{}, err
			}
			if len(page.Items) == limit {
				page.Next = &last
				break
			}
			last = version
			page.Items = append(page.Items, obj)
		}
		return page, rows.Err()
	})
}

type Page struct {
	Items []json.RawMessage `json:"items"`
	Next  *int64            `json:"next_after"`
}

func (s Store) List(ctx context.Context, p, id, after int64, limit int, kind string) (Page, error) {
	return inProject(ctx, s, p, "viewer", func(tx *sql.Tx) (Page, error) {
		const common = " WHERE t.project_id=$1 AND t.id>$2"
		var q string
		args := []any{p, after, limit + 1}
		switch kind {
		case "findings":
			q = "SELECT t.id,CASE WHEN t.evidence_set_version IS NULL THEN to_jsonb(t)-'evidence_set_version' ELSE to_jsonb(t) END FROM findings t" + common + " AND NOT archived"
		case "evidence-links":
			q = "SELECT t.id,to_jsonb(t) FROM observation_evidence t" + common
		case "reviews":
			q = "SELECT t.id,CASE WHEN t.evidence_set_version IS NULL THEN to_jsonb(t)-'evidence_set_version' ELSE to_jsonb(t) END FROM finding_reviews t" + common + " AND finding_id=$4"
			args = append(args, id)
		case "acceptances":
			q = `SELECT t.id,to_jsonb(t)||jsonb_build_object('current', NOT f.archived AND f.revision=r.revision,
 'goal_id',f.goal_id,'goal_version',f.goal_version) FROM goal_acceptances t JOIN findings f ON (f.project_id,f.id)=(t.project_id,t.finding_id)
 JOIN finding_reviews r ON r.id=t.review_id` + common + " AND t.finding_id=$4"
			args = append(args, id)
		default:
			return Page{}, platform.ErrInvalid
		}
		rows, err := tx.QueryContext(ctx, q+" ORDER BY t.id LIMIT $3", args...)
		if err != nil {
			return Page{}, err
		}
		defer rows.Close()
		page := Page{Items: []json.RawMessage{}}
		var last int64
		for rows.Next() {
			var key int64
			var obj json.RawMessage
			if err = rows.Scan(&key, &obj); err != nil {
				return Page{}, err
			}
			if len(page.Items) == limit {
				page.Next = &last
				break
			}
			last = key
			page.Items = append(page.Items, obj)
		}
		if err := rows.Err(); err != nil {
			return Page{}, err
		}
		if err := rows.Close(); err != nil {
			return Page{}, err
		}
		if kind == "findings" {
			for i, obj := range page.Items {
				var key struct {
					ID int64 `json:"id"`
				}
				if err := json.Unmarshal(obj, &key); err != nil {
					return Page{}, err
				}
				page.Items[i], err = projectAgentAssessment(ctx, tx, p, key.ID, obj)
				if err != nil {
					return Page{}, err
				}
			}
		}
		return page, nil
	})
}
