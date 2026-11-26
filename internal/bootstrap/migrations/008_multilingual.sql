-- Immutable retrieval features for ordinary material text. The v1 index is preserved.
CREATE FUNCTION aegis_search_words_v2(input text) RETURNS text[]
IMMUTABLE STRICT PARALLEL SAFE LANGUAGE sql AS $$
 SELECT ARRAY(SELECT w FROM unnest(tsvector_to_array(to_tsvector('pg_catalog.english'::regconfig,
    aegis_context_terms_v1(input)))) w WHERE w COLLATE "C" ~ '[a-zA-Z0-9㐀-䶿一-鿿]'
    AND w <> ALL(ARRAY['多少','什么','怎么','如何','请问','的是','可以','是否','which','mani','give','exampl','列举','列出']))
$$;

CREATE FUNCTION aegis_search_chars_v2(input text) RETURNS text[]
IMMUTABLE STRICT PARALLEL SAFE LANGUAGE sql AS $$
 SELECT ARRAY(SELECT DISTINCT m[1] COLLATE "C" FROM regexp_matches(input COLLATE "C",'[㐀-䶿一-鿿]','g') AS m
  WHERE position(m[1] in '的吗呢了是怎样何什少个请问我在和与')=0 ORDER BY 1)
$$;

CREATE TABLE context_search_chunks (
 project_id bigint NOT NULL, material_id bigint NOT NULL, start_char integer NOT NULL,
 words text[] NOT NULL, chars text[] NOT NULL, heading_words text[] NOT NULL,
 PRIMARY KEY(project_id,material_id,start_char),
 FOREIGN KEY(project_id,material_id,start_char) REFERENCES context_material_chunks(project_id,material_id,start_char)
);
CREATE INDEX context_search_words_idx ON context_search_chunks USING gin(words);
CREATE INDEX context_search_chars_idx ON context_search_chunks USING gin(chars);

CREATE FUNCTION aegis_add_search_chunk_v1() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE title text; body_part text; heading text;
BEGIN
 SELECT name, substr(body,NEW.start_char+1,1024), left(split_part(body,E'\n',1),180)
 INTO STRICT title,body_part,heading FROM materials WHERE project_id=NEW.project_id AND id=NEW.material_id;
 INSERT INTO context_search_chunks VALUES(NEW.project_id,NEW.material_id,NEW.start_char,
   aegis_search_words_v2(title || ' ' || body_part), aegis_search_chars_v2(title || ' ' || body_part),
   aegis_search_words_v2(title || ' ' || heading));
 RETURN NEW;
END $$;
CREATE TRIGGER index_context_search_chunk AFTER INSERT ON context_material_chunks
 FOR EACH ROW EXECUTE FUNCTION aegis_add_search_chunk_v1();

INSERT INTO context_search_chunks
 SELECT c.project_id,c.material_id,c.start_char, aegis_search_words_v2(p.part), aegis_search_chars_v2(p.part),
 aegis_search_words_v2(m.name || ' ' || left(split_part(m.body,E'\n',1),180))
 FROM context_material_chunks c JOIN materials m ON (m.project_id,m.id)=(c.project_id,c.material_id)
 CROSS JOIN LATERAL (SELECT m.name || ' ' || substr(m.body,c.start_char+1,1024) AS part) p;

ALTER TABLE context_snapshots DROP CONSTRAINT context_snapshots_policy_version_check;
ALTER TABLE context_snapshots ADD CONSTRAINT context_snapshots_policy_version_check CHECK(policy_version BETWEEN 1 AND 5);
ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=8;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=8);
