package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const historyHandoffContract = "context-history-handoff@1"

type HistoryHandoffQuery struct {
	Invocation int64
	Citation   int64
	MessageSeq int64
	Unknown    int64
}

type handoffLocator struct {
	Grant      int64  `json:"grant_id"`
	Source     int64  `json:"source_conversation_id"`
	Version    int64  `json:"summary_version"`
	SummarySHA string `json:"summary_sha256"`
	Invocation int64  `json:"invocation_id"`
	InputSHA   string `json:"input_sha256"`
}

type handoffGoal struct {
	ID      int64  `json:"manifest_id"`
	Version int64  `json:"manifest_version"`
	Goal    string `json:"configured_goal"`
}

type handoffSource struct {
	Index int `json:"historical_citation"`
	contextmanager.FixedSourceV2
	Name       string                             `json:"name"`
	ByteLength int64                              `json:"original_bytes"`
	Output     *contextmanager.FixedOutputRef     `json:"output,omitempty"`
	Lineage    []contextmanager.FixedSourceParent `json:"lineage,omitempty"`
	Content    *string                            `json:"content,omitempty"`
}

type handoffUnknown struct {
	Invocation int64  `json:"invocation_id"`
	UserSeq    int64  `json:"user_seq"`
	State      string `json:"state"`
}

type handoffView struct {
	Contract        string                             `json:"contract"`
	Scope           string                             `json:"scope"`
	Locator         handoffLocator                     `json:"origin"`
	SourceGoal      handoffGoal                        `json:"source_manifest"`
	DestinationGoal handoffGoal                        `json:"destination_manifest"`
	State           *contextmanager.HistoricalResearch `json:"historical_research"`
	Unknown         *handoffUnknown                    `json:"unknown_invocation,omitempty"`
	Messages        []historyMessageRef                `json:"original_messages"`
	Sources         []handoffSource                    `json:"sources"`
}

// ReadHistoryHandoff projects one pinned parent of an explicit C.2 grant.
// It never appends context to the destination or issues action permissions.
func (s Store) ReadHistoryHandoff(ctx context.Context, p, dest, id int64, q HistoryHandoffQuery) (any, error) {
	if p < 1 || dest < 1 || id < 1 || q.Invocation < 0 || q.Citation < 0 || q.MessageSeq < 0 || q.Unknown < 0 ||
		(q.Citation > 0 && q.MessageSeq > 0) || (q.Unknown > 0 && (q.Citation > 0 || q.MessageSeq > 0)) {
		return nil, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return nil, err
	}
	ctx, walk := historyWalkFor(ctx)
	g, summary, err := s.resolveHistoryGrant(ctx, tx, p, dest, id)
	if err != nil {
		return nil, err
	}
	if len(summary.Parents) == 0 {
		return nil, platform.ErrConflict
	}
	if q.Invocation == 0 {
		q.Invocation = summary.Parents[len(summary.Parents)-1].Invocation
	}
	for _, parent := range summary.Parents {
		if parent.Invocation != q.Invocation {
			continue
		}
		if q.Citation != 0 {
			turn := walk.sources[summaryKey{p, g.Source, g.Version}][parent.Invocation]
			for _, src := range turn.citations {
				if int64(src.Citation) == q.Citation {
					item := handoffSourceItem(src)
					if src.Representation != "metadata" && src.Range != nil {
						item.Content = &src.Content
					}
					origin := handoffLocator{g.ID, g.Source, g.Version, g.Digest, parent.Invocation, parent.InputSHA}
					return map[string]any{"contract": historyHandoffContract, "origin": origin, "source": item}, tx.Commit()
				}
			}
			return nil, sql.ErrNoRows
		}
		result, err := readHandoffParent(ctx, tx, p, g, summary.ThroughSeq, parent, q)
		if err != nil {
			return nil, err
		}
		return result, tx.Commit()
	}
	return nil, sql.ErrNoRows
}

func handoffSourceItem(src citation) handoffSource {
	return handoffSource{Index: src.Citation, FixedSourceV2: src.FixedSourceV2, Name: src.Name, ByteLength: src.ByteLength,
		Output: src.Output, Lineage: src.Lineage}
}

