-- Signed-reference Invocation metadata uses the existing immutable snapshots and ledger.
-- This version boundary stops v12 binaries before they begin recovery or open the listener.
ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=13;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=13);
