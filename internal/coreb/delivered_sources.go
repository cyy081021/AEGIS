package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// DeliveredFixedCitations reads a successful private invocation under the
// caller's current membership. Reuse history's reconstruction of optional
// ranges and effective messages before lending a citation to another record.
func (s Store) DeliveredFixedCitations(ctx context.Context, tx *sql.Tx, project, conversation, invocation, snapshot int64) ([]contextmanager.ResearchCitation, error) {
	return s.deliveredFixedCitations(ctx, tx, project, conversation, invocation, snapshot, "succeeded")
}

// RejectedFixedCitations is read-only provenance for a rejected correction
// candidate. It never turns the rejected output into admissible evidence.
func (s Store) RejectedFixedCitations(ctx context.Context, tx *sql.Tx, project, conversation, invocation, snapshot int64) ([]contextmanager.ResearchCitation, error) {
	return s.deliveredFixedCitations(ctx, tx, project, conversation, invocation, snapshot, "invalid_output")
}

func (s Store) deliveredFixedCitations(ctx context.Context, tx *sql.Tx, project, conversation, invocation, snapshot int64, state string) ([]contextmanager.ResearchCitation, error) {
	epoch, err := platform.MemberEpoch(ctx, tx, project, platform.Actor(ctx), "viewer")
	if err != nil {
		return nil, err
	}
	var turn originalTurn
	var tail, allRaw []byte
	var hashOK, refsOK bool
	err = tx.QueryRowContext(ctx, `SELECT i.context_digest,i.user_data,i.budget_plan,u.content,
		i.input_sha256=encode(sha256(convert_to(i.effective_messages,'UTF8')),'hex'),
		coalesce((SELECT jsonb_agg(entry-'content' ORDER BY ord)
			FROM jsonb_array_elements(i.user_data::jsonb) WITH ORDINALITY AS entries(entry,ord)), '[]'::jsonb)=i.source_refs,
		jsonb_path_query_array(i.effective_messages::jsonb,'$[last - $count to last]',jsonb_build_object('count',i.source_count)),
		i.effective_messages,
		m.result_profile IN ('document-review','document-feedback')
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
		JOIN coreb_messages u ON (u.project_id,u.conversation_id,u.seq)=(i.project_id,i.conversation_id,i.user_seq)
		JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
		WHERE (i.project_id,i.conversation_id,i.id,b.snapshot_id)=($1,$2,$3,$4)
		  AND c.actor=$5 AND c.actor_generation=$6 AND i.actor_generation=$6 AND u.role='user'
		  AND i.state=$7 AND coalesce(i.result_use_contract,'')=''`,
		project, conversation, invocation, snapshot, platform.Actor(ctx), epoch, state).
		Scan(&turn.contextSHA, &turn.data, &turn.plan, &turn.user, &hashOK, &refsOK, &tail, &allRaw, &turn.document)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Reason(platform.ErrForbidden, "ledger_invocation_unavailable")
	}
	if err != nil {
		return nil, err
	}
	if !hashOK || !refsOK || json.Unmarshal(tail, &turn.tail) != nil || json.Unmarshal(allRaw, &turn.allMessages) != nil {
		return nil, platform.Reason(platform.ErrConflict, "ledger_delivery_mismatch")
	}
	if err := CheckInvocationHistoryAccess(ctx, tx, project, invocation); err != nil {
		return nil, err
	}
	fixed, err := contextmanager.LoadFixed(ctx, tx, project, snapshot, s.Blobs)
	if err != nil {
		return nil, err
	}
	if contextmanager.HasSignedReferences(fixed.TypedSources) {
		return nil, platform.ErrForbidden
	}
	if _, _, err := checkHistorySources(&turn, fixed); err != nil {
		return nil, platform.Reason(platform.ErrConflict, "ledger_delivery_mismatch")
	}
	citations := make([]contextmanager.ResearchCitation, 0, len(turn.citations))
	for _, entry := range turn.citations {
		citations = append(citations, contextmanager.ResearchCitation{Index: entry.Citation, Source: entry.ResolvedFixedSource})
	}
	return citations, nil
}
