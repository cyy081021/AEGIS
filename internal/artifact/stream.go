package artifact

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// StreamMaxBytes bounds one streamed artifact version. Chunks are deliberately
// fixed sized so neither HTTP requests nor PostgreSQL drivers need to buffer a
// whole artifact in memory.
const (
	StreamMaxBytes  = 128 << 20
	streamChunkSize = 64 << 10
)

// BlobStore is the independent object persistence boundary. The database
// manifest and version transaction remain owned by Store.
type BlobStore interface {
	Prepare(context.Context, io.Reader, int64) (PreparedBlob, error)
	ReadTo(context.Context, string, int64, []byte, io.Writer) error
}

type BlobObject struct {
	Key        string
	ByteLength int64
	SHA256     []byte
}
type PreparedBlob interface {
	Object() BlobObject
	Commit() error
	Abort()
}

// ArtifactStore combines the legacy inline API with bounded streaming APIs.
type ArtifactStore interface {
	StreamTo(context.Context, int64, int64, int64, io.Writer) (Metadata, error)
	Create(context.Context, int64, int64, string, string, []byte) (Metadata, error)
	Append(context.Context, int64, int64, int64, string, []byte) (Metadata, error)
	StreamCreate(context.Context, int64, int64, string, string, io.Reader) (Metadata, error)
	StreamAppend(context.Context, int64, int64, int64, string, io.Reader) (Metadata, error)
}

func (s Store) StreamCreate(ctx context.Context, project, material int64, name, filename string, src io.Reader) (Metadata, error) {
	if project <= 0 || material <= 0 || !validLabel(name, 200) || !validLabel(filename, 255) || src == nil {
		return Metadata{}, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return Metadata{}, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES($1,$2,$3,1) RETURNING id`, project, material, name).Scan(&id)
	if err != nil {
		return Metadata{}, err
	}
	out, err := streamVersion(ctx, tx, s, project, id, material, name, 1, filename, src)
	if err != nil {
		return Metadata{}, err
	}
	if err = platform.Audit(ctx, tx, project, "artifact.create", id); err != nil {
		return Metadata{}, err
	}
	if err = tx.Commit(); err != nil {
		return Metadata{}, err
	}
	return out, nil
}

func (s Store) StreamAppend(ctx context.Context, project, id, expectedRevision int64, filename string, src io.Reader) (Metadata, error) {
	if project <= 0 || id <= 0 || expectedRevision <= 0 || !validLabel(filename, 255) || src == nil {
		return Metadata{}, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return Metadata{}, err
	}
	var material, head int64
	var name string
	err = tx.QueryRowContext(ctx, `SELECT material_id,name,latest_version FROM artifacts WHERE project_id=$1 AND id=$2 FOR UPDATE`, project, id).Scan(&material, &name, &head)
	if err != nil {
		return Metadata{}, err
	}
	if head != expectedRevision {
		return Metadata{}, platform.ErrConflict
	}
	next := head + 1
	if _, err = tx.ExecContext(ctx, `UPDATE artifacts SET latest_version=$3 WHERE project_id=$1 AND id=$2`, project, id, next); err != nil {
		return Metadata{}, err
	}
	out, err := streamVersion(ctx, tx, s, project, id, material, name, next, filename, src)
	if err != nil {
		return Metadata{}, err
	}
	if err = platform.Audit(ctx, tx, project, "artifact.version", id); err != nil {
		return Metadata{}, err
	}
	if err = tx.Commit(); err != nil {
		return Metadata{}, err
	}
	return out, nil
}

func streamVersion(ctx context.Context, tx *sql.Tx, s Store, project, id, material int64, name string, version int64, filename string, src io.Reader) (Metadata, error) {
	maxBytes := s.MaxBlobBytes
	if maxBytes <= 0 {
		maxBytes = StreamMaxBytes
	}
	if s.BlobDir == "" && maxBytes > MaxBytes {
		maxBytes = MaxBytes
	}
	if s.BlobDir != "" {
		return streamToDisk(ctx, tx, s, project, id, material, name, version, filename, src, maxBytes)
	}
	var total int64
	h := sha256.New()
	buf := make([]byte, streamChunkSize)
	for {
		n, readErr := readChunk(src, buf)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				return Metadata{}, platform.ErrInvalid
			}
			part := buf[:n]
			_, _ = h.Write(part)
			if _, err := tx.ExecContext(ctx, `INSERT INTO artifact_blob_chunks(project_id,artifact_id,version,chunk_no,data) VALUES($1,$2,$3,$4,$5)`, project, id, version, (total-int64(n))/streamChunkSize, part); err != nil {
				return Metadata{}, err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return Metadata{}, classifyInputReadError(readErr)
		}
	}
	var at time.Time
	sum := h.Sum(nil)
	if err := tx.QueryRowContext(ctx, `INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES($1,$2,$3,$4,NULL,$5) RETURNING created_at`, project, id, version, filename, sum).Scan(&at); err != nil {
		return Metadata{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO artifact_blob_versions(project_id,artifact_id,version,byte_length,sha256) VALUES($1,$2,$3,$4,$5)`, project, id, version, total, sum); err != nil {
		return Metadata{}, err
	}
	return Metadata{ID: id, ProjectID: project, MaterialID: material, Name: name, Filename: filename, Version: version, SHA256: fmt.Sprintf("%x", sum), ByteLength: int(total), CreatedAt: at}, nil
}

func classifyInputReadError(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.Join(platform.ErrInvalid, err)
	}
	return err
}

