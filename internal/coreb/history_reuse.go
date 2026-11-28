package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type HistoryGrantRequest struct {
	RequestKey string `json:"request_key"`
	Source     int64  `json:"source_conversation_id"`
	Version    int64  `json:"summary_version"`
	Digest     string `json:"summary_sha256"`
}

type HistoryGrant struct {
	ID          int64  `json:"id"`
	Destination int64  `json:"destination_id"`
	Source      int64  `json:"source_conversation_id"`
	Version     int64  `json:"summary_version"`
	Digest      string `json:"summary_sha256"`
	Revoked     bool   `json:"revoked"`
}

var summaryDigestPattern = regexp.MustCompile("^[0-9a-f]{64}$")

// The member and epoch locks share the transaction with each read or publication.
// A newly granted membership cannot authorize a previous private conversation.
func privateHistoryEpoch(ctx context.Context, tx *sql.Tx, p, conv int64) (int64, error) {
	var gen int64
	err := tx.QueryRowContext(ctx, `SELECT e.generation FROM coreb_conversations c
	  JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(c.project_id,c.actor,c.actor_generation)
	  WHERE c.project_id=$1 AND c.id=$2 AND c.actor=$3 AND e.present FOR SHARE OF e`, p, conv, platform.Actor(ctx)).Scan(&gen)
	return gen, err
}

func readHistoryGrant(ctx context.Context, tx *sql.Tx, p, dest, id int64) (HistoryGrant, error) {
	var g HistoryGrant
	err := tx.QueryRowContext(ctx, `SELECT g.id,g.destination_id,g.source_id,g.summary_version,g.summary_sha256,g.revoked_at IS NOT NULL
	  FROM coreb_history_grants g
	  JOIN coreb_conversations src ON (src.project_id,src.id,src.actor,src.actor_generation)=(g.project_id,g.source_id,g.actor,g.actor_generation)
	  JOIN coreb_conversations dst ON (dst.project_id,dst.id,dst.actor,dst.actor_generation)=(g.project_id,g.destination_id,g.actor,g.actor_generation)
	  JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(g.project_id,g.actor,g.actor_generation) AND e.present
	  WHERE g.project_id=$1 AND g.destination_id=$2 AND g.id=$3 AND g.actor=$4 FOR SHARE OF g,e`,
		p, dest, id, platform.Actor(ctx)).Scan(&g.ID, &g.Destination, &g.Source, &g.Version, &g.Digest, &g.Revoked)
	return g, err
}

func (s Store) GrantHistory(ctx context.Context, p, dest int64, q HistoryGrantRequest) (HistoryGrant, error) {
	var g HistoryGrant
	if p < 1 || dest < 1 || q.Source < 1 || dest == q.Source || q.Version < 1 || !validKey(q.RequestKey) || !summaryDigestPattern.MatchString(q.Digest) {
		return g, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return g, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return g, err
	}
	gen, err := privateHistoryEpoch(ctx, tx, p, dest)
	if err != nil {
		return g, err
	}
	if _, err = privateHistoryEpoch(ctx, tx, p, q.Source); err != nil {
		return g, err
	}
	summary, err := s.verifyHistorySummaryTx(ctx, tx, p, q.Source, q.Version)
	if err != nil {
		return g, err
	}
	if summary.Digest != q.Digest {
		return g, platform.ErrConflict
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO coreb_history_grants(project_id,destination_id,source_id,summary_version,summary_sha256,actor,actor_generation,request_key)
	  VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING RETURNING id`, p, dest, q.Source, q.Version, q.Digest, platform.Actor(ctx), gen, q.RequestKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM coreb_history_grants WHERE project_id=$1 AND destination_id=$2 AND request_key=$3`, p, dest, q.RequestKey).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return g, platform.ErrConflict
		}
	} else if err == nil {
		err = platform.Audit(ctx, tx, p, "coreb.history.grant", id)
	}
	if err != nil {
		return g, err
	}
	g, err = readHistoryGrant(ctx, tx, p, dest, id)
	if err != nil {
		return g, err
	}
	if g.Source != q.Source || g.Version != q.Version || g.Digest != q.Digest {
		return g, platform.ErrConflict
	}
	if g.Revoked {
		return g, platform.ErrForbidden
	}
	return g, tx.Commit()
}

func (s Store) resolveHistoryGrant(ctx context.Context, tx *sql.Tx, p, dest, id int64) (HistoryGrant, HistorySummary, error) {
	g, err := readHistoryGrant(ctx, tx, p, dest, id)
	if err != nil {
		return g, HistorySummary{}, err
	}
	if g.Revoked {
		return g, HistorySummary{}, platform.ErrForbidden
	}
	summary, err := s.verifyHistorySummaryTx(ctx, tx, p, g.Source, g.Version)
	if err != nil {
		return g, HistorySummary{}, err
	}
	if summary.Digest != g.Digest {
		return g, HistorySummary{}, platform.ErrConflict
	}
	return g, summary, nil
}

