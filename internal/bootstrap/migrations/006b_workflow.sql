CREATE UNIQUE INDEX finding_reviews_project_id_uq ON finding_reviews(project_id,id);
CREATE TABLE workflow_definitions (
  project_id bigint NOT NULL REFERENCES projects(id), id bigint GENERATED ALWAYS AS IDENTITY,
  key text NOT NULL, revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
  active boolean NOT NULL DEFAULT true, created_by text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY(project_id,id), UNIQUE(project_id,key), UNIQUE(project_id,id,key)
);
CREATE TABLE workflow_definition_versions (
  project_id bigint NOT NULL, definition_id bigint NOT NULL, version bigint NOT NULL CHECK(version>0),
  contract_version integer NOT NULL CHECK(contract_version=1), key text NOT NULL,
  steps jsonb NOT NULL, digest text NOT NULL CHECK(digest ~ '^[a-f0-9]{64}$'),
  created_by text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY(project_id,definition_id,version),
  FOREIGN KEY(project_id,definition_id,key) REFERENCES workflow_definitions(project_id,id,key)
);
CREATE TABLE workflow_definition_requests (
  project_id bigint NOT NULL, actor text NOT NULL, request_key text NOT NULL,
  fingerprint text NOT NULL CHECK(fingerprint ~ '^[a-f0-9]{64}$'), owner_generation bigint NOT NULL CHECK(owner_generation>0), definition_id bigint NOT NULL, version bigint NOT NULL,
  revision bigint NOT NULL, digest text NOT NULL CHECK(digest ~ '^[a-f0-9]{64}$'),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(project_id,actor,request_key),
  FOREIGN KEY(project_id,definition_id,version) REFERENCES workflow_definition_versions(project_id,definition_id,version)
);
CREATE TABLE workflow_runs (
  project_id bigint NOT NULL REFERENCES projects(id), id bigint GENERATED ALWAYS AS IDENTITY,
  definition_id bigint NOT NULL, definition_version bigint NOT NULL, actor text NOT NULL, actor_generation bigint NOT NULL CHECK(actor_generation>0),
  request_key text NOT NULL, fingerprint text NOT NULL CHECK(fingerprint ~ '^[a-f0-9]{64}$'), material_id bigint NOT NULL,
  material_sha256 text NOT NULL CHECK(material_sha256 ~ '^[a-f0-9]{64}$'), state text NOT NULL CHECK(state IN ('queued','running','waiting_review','blocked','cancelling','cancelled','failed','succeeded')),
  revision bigint NOT NULL DEFAULT 1 CHECK(revision>0), block_reason text, supersedes bigint,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(), updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY(project_id,id), UNIQUE(project_id,actor,request_key), UNIQUE(project_id,id,definition_id,definition_version),
  FOREIGN KEY(project_id,definition_id,definition_version) REFERENCES workflow_definition_versions(project_id,definition_id,version),
  FOREIGN KEY(project_id,material_id) REFERENCES materials(project_id,id),
  FOREIGN KEY(project_id,supersedes) REFERENCES workflow_runs(project_id,id)
);
CREATE TABLE workflow_steps (
  project_id bigint NOT NULL, run_id bigint NOT NULL, definition_id bigint NOT NULL, definition_version bigint NOT NULL,
  step_key text NOT NULL, kind text NOT NULL, needs jsonb NOT NULL, outputs jsonb NOT NULL,
  state text NOT NULL CHECK(state IN ('pending','ready','running','waiting_review','succeeded','blocked','failed','cancelled')),
  revision bigint NOT NULL DEFAULT 1 CHECK(revision>0), generation bigint NOT NULL DEFAULT 1 CHECK(generation>0),
  current_attempt bigint NOT NULL DEFAULT 0 CHECK(current_attempt>=0), block_reason text, lease_until timestamptz,
  PRIMARY KEY(project_id,run_id,step_key),
  FOREIGN KEY(project_id,run_id,definition_id,definition_version) REFERENCES workflow_runs(project_id,id,definition_id,definition_version)
);
CREATE TABLE workflow_step_attempts (
  project_id bigint NOT NULL, run_id bigint NOT NULL, step_key text NOT NULL, attempt bigint NOT NULL CHECK(attempt>0),
  state text NOT NULL CHECK(state IN ('running','succeeded','failed','blocked','cancelled','outcome_unknown')),
  actor text NOT NULL, actor_generation bigint NOT NULL, step_generation bigint NOT NULL,
  job_id bigint, job_attempt bigint, error_code text, started_at timestamptz NOT NULL DEFAULT clock_timestamp(), finished_at timestamptz,
  PRIMARY KEY(project_id,run_id,step_key,attempt),
  FOREIGN KEY(project_id,run_id,step_key) REFERENCES workflow_steps(project_id,run_id,step_key),
  FOREIGN KEY(project_id,job_id) REFERENCES jobs(project_id,id),
  CHECK(job_attempt IS NULL OR job_id IS NOT NULL)
);
CREATE UNIQUE INDEX workflow_step_job_attempt_binding ON workflow_step_attempts(project_id,job_id,job_attempt) WHERE job_id IS NOT NULL AND job_attempt IS NOT NULL;
CREATE TABLE workflow_checkpoints (
  project_id bigint NOT NULL, run_id bigint NOT NULL, step_key text NOT NULL, attempt bigint NOT NULL,
  schema_version integer NOT NULL CHECK(schema_version=1), input_digest text NOT NULL CHECK(input_digest ~ '^[a-f0-9]{64}$'),
  output_digest text NOT NULL CHECK(output_digest ~ '^[a-f0-9]{64}$'), outputs jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY(project_id,run_id,step_key,attempt),
  FOREIGN KEY(project_id,run_id,step_key,attempt) REFERENCES workflow_step_attempts(project_id,run_id,step_key,attempt)
);
CREATE TABLE workflow_gate_decisions (
  project_id bigint NOT NULL, run_id bigint NOT NULL, step_key text NOT NULL, id bigint GENERATED ALWAYS AS IDENTITY,
  request_key text NOT NULL, actor text NOT NULL, actor_generation bigint NOT NULL, decision text NOT NULL CHECK(decision IN ('accept','return')),
  rationale text NOT NULL, review_id bigint, expected_revision bigint NOT NULL, resulting_revision bigint NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(project_id,id),
  UNIQUE(project_id,run_id,step_key,request_key),
  FOREIGN KEY(project_id,run_id,step_key) REFERENCES workflow_steps(project_id,run_id,step_key),
  FOREIGN KEY(project_id,review_id) REFERENCES finding_reviews(project_id,id)
);
CREATE TABLE workflow_operations (
 project_id bigint NOT NULL, run_id bigint NOT NULL, request_key text NOT NULL, fingerprint text NOT NULL,
 response jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(project_id,run_id,request_key), FOREIGN KEY(project_id,run_id) REFERENCES workflow_runs(project_id,id)
);
CREATE INDEX workflow_runs_page ON workflow_runs(project_id,id);
CREATE INDEX workflow_steps_page ON workflow_steps(project_id,run_id,step_key);
CREATE INDEX workflow_attempts_page ON workflow_step_attempts(project_id,run_id,step_key,attempt);
CREATE FUNCTION aegis_workflow_attempt_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'workflow attempts are retained' USING ERRCODE='23514'; END IF;
 IF OLD.state <> 'running' THEN RAISE EXCEPTION 'terminal workflow attempt is immutable' USING ERRCODE='23514'; END IF;
 IF (NEW.project_id,NEW.run_id,NEW.step_key,NEW.attempt,NEW.actor,NEW.actor_generation,NEW.step_generation,NEW.started_at)
    IS DISTINCT FROM (OLD.project_id,OLD.run_id,OLD.step_key,OLD.attempt,OLD.actor,OLD.actor_generation,OLD.step_generation,OLD.started_at)
 THEN RAISE EXCEPTION 'workflow attempt identity is immutable' USING ERRCODE='23514'; END IF;
 IF OLD.job_id IS NOT NULL AND NEW.job_id IS DISTINCT FROM OLD.job_id THEN RAISE EXCEPTION 'workflow job binding is immutable' USING ERRCODE='23514'; END IF;
 IF OLD.job_attempt IS NOT NULL AND NEW.job_attempt IS DISTINCT FROM OLD.job_attempt THEN RAISE EXCEPTION 'workflow job attempt is immutable' USING ERRCODE='23514'; END IF;
 IF NEW.state NOT IN ('running','succeeded','failed','blocked','cancelled','outcome_unknown') THEN RAISE EXCEPTION 'invalid workflow attempt transition' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER retain_workflow_step_attempt BEFORE UPDATE OR DELETE ON workflow_step_attempts FOR EACH ROW EXECUTE FUNCTION aegis_workflow_attempt_guard();
