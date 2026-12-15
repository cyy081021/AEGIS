// Package artifact stores immutable, content-addressed artifact versions in PostgreSQL.
package artifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const MaxBytes = 1 << 20

// ErrIntegrity means evidence for an immutable, registered source is demonstrably
// missing or differs from its manifest. Transient I/O and authorization errors
// remain distinct so callers do not permanently reject healthy source bindings.
var ErrIntegrity = errors.New("artifact integrity failure")

type Store struct {
	DB               *sql.DB
	BlobStore        BlobStore
	BlobDir          string
	MaxBlobBytes     int64
	ProjectBlobBytes int64
	BlobStoreID      string
}

type Metadata struct {
	ID             int64     `json:"id"`
	ProjectID      int64     `json:"project_id"`
	MaterialID     int64     `json:"material_id"`
	Name           string    `json:"name"`
	Filename       string    `json:"filename"`
	Version        int64     `json:"version"`
	SHA256         string    `json:"sha256"`
	ByteLength     int       `json:"byte_length"`
	CreatedAt      time.Time `json:"created_at"`
	StorageBackend string    `json:"storage_backend,omitempty"`
	StorageKey     string    `json:"storage_key,omitempty"`
}

type Version struct {
	Metadata
	Content []byte `json:"-"`
}

func validate(project, material int64, name, filename string, content []byte) error {
	if project <= 0 || material <= 0 || !validLabel(name, 200) || !validLabel(filename, 255) || len(content) > MaxBytes {
		return platform.ErrInvalid
	}
	return nil
}
func validLabel(s string, max int) bool {
	if len(strings.TrimSpace(s)) == 0 || len([]rune(s)) > max {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}
func (s Store) begin(ctx context.Context) (*sql.Tx, error) {
	if s.DB == nil {
		return nil, errors.New("artifact: nil database")
	}
	return s.DB.BeginTx(ctx, nil)
}

// Create creates an artifact identity and its first immutable content version.
func (s Store) Create(ctx context.Context, project, material int64, name, filename string, content []byte) (Metadata, error) {
	if err := validate(project, material, name, filename, content); err != nil {
		return Metadata{}, err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	out, err := createArtifact(ctx, tx, project, material, name, filename, content)
	if err != nil {
		return Metadata{}, err
	}
	if err = tx.Commit(); err != nil {
		return Metadata{}, err
	}
	return out, nil
}

// CreateTx creates and audits an artifact and its first version in the caller's transaction.
func CreateTx(ctx context.Context, tx *sql.Tx, project, material int64, name, filename string, content []byte) (Metadata, error) {
	if err := validate(project, material, name, filename, content); err != nil {
		return Metadata{}, err
	}
	return createArtifact(ctx, tx, project, material, name, filename, content)
}

func createArtifact(ctx context.Context, tx *sql.Tx, project, material int64, name, filename string, content []byte) (Metadata, error) {
	name = strings.TrimSpace(name)
	if err := platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return Metadata{}, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES($1,$2,$3,1) RETURNING id`, project, material, name).Scan(&id); err != nil {
		return Metadata{}, err
	}
	out, err := putVersion(ctx, tx, project, id, material, name, 1, filename, content)
	if err != nil {
		return Metadata{}, err
	}
	if err := platform.Audit(ctx, tx, project, "artifact.create", id); err != nil {
		return Metadata{}, err
	}
	return out, nil
}

// Append adds the next immutable version only when expectedRevision matches the current head.
func (s Store) Append(ctx context.Context, project, id, expectedRevision int64, filename string, content []byte) (Metadata, error) {
	if project <= 0 || id <= 0 || expectedRevision <= 0 || !validLabel(filename, 255) || len(content) > MaxBytes {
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
	var material int64
	var name string
	var head int64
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
	out, err := putVersion(ctx, tx, project, id, material, name, next, filename, content)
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

func putVersion(ctx context.Context, tx *sql.Tx, project, id, material int64, name string, version int64, filename string, content []byte) (Metadata, error) {
	if content == nil {
		content = []byte{}
	}
	sum := sha256.Sum256(content)
	var at time.Time
	err := tx.QueryRowContext(ctx, `INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at`, project, id, version, filename, content, sum[:]).Scan(&at)
	if err != nil {
		return Metadata{}, err
	}
	return Metadata{ID: id, ProjectID: project, MaterialID: material, Name: name, Filename: filename, Version: version, SHA256: fmt.Sprintf("%x", sum[:]), ByteLength: len(content), CreatedAt: at}, nil
}

func (s Store) List(ctx context.Context, project, after int64, limit int) ([]Metadata, error) {
	if project <= 0 || after < 0 || limit < 1 || limit > 100 {
		return nil, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.project_id,a.material_id,a.name,v.filename,v.version,encode(v.sha256,'hex'),coalesce(b.byte_length,octet_length(v.content)),v.created_at,coalesce(b.backend,''),coalesce(b.storage_key,'') FROM artifacts a JOIN artifact_versions v ON (a.project_id,a.id,v.version)=(v.project_id,v.artifact_id,a.latest_version) LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version) WHERE a.project_id=$1 AND a.id>$2 ORDER BY a.id LIMIT $3`, project, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Metadata{}
	for rows.Next() {
		var m Metadata
		if err = rows.Scan(&m.ID, &m.ProjectID, &m.MaterialID, &m.Name, &m.Filename, &m.Version, &m.SHA256, &m.ByteLength, &m.CreatedAt, &m.StorageBackend, &m.StorageKey); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// ContentMetadata returns the length and digest needed for a fixed-length raw
// HTTP response without loading any content.
func (s Store) ContentMetadata(ctx context.Context, project, id, version int64) (Metadata, error) {
	if project <= 0 || id <= 0 || version <= 0 {
		return Metadata{}, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return Metadata{}, err
	}
	var m Metadata
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.project_id,a.material_id,a.name,v.filename,v.version,encode(v.sha256,'hex'),coalesce(b.byte_length,octet_length(v.content)),v.created_at,coalesce(b.backend,''),coalesce(b.storage_key,'') FROM artifacts a JOIN artifact_versions v ON (a.project_id,a.id)=(v.project_id,v.artifact_id) LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version) WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, id, version).Scan(&m.ID, &m.ProjectID, &m.MaterialID, &m.Name, &m.Filename, &m.Version, &m.SHA256, &m.ByteLength, &m.CreatedAt, &m.StorageBackend, &m.StorageKey)
	if err != nil {
		return Metadata{}, err
	}
	if err = tx.Commit(); err != nil {
		return Metadata{}, err
	}
	return m, nil
}

func (s Store) Get(ctx context.Context, project, id, version int64) (Version, error) {
	if project <= 0 || id <= 0 || version <= 0 {
		return Version{}, platform.ErrInvalid
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Version{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return Version{}, err
	}
	var out Version
	out.Version = version
	var length sql.NullInt64
	var manifestSHA []byte
	var backend, storageKey string
	var inlineLength sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.project_id,a.material_id,a.name,v.filename,encode(v.sha256,'hex'),octet_length(v.content),b.byte_length,v.created_at,v.content,coalesce(b.backend,''),coalesce(b.storage_key,''),b.sha256 FROM artifacts a JOIN artifact_versions v ON (a.project_id,a.id)=(v.project_id,v.artifact_id) LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version) WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, id, version).Scan(&out.ID, &out.ProjectID, &out.MaterialID, &out.Name, &out.Filename, &out.SHA256, &inlineLength, &length, &out.CreatedAt, &out.Content, &backend, &storageKey, &manifestSHA)
	if err != nil {
		return Version{}, err
	}
	if !inlineLength.Valid {
		if !length.Valid || length.Int64 > MaxBytes || length.Int64 < 0 {
			return Version{}, platform.ErrInvalid
		}
		out.ByteLength = int(length.Int64)
		out.Content = make([]byte, 0, out.ByteLength)
		versionSHA, decodeErr := hex.DecodeString(out.SHA256)
		if decodeErr != nil || len(versionSHA) != sha256.Size || !equalBytes(versionSHA, manifestSHA) {
			return Version{}, fmt.Errorf("%w: blob manifest checksum mismatch", ErrIntegrity)
		}
		if backend == "file_sha256" {
			if s.BlobDir == "" {
				return Version{}, errors.New("artifact: external blob directory is not configured")
			}
			var body bytes.Buffer
			expected, err := hex.DecodeString(out.SHA256)
			if err != nil || len(expected) != sha256.Size {
				return Version{}, fmt.Errorf("%w: invalid stored digest", ErrIntegrity)
			}
			if s.BlobStore == nil {
				return Version{}, errors.New("artifact: external blob store is not configured")
			}
			if err := s.BlobStore.ReadTo(ctx, storageKey, length.Int64, expected, &body); err != nil {
				return Version{}, err
			}
			out.Content = body.Bytes()
			out.StorageBackend = backend
			out.StorageKey = storageKey
			if err = tx.Commit(); err != nil {
				return Version{}, err
			}
			return out, nil
		}
		rows, e := tx.QueryContext(ctx, `SELECT chunk_no,data FROM artifact_blob_chunks WHERE project_id=$1 AND artifact_id=$2 AND version=$3 ORDER BY chunk_no`, project, id, version)
		if e != nil {
			return Version{}, e
		}
		h := sha256.New()
		var count int64
		var index int64
		for rows.Next() {
			var no int64
			var chunk []byte
			if e = rows.Scan(&no, &chunk); e != nil {
				rows.Close()
				return Version{}, e
			}
			if no != index || count+int64(len(chunk)) > length.Int64 {
				rows.Close()
				return Version{}, fmt.Errorf("%w: invalid blob chunks", ErrIntegrity)
			}
			out.Content = append(out.Content, chunk...)
			_, _ = h.Write(chunk)
			count += int64(len(chunk))
			index++
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return Version{}, e
		}
		rows.Close()
		if count != length.Int64 || fmt.Sprintf("%x", h.Sum(nil)) != out.SHA256 {
			return Version{}, fmt.Errorf("%w: stored content checksum mismatch", ErrIntegrity)
		}
	}
	out.ByteLength = len(out.Content)
	sum := sha256.Sum256(out.Content)
	if fmt.Sprintf("%x", sum[:]) != out.SHA256 {
		return Version{}, fmt.Errorf("%w: stored content checksum mismatch", ErrIntegrity)
	}
	if err = tx.Commit(); err != nil {
		return Version{}, err
	}
	return out, nil
}
