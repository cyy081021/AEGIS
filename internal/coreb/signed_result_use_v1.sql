ALTER TABLE coreb_invocations
    ADD COLUMN result_use_contract text,
    ADD CONSTRAINT coreb_result_use_contract_check CHECK (result_use_contract IS NULL OR result_use_contract='signed-result-use@1'),
    DROP CONSTRAINT coreb_invocations_state_check,
    ADD CONSTRAINT coreb_invocations_state_check CHECK (
        state IN ('accepted','running','succeeded','refused','invalid_output','provider_error','timed_out','cancelled','revoked','unknown','input_rejected')
        OR (state='completed' AND result_use_contract IS NOT DISTINCT FROM 'signed-result-use@1'));

CREATE FUNCTION retain_coreb_result_use_contract() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.result_use_contract IS DISTINCT FROM OLD.result_use_contract THEN
        RAISE EXCEPTION 'Invocation result-use contract is fixed at admission';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER retain_coreb_result_use_contract BEFORE UPDATE OF result_use_contract ON coreb_invocations
FOR EACH ROW EXECUTE FUNCTION retain_coreb_result_use_contract();

ALTER TABLE corec2_invocation_outputs
    ADD COLUMN signed_request_sha256 text,
    ADD COLUMN signed_http jsonb,
    ADD COLUMN signed_body_bytes bigint,
    ADD COLUMN signed_captured_at timestamptz,
    DROP CONSTRAINT corec2_invocation_outputs_receipt_check,
    DROP CONSTRAINT corec2_invocation_outputs_reason_check,
    DROP CONSTRAINT corec2_invocation_outputs_check,
    DROP CONSTRAINT corec2_invocation_outputs_check2,
    DROP CONSTRAINT corec2_invocation_outputs_check3,
    DROP CONSTRAINT corec2_invocation_outputs_check4,
    ADD CONSTRAINT corec2_output_storage_size CHECK (
        (storage<>'inline' OR coalesce(signed_body_bytes,bytes_seen)<=65536)
        AND (storage<>'file_sha256' OR coalesce(signed_body_bytes,bytes_seen)>65536)),
    ADD CONSTRAINT corec2_signed_http_shape CHECK (
        CASE WHEN signed_http IS NULL THEN
            signed_request_sha256 IS NULL AND signed_body_bytes IS NULL AND signed_captured_at IS NULL
            AND receipt IN ('complete','receive_limit','transport_incomplete','transport_unknown','input_rejected')
            AND reason IN ('','transport_incomplete','receive_limit','store_unavailable','storage_limit','archive_failed','transport_unknown','input_rejected')
            AND (receipt='complete')=(sha256 IS NOT NULL) AND (storage='unavailable' OR receipt='complete')
        ELSE coalesce(
            jsonb_typeof(signed_http)='object'
            AND signed_request_sha256 ~ '^[0-9a-f]{64}$' AND signed_captured_at IS NOT NULL
            AND (signed_http->>'http_status')::int BETWEEN 100 AND 599
            AND coalesce(signed_http->>'error_class','') IN ('','transport_unknown','provider_input_rejected','cancelled',
                'timed_out','refused','service_error','invalid_output','transport_error')
            AND (signed_http->>'bytes_seen')::bigint=bytes_seen AND bytes_seen<=4194305
            AND (signed_http->>'body_bytes')::bigint BETWEEN 0 AND 4194304
            AND signed_body_bytes=CASE WHEN storage='unavailable' THEN 0 ELSE (signed_http->>'body_bytes')::bigint END
            AND CASE WHEN receipt='http_status_only' THEN
                (signed_http->>'http_status')::int<>200 AND signed_http->>'body_status'='not_read'
                AND bytes_seen=0 AND (signed_http->>'body_bytes')::bigint=0 AND sha256 IS NULL
                AND NOT signed_http ? 'body_sha256' AND storage='unavailable' AND reason='body_not_read'
            ELSE
                receipt IN ('complete','transport_incomplete','receive_limit') AND signed_http->>'body_status'=receipt
                AND bytes_seen=(signed_http->>'body_bytes')::bigint+CASE WHEN receipt='receive_limit' THEN 1 ELSE 0 END
                AND signed_http->>'body_sha256'=encode(sha256,'hex')
                AND reason IN ('','store_unavailable','storage_limit','archive_failed')
            END, false)
        END);

