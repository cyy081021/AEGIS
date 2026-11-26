-- Additive deployment fence: the old service rejects base 9 before serving.
ALTER TABLE workflow_definition_versions DROP CONSTRAINT workflow_definition_versions_contract_version_check;
ALTER TABLE workflow_definition_versions ADD CHECK (contract_version IN (1,2));
ALTER TABLE workflow_runs ALTER COLUMN material_id DROP NOT NULL, ALTER COLUMN material_sha256 DROP NOT NULL;
ALTER TABLE workflow_runs ADD CHECK ((material_id IS NULL) = (material_sha256 IS NULL));

-- The declared cardinality and unique consecutive ordinals seal the set at commit.
CREATE TABLE r1_workflow_input_sets (
 project_id bigint NOT NULL, run_id bigint NOT NULL, input_count integer NOT NULL CHECK(input_count BETWEEN 1 AND 16),
 PRIMARY KEY(project_id,run_id), UNIQUE(project_id,run_id,input_count),
 FOREIGN KEY(project_id,run_id) REFERENCES workflow_runs(project_id,id)
);
CREATE TRIGGER retain_r1_workflow_input_set BEFORE UPDATE OR DELETE ON r1_workflow_input_sets FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TABLE r1_workflow_inputs (
 input_count integer NOT NULL CHECK(ordinal < input_count),
 FOREIGN KEY(project_id,run_id,input_count) REFERENCES r1_workflow_input_sets(project_id,run_id,input_count),
 project_id bigint NOT NULL, run_id bigint NOT NULL, ordinal integer NOT NULL CHECK(ordinal BETWEEN 0 AND 15),
 role text NOT NULL, artifact_id bigint NOT NULL, artifact_version bigint NOT NULL, sha256 text NOT NULL CHECK(sha256 ~ '^[0-9a-f]{64}$'),
 PRIMARY KEY(project_id,run_id,ordinal), UNIQUE(project_id,run_id,role),
 FOREIGN KEY(project_id,run_id) REFERENCES workflow_runs(project_id,id),
 FOREIGN KEY(project_id,artifact_id,artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version)
);
CREATE TABLE r1_fixture_grants (
 project_id bigint NOT NULL, actor text NOT NULL, tool text NOT NULL, member_generation bigint NOT NULL,
 generation bigint NOT NULL CHECK(generation>0), enabled boolean NOT NULL, deployment_digest text NOT NULL,
 PRIMARY KEY(project_id,actor,tool), FOREIGN KEY(project_id,actor) REFERENCES project_member_epochs(project_id,actor)
);
CREATE TABLE r1_execution_requests (
 project_id bigint NOT NULL, execution_id bigint NOT NULL, run_id bigint NOT NULL,
 tool text NOT NULL, deployment_digest text NOT NULL, tool_generation bigint NOT NULL, member_generation bigint NOT NULL,
 PRIMARY KEY(project_id,execution_id), FOREIGN KEY(project_id,execution_id) REFERENCES executions(project_id,id),
 FOREIGN KEY(project_id,run_id) REFERENCES workflow_runs(project_id,id)
);
CREATE TRIGGER retain_r1_workflow_inputs BEFORE UPDATE OR DELETE ON r1_workflow_inputs FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_r1_execution_requests BEFORE UPDATE OR DELETE ON r1_execution_requests FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();

CREATE TABLE r1_fixture_grant_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, project_id bigint NOT NULL, grantee text NOT NULL,
 tool text NOT NULL, generation bigint NOT NULL, enabled boolean NOT NULL, changed_by text NOT NULL,
 member_generation bigint NOT NULL, deployment_digest text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(project_id,grantee) REFERENCES project_member_epochs(project_id,actor)
);
CREATE TRIGGER retain_fixture_grant_event BEFORE UPDATE OR DELETE ON r1_fixture_grant_events FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();

-- Raw captures depend on declared run inputs. A decoded result can also cite the
-- raw capture within this execution. Only the parsed <- stdout edge is valid.
CREATE TABLE r1_output_derivations (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL, execution_id bigint NOT NULL, output_role text NOT NULL, output_ordinal integer NOT NULL,
 recipe text NOT NULL, input_role text, input_ordinal integer, raw_role text, raw_ordinal integer,
 CHECK ((input_role IS NULL) = (input_ordinal IS NULL)),
 CHECK ((raw_role IS NULL) = (raw_ordinal IS NULL)),
 CHECK ((input_role IS NULL) <> (raw_role IS NULL)),
 CHECK (raw_role IS NULL OR (output_role='parsed' AND raw_role='stdout')),
 FOREIGN KEY(project_id,execution_id,output_role,output_ordinal) REFERENCES execution_output_members(project_id,execution_id,role,ordinal),
 FOREIGN KEY(project_id,execution_id,input_role,input_ordinal) REFERENCES execution_input_members(project_id,execution_id,role,ordinal),
 FOREIGN KEY(project_id,execution_id,raw_role,raw_ordinal) REFERENCES execution_output_members(project_id,execution_id,role,ordinal)
);
CREATE UNIQUE INDEX r1_derived_input ON r1_output_derivations(project_id,execution_id,output_role,output_ordinal,input_role,input_ordinal) WHERE input_role IS NOT NULL;
CREATE UNIQUE INDEX r1_derived_raw ON r1_output_derivations(project_id,execution_id,output_role,output_ordinal,raw_role,raw_ordinal) WHERE raw_role IS NOT NULL;
CREATE TRIGGER retain_r1_output_derivation BEFORE UPDATE OR DELETE ON r1_output_derivations FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
