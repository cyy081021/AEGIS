-- The research question ledger.
--
-- A question is a record of curiosity with a provenance and a closing protocol.
-- The event table is append-only: every change names the observation behind it, so
-- "the agent changed its mind" is always traceable to evidence rather than to a
-- later rewrite of the same row.
--
-- Both tables are scoped to a run. A project-scoped ledger would let a later run
-- see questions another run (or another member) raised, and a question seen before
-- it is raised is not an independent discovery. The sequence is scoped to the run
-- for the same reason: two runs must never collide on event numbers.
CREATE TABLE IF NOT EXISTS r1_questions (
    project     bigint NOT NULL REFERENCES projects(id),
    run_id      bigint NOT NULL,
    key         text   NOT NULL CHECK (length(key) BETWEEN 1 AND 128),
    statement   text   NOT NULL CHECK (length(statement) BETWEEN 1 AND 400),
    lenses      jsonb  NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(lenses) = 'array'),
    origin      text   NOT NULL CHECK (origin IN ('agent', 'human', 'script')),
    raised_by   text   NOT NULL CHECK (length(raised_by) BETWEEN 1 AND 128),
    checks      jsonb  NOT NULL CHECK (jsonb_typeof(checks) = 'array'),
    state       text   NOT NULL CHECK (state IN ('open', 'answered', 'refuted', 'unanswerable', 'unresolved')),
    reason      text   NOT NULL DEFAULT '',
    revision    bigint NOT NULL DEFAULT 1 CHECK (revision >= 1),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project, run_id, key)
);

CREATE TABLE IF NOT EXISTS r1_question_events (
    project      bigint NOT NULL,
    run_id       bigint NOT NULL,
    seq          bigint NOT NULL CHECK (seq >= 1),
    kind         text   NOT NULL CHECK (kind IN ('raised', 'checked', 'answered', 'refuted', 'unanswerable', 'unresolved', 'reopened')),
    question_key text   NOT NULL,
    caused_by    text   NOT NULL DEFAULT '',
    check_kind   text   NOT NULL DEFAULT '' CHECK (check_kind IN ('', 'reproduce', 'attribute', 'exclude', 'mechanism', 'replay')),
    outcome      text   NOT NULL DEFAULT '' CHECK (outcome IN ('', 'supports', 'contradicts', 'inconclusive')),
    reason       text   NOT NULL DEFAULT '',
    at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project, run_id, seq),
    FOREIGN KEY (project, run_id, question_key) REFERENCES r1_questions(project, run_id, key)
);

CREATE INDEX IF NOT EXISTS r1_question_events_question_idx
    ON r1_question_events (project, run_id, question_key, seq);

ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=16;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=16);
