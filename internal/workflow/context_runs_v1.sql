CREATE TABLE workflow_context_runs (
    project_id bigint NOT NULL,
    run_id bigint NOT NULL,
    snapshot_id bigint NOT NULL,
    snapshot_digest text NOT NULL CHECK(snapshot_digest ~ '^[a-f0-9]{64}$'),
    PRIMARY KEY(project_id,run_id),
    UNIQUE(project_id,run_id,snapshot_id),
    FOREIGN KEY(project_id,run_id) REFERENCES workflow_runs(project_id,id),
    FOREIGN KEY(project_id,snapshot_id) REFERENCES fixed_context_snapshots(project_id,id)
);

CREATE UNIQUE INDEX workflow_fixed_invocation_snapshot ON fixed_context_invocations(project_id,invocation_id,snapshot_id);

CREATE TABLE workflow_invocation_links (
    project_id bigint NOT NULL,
    run_id bigint NOT NULL,
    snapshot_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    run_revision bigint NOT NULL CHECK(run_revision > 0),
    evidence_id bigint,
    PRIMARY KEY(project_id,run_id),
    UNIQUE(project_id,invocation_id),
    FOREIGN KEY(project_id,run_id,snapshot_id) REFERENCES workflow_context_runs(project_id,run_id,snapshot_id),
    FOREIGN KEY(project_id,invocation_id,snapshot_id) REFERENCES fixed_context_invocations(project_id,invocation_id,snapshot_id),
    FOREIGN KEY(project_id,evidence_id) REFERENCES evidence(project_id,id)
);

CREATE TRIGGER retain_workflow_context_run BEFORE UPDATE OR DELETE ON workflow_context_runs
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_workflow_invocation_link BEFORE UPDATE OR DELETE ON workflow_invocation_links
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
