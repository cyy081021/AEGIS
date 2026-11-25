CREATE TABLE artifacts (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id BIGINT NOT NULL,
    material_id BIGINT NOT NULL,
    name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    latest_version BIGINT NOT NULL DEFAULT 0 CHECK (latest_version >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (project_id, id),
    UNIQUE (project_id, material_id, name),
    FOREIGN KEY (project_id, material_id) REFERENCES materials(project_id, id) ON DELETE CASCADE
);
CREATE TABLE artifact_versions (
    project_id BIGINT NOT NULL,
    artifact_id BIGINT NOT NULL,
    version BIGINT NOT NULL CHECK (version > 0),
    filename TEXT NOT NULL CHECK (length(filename) BETWEEN 1 AND 255),
    content BYTEA NOT NULL CHECK (octet_length(content) <= 1048576),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (project_id, artifact_id, version),
    FOREIGN KEY (project_id, artifact_id) REFERENCES artifacts(project_id, id) ON DELETE CASCADE
);
CREATE INDEX artifact_project_page_idx ON artifacts(project_id, id);
