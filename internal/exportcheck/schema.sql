CREATE TABLE IF NOT EXISTS export_check_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id bigint NOT NULL REFERENCES projects(id),
    actor text NOT NULL,
    member_generation bigint NOT NULL,
    request_key text NOT NULL,
    plan jsonb NOT NULL CHECK (jsonb_typeof(plan)='object'),
    checkpoint jsonb NOT NULL CHECK (jsonb_typeof(checkpoint)='object'),
    state text NOT NULL CHECK (state IN ('pending_model','awaiting_model','pending_work','awaiting_work','awaiting_workflow','awaiting_execution',
       'cancelling','cancelled','finished','needs_evidence','blocked','budget_exhausted','unknown')),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    deadline timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(project_id,actor,request_key),
    FOREIGN KEY(project_id,actor) REFERENCES project_member_epochs(project_id,actor)
);
CREATE INDEX IF NOT EXISTS export_check_active_idx ON export_check_runs(updated_at,id)
WHERE state IN ('pending_model','awaiting_model','pending_work','awaiting_work','awaiting_workflow','awaiting_execution','cancelling');
