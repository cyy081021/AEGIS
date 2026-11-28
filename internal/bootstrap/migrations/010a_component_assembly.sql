ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=10;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=10);

ALTER TABLE agent_config_component_versions
  ADD COLUMN assembly_rules jsonb NOT NULL DEFAULT '{}'
  CHECK(jsonb_typeof(assembly_rules)='object');

CREATE TABLE agent_capability_releases (
  id bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  project_id bigint NOT NULL REFERENCES projects(id),
  release_key text NOT NULL,
  version bigint NOT NULL CHECK(version>0),
  definition jsonb NOT NULL CHECK(jsonb_typeof(definition)='object'),
  sha256 text NOT NULL CHECK(sha256 ~ '^[0-9a-f]{64}$'),
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE(project_id,id), PRIMARY KEY(project_id,release_key,version)
);
CREATE INDEX agent_capability_releases_page ON agent_capability_releases(project_id,id);
CREATE TRIGGER retain_capability_release BEFORE UPDATE OR DELETE ON agent_capability_releases
  FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();

CREATE TABLE agent_capability_release_events (
  project_id bigint NOT NULL REFERENCES projects(id),
  release_id bigint NOT NULL,
  revision bigint NOT NULL CHECK(revision>0),
  state text NOT NULL CHECK(state IN ('published','enabled','disabled','withdrawn')),
  reason text NOT NULL CHECK(length(btrim(reason)) BETWEEN 1 AND 240),
  actor text NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  resolved jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(resolved)='array'),
  FOREIGN KEY(project_id,release_id) REFERENCES agent_capability_releases(project_id,id),
  PRIMARY KEY(release_id,revision)
);
CREATE TRIGGER retain_capability_release_event BEFORE UPDATE OR DELETE ON agent_capability_release_events
  FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
