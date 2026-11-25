package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

// Init installs v1 atomically in a dedicated empty schema.
func Init(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(5270145023)"); err != nil {
		return err
	}
	var known bool
	if err = tx.QueryRowContext(ctx, "SELECT to_regclass('aegis_version') IS NOT NULL").Scan(&known); err != nil {
		return err
	}
	if known {
		var v int
		if err = tx.QueryRowContext(ctx, "SELECT version FROM aegis_version").Scan(&v); err != nil {
			return err
		}
		if v != 1 {
			return errors.New("unsupported AEGIS schema version")
		}
		return tx.Commit()
	}
	var occupied bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relkind IN ('r','p','v','m','S','f'))").Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return errors.New("AEGIS needs a dedicated empty schema")
	}
	for _, ddl := range []string{catalog.Schema, platform.Schema, workflow.Schema, "CREATE TABLE aegis_version(version integer PRIMARY KEY CHECK(version=1)); INSERT INTO aegis_version VALUES(1)"} {
		if _, err = tx.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	return tx.Commit()
}
