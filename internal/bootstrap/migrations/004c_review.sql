ALTER TABLE findings ADD COLUMN evidence_set_version bigint;
ALTER TABLE finding_reviews ADD COLUMN evidence_set_version bigint;

CREATE TABLE finding_evidence_sets (
 project_id bigint NOT NULL,
 finding_id bigint NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 created_by text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(project_id,finding_id,version),
 FOREIGN KEY(project_id,finding_id) REFERENCES findings(project_id,id)
);
CREATE TABLE finding_evidence_set_items (
 project_id bigint NOT NULL,
 finding_id bigint NOT NULL,
 version bigint NOT NULL,
 link_id bigint NOT NULL,
 edge_id bigint NOT NULL,
 PRIMARY KEY(project_id,finding_id,version,link_id,edge_id),
 FOREIGN KEY(project_id,finding_id,version) REFERENCES finding_evidence_sets(project_id,finding_id,version),
 FOREIGN KEY(project_id,link_id) REFERENCES observation_evidence(project_id,id),
 FOREIGN KEY(project_id,edge_id) REFERENCES graph_edges(project_id,id)
);
ALTER TABLE findings ADD CONSTRAINT findings_evidence_set_version_fk
 FOREIGN KEY(project_id,id,evidence_set_version) REFERENCES finding_evidence_sets(project_id,finding_id,version);
ALTER TABLE finding_reviews ADD CONSTRAINT finding_reviews_evidence_set_version_fk
 FOREIGN KEY(project_id,finding_id,evidence_set_version) REFERENCES finding_evidence_sets(project_id,finding_id,version);
ALTER TABLE finding_reviews DROP CONSTRAINT IF EXISTS finding_reviews_check;
ALTER TABLE finding_reviews ADD CONSTRAINT finding_reviews_evidence_source_check
 CHECK(status='insufficient' OR evidence_set_version IS NOT NULL OR (link_id IS NOT NULL AND edge_id IS NOT NULL));

CREATE INDEX finding_evidence_sets_page ON finding_evidence_sets(project_id,finding_id,version);
CREATE INDEX finding_evidence_set_items_link ON finding_evidence_set_items(project_id,link_id);
CREATE INDEX finding_evidence_set_items_edge ON finding_evidence_set_items(project_id,edge_id);

CREATE TRIGGER retain_finding_evidence_set BEFORE UPDATE OR DELETE ON finding_evidence_sets
 FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
CREATE TRIGGER retain_finding_evidence_set_item BEFORE UPDATE OR DELETE ON finding_evidence_set_items
 FOR EACH ROW EXECUTE FUNCTION aegis_retain_record();
