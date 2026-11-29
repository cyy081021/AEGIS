-- The Core-B extension installs its tables in the same InitWith transaction.
-- Reject old v13 binaries before they start recovery.
ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=14;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=14);
