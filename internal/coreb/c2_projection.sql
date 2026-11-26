-- Add two explicit member types to the existing fixed-source snapshot. Existing
-- rows keep the same parent, bytes and ordinal. Review version is its recorded
-- finding revision, not its current finding or the current evidence set.
CREATE UNIQUE INDEX c2_review_revision_key ON finding_reviews(project_id,id,revision);
ALTER TABLE fixed_context_source_members
    ADD COLUMN fact_id bigint,
    ADD COLUMN fact_version bigint,
    ADD COLUMN review_id bigint,
    ADD COLUMN review_version bigint,
    DROP CONSTRAINT fixed_context_source_members_check,
    ADD CONSTRAINT c2_fixed_one_parent CHECK(num_nonnulls(material_id,artifact_id,observation_id,fact_id,review_id)=1),
    ADD CONSTRAINT c2_fixed_fact_pair CHECK((fact_id IS NULL)=(fact_version IS NULL)),
    ADD CONSTRAINT c2_fixed_review_pair CHECK((review_id IS NULL)=(review_version IS NULL)),
    ADD CONSTRAINT c2_fixed_fact_fk FOREIGN KEY(project_id,fact_id,fact_version) REFERENCES graph_node_versions(project_id,node_id,version),
    ADD CONSTRAINT c2_fixed_review_fk FOREIGN KEY(project_id,review_id,review_version) REFERENCES finding_reviews(project_id,id,revision);

DROP TRIGGER validate_fixed_source_member ON fixed_context_source_members;
CREATE TRIGGER validate_fixed_source_member BEFORE INSERT ON fixed_context_source_members
    FOR EACH ROW WHEN (NEW.fact_id IS NULL AND NEW.review_id IS NULL)
    EXECUTE FUNCTION aegis_validate_fixed_source_member();

CREATE FUNCTION aegis_validate_fixed_projection_member() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE pin jsonb;
BEGIN
    SELECT sources->(NEW.ordinal-1) INTO pin FROM fixed_context_snapshots
      WHERE project_id=NEW.project_id AND id=NEW.snapshot_id AND contract_version=2;
    IF NOT coalesce(CASE pin->>'kind'
       WHEN 'fact' THEN (NEW.fact_id,NEW.fact_version)=((pin->>'id')::bigint,(pin->>'version')::bigint)
             AND EXISTS(SELECT FROM graph_nodes WHERE project_id=NEW.project_id AND id=NEW.fact_id AND graph='exploration' AND kind='fact')
       WHEN 'review' THEN (NEW.review_id,NEW.review_version)=((pin->>'id')::bigint,(pin->>'version')::bigint)
       END,false) THEN
        RAISE EXCEPTION 'invalid fixed projection member' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER validate_fixed_projection_member BEFORE INSERT ON fixed_context_source_members
    FOR EACH ROW WHEN (NEW.fact_id IS NOT NULL OR NEW.review_id IS NOT NULL)
    EXECUTE FUNCTION aegis_validate_fixed_projection_member();
