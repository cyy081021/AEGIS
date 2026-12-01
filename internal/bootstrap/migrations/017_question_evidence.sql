-- A label in a pre-v17 row cannot identify the invocation or the bytes it read.
ALTER TABLE r1_questions ADD COLUMN raised_ref jsonb
    CHECK (raised_ref IS NULL OR jsonb_typeof(raised_ref)='object');
ALTER TABLE r1_question_events ADD COLUMN evidence_ref jsonb
    CHECK (evidence_ref IS NULL OR jsonb_typeof(evidence_ref)='object');

ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=17;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=17);
