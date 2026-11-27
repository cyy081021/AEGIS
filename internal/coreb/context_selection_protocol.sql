-- Preserve exact octets and versioned validation evidence only for the opt-in wire protocol.
ALTER TABLE coreb_invocations
    ADD COLUMN selector_wire_request bytea,
    ADD COLUMN selector_wire_result jsonb,
    ADD CONSTRAINT coreb_selector_wire_request_shape CHECK (
       selector_wire_request IS NULL OR
       (octet_length(selector_wire_request) BETWEEN 1 AND 4194304
        AND wire_request_sha256 IS NOT NULL
        AND encode(sha256(selector_wire_request),'hex')=wire_request_sha256)),
    ADD CONSTRAINT coreb_selector_wire_result_shape CHECK (
       selector_wire_result IS NULL OR
       (selector_wire_request IS NOT NULL AND jsonb_typeof(selector_wire_result)='object'));

CREATE FUNCTION aegis_retain_selector_wire_evidence() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (OLD.selector_wire_request IS NOT NULL AND NEW.selector_wire_request IS DISTINCT FROM OLD.selector_wire_request)
       OR (OLD.selector_wire_result IS NOT NULL AND NEW.selector_wire_result IS DISTINCT FROM OLD.selector_wire_result) THEN
        RAISE EXCEPTION 'selector wire evidence is immutable';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER retain_selector_wire_evidence BEFORE UPDATE OF selector_wire_request,selector_wire_result ON coreb_invocations
FOR EACH ROW EXECUTE FUNCTION aegis_retain_selector_wire_evidence();

ALTER TABLE fixed_context_schema DROP CONSTRAINT fixed_context_schema_version_check;
UPDATE fixed_context_schema SET version=7;
ALTER TABLE fixed_context_schema ADD CONSTRAINT fixed_context_schema_version_check CHECK(version=7);
