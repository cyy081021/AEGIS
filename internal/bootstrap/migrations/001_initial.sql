CREATE TABLE projects (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200)
);
CREATE TABLE members (
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    actor TEXT NOT NULL CHECK (length(btrim(actor)) BETWEEN 1 AND 200),
    role TEXT NOT NULL CHECK (role IN ('owner', 'editor', 'viewer')),
    PRIMARY KEY (project_id, actor)
);
CREATE TABLE materials (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    body TEXT NOT NULL,
    UNIQUE (project_id, id)
);
CREATE TABLE evidence (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    material_id BIGINT NOT NULL,
    note TEXT NOT NULL CHECK (length(btrim(note)) BETWEEN 1 AND 4000),
    FOREIGN KEY (project_id, material_id)
        REFERENCES materials(project_id, id) ON DELETE CASCADE
);
CREATE TABLE audit_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id), actor TEXT NOT NULL,
    action TEXT NOT NULL, object_id BIGINT NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX audit_project_idx ON audit_events(project_id,id);
CREATE TABLE jobs (
    id BIGSERIAL PRIMARY KEY,
    project_id BIGINT NOT NULL,
    material_id BIGINT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('queued', 'running', 'succeeded')),
    attempt BIGINT NOT NULL DEFAULT 0 CHECK (attempt >= 0),
    lease_until TIMESTAMPTZ,
    result TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (project_id, id),
    FOREIGN KEY (project_id, material_id) REFERENCES materials(project_id, id),
    CHECK ((state = 'running' AND lease_until IS NOT NULL) OR
           (state <> 'running' AND lease_until IS NULL)),
    CHECK ((state = 'succeeded' AND result IS NOT NULL) OR
           (state <> 'succeeded' AND result IS NULL))
);
CREATE INDEX jobs_claim_idx ON jobs(project_id, state, lease_until, id);
CREATE TABLE aegis_version(version integer PRIMARY KEY CHECK(version=1));
INSERT INTO aegis_version VALUES (1);
