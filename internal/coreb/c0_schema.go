package coreb

import (
	"context"
	"database/sql"
	"fmt"
)

// EnsureCoreC0Tx installs all Core-C.0 components after the base migrations
// and semantic v1 have been installed in the same transaction.
func EnsureCoreC0Tx(ctx context.Context, tx *sql.Tx) error {
	if err := EnsureSchemaTx(ctx, tx); err != nil {
		return fmt.Errorf("install Core-B schema: %w", err)
	}
	if err := ensureBindings(ctx, tx); err != nil {
		return err
	}
	if err := CheckSchemaTx(ctx, tx); err != nil {
		return err
	}
	return checkBindings(ctx, tx)
}

// CheckCoreC0 verifies all C.0 components without changing the database.
func CheckCoreC0(ctx context.Context, db *sql.DB) error {
	if err := CheckSchema(ctx, db); err != nil {
		return err
	}
	return checkBindings(ctx, db)
}

// CheckSchemaTx performs the same read-only Core-B completeness check within
// the migration transaction, before the transaction is committed.
func CheckSchemaTx(ctx context.Context, tx *sql.Tx) error {
	return checkCoreBSchema(ctx, tx)
}
