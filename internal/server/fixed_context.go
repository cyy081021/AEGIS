package server

import (
	"database/sql"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func registerFixedContext(add routeAdder, db *sql.DB) {
	const root = "/v1/projects/{project}/fixed-context-snapshots"
	add("POST "+root, 201, func(r *http.Request) (any, error) {
		var req contextmanager.PinRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		ctx := r.Context()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		snapshot, err := contextmanager.Freeze(ctx, tx, pathID(r, "project"), req)
		if err != nil {
			return nil, err
		}
		return snapshot, tx.Commit()
	})
	add("GET "+root+"/{snapshot}", 200, func(r *http.Request) (any, error) {
		ctx := r.Context()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		snapshot, err := contextmanager.LoadFixed(ctx, tx, pathID(r, "project"), pathID(r, "snapshot"))
		if err != nil {
			return nil, err
		}
		return snapshot, tx.Commit()
	})
}
