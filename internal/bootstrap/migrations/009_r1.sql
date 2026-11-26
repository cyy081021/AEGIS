-- R1 adds explicit execution members and output-bound research provenance.
-- Legacy execution columns remain authoritative and are not inferred into these tables.
ALTER TABLE executions ADD CONSTRAINT executions_project_id_unique UNIQUE(project_id,id);

CREATE TABLE execution_input_members (
 project_id bigint NOT NULL, execution_id bigint NOT NULL,
 role text NOT NULL CHECK(length(btrim(role)) BETWEEN 1 AND 80), ordinal integer NOT NULL CHECK(ordinal>=0),
 artifact_id bigint NOT NULL, artifact_version bigint NOT NULL,
 PRIMARY KEY(project_id,execution_id,role,ordinal),
 FOREIGN KEY(project_id,execution_id) REFERENCES executions(project_id,id),
 FOREIGN KEY(project_id,artifact_id,artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version)
);
CREATE TABLE execution_output_members (
 project_id bigint NOT NULL, execution_id bigint NOT NULL,
 role text NOT NULL CHECK(length(btrim(role)) BETWEEN 1 AND 80), ordinal integer NOT NULL CHECK(ordinal>=0),
 artifact_id bigint NOT NULL, artifact_version bigint NOT NULL,
 byte_length bigint NOT NULL CHECK(byte_length>=0),
 PRIMARY KEY(project_id,execution_id,role,ordinal),
 FOREIGN KEY(project_id,execution_id) REFERENCES executions(project_id,id),
 FOREIGN KEY(project_id,artifact_id,artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version)
);

CREATE FUNCTION aegis_validate_execution_output_member() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE actual_length bigint;
BEGIN
 SELECT coalesce(b.byte_length,octet_length(v.content)) INTO STRICT actual_length
 FROM artifact_versions v LEFT JOIN artifact_blob_versions b
 ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
 WHERE (v.project_id,v.artifact_id,v.version)=(NEW.project_id,NEW.artifact_id,NEW.artifact_version);
 IF actual_length IS DISTINCT FROM NEW.byte_length THEN
  RAISE EXCEPTION 'output member length does not match artifact version' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER validate_execution_output_member BEFORE INSERT ON execution_output_members
 FOR EACH ROW EXECUTE FUNCTION aegis_validate_execution_output_member();

CREATE TABLE research_output_evidence (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL, execution_id bigint NOT NULL, output_role text NOT NULL, output_ordinal integer NOT NULL,
 evidence_id bigint NOT NULL, observation_id bigint NOT NULL, observation_version bigint NOT NULL, link_id bigint NOT NULL,
 byte_start bigint, byte_end bigint, created_by text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((byte_start IS NULL)=(byte_end IS NULL)),
 CHECK(byte_start IS NULL OR (byte_start>=0 AND byte_end>=byte_start)),
 UNIQUE(project_id,id),
 FOREIGN KEY(project_id,execution_id,output_role,output_ordinal) REFERENCES execution_output_members(project_id,execution_id,role,ordinal),
 FOREIGN KEY(project_id,evidence_id,observation_id,observation_version) REFERENCES observation_evidence(project_id,evidence_id,observation_id,observation_version),
 FOREIGN KEY(project_id,link_id) REFERENCES observation_evidence(project_id,id),
 FOREIGN KEY(project_id,created_by) REFERENCES project_member_epochs(project_id,actor)
);
CREATE FUNCTION aegis_validate_research_output_range() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE n bigint; source_material bigint; output_material bigint; output_artifact bigint; output_version bigint; observed_artifact bigint; observed_version bigint; exact_link boolean;
BEGIN
 SELECT EXISTS(SELECT 1 FROM observation_evidence WHERE (project_id,id,evidence_id,observation_id,observation_version)=(NEW.project_id,NEW.link_id,NEW.evidence_id,NEW.observation_id,NEW.observation_version)) INTO exact_link;
 IF NOT exact_link THEN RAISE EXCEPTION 'output evidence must reference the exact existing evidence link tuple' USING ERRCODE='23514'; END IF;
 SELECT material_id INTO STRICT source_material FROM evidence WHERE (project_id,id)=(NEW.project_id,NEW.evidence_id);
 SELECT a.material_id,o.artifact_id,o.artifact_version INTO STRICT output_material,output_artifact,output_version FROM execution_output_members o JOIN artifacts a
   ON (a.project_id,a.id)=(o.project_id,o.artifact_id)
   WHERE (o.project_id,o.execution_id,o.role,o.ordinal)=(NEW.project_id,NEW.execution_id,NEW.output_role,NEW.output_ordinal);
 SELECT artifact_id,artifact_version INTO observed_artifact,observed_version FROM graph_node_versions
   WHERE (project_id,node_id,version)=(NEW.project_id,NEW.observation_id,NEW.observation_version);
 IF source_material IS DISTINCT FROM output_material OR (output_artifact,output_version) IS DISTINCT FROM (observed_artifact,observed_version) OR NOT EXISTS (
   SELECT 1 FROM artifacts WHERE (project_id,id,material_id)=(NEW.project_id,observed_artifact,source_material)
 ) THEN RAISE EXCEPTION 'output evidence source does not match cited artifact and observation' USING ERRCODE='23514'; END IF;
 IF NEW.byte_start IS NOT NULL THEN
  SELECT byte_length INTO STRICT n FROM execution_output_members
   WHERE (project_id,execution_id,role,ordinal)=(NEW.project_id,NEW.execution_id,NEW.output_role,NEW.output_ordinal);
  IF NEW.byte_end>n THEN RAISE EXCEPTION 'output evidence range exceeds byte length' USING ERRCODE='23514'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER validate_research_output_range BEFORE INSERT ON research_output_evidence
 FOR EACH ROW EXECUTE FUNCTION aegis_validate_research_output_range();
