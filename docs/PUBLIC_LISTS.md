# Public read lists

Authenticated users can page through their projects and through records in a project where they currently have viewer, editor, or owner membership:

| Endpoint | Items |
| --- | --- |
| `GET /v1/projects` | Projects for the authenticated actor only, with that actor's current `my_role` |
| `GET /v1/projects/{project}/materials` | Material identifiers, project identifiers, and names |
| `GET /v1/projects/{project}/jobs` | Job identifiers, material identifiers, state, attempt, revision, and timestamps |
| `GET /v1/projects/{project}/agent-sessions` | Session identifiers, actor, work-unit ID, state, revision, and creation time |
| `GET /v1/projects/{project}/executions` | Execution identifiers, artifact ID/version, state, and submission time |
| `GET /v1/projects/{project}/materials/{material}` | One material, including its body |

The material detail route is scoped by both project and material ID. The body is returned only after membership authorization succeeds. List results omit material bodies, prompts, model messages, tokens, local paths, process output, and other private execution payloads.

All list endpoints accept `after` (exclusive numeric ID cursor, default start), `limit` (1–100, default 50), and `sort` (`id` ascending by default, or `-id` descending). `after=0` is valid. The response has the shape `{ "items": [], "next_after": null }`. When another row exists, `next_after` is the ID of the last returned item; otherwise it is `null`. In descending order, pass the returned ID to fetch older IDs. Unsupported, repeated, malformed, or invalid query parameters return HTTP 400.

Filters use exact matches. Projects accept `my_role` (`owner`, `editor`, or `viewer`); materials accept `name`; jobs accept `state` (`queued`, `running`, `succeeded`, `failed`, `cancelled`, or `blocked`) and `material_id`; agent sessions accept `state` and `work_unit_id`; executions accept `state` and `artifact_id`. State values must match one of the states defined for that resource, and numeric IDs must be positive integers. Material detail requests do not accept query parameters.

Each project-scoped read checks membership and reads data in the same database transaction. The projects list joins the authenticated actor's membership rows directly; cross-project records are not returned.
