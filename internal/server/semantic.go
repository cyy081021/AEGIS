package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const semanticBase = "/v1/projects/{project}"

type indexInput struct {
	Material int64  `json:"material_id"`
	Family   string `json:"family"`
	Edition  string `json:"edition"`
	Language string `json:"language"`
	Current  *bool  `json:"current"`
}
type searchReceipt struct {
	ID              int64             `json:"id,string"`
	State           string            `json:"state"`
	Model           string            `json:"model"`
	Policy          string            `json:"policy"`
	Items           []semanticItem    `json:"items"`
	Budget          int               `json:"budget"`
	Used            int               `json:"used"`
	Indexed         int               `json:"indexed_materials"`
	Missing         int               `json:"unindexed_materials"`
	Scope           *queryScope       `json:"scope,omitempty"`
	Query           string            `json:"query,omitempty"`
	Facets          [][]string        `json:"support_facets,omitempty"`
	Support         string            `json:"support,omitempty"`
	Coverage        []passageCoverage `json:"coverage,omitempty"`
	IndexIncomplete bool              `json:"index_incomplete,omitempty"`
}

func registerSemantic(add routeAdder, db *sql.DB) {
	add("POST "+semanticBase+"/semantic-index", 200, func(r *http.Request) (any, error) {
		var in indexInput
		if decode(r, &in) != nil || in.Material <= 0 || !label(in.Family, 160) || !label(in.Edition, 64) || !label(in.Language, 32) || in.Current == nil {
			return nil, platform.ErrInvalid
		}
		p := pathID(r, "project")
		ctx := r.Context()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "owner"); err != nil {
			return nil, err
		}
		// Serialize mutable edition labels and avoid duplicate model work on concurrent reindex.
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", p); err != nil {
			return nil, err
		}
		var body, digest string
		err = tx.QueryRowContext(ctx, `SELECT m.body,encode(i.digest,'hex') FROM materials m JOIN context_material_identity i
  ON (m.project_id,m.id)=(i.project_id,i.material_id) WHERE m.project_id=$1 AND m.id=$2`, p, in.Material).Scan(&body, &digest)
		if err != nil {
			return nil, err
		}
		if len(body) > 32768 || strings.TrimSpace(body) == "" {
			return nil, platform.ErrInvalid
		}
		var exists bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM semantic_materials WHERE project_id=$1 AND material_id=$2 AND model=$3 AND digest=$4)", p, in.Material, embeddingModel, digest).Scan(&exists)
		if err != nil {
			return nil, err
		}
		if *in.Current {
			if _, err = tx.ExecContext(ctx, `UPDATE semantic_materials SET current_edition=false WHERE project_id=$1 AND model=$2 AND family=$3 AND language=$4 AND edition<>$5 AND current_edition`, p, embeddingModel, in.Family, in.Language, in.Edition); err != nil {
				return nil, err
			}
		}
		if exists {
			_, err = tx.ExecContext(ctx, `UPDATE semantic_materials SET family=$4,edition=$5,language=$6,current_edition=$7 WHERE project_id=$1 AND material_id=$2 AND model=$3`, p, in.Material, embeddingModel, in.Family, in.Edition, in.Language, *in.Current)
		} else {
			windows, e := encodeText(ctx, body)
			if e != nil {
				return nil, e
			}
			raw, _ := json.Marshal(windows)
			_, err = tx.ExecContext(ctx, `INSERT INTO semantic_materials(project_id,material_id,model,family,edition,language,current_edition,digest,windows)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, p, in.Material, embeddingModel, in.Family, in.Edition, in.Language, *in.Current, digest, string(raw))
		}
		if err != nil {
			return nil, err
		}
		if err = platform.Audit(ctx, tx, p, "semantic.index", in.Material); err != nil {
			return nil, err
		}
		return map[string]any{"material_id": in.Material, "model": embeddingModel, "sha256": digest, "reused_embedding": exists}, tx.Commit()
	})
	post := func(r *http.Request) (any, error) {
		var in searchInput
		if decode(r, &in) != nil || !validSemanticInput(in, strings.HasPrefix(r.URL.Path, "/v2/")) {
			return nil, platform.ErrInvalid
		}
		if in.Budget == 0 {
			in.Budget = 6912
		}
		p := pathID(r, "project")
		ctx := r.Context()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
			return nil, err
		}
		actor := platform.Actor(ctx)
		var gen int64
		if err = tx.QueryRowContext(ctx, "SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present", p, actor).Scan(&gen); err != nil {
			return nil, err
		}
		vectors, err := encodeText(ctx, in.Query)
		if err != nil {
			return nil, err
		}
		out, err := prepareSemantic(ctx, tx, p, in, vectors)
		if err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(out)
		err = tx.QueryRowContext(ctx, `INSERT INTO semantic_searches(project_id,actor,generation,model,receipt) VALUES($1,$2,$3,$4,$5) RETURNING id`, p, actor, gen, embeddingModel, string(raw)).Scan(&out.ID)
		if err != nil {
			return nil, err
		}
		if err = platform.Audit(ctx, tx, p, "semantic.prepare", out.ID); err != nil {
			return nil, err
		}
		return out, tx.Commit()
	}
	read := func(r *http.Request) (any, error) {
		ctx, p, id := r.Context(), pathID(r, "project"), pathID(r, "search")
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
			return nil, err
		}
		var out searchReceipt
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT s.receipt FROM semantic_searches s JOIN project_member_epochs e ON
    (e.project_id,e.actor,e.generation)=(s.project_id,s.actor,s.generation) AND e.present WHERE s.project_id=$1 AND s.id=$2 AND s.actor=$3`, p, id, platform.Actor(ctx)).Scan(&raw)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
		out.ID = id
		if strings.HasPrefix(r.URL.Path, "/v2/") != (out.Scope != nil) {
			return nil, sql.ErrNoRows
		}
		return out, tx.Commit()
	}
	for _, root := range []string{semanticBase, "/v2/projects/{project}"} {
		add("POST "+root+"/semantic-searches", 201, post)
		add("GET "+root+"/semantic-searches/{search}", 200, read)
	}
}

