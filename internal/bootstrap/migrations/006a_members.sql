CREATE TABLE project_member_epochs (
    project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    actor text NOT NULL,
    generation bigint NOT NULL CHECK (generation > 0),
    present boolean NOT NULL,
    PRIMARY KEY (project_id,actor)
);
INSERT INTO project_member_epochs(project_id,actor,generation,present)
SELECT project_id,actor,1,true FROM members;

CREATE FUNCTION track_member_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE project_member_epochs SET generation=generation+1,present=false
          WHERE project_id=OLD.project_id AND actor=OLD.actor;
        RETURN OLD;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.project_id,NEW.actor) IS DISTINCT FROM (OLD.project_id,OLD.actor) THEN
            RAISE EXCEPTION 'member identity is immutable';
        END IF;
        IF NEW.role=OLD.role THEN RETURN NEW; END IF;
    END IF;
    INSERT INTO project_member_epochs(project_id,actor,generation,present)
        VALUES(NEW.project_id,NEW.actor,1,true)
        ON CONFLICT(project_id,actor) DO UPDATE
        SET generation=project_member_epochs.generation+1,present=true;
    RETURN NEW;
END $$;
CREATE TRIGGER track_member_epoch AFTER INSERT OR UPDATE OR DELETE ON members
    FOR EACH ROW EXECUTE FUNCTION track_member_epoch();