// readChunk fills a normal block but preserves the reader's actual terminal
// error. In particular, a transport's io.ErrUnexpectedEOF is never confused
// with the short final block that io.ReadFull synthesizes at clean EOF.
func readChunk(src io.Reader, buf []byte) (int, error) {
	n, empty := 0, 0
	for n < len(buf) {
		m, err := src.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
		if m == 0 {
			empty++
			if empty >= 100 {
				return n, io.ErrNoProgress
			}
		} else {
			empty = 0
		}
	}
	return n, nil
}

func (s Store) StreamTo(ctx context.Context, project, id, version int64, dst io.Writer) (Metadata, error) {
	if project <= 0 || id <= 0 || version <= 0 || dst == nil {
		return Metadata{}, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SET TRANSACTION ISOLATION LEVEL REPEATABLE READ`); err != nil {
		return Metadata{}, err
	}
	out, err := s.StreamToTx(ctx, tx, project, id, version, dst)
	if err != nil {
		return Metadata{}, err
	}
	if err = tx.Commit(); err != nil {
		return Metadata{}, err
	}
	return out, nil
}

// StreamToTx reads and verifies a pinned version in an existing authorized
// transaction. Its caller owns the transaction and retains any resource locks.
func (s Store) StreamToTx(ctx context.Context, tx *sql.Tx, project, id, version int64, dst io.Writer) (Metadata, error) {
	if tx == nil || project <= 0 || id <= 0 || version <= 0 || dst == nil {
		return Metadata{}, platform.ErrInvalid
	}
	if err := platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return Metadata{}, err
	}
	var out Metadata
	var expected []byte
	var versionSum, inline []byte
	var length int64
	var backend, storageKey string
	err := tx.QueryRowContext(ctx, `SELECT a.id,a.project_id,a.material_id,a.name,v.filename,v.version,coalesce(b.byte_length,-1),coalesce(b.sha256,v.sha256),v.sha256,v.created_at,v.content,coalesce(b.backend,''),coalesce(b.storage_key,'') FROM artifacts a JOIN artifact_versions v ON (a.project_id,a.id)=(v.project_id,v.artifact_id) LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version) WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, id, version).Scan(&out.ID, &out.ProjectID, &out.MaterialID, &out.Name, &out.Filename, &out.Version, &length, &expected, &versionSum, &out.CreatedAt, &inline, &backend, &storageKey)
	if err != nil {
		return Metadata{}, err
	}
	if length == -1 {
		if len(inline) > MaxBytes || !equalBytes(sha256Bytes(inline), versionSum) {
			return Metadata{}, fmt.Errorf("%w: stored content checksum mismatch", ErrIntegrity)
		}
		if _, err = dst.Write(inline); err != nil {
			return Metadata{}, err
		}
		out.ByteLength = len(inline)
		out.SHA256 = fmt.Sprintf("%x", versionSum)
		return out, nil
	}
	if length < 0 || (backend == "pg_chunks" && length > StreamMaxBytes) || len(expected) != sha256.Size {
		return Metadata{}, fmt.Errorf("%w: invalid blob metadata", ErrIntegrity)
	}
	if !equalBytes(expected, versionSum) {
		return Metadata{}, fmt.Errorf("%w: blob manifest checksum mismatch", ErrIntegrity)
	}
	if backend == "file_sha256" {
		if s.BlobDir == "" {
			return Metadata{}, errors.New("artifact: external blob directory is not configured")
		}
		if s.BlobStore == nil {
			return Metadata{}, errors.New("artifact: external blob store is not configured")
		}
		if err = s.BlobStore.ReadTo(ctx, storageKey, length, expected, dst); err != nil {
			return Metadata{}, err
		}
		out.ByteLength = int(length)
		out.SHA256 = fmt.Sprintf("%x", expected)
		out.StorageBackend = backend
		out.StorageKey = storageKey
		return out, nil
	}
	if backend != "pg_chunks" {
		return Metadata{}, errors.New("artifact: unknown blob backend")
	}
	rows, err := tx.QueryContext(ctx, `SELECT chunk_no,data FROM artifact_blob_chunks WHERE project_id=$1 AND artifact_id=$2 AND version=$3 ORDER BY chunk_no`, project, id, version)
	if err != nil {
		return Metadata{}, err
	}
	h := sha256.New()
	var seen int64
	var index int64
	for rows.Next() {
		var no int64
		var data []byte
		if err = rows.Scan(&no, &data); err != nil {
			rows.Close()
			return Metadata{}, err
		}
		if no != index || len(data) == 0 || len(data) > streamChunkSize || (seen+int64(len(data)) < length && len(data) != streamChunkSize) {
			rows.Close()
			return Metadata{}, fmt.Errorf("%w: invalid blob chunks", ErrIntegrity)
		}
		_, _ = h.Write(data)
		seen += int64(len(data))
		index++
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return Metadata{}, err
	}
	rows.Close()
	if seen != length || !equalBytes(h.Sum(nil), expected) {
		return Metadata{}, fmt.Errorf("%w: stored content checksum mismatch", ErrIntegrity)
	}
	rows, err = tx.QueryContext(ctx, `SELECT data FROM artifact_blob_chunks WHERE project_id=$1 AND artifact_id=$2 AND version=$3 ORDER BY chunk_no`, project, id, version)
	if err != nil {
		return Metadata{}, err
	}
	for rows.Next() {
		var data []byte
		if err = rows.Scan(&data); err != nil {
			rows.Close()
			return Metadata{}, err
		}
		if _, err = dst.Write(data); err != nil {
			rows.Close()
			return Metadata{}, err
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return Metadata{}, err
	}
	rows.Close()
	out.ByteLength = int(length)
	out.SHA256 = fmt.Sprintf("%x", expected)
	return out, nil
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var d byte
	for i := range a {
		d |= a[i] ^ b[i]
	}
	return d == 0
}

func sha256Bytes(b []byte) []byte { sum := sha256.Sum256(b); return sum[:] }
