CREATE TABLE IF NOT EXISTS fixed_research_action_schema (
    singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
    version integer NOT NULL CHECK(version=1)
);
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM fixed_research_action_schema WHERE singleton) THEN
        IF EXISTS (SELECT FROM pg_stat_activity WHERE datname=current_database()
          AND backend_type='client backend' AND pid<>pg_backend_pid()) THEN
            RAISE EXCEPTION 'fixed research action upgrade requires other clients to disconnect';
        END IF;
        ALTER TABLE coreb_manifests DROP CONSTRAINT coreb_manifest_contract_shape,
            ADD CONSTRAINT coreb_manifest_contract_shape CHECK (
                (contract_version=1 AND result_profile='' AND contracts IS NULL AND capacity_sha256 IS NULL)
                OR (contract_version=2 AND result_profile IN ('archive-draft','experiment-draft','document-review',
                    'document-feedback','context-selection','context-selection-v2','export-field-check','counter-comparison')
                    AND jsonb_typeof(contracts)='object' AND contracts IS NOT NULL
                    AND capacity_sha256 IS NOT NULL AND capacity_sha256 ~ '^[0-9a-f]{64}$'));
        INSERT INTO fixed_research_action_schema(singleton,version) VALUES(true,1);
    END IF;
END $$;
