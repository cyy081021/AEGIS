CREATE TABLE agent_sessions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id bigint NOT NULL REFERENCES projects(id),
    actor text NOT NULL,
    request_key text NOT NULL,
    fingerprint text NOT NULL CHECK (length(fingerprint)=64),
    work_unit_id bigint NOT NULL,
    timeout_ms integer NOT NULL CHECK (timeout_ms BETWEEN 1 AND 120000),
    state text NOT NULL DEFAULT 'running' CHECK (state IN
      ('running','cancel_requested','succeeded','model_error','tool_error','invalid_output',
       'refused','timed_out','cancelled','revoked','interrupted')),
    revision bigint NOT NULL DEFAULT 1,
    snapshot jsonb NOT NULL,
    provider text NOT NULL,
    capability text NOT NULL,
    model_epoch bigint NOT NULL,
    tool_epoch bigint NOT NULL,
    draft jsonb,
    reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    UNIQUE(project_id, actor, request_key),
    FOREIGN KEY(project_id,work_unit_id) REFERENCES jobs(project_id,id),
    CHECK ((finished_at IS NULL)=(state IN ('running','cancel_requested'))),
    CHECK ((draft IS NOT NULL)=(state='succeeded'))
);
CREATE INDEX agent_sessions_active ON agent_sessions(id) WHERE finished_at IS NULL;
CREATE INDEX agent_sessions_page ON agent_sessions(project_id,id);
CREATE TABLE agent_tool_executions (
    session_id bigint PRIMARY KEY REFERENCES agent_sessions(id), capability text NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','succeeded','tool_error','timed_out','cancelled','revoked','interrupted','skipped')),
    input_digest text, output jsonb, started_at timestamptz, finished_at timestamptz
);
CREATE TABLE agent_model_invocations (
    session_id bigint PRIMARY KEY REFERENCES agent_sessions(id), provider text NOT NULL,
    model_identity text NOT NULL, state text NOT NULL DEFAULT 'pending' CHECK (state IN
      ('pending','running','succeeded','model_error','invalid_output','refused','timed_out','cancelled','revoked','interrupted','skipped')),
    effective_messages jsonb, prompt_sha256 text, started_at timestamptz, finished_at timestamptz
);
ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=5;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=5);