func validSemanticInput(in searchInput, v2 bool) bool {
	if !label(in.Query, 2048) || len(in.Edition) > 64 || in.Budget < 0 || in.Budget > 6912 {
		return false
	}
	if !v2 {
		return in.Scope == nil && in.Facets == nil && (in.Strategy == "" || in.Strategy == "g7" || in.Strategy == "g8")
	}
	if in.Scope == nil || !in.Scope.valid() || in.Edition != "" || in.Historical {
		return false
	}
	switch in.Strategy {
	case "g8", "g8-no-query-gate":
		return in.Facets == nil
	case "evidence-v1":
		return validFacets(in.Facets)
	}
	return false
}

func label(s string, limit int) bool { return strings.TrimSpace(s) != "" && len(s) <= limit }
func prepareSemantic(ctx context.Context, tx *sql.Tx, p int64, in searchInput, vectors []vectorWindow) (searchReceipt, error) {
	out := searchReceipt{Model: embeddingModel, Policy: "g7-union-v1", Budget: in.Budget, State: "insufficient_sources", Items: []semanticItem{}, Used: utf8.RuneCountInString(in.Query)}
	switch in.Strategy {
	case "g8":
		out.Policy = "g8-parallel-passages-v1"
	case "g8-no-query-gate":
		out.Policy = "g8-no-query-gate-v1"
	case "evidence-v1":
		out.Policy = "literal-passage-support-v1"
	}
	if in.Scope != nil {
		out.Scope, out.Query, out.Facets = in.Scope, in.Query, in.Facets
	}
	rows, err := tx.QueryContext(ctx, `WITH terms AS MATERIALIZED (SELECT aegis_search_words_v2($3) q)
 SELECT s.material_id,m.name,s.family,s.edition,s.language,s.current_edition,s.digest,s.windows,
 coalesce((SELECT max((SELECT count(*) FROM unnest(q) t WHERE t=ANY(c.words))::float8 / greatest(1,cardinality(q)))
 FROM context_search_chunks c WHERE c.project_id=s.project_id AND c.material_id=s.material_id),0)
 FROM semantic_materials s JOIN materials m ON (m.project_id,m.id)=(s.project_id,s.material_id) CROSS JOIN terms
 WHERE s.project_id=$1 AND s.model=$2 ORDER BY s.material_id`, p, embeddingModel, in.Query)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var candidates []semanticItem
	for rows.Next() {
		var it semanticItem
		var raw []byte
		if err = rows.Scan(&it.Material, &it.Name, &it.Family, &it.Edition, &it.Language, &it.Current, &it.SHA, &raw, &it.Lexical); err != nil {
			return out, err
		}
		var windows []vectorWindow
		if err = json.Unmarshal(raw, &windows); err != nil {
			return out, err
		}
		for _, w := range windows {
			if len(w.V) != 384 {
				return out, errSystemUnavailable
			}
		}
		it.Semantic, it.Start, it.End = channelScore(vectors, windows)
		if in.Strategy == "g8" || in.Strategy == "g8-no-query-gate" {
			for _, w := range windows {
				if w.Start == it.Start && w.End == it.End {
					it.vector = w.V
					break
				}
			}
		}
		candidates = append(candidates, it)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	out.Indexed = len(candidates)
	if err = tx.QueryRowContext(ctx, "SELECT count(*)-$2::integer FROM materials WHERE project_id=$1", p, out.Indexed).Scan(&out.Missing); err != nil {
		return out, err
	}
	out.Items = applyRank(candidates, in)
	if out.Items == nil {
		out.Items = []semanticItem{}
	}
	selected := 0
	for i := range out.Items {
		it := &out.Items[i]
		if it.Reason != "eligible" {
			continue
		}
		var body string
		if err = tx.QueryRowContext(ctx, "SELECT body FROM materials WHERE project_id=$1 AND id=$2", p, it.Material).Scan(&body); err != nil {
			return out, err
		}
		if it.Start < 0 || it.Start >= it.End || it.End > len(body) || !utf8.ValidString(body[it.Start:it.End]) {
			return out, errSystemUnavailable
		}
		snippet := body[it.Start:it.End]
		if in.Strategy == "evidence-v1" {
			it.Facets = supportMatches(snippet, in.Facets)
			if len(it.Facets) == 0 {
				it.Reason = "unsupported_facets"
				continue
			}
		}
		if in.Scope != nil && selected == 16 {
			it.Reason = "selection_limit"
			continue
		}
		size := utf8.RuneCountInString(snippet) + 1
		if out.Used+size > out.Budget {
			it.Reason = "budget_exceeded"
			continue
		}
		it.Content = snippet
		it.Selected = true
		selected++
		it.Reason = "selected"
		out.Used += size
		out.State = "prepared"
	}
	if out.Used > in.Budget {
		return out, platform.ErrInvalid
	}
	recordCoverage(&out, in)
	if in.Scope != nil {
		out.IndexIncomplete = out.Missing > 0
	} else if out.Missing > 0 && out.State == "insufficient_sources" {
		out.State = "index_incomplete"
	}
	return out, nil
}
