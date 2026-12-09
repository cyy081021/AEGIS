ALTER TABLE coreb_manifests DROP CONSTRAINT coreb_manifest_contract_shape,
    ADD CONSTRAINT coreb_manifest_contract_shape CHECK (
       (contract_version=1 AND result_profile='' AND contracts IS NULL AND capacity_sha256 IS NULL)
       OR (contract_version=2 AND result_profile IN ('archive-draft','experiment-draft','document-review')
           AND jsonb_typeof(contracts)='object' AND contracts IS NOT NULL
           AND capacity_sha256 IS NOT NULL AND capacity_sha256 ~ '^[0-9a-f]{64}$'));

ALTER TABLE fixed_context_snapshots DROP CONSTRAINT fixed_context_snapshots_sources_check,
    ADD CONSTRAINT c31_fixed_sources_shape CHECK (
        jsonb_typeof(sources)='array' AND jsonb_array_length(sources) BETWEEN 0 AND 256
        AND (contract_version=2 OR jsonb_array_length(sources)>0));

ALTER TABLE coreb_invocations DROP CONSTRAINT coreb_invocations_source_count_check,
    ADD CONSTRAINT c31_invocation_source_count CHECK (source_count BETWEEN 0 AND 256);

CREATE FUNCTION aegis_c31_require_document_profile() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS(SELECT FROM coreb_conversations c JOIN coreb_manifests m
       ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
       WHERE (c.project_id,c.id)=(NEW.project_id,NEW.conversation_id) AND m.contract_version=2
          AND m.result_profile='document-review') THEN
        RAISE EXCEPTION 'a source-free invocation requires the document result contract' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER c31_require_document_profile BEFORE INSERT OR UPDATE OF source_count ON coreb_invocations
    FOR EACH ROW WHEN (NEW.source_count=0) EXECUTE FUNCTION aegis_c31_require_document_profile();

ALTER TABLE fixed_context_schema DROP CONSTRAINT fixed_context_schema_version_check;
UPDATE fixed_context_schema SET version=4;
ALTER TABLE fixed_context_schema ADD CONSTRAINT fixed_context_schema_version_check CHECK(version=4);