CREATE UNIQUE INDEX research_output_evidence_idempotency ON research_output_evidence
 (project_id,execution_id,output_role,output_ordinal,link_id,coalesce(byte_start,-1),coalesce(byte_end,-1));

-- Fixture lineage is an engineering attestation. Human review is kept in the
-- existing finding_reviews/goal_acceptances tables and is never synthesized here.
CREATE TABLE execution_fixture_attestations (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL, execution_id bigint NOT NULL, fixture_sha256 text NOT NULL CHECK(fixture_sha256 ~ '^[0-9a-f]{64}$'),
 adapter text NOT NULL, adapter_version text NOT NULL, manifest jsonb NOT NULL,
 attested_by text NOT NULL, attested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(project_id,id),
 FOREIGN KEY(project_id,execution_id) REFERENCES executions(project_id,id),
 FOREIGN KEY(project_id,attested_by) REFERENCES project_member_epochs(project_id,actor)
);

CREATE TABLE research_execution_retests (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL, finding_id bigint NOT NULL,
 affected_execution_id bigint NOT NULL, retest_execution_id bigint NOT NULL,
 affected_artifact_id bigint NOT NULL, affected_artifact_version bigint NOT NULL,
 retested_artifact_id bigint NOT NULL, retested_artifact_version bigint NOT NULL,
 protocol_artifact_id bigint NOT NULL, protocol_artifact_version bigint NOT NULL,
 condition text NOT NULL CHECK(length(btrim(condition)) BETWEEN 1 AND 2000),
 verdict text NOT NULL CHECK(verdict IN ('conforms','does_not_conform','undetermined')),
 rationale text NOT NULL CHECK(length(btrim(rationale)) BETWEEN 1 AND 4000),
 actor text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(project_id,id),
 FOREIGN KEY(project_id,finding_id) REFERENCES findings(project_id,id),
 FOREIGN KEY(project_id,affected_execution_id) REFERENCES executions(project_id,id),
 FOREIGN KEY(project_id,retest_execution_id) REFERENCES executions(project_id,id),
 FOREIGN KEY(project_id,affected_artifact_id,affected_artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version),
 FOREIGN KEY(project_id,retested_artifact_id,retested_artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version),
 FOREIGN KEY(project_id,protocol_artifact_id,protocol_artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version),
 FOREIGN KEY(project_id,actor) REFERENCES project_member_epochs(project_id,actor),
 CHECK(affected_execution_id<>retest_execution_id)
);
CREATE FUNCTION aegis_validate_execution_retest() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE affected_ok boolean; retested_ok boolean; original_protocol_ok boolean; retest_protocol_ok boolean; inputs_match boolean;
 old_state text; new_state text; old_finished timestamptz; new_finished timestamptz;
 old_os text; new_os text; old_arch text; new_arch text; old_cpu integer; new_cpu integer; old_slots integer; new_slots integer; old_conditions jsonb; new_conditions jsonb;
 old_request boolean; new_request boolean; old_output boolean; new_output boolean;
