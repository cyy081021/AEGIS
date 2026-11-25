// Package research records sourced observations, findings and human decisions.
package research

import (
	"context"
	"database/sql"
	"encoding/json"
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
	Revision  int64  `json:"revision"`
	Status    string `json:"status"`
	LinkID    *int64 `json:"link_id"`
	Rationale string `json:"rationale"`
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
func (s Store) Review(ctx context.Context, p, id int64, r Review) (int64, error) {
	if !validRationale(r.Rationale) || (r.Status != "confirmed" && r.Status != "refuted" && r.Status != "insufficient") || (r.Status != "insufficient" && r.LinkID == nil) {
		return 0, platform.ErrInvalid
	}
	return write(ctx, s, p, "owner", "finding.review", func(tx *sql.Tx) (int64, error) {
		if _, err := lockFinding(ctx, tx, p, id, r.Revision); err != nil {
			return 0, err
		}
		var edgeID *int64
		if r.Status != "insufficient" {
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
		err := tx.QueryRowContext(ctx, `INSERT INTO finding_reviews(project_id,finding_id,revision,status,rationale,link_id,edge_id,actor)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, p, id, r.Revision+1, r.Status, r.Rationale, r.LinkID, edgeID, platform.Actor(ctx)).Scan(&key)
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
		err := tx.QueryRowContext(ctx, "SELECT to_jsonb(t) FROM "+table+" t WHERE project_id=$1 AND id=$2", p, id).Scan(&obj)
		return obj, err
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
			q = "SELECT t.id,to_jsonb(t) FROM findings t" + common + " AND NOT archived"
		case "evidence-links":
			q = "SELECT t.id,to_jsonb(t) FROM observation_evidence t" + common
		case "reviews":
			q = "SELECT t.id,to_jsonb(t) FROM finding_reviews t" + common + " AND finding_id=$4"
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
		return page, rows.Err()
	})
}
