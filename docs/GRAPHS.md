# Project graphs

AEGIS exposes two descriptive graph namespaces under `/v1/projects/{project}/graphs/{graph}`:

* `asset`: `component` and `document` nodes.
* `exploration`: `goal`, `observation`, `fact`, `hypothesis`, and `conclusion` nodes.

Graph records are metadata. The API does not execute nodes, edges, labels, or source references. Every node revision requires a source reference to one existing `artifact_versions(project_id, artifact_id, version)` row. Revisions retain their own label and source reference; existing versions and edges are immutable.

## Nodes

`POST .../nodes` creates a node (201) with `{ "kind", "key", "label", "artifact_id", "artifact_version" }`. `key` is stable and unique within a project, graph, and kind. The response is a node object containing `project_id`, `id`, `graph`, `kind`, `key`, `archived`, `version`, `label`, `artifact_id`, `artifact_version`, and `created_at`.

`GET .../nodes?after=<id>&limit=<1..100>` returns `{ "items": [...], "next_after": <id|null> }` for current, unarchived nodes in ascending ID order. The default limit is 50. `GET .../nodes/{node}` reads its current revision; adding `?version=<positive integer>` reads that immutable revision. Historical versions remain readable after archival.

`PUT .../nodes/{node}` creates the next immutable version. Its body is `{ "revision": <expected current version>, "label", "artifact_id", "artifact_version" }`; the expected revision is a compare-and-swap guard. It returns the new node object (200). A stale revision returns 409.

`DELETE .../nodes/{node}` archives a node logically; its body is `{ "revision": <expected current version> }`. It returns 204. The key remains reserved, historical versions and edges remain readable, and archived nodes cannot receive new edges.

## Edges

`POST .../nodes/{node}/edges` creates a pinned edge (201). Body: `{ "from_version", "to_node_id", "to_version", "kind" }`. Asset edge kinds are `depends_on`, `contains`, and `documents`; exploration edge kinds are `supports`, `contradicts`, `derives_from`, `references`, and `addresses`. Both explicit endpoint revisions must exist in the same project and graph; the source version must still be current and both nodes must be unarchived at creation. Duplicate endpoint/version/kind tuples return 409. The response contains `id`, `project_id`, `graph`, `from_node_id`, `from_version`, `to_node_id`, `to_version`, `kind`, and `created_at`.

`GET .../nodes/{node}/edges?direction=in|out|both&after=<edge id>&limit=<1..100>` returns the same page envelope as node listing. Direction defaults to `both`; results are ordered by edge ID. Edges are immutable and pin both endpoint revisions.

All reads require project viewer access. Creates, updates, edges, and archival require editor access. Each mutation and its project audit event commit in one transaction. Duplicate keys, stale updates/archives, and duplicate edges are rejected. Invalid graph/kind combinations and invalid foreign-key source references return client errors (400 for invalid/unknown source references; 409 for uniqueness conflicts).