CREATE FUNCTION check_coreb_signed_capture() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE pinned text; wire text;
BEGIN
    SELECT result_use_contract, wire_request_sha256 INTO STRICT pinned, wire
      FROM coreb_invocations WHERE (project_id,id)=(NEW.project_id,NEW.invocation_id);
    IF (pinned IS NULL) IS DISTINCT FROM (NEW.signed_http IS NULL)
        OR (pinned IS NOT NULL AND (wire IS NULL OR wire IS DISTINCT FROM NEW.signed_request_sha256)) THEN
        RAISE EXCEPTION 'signed receipt does not match its fixed Invocation request';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER check_coreb_signed_capture BEFORE INSERT ON corec2_invocation_outputs
FOR EACH ROW EXECUTE FUNCTION check_coreb_signed_capture();

CREATE OR REPLACE VIEW corec2_blob_inventory AS
SELECT b.project_id,b.storage_key,b.byte_length,b.backend,b.sha256,v.sha256 AS version_sha256
FROM artifact_blob_versions b JOIN artifact_versions v USING(project_id,artifact_id,version)
UNION ALL
SELECT project_id,storage_key,coalesce(signed_body_bytes,bytes_seen),'file_sha256',sha256,sha256
FROM corec2_invocation_outputs WHERE storage='file_sha256';

CREATE TABLE coreb_signed_result_publications (
    project_id bigint NOT NULL,
    invocation_id bigint NOT NULL,
    contract_version smallint NOT NULL CHECK (contract_version=1),
    request_sha256 text NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    input_sha256 text NOT NULL CHECK (input_sha256 ~ '^[0-9a-f]{64}$'),
    receipt_sha256 text CHECK (receipt_sha256 ~ '^[0-9a-f]{64}$'),
    result_schema jsonb NOT NULL CHECK (jsonb_typeof(result_schema)='object'),
    validation text NOT NULL CHECK (validation IN ('not_run','valid','invalid')),
    decision text NOT NULL CHECK (decision IN ('published','not_published')),
    reason text NOT NULL CHECK (reason ~ '^[a-z_]{1,64}$'),
    decided_at timestamptz NOT NULL,
    conversation_id bigint,
    message_seq bigint,
    result_sha256 text CHECK (result_sha256 ~ '^[0-9a-f]{64}$'),
    PRIMARY KEY (project_id,invocation_id),
    CONSTRAINT coreb_signed_publication_receipt FOREIGN KEY (project_id,invocation_id)
        REFERENCES corec2_invocation_outputs(project_id,invocation_id),
    CONSTRAINT coreb_signed_publication_result FOREIGN KEY (project_id,conversation_id,message_seq)
        REFERENCES coreb_messages(project_id,conversation_id,seq),
    CHECK ((decision='published' AND validation='valid' AND reason='qualified'
                AND conversation_id IS NOT NULL AND message_seq IS NOT NULL AND result_sha256 IS NOT NULL AND receipt_sha256 IS NOT NULL)
           OR (decision='not_published' AND reason<>'qualified'
                AND conversation_id IS NULL AND message_seq IS NULL AND result_sha256 IS NULL))
);

CREATE FUNCTION retain_coreb_signed_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'signed result publication evidence is immutable'; END $$;
CREATE TRIGGER retain_coreb_signed_publication BEFORE UPDATE OR DELETE ON coreb_signed_result_publications
FOR EACH ROW EXECUTE FUNCTION retain_coreb_signed_publication();

