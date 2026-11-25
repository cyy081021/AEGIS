CREATE TABLE graph_nodes (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    graph TEXT NOT NULL CHECK (graph IN ('asset','exploration')),
    kind TEXT NOT NULL,
    node_key TEXT NOT NULL CHECK (length(btrim(node_key)) BETWEEN 1 AND 200),
    archived_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (project_id,id), UNIQUE (project_id,id,graph),
    UNIQUE (project_id,graph,kind,node_key),
    CHECK ((graph='asset' AND kind IN ('component','document')) OR (graph='exploration' AND kind IN ('goal','observation','fact','hypothesis','conclusion')))
);
CREATE TABLE graph_node_versions (
    project_id BIGINT NOT NULL,
    node_id BIGINT NOT NULL,
    version BIGINT NOT NULL CHECK (version > 0),
    graph TEXT NOT NULL CHECK (graph IN ('asset','exploration')),
    label TEXT NOT NULL CHECK (length(btrim(label)) BETWEEN 1 AND 1000),
    artifact_id BIGINT NOT NULL,
    artifact_version BIGINT NOT NULL CHECK (artifact_version > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(project_id,node_id,version), UNIQUE(project_id,node_id,version,graph),
    FOREIGN KEY(project_id,node_id,graph) REFERENCES graph_nodes(project_id,id,graph),
    FOREIGN KEY(project_id,artifact_id,artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version)
);
CREATE INDEX graph_nodes_page_idx ON graph_nodes(project_id,graph,id) WHERE archived_at IS NULL;
CREATE TABLE graph_edges (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id BIGINT NOT NULL,
    graph TEXT NOT NULL CHECK (graph IN ('asset','exploration')),
    from_node_id BIGINT NOT NULL,
    from_version BIGINT NOT NULL,
    to_node_id BIGINT NOT NULL,
    to_version BIGINT NOT NULL,
    kind TEXT NOT NULL CHECK (length(btrim(kind)) BETWEEN 1 AND 100),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY(project_id,from_node_id,from_version,graph) REFERENCES graph_node_versions(project_id,node_id,version,graph),
    UNIQUE(project_id,id),
    FOREIGN KEY(project_id,to_node_id,to_version,graph) REFERENCES graph_node_versions(project_id,node_id,version,graph),
    UNIQUE(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind),
    CHECK(from_node_id <> to_node_id OR from_version <> to_version),
    CHECK ((graph='asset' AND kind IN ('depends_on','contains','documents')) OR
           (graph='exploration' AND kind IN ('supports','contradicts','derives_from','references','addresses')))
);
CREATE INDEX graph_edges_from_idx ON graph_edges(project_id,graph,from_node_id,id);
CREATE INDEX graph_edges_to_idx ON graph_edges(project_id,graph,to_node_id,id);
