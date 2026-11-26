package contextmanager

// Policies 4 and 5 use the same immutable chunks and content groups as G2.
// Keep independent lexical hits when another document happens to match strictly.
// A numeric quantity contributes to relevance; only a named edition constrains
// eligibility. For multi-edition questions a chunk may address either edition.
const naturalMatches = `WITH q AS MATERIALIZED (
 SELECT aegis_search_words_v2($2) AS words,
 CASE WHEN $4 THEN aegis_search_chars_v2($2) ELSE ARRAY[]::text[] END AS chars,
 ARRAY(SELECT DISTINCT lower(m[1]) FROM regexp_matches(lower($2 COLLATE "C"),
 '(?:version[[:space:]]*|edition[[:space:]]*|版本[[:space:]]*|版次[[:space:]]*|\mv)([0-9]+(?:[.][0-9]+)*)','g') m) AS editions
), overlap AS (
 SELECT c.material_id,c.start_char,q.words,q.chars,
 ARRAY(SELECT w FROM unnest(q.words) w WHERE w=ANY(c.words)) AS shared,
 ARRAY(SELECT h FROM unnest(q.chars) h WHERE h=ANY(c.chars)) AS glyphs,
 c.heading_words
 FROM context_search_chunks c CROSS JOIN q WHERE c.project_id=$1 AND c.material_id<=$3
 AND (c.words && q.words OR ($4 AND c.chars && q.chars))
 AND (NOT $4 OR cardinality(q.editions)=0 OR EXISTS
    (SELECT FROM unnest(q.editions) e WHERE e=ANY(c.words) OR ('v'||e)=ANY(c.words)))
), signals AS (
 SELECT *, cardinality(shared)::real/greatest(1,cardinality(words)) AS coverage,
 cardinality(glyphs)::real/greatest(1,cardinality(chars)) AS char_coverage,
 (SELECT count(*) FROM unnest(shared) w WHERE w=ANY(heading_words)) AS heading_hits
 FROM overlap
), scored AS (
 SELECT material_id,start_char,coverage
   + least(heading_hits,4)*0.10 + least(cardinality(shared),8)*0.035
   + CASE WHEN $4 THEN char_coverage*0.35 ELSE 0 END AS score
 FROM signals WHERE cardinality(words)>0 AND (
   cardinality(shared)=cardinality(words)
   OR (cardinality(shared)>=2 AND (cardinality(shared)>heading_hits OR coverage>=0.60) AND
       (coverage>=0.30 OR ($4 AND char_coverage>=0.40)))
   OR ($4 AND cardinality(glyphs)>=3 AND char_coverage>=0.70))
), compared AS (
 SELECT *,max(score) OVER() AS best FROM scored
)
SELECT material_id,start_char,score FROM compared WHERE score >= best*0.65`
