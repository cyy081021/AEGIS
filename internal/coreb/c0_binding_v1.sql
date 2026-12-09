-- Deploy after the two historical version-8 extensions, in the same upgrade transaction.
CREATE TABLE fixed_context_schema(version integer PRIMARY KEY CHECK(version=1));
INSERT INTO fixed_context_schema VALUES (1);

CREATE UNIQUE INDEX semantic_searches_provenance_key ON semantic_searches(project_id, id, actor, generation);
CREATE TABLE fixed_context_snapshots (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id bigint NOT NULL,
    actor text NOT NULL,
    generation bigint NOT NULL,
    search_id bigint NOT NULL,
    digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
    sources jsonb NOT NULL CHECK(jsonb_typeof(sources)='array' AND jsonb_array_length(sources) BETWEEN 1 AND 256),
    UNIQUE(project_id, id),
    UNIQUE(project_id, actor, generation, search_id, digest),
    FOREIGN KEY(project_id, search_id, actor, generation)
        REFERENCES semantic_searches(project_id, id, actor, generation)
);
CREATE TRIGGER retain_fixed_context BEFORE UPDATE OR DELETE ON fixed_context_snapshots
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();

CREATE TABLE fixed_context_invocations (
    project_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    snapshot_id bigint NOT NULL,
    PRIMARY KEY(project_id, invocation_id),
    FOREIGN KEY(project_id, invocation_id) REFERENCES coreb_invocations(project_id,id),
    FOREIGN KEY(project_id, snapshot_id) REFERENCES fixed_context_snapshots(project_id,id)
);
CREATE TRIGGER retain_fixed_invocation BEFORE UPDATE OR DELETE ON fixed_context_invocations
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();
