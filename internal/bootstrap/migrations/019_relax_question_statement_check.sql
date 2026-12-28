-- Relax r1_questions.statement length ceiling so Go (internal/question/proposal.go)
-- is the authoritative validator while PostgreSQL enforces non-empty and defensive upper bound.
ALTER TABLE r1_questions DROP CONSTRAINT IF EXISTS r1_questions_statement_check;
ALTER TABLE r1_questions ADD CONSTRAINT r1_questions_statement_check CHECK (length(statement) >= 1 AND length(statement) <= 4000);

ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=19;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=19);
