CREATE TABLE skill_trust_keys (
 project_id BIGINT NOT NULL REFERENCES projects(id), key_id TEXT NOT NULL,
 public_key BYTEA NOT NULL CHECK(octet_length(public_key)=32),
 state TEXT NOT NULL CHECK(state IN ('active','retired','revoked')),
 expires_at TIMESTAMPTZ, created_by TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 changed_by TEXT, changed_at TIMESTAMPTZ NOT NULL DEFAULT now(), revision BIGINT NOT NULL DEFAULT 1 CHECK(revision>0),
 PRIMARY KEY(project_id,key_id),
 FOREIGN KEY(project_id,created_by) REFERENCES project_member_epochs(project_id,actor),
 FOREIGN KEY(project_id,changed_by) REFERENCES project_member_epochs(project_id,actor)
);
CREATE TABLE skill_releases (
 id BIGSERIAL PRIMARY KEY, project_id BIGINT NOT NULL REFERENCES projects(id), logical_id TEXT NOT NULL,
 version TEXT NOT NULL, media_type TEXT NOT NULL CHECK(media_type IN ('text/markdown','application/vnd.aegis.skill+json')),
 artifact_id BIGINT NOT NULL, artifact_version BIGINT NOT NULL, sha256 BYTEA NOT NULL CHECK(octet_length(sha256)=32),
 byte_length BIGINT NOT NULL CHECK(byte_length BETWEEN 0 AND 1048576), key_id TEXT NOT NULL,
 signature BYTEA NOT NULL CHECK(octet_length(signature)=64), imported_by TEXT NOT NULL,
 imported_at TIMESTAMPTZ NOT NULL DEFAULT now(), state TEXT NOT NULL DEFAULT 'active' CHECK(state IN ('active','withdrawn')),
 revision BIGINT NOT NULL DEFAULT 1 CHECK(revision>0),
 UNIQUE(project_id,logical_id,version), UNIQUE(project_id,id),
 FOREIGN KEY(project_id,artifact_id,artifact_version) REFERENCES artifact_versions(project_id,artifact_id,version),
 FOREIGN KEY(project_id,key_id) REFERENCES skill_trust_keys(project_id,key_id),
 FOREIGN KEY(project_id,imported_by) REFERENCES project_member_epochs(project_id,actor)
);
CREATE TABLE skill_release_events (
 id BIGSERIAL PRIMARY KEY, project_id BIGINT NOT NULL REFERENCES projects(id), release_id BIGINT,
 key_id TEXT, actor TEXT NOT NULL, action TEXT NOT NULL CHECK(action IN ('imported','withdrawn','key_retired','key_revoked')),
 reason TEXT NOT NULL CHECK(length(reason) BETWEEN 1 AND 240), recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY(project_id,release_id) REFERENCES skill_releases(project_id,id),
 FOREIGN KEY(project_id,key_id) REFERENCES skill_trust_keys(project_id,key_id),
 FOREIGN KEY(project_id,actor) REFERENCES project_member_epochs(project_id,actor)
);
CREATE INDEX skill_releases_project_cursor ON skill_releases(project_id,id DESC);
CREATE INDEX skill_release_events_project_cursor ON skill_release_events(project_id,id DESC);

CREATE FUNCTION reject_skill_trust_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'skill trust history is append only'; END $$;
CREATE TRIGGER skill_release_events_immutable BEFORE UPDATE OR DELETE ON skill_release_events FOR EACH ROW EXECUTE FUNCTION reject_skill_trust_mutation();
CREATE FUNCTION guard_skill_release_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'skill release history is retained'; END IF;
 IF to_jsonb(NEW)-'state'-'revision' <> to_jsonb(OLD)-'state'-'revision'
    OR OLD.state<>'active' OR NEW.state<>'withdrawn' OR NEW.revision<>OLD.revision+1 THEN
   RAISE EXCEPTION 'invalid skill release transition';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER skill_release_identity_immutable BEFORE UPDATE OR DELETE ON skill_releases FOR EACH ROW EXECUTE FUNCTION guard_skill_release_identity();

CREATE FUNCTION guard_skill_trust_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'skill key history is retained'; END IF;
 IF to_jsonb(NEW)-'state'-'revision'-'changed_at'-'changed_by' <> to_jsonb(OLD)-'state'-'revision'-'changed_at'-'changed_by'
    OR OLD.state='revoked' OR NEW.state='active' OR NEW.state=OLD.state OR NEW.revision<>OLD.revision+1 THEN
   RAISE EXCEPTION 'invalid skill key transition';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER skill_trust_identity_immutable BEFORE UPDATE OR DELETE ON skill_trust_keys FOR EACH ROW EXECUTE FUNCTION guard_skill_trust_identity();
