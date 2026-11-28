ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=11;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=11);
ALTER TABLE workflow_definition_versions DROP CONSTRAINT workflow_definition_versions_contract_version_check;
ALTER TABLE workflow_definition_versions ADD CONSTRAINT workflow_definition_versions_contract_version_check
  CHECK(contract_version IN (1,2,3));
