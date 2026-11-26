-- Profiles and budget evidence attach to their existing manifest and invocation identities.
ALTER TABLE coreb_manifests
    ADD COLUMN contract_version smallint NOT NULL DEFAULT 1,
    ADD COLUMN result_profile text NOT NULL DEFAULT '',
    ADD COLUMN contracts jsonb,
    ADD COLUMN capacity_sha256 text,
    ADD CONSTRAINT coreb_manifest_contract_shape CHECK (
       (contract_version=1 AND result_profile='' AND contracts IS NULL AND capacity_sha256 IS NULL)
       OR (contract_version=2 AND result_profile IN ('archive-draft','experiment-draft') AND jsonb_typeof(contracts)='object'
           AND contracts IS NOT NULL AND capacity_sha256 IS NOT NULL AND capacity_sha256 ~ '^[0-9a-f]{64}$')),
    DROP CONSTRAINT coreb_manifests_project_id_profile_profile_version_key,
    ADD UNIQUE(project_id,profile,profile_version,contract_version,result_profile);

ALTER TABLE coreb_invocations
    ADD COLUMN capacity jsonb,
    ADD COLUMN capacity_status text,
    ADD COLUMN budget_plan jsonb,
    ADD COLUMN wire_request_sha256 text CHECK (wire_request_sha256 ~ '^[0-9a-f]{64}$'),
    ADD COLUMN provider_prompt_tokens int CHECK (provider_prompt_tokens >= 0),
    ADD COLUMN raw_result bytea CHECK (octet_length(raw_result) <= 65536),
    ADD CONSTRAINT coreb_capacity_status CHECK (capacity_status IN
       ('prepared','verified','budget_exceeded','profile_byte_limit','counter_unavailable','deployment_changed','unsupported_result_contract','input_changed')),
    DROP CONSTRAINT coreb_invocations_state_check,
    ADD CONSTRAINT coreb_invocations_state_check CHECK (state IN
      ('accepted','running','succeeded','refused','invalid_output','provider_error','timed_out','cancelled','revoked','unknown','input_rejected'));