CREATE FUNCTION check_coreb_signed_publication() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    inv coreb_invocations%ROWTYPE;
    receipt corec2_invocation_outputs%ROWTYPE;
    schema_pin jsonb;
    result_digest text;
BEGIN
    SELECT * INTO STRICT inv FROM coreb_invocations WHERE (project_id,id)=(NEW.project_id,NEW.invocation_id);
    SELECT * INTO STRICT receipt FROM corec2_invocation_outputs WHERE (project_id,invocation_id)=(NEW.project_id,NEW.invocation_id);
    SELECT m.contracts->'result_schema_ref' INTO STRICT schema_pin
      FROM coreb_conversations c JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
      WHERE (c.project_id,c.id)=(inv.project_id,inv.conversation_id);
    IF inv.result_use_contract IS DISTINCT FROM 'signed-result-use@1'
        OR inv.input_sha256 IS DISTINCT FROM NEW.input_sha256
        OR inv.wire_request_sha256 IS DISTINCT FROM NEW.request_sha256
        OR receipt.signed_request_sha256 IS DISTINCT FROM NEW.request_sha256
        OR encode(receipt.sha256,'hex') IS DISTINCT FROM NEW.receipt_sha256
        OR schema_pin IS DISTINCT FROM NEW.result_schema
        OR NEW.decided_at<receipt.signed_captured_at THEN
        RAISE EXCEPTION 'signed publication identity does not match the Invocation and receipt';
    END IF;
    IF NEW.decision='published' OR inv.state='completed' THEN
        IF NEW.validation<>'valid' OR receipt.receipt<>'complete' OR receipt.storage='unavailable'
            OR receipt.signed_http->>'http_status' IS DISTINCT FROM '200' THEN
            RAISE EXCEPTION 'signed publication lifecycle requires a complete, valid HTTP response';
        END IF;
    END IF;
    IF NEW.decision='published' THEN
        SELECT encode(sha256(convert_to(content,'UTF8')),'hex') INTO result_digest FROM coreb_messages
          WHERE (project_id,conversation_id,seq,role)=(inv.project_id,inv.conversation_id,inv.user_seq+1,'assistant');
        IF inv.state<>'succeeded' OR NEW.conversation_id<>inv.conversation_id OR NEW.message_seq<>inv.user_seq+1
            OR result_digest IS DISTINCT FROM NEW.result_sha256 THEN
            RAISE EXCEPTION 'signed publication does not match its formal assistant result';
        END IF;
    ELSIF inv.state IN ('accepted','running','succeeded') OR EXISTS (
        SELECT FROM coreb_messages WHERE (project_id,conversation_id,seq,role)=(inv.project_id,inv.conversation_id,inv.user_seq+1,'assistant')) THEN
        RAISE EXCEPTION 'unpublished signed result cannot have a formal assistant result';
    END IF;
    RETURN NEW;
END $$;
CREATE CONSTRAINT TRIGGER check_coreb_signed_publication AFTER INSERT ON coreb_signed_result_publications
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_coreb_signed_publication();

CREATE FUNCTION check_coreb_signed_terminal() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE expected text;
BEGIN
    expected := CASE WHEN NEW.state='succeeded' THEN 'published' ELSE 'not_published' END;
    IF NOT EXISTS (SELECT FROM coreb_signed_result_publications
        WHERE (project_id,invocation_id,decision)=(NEW.project_id,NEW.id,expected)) THEN
        RAISE EXCEPTION 'signed terminal state requires matching publication evidence';
    END IF;
    RETURN NEW;
END $$;
CREATE CONSTRAINT TRIGGER check_coreb_signed_terminal AFTER INSERT OR UPDATE OF state ON coreb_invocations
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
WHEN (NEW.result_use_contract IS NOT NULL AND NEW.state IN ('succeeded','completed'))
EXECUTE FUNCTION check_coreb_signed_terminal();
