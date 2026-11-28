
ALTER TABLE workflow_definition_versions DROP CONSTRAINT workflow_definition_versions_contract_version_check;
ALTER TABLE workflow_definition_versions ADD CONSTRAINT workflow_definition_versions_contract_version_check
  CHECK(contract_version IN (1,2,3,4));
ALTER TABLE workflow_steps DROP CONSTRAINT workflow_steps_state_check;
ALTER TABLE workflow_steps ADD CONSTRAINT workflow_steps_state_check
  CHECK(state IN ('pending','ready','running','waiting_review','succeeded','blocked','failed','cancelled','skipped'));

CREATE TABLE workflow_typed_inputs (
    project_id bigint NOT NULL,
    run_id bigint NOT NULL,
    bindings jsonb NOT NULL CHECK(jsonb_typeof(bindings)='object'),
    PRIMARY KEY(project_id,run_id),
    FOREIGN KEY(project_id,run_id) REFERENCES workflow_runs(project_id,id)
);

CREATE TABLE workflow_choice_decisions (
    project_id bigint NOT NULL,
    run_id bigint NOT NULL,
    choice_key text NOT NULL,
    case_key text NOT NULL,
    predicate_step text NOT NULL,
    predicate_attempt bigint NOT NULL,
    predicate_port text NOT NULL,
    predicate_value jsonb NOT NULL CHECK(jsonb_typeof(predicate_value)='boolean'),
    PRIMARY KEY(project_id,run_id,choice_key),
    FOREIGN KEY(project_id,run_id,predicate_step,predicate_attempt)
      REFERENCES workflow_checkpoints(project_id,run_id,step_key,attempt)
);

CREATE TRIGGER retain_workflow_typed_input BEFORE UPDATE OR DELETE ON workflow_typed_inputs
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_workflow_choice_decision BEFORE UPDATE OR DELETE ON workflow_choice_decisions
    FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();

ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=12;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=12);
