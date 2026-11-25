// Package artifact stores immutable, content-addressed artifact versions in PostgreSQL.
package artifact

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const MaxBytes = 1 << 20

type Store struct{ DB *sql.DB }

type Metadata struct {
	ID         int64     `json:"id"`
	ProjectID  int64     `json:"project_id"`
	MaterialID int64     `json:"material_id"`
	Name       string    `json:"name"`
	Filename   string    `json:"filename"`
	Version    int64     `json:"version"`
	SHA256     string    `json:"sha256"`
	ByteLength int       `json:"byte_length"`
	CreatedAt  time.Time `json:"created_at"`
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
	name = strings.TrimSpace(name)
	tx, err := s.begin(ctx)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return Metadata{}, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES($1,$2,$3,1) RETURNING id`, project, material, strings.TrimSpace(name)).Scan(&id)
	if err != nil {
		return Metadata{}, err
	}
	out, err := putVersion(ctx, tx, project, id, material, name, 1, filename, content)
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
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.project_id,a.material_id,a.name,v.filename,v.version,encode(v.sha256,'hex'),octet_length(v.content),v.created_at FROM artifacts a JOIN artifact_versions v ON (a.project_id,a.id,v.version)=(v.project_id,v.artifact_id,a.latest_version) WHERE a.project_id=$1 AND a.id>$2 ORDER BY a.id LIMIT $3`, project, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Metadata{}
	for rows.Next() {
		var m Metadata
		if err = rows.Scan(&m.ID, &m.ProjectID, &m.MaterialID, &m.Name, &m.Filename, &m.Version, &m.SHA256, &m.ByteLength, &m.CreatedAt); err != nil {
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
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.project_id,a.material_id,a.name,v.filename,encode(v.sha256,'hex'),octet_length(v.content),v.created_at,v.content FROM artifacts a JOIN artifact_versions v ON (a.project_id,a.id)=(v.project_id,v.artifact_id) WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, id, version).Scan(&out.ID, &out.ProjectID, &out.MaterialID, &out.Name, &out.Filename, &out.SHA256, &out.ByteLength, &out.CreatedAt, &out.Content)
	if err != nil {
		return Version{}, err
	}
	sum := sha256.Sum256(out.Content)
	if fmt.Sprintf("%x", sum[:]) != out.SHA256 {
		return Version{}, errors.New("artifact: stored content checksum mismatch")
	}
	if err = tx.Commit(); err != nil {
		return Version{}, err
	}
	return out, nil
}
