CREATE TABLE IF NOT EXISTS fixed_research_action_schema (
    singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
    version integer NOT NULL CHECK(version BETWEEN 1 AND 4)
);
ALTER TABLE fixed_research_action_schema DROP CONSTRAINT IF EXISTS fixed_research_action_schema_version_check;
ALTER TABLE fixed_research_action_schema ADD CONSTRAINT fixed_research_action_schema_version_check CHECK(version BETWEEN 1 AND 4);
DO $$
DECLARE current integer;
BEGIN
    SELECT version INTO current FROM fixed_research_action_schema WHERE singleton;
    IF current IS NULL THEN
        IF EXISTS (SELECT FROM pg_stat_activity WHERE datname=current_database()
          AND backend_type='client backend' AND pid<>pg_backend_pid()) THEN
            RAISE EXCEPTION 'fixed research action upgrade requires other clients to disconnect';
        END IF;
        INSERT INTO fixed_research_action_schema(singleton,version) VALUES(true,4);
        current := 1;
    END IF;
    -- v2 widens the accepted result profiles with the generic red team action
    -- contract. Existing databases converge here on their next start.
    IF current < 2 THEN
        IF EXISTS (SELECT FROM pg_stat_activity WHERE datname=current_database()
          AND backend_type='client backend' AND pid<>pg_backend_pid()) THEN
            RAISE EXCEPTION 'fixed research action upgrade requires other clients to disconnect';
        END IF;
        ALTER TABLE coreb_manifests DROP CONSTRAINT IF EXISTS coreb_manifest_contract_shape,
            ADD CONSTRAINT coreb_manifest_contract_shape CHECK (
                (contract_version=1 AND result_profile='' AND contracts IS NULL AND capacity_sha256 IS NULL)
                OR (contract_version=2 AND result_profile IN ('archive-draft','experiment-draft','document-review',
                    'document-feedback','context-selection','context-selection-v2','export-field-check','counter-comparison',
                    'redteam-action')
                    AND jsonb_typeof(contracts)='object' AND contracts IS NOT NULL
                    AND capacity_sha256 IS NOT NULL AND capacity_sha256 ~ '^[0-9a-f]{64}$'));
        UPDATE fixed_research_action_schema SET version=2 WHERE singleton;
        current := 2;
    END IF;
    -- v3 admits the question ledgers' two step contracts. Without this the new
    -- profiles are valid Go but cannot be stored as a manifest, so a user cannot
    -- actually start one.
    IF current < 3 THEN
        IF EXISTS (SELECT FROM pg_stat_activity WHERE datname=current_database()
          AND backend_type='client backend' AND pid<>pg_backend_pid()) THEN
            RAISE EXCEPTION 'fixed research action upgrade requires other clients to disconnect';
        END IF;
        ALTER TABLE coreb_manifests DROP CONSTRAINT IF EXISTS coreb_manifest_contract_shape,
            ADD CONSTRAINT coreb_manifest_contract_shape CHECK (
                (contract_version=1 AND result_profile='' AND contracts IS NULL AND capacity_sha256 IS NULL)
                OR (contract_version=2 AND result_profile IN ('archive-draft','experiment-draft','document-review',
                    'document-feedback','context-selection','context-selection-v2','export-field-check','counter-comparison',
                    'redteam-action','question-proposal','question-check')
                    AND jsonb_typeof(contracts)='object' AND contracts IS NOT NULL
                    AND capacity_sha256 IS NOT NULL AND capacity_sha256 ~ '^[0-9a-f]{64}$'));
        UPDATE fixed_research_action_schema SET version=3 WHERE singleton;
        current := 3;
    END IF;
    -- v4 admits the combined research step, where one round may propose, check,
    -- act or finish. The older single-purpose profiles stay accepted.
    IF current < 4 THEN
        IF EXISTS (SELECT FROM pg_stat_activity WHERE datname=current_database()
          AND backend_type='client backend' AND pid<>pg_backend_pid()) THEN
            RAISE EXCEPTION 'fixed research action upgrade requires other clients to disconnect';
        END IF;
        ALTER TABLE coreb_manifests DROP CONSTRAINT IF EXISTS coreb_manifest_contract_shape,
            ADD CONSTRAINT coreb_manifest_contract_shape CHECK (
                (contract_version=1 AND result_profile='' AND contracts IS NULL AND capacity_sha256 IS NULL)
                OR (contract_version=2 AND result_profile IN ('archive-draft','experiment-draft','document-review',
                    'document-feedback','context-selection','context-selection-v2','export-field-check','counter-comparison',
                    'redteam-action','question-proposal','question-check','research-step')
                    AND jsonb_typeof(contracts)='object' AND contracts IS NOT NULL
                    AND capacity_sha256 IS NOT NULL AND capacity_sha256 ~ '^[0-9a-f]{64}$'));
        UPDATE fixed_research_action_schema SET version=4 WHERE singleton;
    END IF;
END $$;
