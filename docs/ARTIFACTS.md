# Artifact storage API

v0.3.0 支持流式上传和下载、外置内容寻址存储以及历史 BYTEA 版本。JSON 客户端可按原约定访问小制品；大版本使用 raw content 端点。配额、运维与 API 参见[流式制品契约](BLOBS-v0.3.0.md)。

## v0.2.0 历史接口与存储形式

Artifacts keep immutable byte content as PostgreSQL `BYTEA` versions. The filename is display metadata only; the server never uses it as a path. Each artifact belongs to one project and one existing material. An identity is unique by `(project_id, material_id, name)`.

All routes require the existing bearer authentication and project membership. Editors can create or append; viewers can list metadata and read a version. Content is transported as standard Base64 and is limited to 1 MiB after decoding. SHA-256 is returned as lowercase hexadecimal and checked whenever stored content is read.

## Create an artifact

`POST /v1/projects/{project}/artifacts`

```json
{"material_id":17,"name":"scan","filename":"report.bin","content_base64":"AAE="}
```

Returns `201` and metadata for version 1. Duplicate `(project, material, name)` identities fail with `409`.

## Append a version

`POST /v1/projects/{project}/artifacts/{artifact}/versions`

```json
{"expected_revision":1,"filename":"report-v2.bin","content_base64":"AgM="}
```

Returns `201` and metadata for the newly appended version. `expected_revision` must match the current latest version. A stale revision returns `409`; the old content remains readable.

## List latest version metadata

`GET /v1/projects/{project}/artifacts?after=12&limit=50`

Returns an array ordered by artifact ID, containing each artifact's latest version metadata. `after` is an exclusive artifact ID cursor (default `0`); `limit` is 1–100 (default `50`).

## Read a specific version

`GET /v1/projects/{project}/artifacts/{artifact}/versions/{version}`

Returns metadata and `content_base64` for that immutable version. Missing artifacts or versions return `404`.

Metadata fields are `id`, `project_id`, `material_id`, `name`, `filename`, `version`, `sha256`, `byte_length`, and `created_at`.