func (s Store) ReadHistoryGrant(ctx context.Context, p, dest, id int64) (any, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return nil, err
	}
	g, sum, err := s.resolveHistoryGrant(ctx, tx, p, dest, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"grant": g, "summary": sum}, tx.Commit()
}

func (s Store) historyImportMessage(ctx context.Context, tx *sql.Tx, p, dest, id int64) (agentruntime.Message, error) {
	g, sum, err := s.resolveHistoryGrant(ctx, tx, p, dest, id)
	if err != nil {
		return agentruntime.Message{}, err
	}
	payload, err := json.Marshal(map[string]any{"representation": "history_summary", "trust": "unreviewed_conversation", "grant_id": g.ID,
		"source_conversation_id": g.Source, "summary_version": g.Version, "summary_sha256": g.Digest, "through_seq": sum.ThroughSeq, "content": sum.Content})
	return agentruntime.Message{Role: "user", Content: string(payload)}, err
}

func (s Store) RevokeHistoryGrant(ctx context.Context, p, dest, id int64) (HistoryGrant, error) {
	var g HistoryGrant
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return g, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return g, err
	}
	if _, err = privateHistoryEpoch(ctx, tx, p, dest); err != nil {
		return g, err
	}
	// Update first to serialize concurrent revokes; a share-to-update lock upgrade
	// on two concurrent copies of the grant would instead create a deadlock.
	res, err := tx.ExecContext(ctx, `UPDATE coreb_history_grants SET revoked_at=clock_timestamp()
		WHERE project_id=$1 AND destination_id=$2 AND id=$3 AND actor=$4 AND revoked_at IS NULL`, p, dest, id, platform.Actor(ctx))
	if err != nil {
		return g, err
	}
	g, err = readHistoryGrant(ctx, tx, p, dest, id)
	if err != nil {
		return g, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return g, err
	}
	if n == 0 {
		return g, tx.Commit()
	}
	if err = platform.Audit(ctx, tx, p, "coreb.history.revoke", id); err != nil {
		return g, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.invocation_id FROM coreb_history_dependencies d JOIN coreb_invocations i ON(i.project_id,i.id)=(d.project_id,d.invocation_id)
		WHERE d.project_id=$1 AND d.grant_id=$2 AND i.state='running'`, p, id)
	if err != nil {
		return g, err
	}
	var running []int64
	for rows.Next() {
		var i int64
		if err = rows.Scan(&i); err != nil {
			rows.Close()
			return g, err
		}
		running = append(running, i)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return g, err
	}
	rows.Close()
	if err = tx.Commit(); err != nil {
		return g, err
	}
	for _, i := range running {
		if s.cancels != nil {
			if cancel, ok := s.cancels.Load(i); ok {
				cancel.(context.CancelFunc)()
			}
		}
	}
	return g, nil
}

// A restarted accepted turn may have outlived its original source or grant.
// Rebuild the direct imported message at its original position (immediately
// before the current fixed citations and user question) before provider I/O.
func (s Store) verifyWireImport(ctx context.Context, tx *sql.Tx, p pending, raw []byte, sourceCount int) (string, error) {
	var grant int64
	err := tx.QueryRowContext(ctx, `SELECT grant_id FROM coreb_history_dependencies
		WHERE project_id=$1 AND invocation_id=$2 AND direct_use`, p.project, p.invocation).Scan(&grant)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var msgs []agentruntime.Message
	if json.Unmarshal(raw, &msgs) != nil {
		return "input_changed", nil
	}
	idx := len(msgs) - sourceCount - 2
	if idx < 1 || idx >= len(msgs) {
		return "input_changed", nil
	}
	expected, selected, err := s.rebuildHistoryImport(ctx, tx, p.project, p.conversation, grant, msgs[idx].Content)
	if invalidHistoryInput(err) {
		return "input_changed", nil
	}
	if err != nil {
		return "", err
	}
	if msgs[idx] != expected {
		return "input_changed", nil
	}
	if selected.grant.ID != 0 {
		var profile string
		err = tx.QueryRowContext(ctx, `SELECT m.result_profile FROM coreb_conversations c
			JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
			WHERE c.project_id=$1 AND c.id=$2`, p.project, p.conversation).Scan(&profile)
		if err != nil {
			return "", err
		}
		if !supportsHistorySources(profile) {
			return "input_changed", nil
		}
		return s.verifyTurnSourceSet(ctx, tx, p, msgs, sourceCount, profile == agentruntime.DocumentReview, selected)
	}
	return "", nil
}
