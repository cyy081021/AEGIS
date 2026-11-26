ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=6;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=6);
