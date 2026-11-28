
CREATE TABLE workflow_step_invocations (
    project_id bigint NOT NULL,
    run_id bigint NOT NULL,
    step_key text NOT NULL,
    attempt bigint NOT NULL,
    step_generation bigint NOT NULL CHECK(step_generation>0),
    snapshot_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    schema_key text NOT NULL,
    schema_version integer NOT NULL CHECK(schema_version>0),
    schema_sha256 text NOT NULL CHECK(schema_sha256 ~ '^[a-f0-9]{64}$'),
    input_digest text NOT NULL CHECK(input_digest ~ '^[a-f0-9]{64}$'),
    PRIMARY KEY(project_id,run_id,step_key,attempt),
    UNIQUE(project_id,invocation_id),
    FOREIGN KEY(project_id,run_id,step_key,attempt)
      REFERENCES workflow_step_attempts(project_id,run_id,step_key,attempt),
    FOREIGN KEY(project_id,run_id,snapshot_id) REFERENCES workflow_context_runs(project_id,run_id,snapshot_id),
    FOREIGN KEY(project_id,invocation_id,snapshot_id) REFERENCES fixed_context_invocations(project_id,invocation_id,snapshot_id)
);
CREATE TABLE workflow_step_results (
    project_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    conversation_id bigint NOT NULL,
    message_seq bigint NOT NULL,
    content_sha256 text NOT NULL CHECK(content_sha256 ~ '^[a-f0-9]{64}$'),
    PRIMARY KEY(project_id,invocation_id),
    FOREIGN KEY(project_id,invocation_id) REFERENCES workflow_step_invocations(project_id,invocation_id),
    FOREIGN KEY(project_id,conversation_id,message_seq) REFERENCES coreb_messages(project_id,conversation_id,seq)
);
CREATE TRIGGER retain_workflow_step_invocation BEFORE UPDATE OR DELETE ON workflow_step_invocations
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_workflow_step_result BEFORE UPDATE OR DELETE ON workflow_step_results
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
