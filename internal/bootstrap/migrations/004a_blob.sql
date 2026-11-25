ALTER TABLE artifact_versions ALTER COLUMN content DROP NOT NULL;
CREATE TABLE artifact_blob_versions (
    project_id BIGINT NOT NULL,
    artifact_id BIGINT NOT NULL,
    version BIGINT NOT NULL,
    byte_length BIGINT NOT NULL CHECK (byte_length >= 0),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256)=32),
    backend TEXT NOT NULL DEFAULT 'pg_chunks' CHECK (backend IN ('pg_chunks','file_sha256')),
    storage_key TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK ((backend='pg_chunks' AND storage_key IS NULL) OR (backend='file_sha256' AND storage_key ~ '^[0-9a-f]{64}$')),
    PRIMARY KEY(project_id,artifact_id,version),
    FOREIGN KEY(project_id,artifact_id,version) REFERENCES artifact_versions(project_id,artifact_id,version) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE artifact_blob_store_identity (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK(singleton),
    storage_id UUID NOT NULL
);
INSERT INTO artifact_blob_store_identity(singleton,storage_id) VALUES(TRUE,gen_random_uuid());
CREATE TABLE artifact_blob_chunks (
    project_id BIGINT NOT NULL,
    artifact_id BIGINT NOT NULL,
    version BIGINT NOT NULL,
    chunk_no BIGINT NOT NULL CHECK(chunk_no>=0),
    data BYTEA NOT NULL CHECK(octet_length(data) BETWEEN 1 AND 65536),
    PRIMARY KEY(project_id,artifact_id,version,chunk_no),
    FOREIGN KEY(project_id,artifact_id,version) REFERENCES artifact_versions(project_id,artifact_id,version) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
CREATE TRIGGER retain_artifact_blob_version BEFORE DELETE OR UPDATE ON artifact_blob_versions FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_artifact_blob_chunk BEFORE DELETE OR UPDATE ON artifact_blob_chunks FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
