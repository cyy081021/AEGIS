-- Core-A benign archive context snapshots. Search remains project scoped and
-- operates only on ordinary material text; no private conversation is indexed.
-- English words use PostgreSQL's English dictionary. Both query and index use
-- adjacent Han character pairs, with a single-character token for a one-Han run.
CREATE FUNCTION aegis_context_terms_v1(input text) RETURNS text
IMMUTABLE STRICT PARALLEL SAFE LANGUAGE plpgsql AS $$
DECLARE
    parts text[];
    chars text[];
    tokens text[] := '{}';
    part text;
BEGIN
    IF (input COLLATE "C") !~ '[㐀-䶿一-鿿]' THEN RETURN input; END IF;
    FOR parts IN SELECT regexp_matches(input COLLATE "C",'[㐀-䶿一-鿿]+|[^㐀-䶿一-鿿]+','g') LOOP
        part := parts[1];
        IF (part COLLATE "C") ~ '^[㐀-䶿一-鿿]' AND length(part)>1 THEN
            chars := string_to_array(part,NULL);
            SELECT string_agg(chars[i] || chars[i+1],' ' ORDER BY i)
              INTO part FROM generate_series(1,cardinality(chars)-1) i;
        END IF;
        tokens := array_append(tokens,part);
    END LOOP;
    RETURN array_to_string(tokens,' ');
END $$;

CREATE TABLE context_material_chunks (
    project_id bigint NOT NULL,
    material_id bigint NOT NULL,
    start_char integer NOT NULL CHECK(start_char >= 0),
    terms tsvector NOT NULL,
    PRIMARY KEY(project_id,material_id,start_char),
    FOREIGN KEY(project_id,material_id) REFERENCES materials(project_id,id)
);
CREATE INDEX materials_context_fts_idx ON context_material_chunks USING gin(terms);
CREATE INDEX materials_context_name_idx ON materials(project_id,lower(name COLLATE "C"),id);
-- 1024 characters including a 64-character overlap. The bounded vector avoids the
-- per-vector size ceiling even for high-entropy historical one-megabyte documents.
CREATE FUNCTION aegis_context_chunks_v1(title text, body text)
RETURNS TABLE(start_char integer,terms tsvector) IMMUTABLE STRICT LANGUAGE sql AS $$
    SELECT pos, to_tsvector('pg_catalog.english'::regconfig,
        aegis_context_terms_v1(title || ' ' || substr(body,pos+1,1024)))
    FROM generate_series(0,greatest(0,length(body)-1),960) pos
$$;
INSERT INTO context_material_chunks(project_id,material_id,start_char,terms)
    SELECT m.project_id,m.id,c.start_char,c.terms FROM materials m
    CROSS JOIN LATERAL aegis_context_chunks_v1(m.name,m.body) c;
CREATE FUNCTION index_context_material_v1() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO context_material_chunks(project_id,material_id,start_char,terms)
        SELECT NEW.project_id,NEW.id,c.start_char,c.terms FROM aegis_context_chunks_v1(NEW.name,NEW.body) c;
    RETURN NEW;
END $$;
CREATE TRIGGER index_context_material AFTER INSERT ON materials
    FOR EACH ROW EXECUTE FUNCTION index_context_material_v1();

CREATE TABLE context_snapshots (
 id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 actor TEXT NOT NULL,
 actor_generation BIGINT NOT NULL CHECK(actor_generation > 0),
 request_key TEXT NOT NULL CHECK(length(request_key) BETWEEN 1 AND 128),
 fingerprint BYTEA NOT NULL CHECK(octet_length(fingerprint)=32),
 query_digest BYTEA NOT NULL CHECK(octet_length(query_digest)=32),
 query TEXT NOT NULL CHECK(length(query) BETWEEN 1 AND 8192),
 purpose TEXT NOT NULL CHECK(purpose IN ('document_check','evidence_review','material_qa')),
 policy_version INTEGER NOT NULL CHECK(policy_version=1),
 model_key TEXT NOT NULL CHECK(model_key='mock-doc'),
 model_version INTEGER NOT NULL CHECK(model_version=1),
 tokenizer_ref TEXT NOT NULL CHECK(tokenizer_ref='fixture-codepoint@1'),
 window_tokens INTEGER NOT NULL CHECK(window_tokens>0),
 input_tokens INTEGER NOT NULL CHECK(input_tokens>=0),
 output_reserve INTEGER NOT NULL CHECK(output_reserve>=0),
 safety_margin INTEGER NOT NULL CHECK(safety_margin>=0),
 measurement TEXT NOT NULL CHECK(measurement IN ('exact','estimate')),
 state TEXT NOT NULL CHECK(state IN ('ready','failed','cancelled','revoked')),
 index_watermark BIGINT NOT NULL DEFAULT 0 CHECK(index_watermark>=0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(project_id,id),
 UNIQUE(project_id,actor,request_key)
);
CREATE INDEX context_snapshots_actor_page_idx ON context_snapshots(project_id,actor,id);

CREATE TABLE context_snapshot_items (
 project_id BIGINT NOT NULL,
 snapshot_id BIGINT NOT NULL,
 ordinal INTEGER NOT NULL CHECK(ordinal>0),
 source_ref JSONB NOT NULL,
 original_sha256 TEXT NOT NULL CHECK(original_sha256 ~ '^[0-9a-f]{64}$'),
 representation TEXT NOT NULL CHECK(representation IN ('raw_content','transformed_text','summary','metadata_only','unknown')),
 range_start BIGINT,
 range_end BIGINT,
 derived_sha256 TEXT CHECK(derived_sha256 IS NULL OR derived_sha256 ~ '^[0-9a-f]{64}$'),
 content TEXT,
 omission_reason TEXT,
 rank INTEGER NOT NULL CHECK(rank>=0),
 hit_reason TEXT NOT NULL CHECK(hit_reason IN ('explicit','exact','full_text','relationship')),
 PRIMARY KEY(project_id,snapshot_id,ordinal),
 FOREIGN KEY(project_id,snapshot_id) REFERENCES context_snapshots(project_id,id) ON DELETE CASCADE,
 CHECK((range_start IS NULL AND range_end IS NULL) OR (range_start>=0 AND range_end>=range_start)),
 CHECK(content IS NULL OR derived_sha256 IS NOT NULL),
 CHECK(content IS NULL OR representation IN ('raw_content','transformed_text','summary'))
);

CREATE FUNCTION aegis_retain_context_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'immutable context snapshot record' USING ERRCODE='23514';
END $$;
CREATE TRIGGER retain_context_snapshot BEFORE DELETE OR UPDATE ON context_snapshots
 FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();
CREATE TRIGGER retain_context_snapshot_item BEFORE DELETE OR UPDATE ON context_snapshot_items
 FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();