func readHandoffParent(ctx context.Context, tx *sql.Tx, p int64, g HistoryGrant, through int64, parent historyParent, q HistoryHandoffQuery) (any, error) {
	origin := handoffLocator{g.ID, g.Source, g.Version, g.Digest, parent.Invocation, parent.InputSHA}
	if q.MessageSeq != 0 {
		for _, ref := range parent.Messages {
			if ref.Seq != q.MessageSeq {
				continue
			}
			var content string
			role := ref.Role
			if role == "assistant_draft" {
				role = "assistant"
			}
			err := tx.QueryRowContext(ctx, `SELECT content FROM coreb_messages
				WHERE project_id=$1 AND conversation_id=$2 AND seq=$3 AND role=$4`, p, g.Source, ref.Seq, role).Scan(&content)
			if err != nil {
				return nil, err
			}
			if ref.Start != 0 || ref.End != len(content) || ref.SHA != requestHash([]byte(content)) {
				return nil, platform.ErrConflict
			}
			return map[string]any{"contract": historyHandoffContract, "origin": origin, "scope": "historical_unreviewed", "message": ref, "content": content}, nil
		}
		return nil, sql.ErrNoRows
	}
	selected, wire, resultProfile, err := readHandoffSources(ctx, tx, p, g.Source, parent)
	if err != nil {
		return nil, err
	}
	// resolveHistoryGrant already compared user_data with each fixed source and
	// with the original wire tail. A citation here stays scoped to this parent.
	sources := make([]handoffSource, 0, len(selected))
	for _, src := range selected {
		sources = append(sources, handoffSourceItem(src))
	}
	out := handoffView{Contract: historyHandoffContract, Scope: "historical_read_only", Locator: origin, Messages: parent.Messages, Sources: sources}
	for _, ref := range []struct {
		id   int64
		goal *handoffGoal
	}{{g.Source, &out.SourceGoal}, {g.Destination, &out.DestinationGoal}} {
		err = tx.QueryRowContext(ctx, `SELECT m.id,m.profile_version,coalesce(m.snapshot#>>'{config,goal}','')
			FROM coreb_conversations c JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
			WHERE c.project_id=$1 AND c.id=$2`, p, ref.id).Scan(&ref.goal.ID, &ref.goal.Version, &ref.goal.Goal)
		if err != nil {
			return nil, err
		}
	}
	if agentruntime.IsFixedResearchResult(resultProfile) {
		position := len(wire) - len(selected) - 2
		if wire[position].Role == "user" {
			out.State, err = contextmanager.ReadHistoricalResearch(p, wire[position].Content, len(selected))
			if err != nil {
				return nil, fmt.Errorf("historical research projection: %w", err)
			}
		}
	}
	if q.Unknown != 0 {
		// An explicitly selected later unknown is outcome metadata only. Its
		// messages, inputs, and action details are outside the granted prefix.
		unknown := handoffUnknown{Invocation: q.Unknown}
		err = tx.QueryRowContext(ctx, `SELECT user_seq,state FROM coreb_invocations
			WHERE project_id=$1 AND conversation_id=$2 AND id=$3 AND user_seq>$4 AND state='unknown'`,
			p, g.Source, q.Unknown, through).Scan(&unknown.UserSeq, &unknown.State)
		if err != nil {
			return nil, err
		}
		if err = CheckInvocationHistoryAccess(ctx, tx, p, q.Unknown); err != nil {
			return nil, err
		}
		out.Unknown = &unknown
	}
	return out, nil
}

// The grant has already verified the fixed sources and the invocation's
// effective tail. The same receipt serves A06 inspection and A07 selection.
func readHandoffSources(ctx context.Context, tx *sql.Tx, project, source int64, parent historyParent) ([]citation, []agentruntime.Message, string, error) {
	var data, raw, resultProfile string
	var sourceCount int
	err := tx.QueryRowContext(ctx, `SELECT i.user_data,i.effective_messages,i.source_count,m.result_profile
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
		WHERE i.project_id=$1 AND i.conversation_id=$2 AND i.id=$3 AND i.state='succeeded'`,
		project, source, parent.Invocation).Scan(&data, &raw, &sourceCount, &resultProfile)
	if err != nil {
		return nil, nil, "", err
	}
	var selected []citation
	var wire []agentruntime.Message
	if requestHash([]byte(raw)) != parent.InputSHA || json.Unmarshal([]byte(raw), &wire) != nil ||
		json.Unmarshal([]byte(data), &selected) != nil || len(selected) != sourceCount || len(wire) < sourceCount+2 {
		return nil, nil, "", platform.ErrConflict
	}
	return selected, wire, resultProfile, nil
}
