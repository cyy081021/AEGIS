-- Invocation output never receives a project-visible Artifact alias.
CREATE TABLE corec2_invocation_outputs (
    project_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    version smallint NOT NULL DEFAULT 1 CHECK (version=1),
    receipt text NOT NULL CHECK (receipt IN ('complete','receive_limit','transport_incomplete')),
    storage text NOT NULL CHECK (storage IN ('inline','file_sha256','unavailable')),
    bytes_seen bigint NOT NULL CHECK (bytes_seen >= 0),
    sha256 bytea CHECK (octet_length(sha256)=32),
    storage_key text,
    reason text NOT NULL CHECK (reason IN ('','transport_incomplete','receive_limit','store_unavailable','storage_limit','archive_failed')),
    model_finish text NOT NULL CHECK (model_finish IN ('','stop','length','content_filter','other')),
    PRIMARY KEY (project_id,invocation_id),
    FOREIGN KEY (project_id,invocation_id) REFERENCES coreb_invocations(project_id,id),
    CHECK ((receipt='complete')=(sha256 IS NOT NULL)),
    CHECK ((storage='unavailable')=(reason<>'')),
    CHECK (storage='unavailable' OR receipt='complete'),
    CHECK (storage<>'inline' OR bytes_seen<=65536),
    CHECK (storage<>'file_sha256' OR bytes_seen>65536),
    CHECK ((storage='file_sha256')=(storage_key IS NOT NULL)),
    CHECK (storage_key IS NULL OR storage_key=encode(sha256,'hex'))
);
CREATE FUNCTION retain_corec2_output() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'invocation output receipt is immutable'; END $$;
CREATE TRIGGER retain_corec2_output BEFORE UPDATE OR DELETE ON corec2_invocation_outputs
FOR EACH ROW EXECUTE FUNCTION retain_corec2_output();

-- Both access domains participate in quota, backup and reconciliation.
CREATE VIEW corec2_blob_inventory AS
SELECT b.project_id,b.storage_key,b.byte_length,b.backend,b.sha256,v.sha256 AS version_sha256
FROM artifact_blob_versions b JOIN artifact_versions v USING(project_id,artifact_id,version)
UNION ALL
SELECT project_id,storage_key,bytes_seen,'file_sha256',sha256,sha256
FROM corec2_invocation_outputs WHERE storage='file_sha256';
