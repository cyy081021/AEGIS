ALTER TABLE evidence ADD CONSTRAINT evidence_project_id_unique UNIQUE(project_id,id);
CREATE TABLE observation_evidence (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL, evidence_id bigint NOT NULL, observation_id bigint NOT NULL, observation_version bigint NOT NULL,
 UNIQUE(project_id,id), UNIQUE(project_id,evidence_id,observation_id,observation_version),
 FOREIGN KEY(project_id,evidence_id) REFERENCES evidence(project_id,id),
 FOREIGN KEY(project_id,observation_id,observation_version) REFERENCES graph_node_versions(project_id,node_id,version)
);
CREATE TABLE findings (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL, goal_id bigint NOT NULL, goal_version bigint NOT NULL,
 conclusion_id bigint NOT NULL, conclusion_version bigint NOT NULL,
 revision bigint NOT NULL DEFAULT 1 CHECK (revision>0), archived boolean NOT NULL DEFAULT false,
 status text NOT NULL DEFAULT 'candidate' CHECK(status IN ('candidate','confirmed','refuted','insufficient')),
 UNIQUE(project_id,id), UNIQUE(project_id,goal_id,goal_version,conclusion_id,conclusion_version),
 FOREIGN KEY(project_id,goal_id,goal_version) REFERENCES graph_node_versions(project_id,node_id,version),
 FOREIGN KEY(project_id,conclusion_id,conclusion_version) REFERENCES graph_node_versions(project_id,node_id,version)
);
CREATE TABLE finding_reviews (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, project_id bigint NOT NULL, finding_id bigint NOT NULL,
 revision bigint NOT NULL, status text NOT NULL CHECK(status IN ('confirmed','refuted','insufficient')),
 rationale text NOT NULL CHECK(length(btrim(rationale))>0), link_id bigint, edge_id bigint, actor text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(status='insufficient' OR (link_id IS NOT NULL AND edge_id IS NOT NULL)),
 UNIQUE(project_id,finding_id,id), UNIQUE(project_id,finding_id,revision),
 FOREIGN KEY(project_id,finding_id) REFERENCES findings(project_id,id),
 FOREIGN KEY(project_id,link_id) REFERENCES observation_evidence(project_id,id),
 FOREIGN KEY(project_id,edge_id) REFERENCES graph_edges(project_id,id)
);
CREATE TABLE goal_acceptances (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, project_id bigint NOT NULL,
 finding_id bigint NOT NULL, review_id bigint NOT NULL, actor text NOT NULL, rationale text NOT NULL CHECK(length(btrim(rationale))>0),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(), UNIQUE(project_id,finding_id,review_id),
 FOREIGN KEY(project_id,finding_id,review_id) REFERENCES finding_reviews(project_id,finding_id,id)
);
CREATE INDEX goal_acceptances_page ON goal_acceptances(project_id,id);
CREATE INDEX observation_evidence_page ON observation_evidence(project_id,id);
-- Fail closed on accidental SQL updates to history, including from future adapters.
CREATE FUNCTION aegis_retain_record() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'immutable archive record in %', TG_TABLE_NAME USING ERRCODE='23514';
END $$;
CREATE TRIGGER retain_artifact_version BEFORE DELETE OR UPDATE ON artifact_versions FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_material BEFORE DELETE OR UPDATE ON materials FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_evidence BEFORE DELETE OR UPDATE ON evidence FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_graph_version BEFORE DELETE OR UPDATE ON graph_node_versions FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_graph_edge BEFORE DELETE OR UPDATE ON graph_edges FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_evidence_link BEFORE DELETE OR UPDATE ON observation_evidence FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_review BEFORE DELETE OR UPDATE ON finding_reviews FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_acceptance BEFORE DELETE OR UPDATE ON goal_acceptances FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
ALTER TABLE aegis_version DROP CONSTRAINT aegis_version_version_check;
UPDATE aegis_version SET version=3;
ALTER TABLE aegis_version ADD CONSTRAINT aegis_version_version_check CHECK(version=3);
