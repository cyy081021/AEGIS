-- A correction is a first-class ledger event: the same observation, judged
-- wrongly the first time. Drop whatever check constraint currently restricts the
-- kind column, then state the full set including the new event.
DO $$
DECLARE con record;
BEGIN
    FOR con IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'r1_question_events'::regclass AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%raised%'
    LOOP
        EXECUTE format('ALTER TABLE r1_question_events DROP CONSTRAINT %I', con.conname);
    END LOOP;
END $$;
ALTER TABLE r1_question_events ADD CONSTRAINT r1_question_events_kind_check
    CHECK (kind IN ('raised', 'checked', 'answered', 'refuted', 'unanswerable', 'unresolved', 'reopened', 'corrected'));

ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=18;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=18);
