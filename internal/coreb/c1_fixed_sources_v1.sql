ALTER TABLE fixed_context_snapshots
    ADD COLUMN contract_version integer NOT NULL DEFAULT 1,
    ALTER COLUMN search_id DROP NOT NULL,
    ADD CONSTRAINT fixed_context_version_check CHECK (
        contract_version = 2 OR (contract_version = 1 AND search_id IS NOT NULL));
CREATE UNIQUE INDEX fixed_context_v2_digest ON fixed_context_snapshots(project_id, actor, generation, digest)
    WHERE contract_version = 2;

-- One FK-backed member per v2 citation. A v1 snapshot retains its original
-- search receipt and does not acquire synthetic source membership.
CREATE TABLE fixed_context_source_members (
    project_id bigint NOT NULL, snapshot_id bigint NOT NULL,
    ordinal integer NOT NULL CHECK (ordinal BETWEEN 1 AND 256),
    material_id bigint, artifact_id bigint, artifact_version bigint,
    observation_id bigint, observation_version bigint,
    PRIMARY KEY (project_id, snapshot_id, ordinal),
    CHECK (num_nonnulls(material_id,artifact_id,observation_id)=1),
    CHECK ((artifact_id IS NULL)=(artifact_version IS NULL)),
    CHECK ((observation_id IS NULL)=(observation_version IS NULL)),
    FOREIGN KEY (project_id, snapshot_id) REFERENCES fixed_context_snapshots(project_id,id),
    FOREIGN KEY (project_id, material_id) REFERENCES materials(project_id,id),
    FOREIGN KEY (project_id, artifact_id, artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version),
    FOREIGN KEY (project_id, observation_id, observation_version) REFERENCES graph_node_versions(project_id,node_id,version)
);
CREATE TRIGGER retain_fixed_source_member BEFORE UPDATE OR DELETE ON fixed_context_source_members
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();

CREATE FUNCTION aegis_validate_fixed_source_member() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE pin jsonb;
BEGIN
    SELECT sources->(NEW.ordinal-1) INTO pin FROM fixed_context_snapshots
      WHERE project_id=NEW.project_id AND id=NEW.snapshot_id AND contract_version=2;
    IF pin IS NULL OR NOT coalesce(CASE pin->>'kind'
       WHEN 'material' THEN NEW.material_id=(pin->>'id')::bigint AND (pin->>'version')::bigint=1
       WHEN 'observation' THEN (NEW.observation_id,NEW.observation_version)=((pin->>'id')::bigint,(pin->>'version')::bigint)
       WHEN 'artifact' THEN (NEW.artifact_id,NEW.artifact_version)=((pin->>'id')::bigint,(pin->>'version')::bigint)
       WHEN 'execution_output' THEN (NEW.artifact_id,NEW.artifact_version)=((pin->>'id')::bigint,(pin->>'version')::bigint)
       END,false) THEN
        RAISE EXCEPTION 'invalid fixed source member' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER validate_fixed_source_member BEFORE INSERT ON fixed_context_source_members
    FOR EACH ROW EXECUTE FUNCTION aegis_validate_fixed_source_member();

CREATE FUNCTION aegis_check_fixed_member_count() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (SELECT count(*) FROM fixed_context_source_members WHERE (project_id,snapshot_id)=(NEW.project_id,NEW.id))
        <> jsonb_array_length(NEW.sources) THEN
        RAISE EXCEPTION 'incomplete fixed source membership' USING ERRCODE='23514';
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER seal_fixed_source_members AFTER INSERT ON fixed_context_snapshots
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.contract_version=2)
    EXECUTE FUNCTION aegis_check_fixed_member_count();
