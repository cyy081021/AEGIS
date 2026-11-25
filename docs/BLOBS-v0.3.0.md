# Streaming artifacts (v0.3.0)

The legacy JSON endpoints keep storing `artifact_versions.content` as BYTEA and
retain their 1 MiB limit. Streamed versions set `content` to NULL and store a
manifest plus ordered 64 KiB rows in `artifact_blob_chunks` when PostgreSQL is
the backend. Both representations share artifact/version identity and immutable
history.

With a configured private disk directory, streamed input is capped by
`AEGIS_BLOB_MAX_BYTES` (default 128 MiB) and by the remaining
`AEGIS_BLOB_PROJECT_BYTES` quota (zero means unlimited). With no directory,
streamed content stays in PostgreSQL chunks and is capped at 1 MiB; the legacy
JSON API remains compatible. The per-project quota sums `byte_length` across
all `artifact_blob_versions` backends, including retained streamed versions;
legacy inline BYTEA writes are governed by their separate 1 MiB limit and do
not consume the streamed quota.
Changing the current upload limit never blocks reading a previously committed
version. File contents are staged in a private temporary
file, hashed, fsynced, and atomically renamed before the database manifest
commits. A failed SQL commit may leave an unreferenced object for reconciliation;
it is never deleted speculatively after an ambiguous commit.

## Store API

```go
type BlobStore interface {
    Prepare(ctx context.Context, src io.Reader, maxBytes int64) (artifact.PreparedBlob, error)
    ReadTo(ctx context.Context, key string, byteLength int64, sha256 []byte, dst io.Writer) error
}

type PreparedBlob interface {
    Object() artifact.BlobObject
    Commit() error
    Abort()
}

func (s artifact.Store) StreamCreate(ctx context.Context, projectID, materialID int64,
    name, filename string, src io.Reader) (artifact.Metadata, error)
func (s artifact.Store) StreamAppend(ctx context.Context, projectID, artifactID,
    expectedRevision int64, filename string, src io.Reader) (artifact.Metadata, error)
func (s artifact.Store) StreamTo(ctx context.Context, projectID, artifactID,
    version int64, dst io.Writer) (artifact.Metadata, error)
func artifact.OpenStore(ctx context.Context, db *sql.DB, directory string,
    maxBytes, projectBytes int64) (artifact.Store, error)
func (s artifact.Store) ReconcileBlobs(ctx context.Context) (artifact.ReconcileReport, error)
func artifact.WithExclusiveBlobLock(ctx context.Context, db *sql.DB, fn func() error) error
```

`StreamTo` supports historical inline versions and new chunked or file-backed
versions. It validates chunk order, total length, manifest hash, and the version
row hash before writing a chunked payload. File-backed reads validate the file
length and digest before writing. `Store.Get` may materialize a streamed version
up to 1 MiB for the legacy JSON API; larger streamed versions return HTTP 400
through the existing invalid-input mapping.

## HTTP routes

Call `registerArtifacts(add routeAdder, store artifact.Store)` and
`registerArtifactStreams(mux *http.ServeMux, store artifact.Store)` with the
same `OpenStore` result on the mux served inside the global bearer-authenticated
handler. Raw-body routes bypass the JSON wrapper's 2 MiB request cap.

* `POST /v1/projects/{project}/artifact-streams?material_id=…&name=…&filename=…`
  creates an artifact from raw request bytes.
* `POST /v1/projects/{project}/artifacts/{artifact}/streams?expected_revision=…&filename=…`
  appends only when the current revision matches.
* `GET /v1/projects/{project}/artifacts/{artifact}/versions/{version}/content`
  returns raw content, including historical inline versions.

A damaged object is rejected before the first response byte. A client
disconnect or writer error interrupts the response and is returned to callers
of `StreamTo`.

## Database and directory identity

The migration seeds `artifact_blob_store_identity(singleton=true, storage_id UUID)`.
`OpenStore` binds one configured absolute private directory to that UUID using
`.aegis-blob-store-id`, whose exact UTF-8 contents are the lowercase canonical
UUID followed by one newline. An unmarked non-empty directory is rejected, as
is an empty replacement directory when the database already references file
objects. Each external `artifact_blob_versions` row records
`backend='file_sha256'`, a lowercase 64-character SHA-256 hex `storage_key`,
the actual `byte_length`, and the 32-byte raw digest. The file path is
`<directory>/<storage_key[0:2]>/<storage_key>.blob`.

For a consistent database-and-directory backup, perform both the database
backup and blob-directory copy synchronously inside `WithExclusiveBlobLock`.
This session-level exclusive advisory lock conflicts with streamed file writes,
which hold the shared transaction lock from before temporary-file creation
through transaction completion. Restore the database and directory pair
together, retaining the marker. `ReconcileBlobs` uses the exclusive lock,
checks the marker, removes only unreferenced correctly named `.blob` objects
and managed `.aegis-blob-tmp-*` files, and reports missing or corrupt referenced
objects.

## Verification

Run the self-contained PostgreSQL and HTTP suite from the repository root with
`python3 integration/blob_v030.py`. It exercises PostgreSQL fallback through
1 MiB; file-backed versions above 1 MiB and exactly at the configured limit;
one byte over the limit; concurrent writes at a project quota boundary; old
JSON and inline raw reads; cross-project denial; missing and corrupted files;
disk-target failure; truncated request rollback; SQL/audit rollback after the
atomic rename; process death during upload; orphan and temporary-file cleanup;
exclusive maintenance-lock coordination; refusal of missing or mismatched
directory identities; and successful reads after lowering the configured
upload cap. It checks corrupt files are rejected before payload output and that
a client stopping a download cannot mistake the fixed-length response for a
complete body.

Go unit tests cover chunk-boundary reader errors, disk round-trip and digest
verification, writer error propagation, and corrupt-file rejection before
output. The legacy JSON endpoint materializes streamed data only up to 1 MiB;
larger versions return HTTP 400 while raw content reads continue to work.
