CREATE TABLE semantic_schema(version integer PRIMARY KEY CHECK(version=1));
INSERT INTO semantic_schema VALUES (1);
CREATE TABLE semantic_materials (
 project_id bigint NOT NULL, material_id bigint NOT NULL, model text NOT NULL,
 family text NOT NULL, edition text NOT NULL, language text NOT NULL, current_edition boolean NOT NULL,
 digest text NOT NULL CHECK(length(digest)=64), windows jsonb NOT NULL CHECK(jsonb_typeof(windows)='array'),
 PRIMARY KEY(project_id,material_id,model),
 FOREIGN KEY(project_id,material_id) REFERENCES materials(project_id,id)
);
CREATE TABLE semantic_searches (
 id bigserial PRIMARY KEY, project_id bigint NOT NULL REFERENCES projects(id),
 actor text NOT NULL, generation bigint NOT NULL, model text NOT NULL, receipt jsonb NOT NULL
);
CREATE TRIGGER retain_semantic_search BEFORE UPDATE OR DELETE ON semantic_searches
 FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot();