BEGIN
 SELECT x.state,x.finished_at,e.runtime_os,e.arch,e.cpu_count,e.slots,e.conditions
 INTO STRICT old_state,old_finished,old_os,old_arch,old_cpu,old_slots,old_conditions
 FROM executions x JOIN execution_environments e ON e.id=x.environment_id
 WHERE (x.project_id,x.id)=(NEW.project_id,NEW.affected_execution_id);
 SELECT x.state,x.finished_at,e.runtime_os,e.arch,e.cpu_count,e.slots,e.conditions
 INTO STRICT new_state,new_finished,new_os,new_arch,new_cpu,new_slots,new_conditions
 FROM executions x JOIN execution_environments e ON e.id=x.environment_id
 WHERE (x.project_id,x.id)=(NEW.project_id,NEW.retest_execution_id);
 SELECT EXISTS(SELECT 1 FROM r1_execution_requests WHERE (project_id,execution_id)=(NEW.project_id,NEW.affected_execution_id)) INTO old_request;
 SELECT EXISTS(SELECT 1 FROM r1_execution_requests WHERE (project_id,execution_id)=(NEW.project_id,NEW.retest_execution_id)) INTO new_request;
 SELECT EXISTS(SELECT 1 FROM execution_output_members WHERE project_id=NEW.project_id AND execution_id=NEW.affected_execution_id AND role IN ('stdout','stderr') AND byte_length>0) INTO old_output;
 SELECT EXISTS(SELECT 1 FROM execution_output_members WHERE project_id=NEW.project_id AND execution_id=NEW.retest_execution_id AND role IN ('stdout','stderr') AND byte_length>0) INTO new_output;
 IF NOT old_request OR NOT new_request OR old_finished IS NULL OR new_finished IS NULL
    OR old_state NOT IN ('succeeded','failed') OR new_state NOT IN ('succeeded','failed')
    OR (NEW.verdict='conforms' AND new_state<>'succeeded')
    OR NOT old_output OR NOT new_output THEN
  RAISE EXCEPTION 'retest requires completed R1 executions with nonempty raw output; conforms requires succeeded runs' USING ERRCODE='23514';
 END IF;
 IF (old_os,old_arch,old_cpu,old_slots,old_conditions) IS DISTINCT FROM (new_os,new_arch,new_cpu,new_slots,new_conditions) THEN
  RAISE EXCEPTION 'retest execution environments differ in operating system, architecture, capacity, or conditions' USING ERRCODE='23514';
 END IF;
 SELECT count(*)=1 FROM execution_input_members WHERE project_id=NEW.project_id AND execution_id=NEW.affected_execution_id AND role='program' AND (artifact_id,artifact_version)=(NEW.affected_artifact_id,NEW.affected_artifact_version) INTO affected_ok;
 SELECT count(*)=1 FROM execution_input_members WHERE project_id=NEW.project_id AND execution_id=NEW.retest_execution_id AND role='program' AND (artifact_id,artifact_version)=(NEW.retested_artifact_id,NEW.retested_artifact_version) INTO retested_ok;
 SELECT EXISTS(SELECT 1 FROM execution_input_members WHERE (project_id,execution_id,role,artifact_id,artifact_version)=(NEW.project_id,NEW.affected_execution_id,'protocol',NEW.protocol_artifact_id,NEW.protocol_artifact_version)) INTO original_protocol_ok;
 SELECT EXISTS(SELECT 1 FROM execution_input_members WHERE (project_id,execution_id,role,artifact_id,artifact_version)=(NEW.project_id,NEW.retest_execution_id,'protocol',NEW.protocol_artifact_id,NEW.protocol_artifact_version)) INTO retest_protocol_ok;
 SELECT NOT EXISTS (
   SELECT 1 FROM execution_input_members o WHERE o.project_id=NEW.project_id AND o.execution_id=NEW.affected_execution_id AND o.role<>'program'
    AND NOT EXISTS(SELECT 1 FROM execution_input_members r WHERE (r.project_id,r.execution_id,r.role,r.ordinal,r.artifact_id,r.artifact_version)=(o.project_id,NEW.retest_execution_id,o.role,o.ordinal,o.artifact_id,o.artifact_version))
   UNION ALL
   SELECT 1 FROM execution_input_members r WHERE r.project_id=NEW.project_id AND r.execution_id=NEW.retest_execution_id AND r.role<>'program'
    AND NOT EXISTS(SELECT 1 FROM execution_input_members o WHERE (o.project_id,o.execution_id,o.role,o.ordinal,o.artifact_id,o.artifact_version)=(r.project_id,NEW.affected_execution_id,r.role,r.ordinal,r.artifact_id,r.artifact_version))
 ) INTO inputs_match;
 IF NOT affected_ok OR NOT retested_ok OR NOT original_protocol_ok OR NOT retest_protocol_ok OR NOT inputs_match THEN
  RAISE EXCEPTION 'retest must bind matching fixed inputs, program versions, and identical protocol input in both executions' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER validate_execution_retest BEFORE INSERT ON research_execution_retests
 FOR EACH ROW EXECUTE FUNCTION aegis_validate_execution_retest();

CREATE FUNCTION aegis_r1_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'immutable R1 provenance in %',TG_TABLE_NAME USING ERRCODE='23514'; END $$;
CREATE TRIGGER retain_execution_input_member BEFORE UPDATE OR DELETE ON execution_input_members FOR EACH ROW EXECUTE FUNCTION aegis_r1_immutable();
CREATE TRIGGER retain_execution_output_member BEFORE UPDATE OR DELETE ON execution_output_members FOR EACH ROW EXECUTE FUNCTION aegis_r1_immutable();
CREATE TRIGGER retain_research_output_evidence BEFORE UPDATE OR DELETE ON research_output_evidence FOR EACH ROW EXECUTE FUNCTION aegis_r1_immutable();
CREATE TRIGGER retain_execution_fixture_attestation BEFORE UPDATE OR DELETE ON execution_fixture_attestations FOR EACH ROW EXECUTE FUNCTION aegis_r1_immutable();
CREATE TRIGGER retain_execution_retest BEFORE UPDATE OR DELETE ON research_execution_retests FOR EACH ROW EXECUTE FUNCTION aegis_r1_immutable();

ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=9;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=9);
