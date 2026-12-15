// Package catalog stores projects and their source material and evidence.
package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"

	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// Store is the catalog persistence boundary. The caller owns DB lifecycle.
type Store struct{ DB *sql.DB }

type Project struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Material struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Body     string     `json:"body"`
	SHA256   string     `json:"sha256"`
	Evidence []Evidence `json:"evidence"`
}

type Evidence struct {
	ID         int64  `json:"id"`
	MaterialID int64  `json:"material_id"`
	Note       string `json:"note"`
}

type Snapshot struct {
	Project   Project    `json:"project"`
	Materials []Material `json:"materials"`
}

func (s Store) check() error {
	if s.DB == nil {
		return errors.New("catalog: nil database")
	}
	return nil
}

func validText(v string, max int) bool {
	v = strings.TrimSpace(v)
	n := len(v) // Bounds persisted bytes as well as avoiding oversized UTF-8 values.
	return n > 0 && n <= max
}

func validActor(v string) bool {
	if !validText(v, 200) {
		return false
	}
	for _, r := range v {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		if strings.ContainsRune("@._:-", r) {
			continue
		}
		return false
	}
	return true
}

func (s Store) CreateProject(ctx context.Context, name string) (int64, error) {
	if err := s.check(); err != nil {
		return 0, err
	}
	if !validText(name, 200) {
		return 0, platform.ErrInvalid
	}
	actor := strings.TrimSpace(platform.Actor(ctx))
	if !validText(actor, 200) {
		return 0, errors.New("catalog: authenticated actor required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO projects(name) VALUES ($1) RETURNING id`, strings.TrimSpace(name)).Scan(&id); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO members(project_id, actor, role) VALUES ($1,$2,'owner')`, id, actor); err != nil {
		return 0, err
	}
	if err = platform.Audit(ctx, tx, id, "project.create", id); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (s Store) Grant(ctx context.Context, project int64, member, role string) error {
	if err := s.check(); err != nil {
		return err
	}
	member = strings.TrimSpace(member)
	role = strings.TrimSpace(role)
	if project <= 0 || !validActor(member) || (role != "editor" && role != "viewer") {
		return platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "owner"); err != nil {
		return err
	}
	// Owner rows cannot be downgraded by a grant, including on repeated calls.
	result, execErr := tx.ExecContext(ctx, `INSERT INTO members(project_id,actor,role) VALUES ($1,$2,$3) ON CONFLICT (project_id,actor) DO UPDATE SET role=EXCLUDED.role WHERE members.role <> 'owner'`, project, member, role)
	if execErr != nil {
		err = execErr
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return platform.ErrConflict
	}
	if err = platform.Audit(ctx, tx, project, "project.grant:"+role+":"+member, project); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) AddMaterial(ctx context.Context, project int64, name, body string) (int64, error) {
	if err := s.check(); err != nil {
		return 0, err
	}
	if err := validateMaterial(project, name, body); err != nil {
		return 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := addMaterial(ctx, tx, project, name, body)
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// AddMaterialTx adds and audits a material in the caller's transaction.
func AddMaterialTx(ctx context.Context, tx *sql.Tx, project int64, name, body string) (int64, error) {
	if err := validateMaterial(project, name, body); err != nil {
		return 0, err
	}
	return addMaterial(ctx, tx, project, name, body)
}

func validateMaterial(project int64, name, body string) error {
	if project <= 0 || !validText(name, 200) || len(body) > 1_000_000 {
		return platform.ErrInvalid
	}
	return nil
}

func addMaterial(ctx context.Context, tx *sql.Tx, project int64, name, body string) (int64, error) {
	if err := platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO materials(project_id,name,body) VALUES ($1,$2,$3) RETURNING id`, project, strings.TrimSpace(name), body).Scan(&id); err != nil {
		return 0, err
	}
	if err := platform.Audit(ctx, tx, project, "material.add", id); err != nil {
		return 0, err
	}
	return id, nil
}

func (s Store) AddEvidence(ctx context.Context, project, material int64, note string) (int64, error) {
	if err := s.check(); err != nil {
		return 0, err
	}
	if project <= 0 || material <= 0 || !validText(note, 4000) {
		return 0, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return 0, err
	}
	var id int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO evidence(project_id,material_id,note) VALUES ($1,$2,$3) RETURNING id`, project, material, strings.TrimSpace(note)).Scan(&id); err != nil {
		return 0, err
	}
	if err = platform.Audit(ctx, tx, project, "evidence.add", id); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (s Store) Show(ctx context.Context, project int64) (Snapshot, error) {
	var out Snapshot
	if err := s.check(); err != nil {
		return out, err
	}
	if project <= 0 {
		return out, platform.ErrInvalid
	}
	// A stable snapshot makes the multi-query catalog view internally consistent.
	// This remains read-write because Authorize takes a PostgreSQL row share lock.
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT id,name FROM projects WHERE id=$1`, project).Scan(&out.Project.ID, &out.Project.Name); err != nil {
		return out, err
	}
	out.Materials = []Material{}
	rows, err := tx.QueryContext(ctx, `SELECT id,name,body FROM materials WHERE project_id=$1 ORDER BY id`, project)
	if err != nil {
		return out, err
	}
	byID := make(map[int64]int)
	for rows.Next() {
		var m Material
		if err = rows.Scan(&m.ID, &m.Name, &m.Body); err != nil {
			rows.Close()
			return out, err
		}
		m.Evidence = []Evidence{}
		byID[m.ID] = len(out.Materials)
		m.SHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(m.Body)))
		out.Materials = append(out.Materials, m)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT id,material_id,note FROM evidence WHERE project_id=$1 ORDER BY id`, project)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var e Evidence
		if err = rows.Scan(&e.ID, &e.MaterialID, &e.Note); err != nil {
			rows.Close()
			return out, err
		}
		idx, ok := byID[e.MaterialID]
		if !ok {
			rows.Close()
			return out, fmt.Errorf("catalog: evidence %d references missing material", e.ID)
		}
		out.Materials[idx].Evidence = append(out.Materials[idx].Evidence, e)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	if err = tx.Commit(); err != nil {
		return Snapshot{}, err
	}
	return out, nil
}
