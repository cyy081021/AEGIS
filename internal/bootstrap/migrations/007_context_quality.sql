-- Project-local search metadata. Material rows and all domain references stay immutable.
CREATE TABLE context_material_identity (
 project_id bigint NOT NULL, material_id bigint NOT NULL, digest bytea NOT NULL CHECK(octet_length(digest)=32),
 PRIMARY KEY(project_id,material_id),
 FOREIGN KEY(project_id,material_id) REFERENCES materials(project_id,id)
);
CREATE INDEX context_material_digest_idx ON context_material_identity(project_id,digest,material_id);
INSERT INTO context_material_identity SELECT project_id,id,sha256(convert_to(body,'UTF8')) FROM materials;
CREATE FUNCTION index_context_identity_v1() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO context_material_identity VALUES(NEW.project_id,NEW.id,sha256(convert_to(NEW.body,'UTF8')));
 RETURN NEW;
END $$;
CREATE TRIGGER index_context_identity AFTER INSERT ON materials FOR EACH ROW EXECUTE FUNCTION index_context_identity_v1();
ALTER TABLE context_snapshots DROP CONSTRAINT context_snapshots_policy_version_check;
ALTER TABLE context_snapshots ADD CONSTRAINT context_snapshots_policy_version_check CHECK(policy_version BETWEEN 1 AND 3);
-- The ordered list is captured during discovery, never inferred later from a watermark.
ALTER TABLE context_snapshot_items ADD COLUMN material_members bigint[],
 ADD COLUMN rank_reason text,
 ADD CONSTRAINT context_members_shape CHECK(material_members IS NULL OR
   (source_ref->>'kind'='material' AND cardinality(material_members)>0 AND (source_ref->>'id')::bigint=ANY(material_members)));
ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=7;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=7);
