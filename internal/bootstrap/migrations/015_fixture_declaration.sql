-- Bind a fixture authorization to the tool's declaration, not only to the
-- program bytes. Changing protocol, adapter, output mode or accepted input roles
-- is a different capability even when the executable digest is unchanged.
--
-- Existing rows keep NULL. A NULL declaration is a historic program-only
-- binding: it stays readable, records its original meaning, and cannot authorise
-- a new execution, so an operator must re-issue the grant.
ALTER TABLE r1_fixture_grants ADD COLUMN declaration_digest text
    CHECK (declaration_digest IS NULL OR declaration_digest ~ '^[0-9a-f]{64}$');
ALTER TABLE r1_execution_requests ADD COLUMN declaration_digest text
    CHECK (declaration_digest IS NULL OR declaration_digest ~ '^[0-9a-f]{64}$');

ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=15;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=15);
