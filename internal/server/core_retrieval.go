package server

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// The cursor is a one-based ordinal inside the captured membership, independent
// of material IDs. The originating actor and membership generation guard every page.
func groupSources(db *sql.DB) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		ctx := r.Context()
		p, snapshot, ordinal := pathID(r, "project"), pathID(r, "snapshot"), pathID(r, "ordinal")
		after, limit, err := pageArgs(r)
		if err != nil || p <= 0 || snapshot <= 0 || ordinal <= 0 {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
			return nil, err
		}
		if err = authorizeSnapshotGeneration(r, tx, p, snapshot); err != nil {
			return nil, err
		}
		type entry struct {
			Source contextmanager.SourceRef `json:"source_ref"`
			Digest string                   `json:"original_sha256"`
			Name   string                   `json:"name,omitempty"`
		}
		items := []entry{}
		// PostgreSQL array subscripts are 32-bit. The largest possible captured
		// membership therefore cannot have an element after this cursor. Check
		// the ordinal's existence before returning a valid empty page.
		if after >= 2147483647 {
			var exists bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM context_snapshot_items WHERE project_id=$1 AND snapshot_id=$2 AND ordinal=$3)`, p, snapshot, ordinal).Scan(&exists); err != nil {
				return nil, err
			}
			if !exists {
				return nil, sql.ErrNoRows
			}
			if err = tx.Commit(); err != nil {
				return nil, err
			}
			return map[string]any{"items": items, "next_after": nil}, nil
		}
		// Read the snapshot row and only the requested material slice in one
		// round trip. The lateral slice is bounded by pageArgs' limit; the
		// materials join remains project-scoped so stale/corrupt IDs fail closed.
		rows, err := tx.QueryContext(ctx, `SELECT i.source_ref,i.original_sha256,
      coalesce(cardinality(i.material_members),0),m.id,m.name
      FROM context_snapshot_items i
      LEFT JOIN LATERAL unnest(CASE WHEN $4::bigint>=coalesce(cardinality(i.material_members),0) THEN ARRAY[]::bigint[] ELSE
        i.material_members[($4::bigint+1)::int:least($4::bigint+$5,cardinality(i.material_members))::int] END) WITH ORDINALITY k(id,pos) ON true
      LEFT JOIN materials m ON m.project_id=$1 AND m.id=k.id
      WHERE i.project_id=$1 AND i.snapshot_id=$2 AND i.ordinal=$3
      ORDER BY k.pos`, p, snapshot, ordinal, after, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var digest string
		var count int
		found := false
		for rows.Next() {
			found = true
			var raw []byte
			var id sql.NullInt64
			var name sql.NullString
			if err = rows.Scan(&raw, &digest, &count, &id, &name); err != nil {
				return nil, err
			}
			if count == 0 {
				if after == 0 {
					var ref contextmanager.SourceRef
					if err = json.Unmarshal(raw, &ref); err != nil {
						return nil, err
					}
					items = append(items, entry{Source: ref, Digest: digest})
				}
				continue
			}
			if !id.Valid || !name.Valid {
				if int64(count) <= after {
					continue
				}
				return nil, sql.ErrNoRows
			}
			items = append(items, entry{Source: contextmanager.SourceRef{Kind: "material", ID: id.Int64, SHA256: digest}, Digest: digest, Name: name.String})
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if !found {
			return nil, sql.ErrNoRows
		}
		var next any
		if int64(count) > after+int64(len(items)) && len(items) > 0 {
			next = after + int64(len(items))
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"items": items, "next_after": next}, nil
	}
}
