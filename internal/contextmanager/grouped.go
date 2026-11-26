package contextmanager

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/lib/pq"
)

// Policy 1 receipts retain their frozen JSON shape.
func policyField(version int) int {
	if version == 1 {
		return 0
	}
	return version
}

func mergeIDs(a, b []int64) []int64 {
	ids := append(append([]int64(nil), a...), b...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := ids[:0]
	for _, id := range ids {
		if len(out) == 0 || out[len(out)-1] != id {
			out = append(out, id)
		}
	}
	return out
}

// Each channel selects distinct bodies before its quota. Equal bytes share a
// slot only for immutable materials; typed evidence and graph pins stay distinct.
const exactMatches = `SELECT m.id AS material_id,0 AS start_char,1.0::real AS score
 FROM materials m WHERE m.project_id=$1 AND m.id<=$3
 AND lower(m.name COLLATE "C")=lower($2 COLLATE "C")`

const strictMatches = `WITH q AS MATERIALIZED (
 SELECT plainto_tsquery('english',aegis_context_terms_v1($2)) AS query)
 SELECT c.material_id,c.start_char,ts_rank_cd(c.terms,q.query) AS score
 FROM context_material_chunks c CROSS JOIN q
 WHERE c.project_id=$1 AND c.material_id<=$3 AND c.terms @@ q.query`

// Full lexical coverage wins first. When natural question wording prevents an
// intersection, use partial coverage with matching numeric identifiers (e.g.
// editions). Rank on bounded frequency, coverage and proximity. No corpus labels.
const qualityMatches = `WITH tokens AS MATERIALIZED (
 SELECT tsvector_to_array(to_tsvector('english',aegis_context_terms_v1($2))) AS words
 ), q AS MATERIALIZED (
 SELECT words,plainto_tsquery('english',aegis_context_terms_v1($2)) AS strict,
 (SELECT string_agg(quote_literal(w),' | ')::tsquery FROM unnest(words) w) AS loose,
 ARRAY(SELECT w FROM unnest(words) w WHERE w ~ '[0-9]') AS identifiers FROM tokens
 ), strong AS MATERIALIZED (
 SELECT c.material_id,c.start_char,1.0 + ts_rank_cd(c.terms,q.strict,32) + 0.15*ts_rank(c.terms,q.strict,2|32) + 0.02*least(length(c.terms),64)/64.0 AS score
 FROM context_material_chunks c CROSS JOIN q WHERE c.project_id=$1 AND c.material_id<=$3 AND c.terms @@ q.strict
 ), partial AS (
 SELECT c.material_id,c.start_char,q.words,c.terms,q.loose,
 ARRAY(SELECT w FROM unnest(q.words) w WHERE w = ANY(tsvector_to_array(c.terms))) AS matched
 FROM context_material_chunks c CROSS JOIN q WHERE NOT EXISTS(SELECT FROM strong)
 AND cardinality(q.words)>1 AND c.project_id=$1 AND c.material_id<=$3 AND c.terms @@ q.loose
 AND q.identifiers <@ tsvector_to_array(c.terms)
 )
 SELECT * FROM strong UNION ALL
 SELECT material_id,start_char,cardinality(matched)::real/cardinality(words) + 0.05*ts_rank_cd(terms,loose,32)
 FROM partial WHERE cardinality(matched)>=greatest(2,ceil(cardinality(words)*0.55))`

const groupWinners = `, grouped AS (
 SELECT DISTINCT ON (i.digest) i.digest,h.material_id,h.start_char,h.score
 FROM hits h JOIN context_material_identity i ON i.project_id=$1 AND i.material_id=h.material_id
 ORDER BY i.digest,h.score DESC,h.material_id,h.start_char
 ), winners AS (
 SELECT * FROM grouped ORDER BY score DESC,material_id LIMIT 20)
 SELECT m.id,m.name,m.body,octet_length(left(m.body,w.start_char)),w.score,
 ARRAY(SELECT i.material_id FROM context_material_identity i
 WHERE i.project_id=$1 AND i.digest=w.digest AND i.material_id<=$3 ORDER BY i.material_id)
 FROM winners w JOIN materials m ON m.project_id=$1 AND m.id=w.material_id
 ORDER BY w.score DESC,m.id`

func groupedMaterials(ctx context.Context, tx *sql.Tx, project int64, req PrepareRequest, watermark int64, exact bool) ([]source, error) {
	query, channel, reason := strictMatches, "full_text", "full lexical match; cover density"
	if exact {
		query, channel, reason = exactMatches, "exact", "exact title"
	} else if req.RetrievalPolicyVersion == 3 {
		query, reason = qualityMatches, "lexical coverage and bounded proximity"
	}
	args := []any{project, req.Query, watermark}
	if !exact && req.RetrievalPolicyVersion >= 4 {
		query, reason = naturalMatches, "normalized question and lexical overlap"
		includeCharacters := req.RetrievalPolicyVersion == 5
		if includeCharacters {
			reason = "version-aware word and Han-character relevance"
		}
		args = append(args, includeCharacters)
	}
	rows, err := tx.QueryContext(ctx, "WITH hits AS ("+query+")"+groupWinners, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var matches []source
	for rows.Next() {
		var c source
		var score float64
		if err := rows.Scan(&c.ref.ID, &c.label, &c.text, &c.startByte, &score, pq.Array(&c.members)); err != nil {
			return nil, err
		}
		c.digest = sumHex([]byte(c.text))
		c.ref.Kind, c.ref.SHA256 = "material", c.digest
		c.hit, c.explanation = channel, fmt.Sprintf("%s; score %.6f; body group before channel limit", reason, score)
		matches = append(matches, c)
	}
	return matches, rows.Err()
}
