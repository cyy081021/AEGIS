-- The consent is for one immutable summary and one private destination. Versions,
-- digests and actor epoch are fixed at issuance. Only revocation can be updated.
CREATE TABLE coreb_history_grants (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id bigint NOT NULL,
    destination_id bigint NOT NULL,
    source_id bigint NOT NULL CHECK (source_id <> destination_id),
    summary_version bigint NOT NULL,
    summary_sha256 text NOT NULL CHECK (summary_sha256 ~ '^[0-9a-f]{64}$'),
    actor text NOT NULL,
    actor_generation bigint NOT NULL CHECK (actor_generation > 0),
    request_key text NOT NULL,
    issued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    revoked_at timestamptz,
    UNIQUE (project_id,id),
    UNIQUE (project_id,destination_id,request_key),
    FOREIGN KEY (project_id,destination_id) REFERENCES coreb_conversations(project_id,id),
    FOREIGN KEY (project_id,source_id,summary_version)
        REFERENCES coreb_history_summaries(project_id,conversation_id,version)
);
CREATE UNIQUE INDEX coreb_one_live_history_grant ON coreb_history_grants
    (project_id,destination_id,source_id,summary_version) WHERE revoked_at IS NULL;
CREATE FUNCTION aegis_seal_history_grant() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL
       AND (to_jsonb(NEW) - 'revoked_at') = (to_jsonb(OLD) - 'revoked_at') THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'immutable history grant';
END $$;
CREATE TRIGGER seal_coreb_history_grant BEFORE UPDATE OR DELETE ON coreb_history_grants
    FOR EACH ROW EXECUTE FUNCTION aegis_seal_history_grant();

CREATE TABLE coreb_history_dependencies (
    project_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    grant_id bigint NOT NULL,
    direct_use boolean NOT NULL,
    PRIMARY KEY (project_id,invocation_id,grant_id),
    FOREIGN KEY (project_id,invocation_id) REFERENCES coreb_invocations(project_id,id),
    FOREIGN KEY (project_id,grant_id) REFERENCES coreb_history_grants(project_id,id)
);
CREATE INDEX coreb_history_dependents ON coreb_history_dependencies(project_id,grant_id,invocation_id);
CREATE UNIQUE INDEX coreb_one_direct_history_grant ON coreb_history_dependencies(project_id,invocation_id) WHERE direct_use;
CREATE TRIGGER retain_coreb_history_dependency BEFORE UPDATE OR DELETE ON coreb_history_dependencies
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();
