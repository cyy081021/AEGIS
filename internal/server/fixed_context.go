package server

import (
	"database/sql"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func registerFixedContext(add routeAdder, db *sql.DB, blobs artifact.Store) {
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
	const v2 = "/v2/projects/{project}/fixed-context-snapshots"
	add("POST "+v2, 201, func(r *http.Request) (any, error) {
		var q contextmanager.PinRequestV2
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		ctx := r.Context()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		s, err := contextmanager.FreezeV2(ctx, tx, pathID(r, "project"), q, blobs)
		if err != nil {
			return nil, err
		}
		return s, tx.Commit()
	})
	read := func(r *http.Request) (any, error) {
		ctx := r.Context()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		snapshot, err := contextmanager.LoadFixed(ctx, tx, pathID(r, "project"), pathID(r, "snapshot"), blobs)
		if err != nil {
			return nil, err
		}
		return snapshot, tx.Commit()
	}
	add("GET "+root+"/{snapshot}", 200, read)
	add("GET "+v2+"/{snapshot}", 200, read)
}
