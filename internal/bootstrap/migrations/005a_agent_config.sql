CREATE TABLE agent_profiles (
 project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 profile text NOT NULL CHECK(length(btrim(profile)) BETWEEN 1 AND 100),
 builtin boolean NOT NULL DEFAULT false,
 current_version bigint NOT NULL CHECK(current_version > 0),
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(project_id,profile)
);
CREATE TABLE agent_profile_versions (
 project_id bigint NOT NULL,
 profile text NOT NULL,
 version bigint NOT NULL CHECK(version > 0),
 config jsonb NOT NULL,
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(project_id,profile,version),
 FOREIGN KEY(project_id,profile) REFERENCES agent_profiles(project_id,profile)
);
CREATE TRIGGER retain_agent_profile_version BEFORE UPDATE OR DELETE ON agent_profile_versions
 FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();

CREATE TABLE agent_config_components (
 project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 kind text NOT NULL CHECK(kind IN ('role','domain','goal','model','template','context','budget','capability','workflow','parameters','provider')),
 component_key text NOT NULL CHECK(length(btrim(component_key)) BETWEEN 1 AND 100),
 current_version bigint NOT NULL CHECK(current_version>0),
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(project_id,kind,component_key)
);
CREATE TABLE agent_config_component_versions (
 project_id bigint NOT NULL,
 kind text NOT NULL,
 component_key text NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 value jsonb NOT NULL,
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(project_id,kind,component_key,version),
 FOREIGN KEY(project_id,kind,component_key) REFERENCES agent_config_components(project_id,kind,component_key)
);
CREATE TRIGGER retain_agent_config_component_version BEFORE UPDATE OR DELETE ON agent_config_component_versions
 FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();

-- Built-ins are seeded per project on first profile access. The profiles table
-- intentionally contains no global mutable rows, preserving project isolation.
