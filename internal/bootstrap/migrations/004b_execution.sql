CREATE TABLE execution_environments (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 adapter text NOT NULL, tool text NOT NULL, tool_version text NOT NULL, digest text NOT NULL,
 runtime_os text NOT NULL, arch text NOT NULL, cpu_count integer NOT NULL, slots integer NOT NULL,
 conditions jsonb NOT NULL,
 health text NOT NULL CHECK(health IN ('ready','disabled','unavailable')),
 registered_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE execution_grants (
 project_id bigint NOT NULL, actor text NOT NULL, enabled boolean NOT NULL,
 generation bigint NOT NULL DEFAULT 1,
 PRIMARY KEY(project_id,actor), FOREIGN KEY(project_id,actor) REFERENCES members(project_id,actor)
);
-- A role change invalidates the execution grant, even if elevation is immediately restored.
CREATE FUNCTION invalidate_execution_grant() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE execution_grants SET enabled=false,generation=generation+1 WHERE project_id=NEW.project_id AND actor=NEW.actor;
 RETURN NEW;
END $$;
CREATE TRIGGER invalidate_execution_role AFTER UPDATE OF role ON members FOR EACH ROW
 WHEN (OLD.role IS DISTINCT FROM NEW.role) EXECUTE FUNCTION invalidate_execution_grant();
CREATE TABLE execution_grant_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, project_id bigint NOT NULL REFERENCES projects(id),
 grantee text NOT NULL, enabled boolean NOT NULL, changed_by text NOT NULL
);
CREATE TABLE executions (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL, actor text NOT NULL, request_key text NOT NULL, grant_generation bigint NOT NULL,
 environment_id bigint NOT NULL REFERENCES execution_environments(id),
 artifact_id bigint NOT NULL, artifact_version bigint NOT NULL, material_id bigint NOT NULL,
 expected_sha256 text NOT NULL, pace_ms integer NOT NULL CHECK(pace_ms BETWEEN 0 AND 25),
 timeout_ms integer NOT NULL CHECK(timeout_ms BETWEEN 1 AND 30000),
 state text NOT NULL DEFAULT 'running' CHECK(state IN ('running','cancel_requested','succeeded','failed','timed_out','cancelled','revoked','interrupted')),
 reason text NOT NULL DEFAULT '', stdout text NOT NULL DEFAULT '', stderr text NOT NULL DEFAULT '',
 exit_code integer, startup_us bigint, wall_us bigint, cpu_us bigint, max_rss_kib bigint,
 submitted_at timestamptz NOT NULL DEFAULT clock_timestamp(), finished_at timestamptz,
 evidence_id bigint, output_artifact_id bigint, output_version bigint,
 UNIQUE(project_id,actor,request_key),
 FOREIGN KEY(project_id,artifact_id,artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version),
 FOREIGN KEY(project_id,material_id) REFERENCES materials(project_id,id),
 FOREIGN KEY(project_id,evidence_id) REFERENCES evidence(project_id,id),
 FOREIGN KEY(project_id,output_artifact_id,output_version) REFERENCES artifact_versions(project_id,artifact_id,version),
 CHECK((evidence_id IS NULL)=(output_artifact_id IS NULL) AND (output_artifact_id IS NULL)=(output_version IS NULL)),
 CHECK((state IN ('running','cancel_requested'))=(finished_at IS NULL))
);
CREATE INDEX executions_project_page ON executions(project_id,id);
CREATE INDEX executions_recovery ON executions(id) WHERE finished_at IS NULL;
ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=4;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=4);
