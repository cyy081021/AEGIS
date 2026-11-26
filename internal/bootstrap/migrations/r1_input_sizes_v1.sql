-- Fixed lengths are captured before Execution admission, when the workflow
-- binds its exact versions. Receipts remain readable during Blob Store stalls.
LOCK TABLE r1_workflow_inputs IN SHARE ROW EXCLUSIVE MODE;
CREATE TABLE r1_workflow_input_sizes (
    project_id bigint NOT NULL,
    run_id bigint NOT NULL,
    ordinal integer NOT NULL,
    byte_length bigint NOT NULL CHECK (byte_length >= 0),
    PRIMARY KEY (project_id, run_id, ordinal),
    FOREIGN KEY (project_id, run_id, ordinal) REFERENCES r1_workflow_inputs(project_id, run_id, ordinal)
);

CREATE FUNCTION aegis_capture_r1_input_size() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE size_bytes bigint;
BEGIN
    SELECT coalesce(b.byte_length,octet_length(v.content)) INTO STRICT size_bytes
    FROM artifact_versions v LEFT JOIN artifact_blob_versions b USING (project_id,artifact_id,version)
    WHERE (v.project_id,v.artifact_id,v.version)=(NEW.project_id,NEW.artifact_id,NEW.artifact_version);
    INSERT INTO r1_workflow_input_sizes VALUES (NEW.project_id,NEW.run_id,NEW.ordinal,size_bytes);
    RETURN NEW;
END $$;

-- Backfill only exact existing source bindings. Nothing is inferred about
-- executions, unrecorded sources, user roles or historical model calls.
INSERT INTO r1_workflow_input_sizes (project_id,run_id,ordinal,byte_length)
SELECT i.project_id,i.run_id,i.ordinal,coalesce(b.byte_length,octet_length(v.content))
FROM r1_workflow_inputs i JOIN artifact_versions v
  ON (v.project_id,v.artifact_id,v.version)=(i.project_id,i.artifact_id,i.artifact_version)
LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version);
CREATE TRIGGER capture_r1_input_size AFTER INSERT ON r1_workflow_inputs
FOR EACH ROW EXECUTE FUNCTION aegis_capture_r1_input_size();
CREATE TRIGGER retain_r1_input_size BEFORE UPDATE OR DELETE ON r1_workflow_input_sizes
FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
