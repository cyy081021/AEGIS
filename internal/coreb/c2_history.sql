CREATE TABLE coreb_history_summaries (
    project_id bigint NOT NULL,
    conversation_id bigint NOT NULL,
    version bigint NOT NULL CHECK(version>0),
    request_key text NOT NULL CHECK(length(request_key) BETWEEN 1 AND 100),
    actor_generation bigint NOT NULL CHECK(actor_generation>0),
    through_seq bigint NOT NULL CHECK(through_seq BETWEEN 2 AND 8192 AND through_seq%2=0),
    sha256 text NOT NULL CHECK(sha256 ~ '^[0-9a-f]{64}$'),
    document jsonb NOT NULL CHECK(jsonb_typeof(document)='object'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(project_id,conversation_id,version),
    UNIQUE(project_id,conversation_id,request_key),
    FOREIGN KEY(project_id,conversation_id,through_seq) REFERENCES coreb_messages(project_id,conversation_id,seq)
);
CREATE TRIGGER retain_coreb_history_summary BEFORE UPDATE OR DELETE ON coreb_history_summaries
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();

CREATE UNIQUE INDEX coreb_invocation_conversation_identity ON coreb_invocations(project_id,conversation_id,id);
CREATE TABLE coreb_invocation_history (
    project_id bigint NOT NULL,
    conversation_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    summary_version bigint NOT NULL,
    comparison jsonb NOT NULL CHECK(jsonb_typeof(comparison)='object'),
    PRIMARY KEY(project_id,invocation_id),
    FOREIGN KEY(project_id,conversation_id,invocation_id) REFERENCES coreb_invocations(project_id,conversation_id,id),
    FOREIGN KEY(project_id,conversation_id,summary_version) REFERENCES coreb_history_summaries(project_id,conversation_id,version)
);
CREATE TRIGGER retain_coreb_invocation_history BEFORE UPDATE OR DELETE ON coreb_invocation_history
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();
