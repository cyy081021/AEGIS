ALTER TABLE coreb_manifests DROP CONSTRAINT coreb_manifest_contract_shape,
    ADD CONSTRAINT coreb_manifest_contract_shape CHECK (
       (contract_version=1 AND result_profile='' AND contracts IS NULL AND capacity_sha256 IS NULL)
       OR (contract_version=2 AND result_profile IN ('archive-draft','experiment-draft','document-review','document-feedback','context-selection')
           AND jsonb_typeof(contracts)='object' AND contracts IS NOT NULL
           AND capacity_sha256 IS NOT NULL AND capacity_sha256 ~ '^[0-9a-f]{64}$'));

CREATE OR REPLACE FUNCTION aegis_c31_require_document_profile() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS(SELECT FROM coreb_conversations c JOIN coreb_manifests m
       ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
       WHERE (c.project_id,c.id)=(NEW.project_id,NEW.conversation_id) AND m.contract_version=2
          AND m.result_profile IN ('document-review','document-feedback','context-selection')) THEN
        RAISE EXCEPTION 'a source-free invocation requires a document or selection contract' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;

CREATE TABLE coreb_context_selection_publications (
    project_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    snapshot_id bigint,
    receipt jsonb NOT NULL CHECK (jsonb_typeof(receipt)='object'),
    PRIMARY KEY (project_id, invocation_id),
    FOREIGN KEY (project_id, invocation_id) REFERENCES coreb_invocations(project_id,id),
    FOREIGN KEY (project_id, snapshot_id) REFERENCES fixed_context_snapshots(project_id,id)
);
CREATE TRIGGER retain_context_selection_publication BEFORE UPDATE OR DELETE ON coreb_context_selection_publications
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();

ALTER TABLE fixed_context_schema DROP CONSTRAINT fixed_context_schema_version_check;
UPDATE fixed_context_schema SET version=6;
ALTER TABLE fixed_context_schema ADD CONSTRAINT fixed_context_schema_version_check CHECK(version=6);
