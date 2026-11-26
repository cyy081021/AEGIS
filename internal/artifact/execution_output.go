package artifact

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// RecordOutputTx registers bounded capture bytes in the executor's terminal transaction.
// The caller has already fenced the execution and authorized the project.
func RecordOutputTx(ctx context.Context, tx *sql.Tx, project, material int64, label string, data []byte) (Metadata, error) {
	if !validLabel(label, 80) || len(data) > MaxBytes {
		return Metadata{}, platform.ErrInvalid
	}
	var id int64
	var name string
	err := tx.QueryRowContext(ctx, `INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES($1,$2,$3||'-'||gen_random_uuid()::text,1) RETURNING id,name`, project, material, label).Scan(&id, &name)
	if err != nil {
		return Metadata{}, err
	}
	return putVersion(ctx, tx, project, id, material, name, 1, label, data)
}
