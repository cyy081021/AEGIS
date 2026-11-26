package coreb

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const invocationHistoryIDs = `SELECT grant_id FROM coreb_history_dependencies WHERE project_id=$1 AND invocation_id=$2`
const conversationHistoryIDs = `SELECT d.grant_id FROM coreb_history_dependencies d
	JOIN coreb_invocations i ON (i.project_id,i.id)=(d.project_id,d.invocation_id)
	WHERE i.project_id=$1 AND i.conversation_id=$2 AND ($4::bigint=0 OR i.user_seq<=$4)`

// The two ID selectors are internal SQL constants. Test all dependencies (also
// prerequisites inherited from another summary), not just currently active ones.
func checkHistoryDependencies(ctx context.Context, tx *sql.Tx, ids string, args ...any) error {
	rows, err := tx.QueryContext(ctx, `SELECT g.revoked_at IS NULL AND g.actor=$3 AND
		EXISTS (SELECT FROM coreb_conversations s,coreb_conversations d,project_member_epochs e
		WHERE (s.project_id,s.id,s.actor,s.actor_generation)=(g.project_id,g.source_id,g.actor,g.actor_generation)
		AND (d.project_id,d.id,d.actor,d.actor_generation)=(g.project_id,g.destination_id,g.actor,g.actor_generation)
		AND (e.project_id,e.actor,e.generation)=(g.project_id,g.actor,g.actor_generation) AND e.present)
		FROM coreb_history_grants g WHERE g.project_id=$1 AND g.id IN (`+ids+`) ORDER BY g.id FOR SHARE OF g`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var live bool
		if err = rows.Scan(&live); err != nil {
			return err
		}
		if !live {
			return platform.ErrForbidden
		}
	}
	return rows.Err()
}

// These checks supplement existing private-owner, project and generation checks.
// A whole-conversation response cannot expose an assistant draft after consent expires.
func CheckConversationHistoryAccess(ctx context.Context, tx *sql.Tx, p, conversation, throughSeq int64) error {
	return checkHistoryDependencies(ctx, tx, conversationHistoryIDs, p, conversation, platform.Actor(ctx), throughSeq)
}

func CheckInvocationHistoryAccess(ctx context.Context, tx *sql.Tx, p, invocation int64) error {
	return checkHistoryDependencies(ctx, tx, invocationHistoryIDs, p, invocation, platform.Actor(ctx))
}

func recordInvocationHistoryUse(ctx context.Context, tx *sql.Tx, p, conversation, seq, invocation, directGrant int64) error {
	// A later answer or summary can contain an earlier imported passage. Materialize
	// its exact consent prerequisites, so revocation reaches every derived receipt.
	// Only succeeded turns can contribute an assistant answer to a v2 transcript.
	_, err := tx.ExecContext(ctx, `WITH ancestry(id) AS (
		SELECT d.grant_id FROM coreb_invocations i JOIN coreb_history_dependencies d
			ON (d.project_id,d.invocation_id)=(i.project_id,i.id)
		WHERE i.project_id=$1 AND i.conversation_id=$2 AND i.user_seq<$3 AND i.state='succeeded'
		UNION SELECT d.grant_id FROM coreb_history_grants g
			JOIN coreb_history_summaries s ON (s.project_id,s.conversation_id,s.version)=(g.project_id,g.source_id,g.summary_version)
			JOIN coreb_invocations i ON (i.project_id,i.conversation_id)=(s.project_id,s.conversation_id)
			JOIN coreb_history_dependencies d ON (d.project_id,d.invocation_id)=(i.project_id,i.id)
			WHERE g.project_id=$1 AND g.destination_id=$2 AND g.id=$5 AND i.user_seq<=s.through_seq AND i.state='succeeded'
		UNION SELECT $5::bigint WHERE $5>0)
	  INSERT INTO coreb_history_dependencies(project_id,invocation_id,grant_id,direct_use)
		SELECT $1,$4,id,id=$5 FROM ancestry`, p, conversation, seq, invocation, directGrant)
	if err != nil {
		return err
	}
	return CheckInvocationHistoryAccess(ctx, tx, p, invocation)
}

type HistoryReference struct {
	Grant       int64  `json:"grant_id"`
	Source      int64  `json:"source_conversation_id"`
	Destination int64  `json:"destination_id"`
	Version     int64  `json:"summary_version"`
	Digest      string `json:"summary_sha256"`
	Direct      bool   `json:"direct_use"`
}

// Called after the private invocation and current consent epochs have been checked.
func HistoryReferences(ctx context.Context, tx *sql.Tx, p, invocation int64) ([]HistoryReference, error) {
	rows, err := tx.QueryContext(ctx, `SELECT g.id,g.source_id,g.destination_id,g.summary_version,g.summary_sha256,d.direct_use
		FROM coreb_history_dependencies d JOIN coreb_history_grants g ON(g.project_id,g.id)=(d.project_id,d.grant_id)
		WHERE d.project_id=$1 AND d.invocation_id=$2 ORDER BY d.direct_use DESC,g.id`, p, invocation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryReference
	for rows.Next() {
		var ref HistoryReference
		if err = rows.Scan(&ref.Grant, &ref.Source, &ref.Destination, &ref.Version, &ref.Digest, &ref.Direct); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
