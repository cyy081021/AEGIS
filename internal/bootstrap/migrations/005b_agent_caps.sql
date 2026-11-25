CREATE TABLE agent_capabilities (
 capability_key text PRIMARY KEY CHECK(capability_key ~ '^[a-z][a-z0-9.-]{0,63}@[1-9][0-9]{0,2}$'),
 version integer NOT NULL CHECK(version BETWEEN 1 AND 999),
 description text NOT NULL CHECK(length(description) BETWEEN 1 AND 960),
 source text NOT NULL CHECK(length(source) BETWEEN 1 AND 120),
 implementation text NOT NULL CHECK(length(implementation) BETWEEN 1 AND 120),
 input_schema jsonb NOT NULL CHECK(jsonb_typeof(input_schema)='object'),
 output_schema jsonb NOT NULL CHECK(jsonb_typeof(output_schema)='object'),
 dependencies jsonb NOT NULL CHECK(jsonb_typeof(dependencies)='array'),
 health_probe jsonb NOT NULL CHECK(jsonb_typeof(health_probe)='object'),
 resources jsonb NOT NULL CHECK(jsonb_typeof(resources)='object'),
 permissions jsonb NOT NULL CHECK(jsonb_typeof(permissions)='array'),
 integrity_sha256 char(64) NOT NULL CHECK(integrity_sha256 ~ '^[a-f0-9]{64}$'),
 enabled boolean NOT NULL DEFAULT true,
 registered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE agent_capability_grants (
 project_id bigint NOT NULL,
 actor text NOT NULL,
 capability_key text NOT NULL REFERENCES agent_capabilities(capability_key),
 enabled boolean NOT NULL,
 generation bigint NOT NULL DEFAULT 1 CHECK(generation>0),
 changed_by text NOT NULL,
 changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(project_id,actor,capability_key),
 FOREIGN KEY(project_id,actor) REFERENCES members(project_id,actor) ON DELETE CASCADE
);
CREATE INDEX agent_capability_grants_actor_idx ON agent_capability_grants(project_id,actor,enabled);

CREATE TABLE agent_capability_grant_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 grantee text NOT NULL,
 capability_key text NOT NULL REFERENCES agent_capabilities(capability_key),
 enabled boolean NOT NULL,
 generation bigint NOT NULL CHECK(generation>0),
 changed_by text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX agent_capability_grant_events_project_idx ON agent_capability_grant_events(project_id,id);

-- A role transition invalidates every prior capability epoch, even if a member
-- is later elevated again. Regranting requires a separate owner action.
CREATE FUNCTION invalidate_agent_capability_grants() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE old_grant record;
BEGIN
 IF OLD.role IS DISTINCT FROM NEW.role THEN
  FOR old_grant IN
   UPDATE agent_capability_grants SET enabled=false,generation=generation+1,
    changed_by='system:member-role-change',changed_at=clock_timestamp()
   WHERE project_id=NEW.project_id AND actor=NEW.actor AND enabled
   RETURNING capability_key,generation
  LOOP
   INSERT INTO agent_capability_grant_events(project_id,grantee,capability_key,enabled,generation,changed_by)
    VALUES(NEW.project_id,NEW.actor,old_grant.capability_key,false,old_grant.generation,'system:member-role-change');
  END LOOP;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER invalidate_agent_capability_role
 AFTER UPDATE OF role ON members FOR EACH ROW
 EXECUTE FUNCTION invalidate_agent_capability_grants();