CREATE TRIGGER retain_workflow_definition_version BEFORE UPDATE OR DELETE ON workflow_definition_versions FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_workflow_checkpoint BEFORE UPDATE OR DELETE ON workflow_checkpoints FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_workflow_gate_decision BEFORE UPDATE OR DELETE ON workflow_gate_decisions FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();

ALTER TABLE jobs ADD COLUMN managed_run_id bigint;
ALTER TABLE jobs ADD COLUMN managed_step_key text;
ALTER TABLE jobs ADD COLUMN managed_actor text;
ALTER TABLE jobs ADD COLUMN managed_actor_generation bigint;
ALTER TABLE jobs ADD COLUMN managed_generation bigint;
ALTER TABLE jobs ADD CONSTRAINT jobs_managed_binding_fk FOREIGN KEY(project_id,managed_run_id,managed_step_key) REFERENCES workflow_steps(project_id,run_id,step_key);
ALTER TABLE jobs ADD CONSTRAINT jobs_managed_binding_shape CHECK ((managed_run_id IS NULL AND managed_step_key IS NULL AND managed_actor IS NULL AND managed_actor_generation IS NULL AND managed_generation IS NULL) OR (managed_run_id IS NOT NULL AND managed_step_key IS NOT NULL AND managed_actor IS NOT NULL AND managed_actor_generation IS NOT NULL AND managed_actor_generation>0 AND managed_generation IS NOT NULL AND managed_generation>0));
CREATE UNIQUE INDEX jobs_one_per_managed_step_attempt ON jobs(project_id,managed_run_id,managed_step_key,managed_generation) WHERE managed_run_id IS NOT NULL;
