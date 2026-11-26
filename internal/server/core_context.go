package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerCoreContext(add routeAdder, db *sql.DB, blobs artifact.Store) {
	store := contextmanager.Store{DB: db, Artifacts: blobs}
	const base = "/v1/projects/{project}/context-snapshots"
	add("POST "+base, 201, func(r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, platform.ErrInvalid
		}
		var req contextmanager.PrepareRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			return nil, platform.ErrInvalid
		}
		if dec.Decode(new(any)) != io.EOF {
			return nil, platform.ErrInvalid
		}
		receipt, _, err := store.Prepare(r.Context(), pathID(r, "project"), req)
		return receipt, err
	})
	add("GET "+base+"/{snapshot}", 200, func(r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, platform.ErrInvalid
		}
		p, id := pathID(r, "project"), pathID(r, "snapshot")
		if p <= 0 || id <= 0 {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		if err = authorizeSnapshotGeneration(r, tx, p, id); err != nil {
			return nil, err
		}
		return snapshotReceipt(r.Context(), tx, p, id)
	})
	add("GET "+base+"/{snapshot}/items", 200, func(r *http.Request) (any, error) {
		p, id := pathID(r, "project"), pathID(r, "snapshot")
		if p <= 0 || id <= 0 {
			return nil, platform.ErrInvalid
		}
		after, limit, err := pageArgs(r)
		if err != nil {
			return nil, err
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		if err = authorizeSnapshotGeneration(r, tx, p, id); err != nil {
			return nil, err
		}
		var exists bool
		if err = tx.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM context_snapshots WHERE project_id=$1 AND id=$2 AND state='ready')`, p, id).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, sql.ErrNoRows
		}
		rows, err := tx.QueryContext(r.Context(), `SELECT ordinal,source_ref,original_sha256,representation,range_start,range_end,derived_sha256,content,omission_reason,rank,hit_reason,coalesce(rank_reason,''),CASE WHEN rank_reason IS NULL THEN 0 ELSE coalesce(cardinality(material_members),1) END FROM context_snapshot_items WHERE project_id=$1 AND snapshot_id=$2 AND ordinal>$3 ORDER BY ordinal LIMIT $4`, p, id, after, limit+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		type rowItem struct {
			RankReason         string          `json:"rank_reason,omitempty"`
			GroupSize          int             `json:"group_size,omitempty"`
			ContentGroupSHA256 string          `json:"content_group_sha256,omitempty"`
			Ordinal            int             `json:"ordinal"`
			SourceRef          json.RawMessage `json:"source_ref"`
			OriginalSHA256     string          `json:"original_sha256"`
			Representation     string          `json:"representation"`
			RangeStart         *int64          `json:"range_start"`
			RangeEnd           *int64          `json:"range_end"`
			DerivedSHA256      *string         `json:"derived_sha256"`
			Content            *string         `json:"content"`
			OmissionReason     *string         `json:"omission_reason"`
			Rank               int             `json:"rank"`
			HitReason          string          `json:"hit_reason"`
		}
		items := []rowItem{}
		for rows.Next() {
			var it rowItem
			var start, end sql.NullInt64
			var derived, content, omission sql.NullString
			if err = rows.Scan(&it.Ordinal, &it.SourceRef, &it.OriginalSHA256, &it.Representation, &start, &end, &derived, &content, &omission, &it.Rank, &it.HitReason, &it.RankReason, &it.GroupSize); err != nil {
				return nil, err
			}
			if it.GroupSize > 0 {
				it.ContentGroupSHA256 = it.OriginalSHA256
			}
			if start.Valid {
				x := start.Int64
				it.RangeStart = &x
			}
			if end.Valid {
				x := end.Int64
				it.RangeEnd = &x
			}
			if derived.Valid {
				x := derived.String
				it.DerivedSHA256 = &x
			}
			if content.Valid {
				x := content.String
				it.Content = &x
			}
			if omission.Valid {
				x := omission.String
				it.OmissionReason = &x
			}
			items = append(items, it)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		var next any
		if len(items) > limit {
			items = items[:limit]
			next = items[len(items)-1].Ordinal
		}
		return map[string]any{"items": items, "next_after": next}, nil
	})
	add("GET "+base+"/{snapshot}/items/{ordinal}/sources", 200, groupSources(db))
}

func authorizeSnapshotGeneration(r *http.Request, tx *sql.Tx, project, id int64) error {
	var saved, current int64
	actor := platform.Actor(r.Context())
	if err := tx.QueryRowContext(r.Context(), `SELECT actor_generation FROM context_snapshots WHERE project_id=$1 AND id=$2 AND actor=$3`, project, id, actor).Scan(&saved); err != nil {
		return err
	}
	if err := tx.QueryRowContext(r.Context(), `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present=true`, project, actor).Scan(&current); err != nil {
		return platform.ErrForbidden
	}
	if saved != current {
		return platform.ErrForbidden
	}
	return nil
}
func snapshotReceipt(ctx context.Context, tx *sql.Tx, p, id int64) (any, error) {
	var out contextmanager.SnapshotReceipt
	var window, input, reserve, margin int
	err := tx.QueryRowContext(ctx, `SELECT CASE WHEN policy_version>1 THEN policy_version ELSE 0 END,index_watermark::text,tokenizer_ref,window_tokens,input_tokens,output_reserve,safety_margin,measurement FROM context_snapshots WHERE project_id=$1 AND id=$2 AND state='ready'`, p, id).Scan(&out.RetrievalPolicyVersion, &out.IndexWatermark, &out.TokenizerRef, &window, &input, &reserve, &margin, &out.Budget.Measurement)
	if err != nil {
		return nil, err
	}
	out.ContractVersion = 1
	out.ID = id
	out.State = "ready"
	out.Budget = contextmanager.Budget{Window: window, InputTokens: input, OutputReserve: reserve, SafetyMargin: margin, Measurement: out.Budget.Measurement}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM context_snapshot_items WHERE project_id=$1 AND snapshot_id=$2 AND content IS NOT NULL`, p, id).Scan(&out.SelectedCount); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
