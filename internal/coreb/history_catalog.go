package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const historyCatalogContract = "context-history-catalog@1"

type HistoryCatalogCursor struct {
	TurnSeq int64 `json:"turn_seq"`
	Ordinal int64 `json:"ordinal"`
}

type historyCatalogObservation struct {
	Record   contextmanager.ResearchRecordRef  `json:"record"`
	Relation string                            `json:"relation"`
	Run      *contextmanager.ResearchRecordRef `json:"execution,omitempty"`
}

type historyCatalogItem struct {
	HistoryCatalogCursor
	Origin         handoffLocator                    `json:"origin"`
	RecordType     string                            `json:"record_type"`
	Body           string                            `json:"body_availability"`
	Applicability  string                            `json:"applicability"`
	CurrentVersion int64                             `json:"current_version,omitempty"`
	RecordedAt     time.Time                         `json:"recorded_at"`
	ObjectUpdated  *time.Time                        `json:"object_updated_at,omitempty"`
	Source         *handoffSource                    `json:"source,omitempty"`
	Prior          *historicalOrigin                 `json:"historical_origin,omitempty"`
	Message        *historyMessageRef                `json:"message,omitempty"`
	Review         *contextmanager.FixedReview       `json:"review,omitempty"`
	Record         *contextmanager.ResearchRecordRef `json:"record,omitempty"`
	Goal           *contextmanager.ResearchRecordRef `json:"historical_goal,omitempty"`
	Observations   []historyCatalogObservation       `json:"recorded_observations,omitempty"`
}

type historyCatalogPage struct {
	Contract string                `json:"contract"`
	Grant    HistoryGrant          `json:"grant"`
	Items    []historyCatalogItem  `json:"items"`
	Next     *HistoryCatalogCursor `json:"next,omitempty"`
}

// ReadHistoryCatalog uses the same verified prefix as handoff. Only metadata
// leaves the transaction; original reads still use the existing authorized API.
func (s Store) ReadHistoryCatalog(ctx context.Context, p, dest, id, limit int64, after HistoryCatalogCursor) (any, error) {
	if p < 1 || dest < 1 || id < 1 || limit < 1 || limit > 100 ||
		after.TurnSeq < 0 || after.TurnSeq > 255 || after.TurnSeq > 0 && after.TurnSeq%2 != 1 ||
		after.Ordinal < 0 || (after.TurnSeq == 0) != (after.Ordinal == 0) {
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
	walk.catalog = true
	g, summary, err := s.resolveHistoryGrant(ctx, tx, p, dest, id)
	if err != nil {
		return nil, err
	}
	verified := walk.sources[summaryKey{p, g.Source, g.Version}]
	out := historyCatalogPage{Contract: historyCatalogContract, Grant: g, Items: []historyCatalogItem{}}
nextPage:
	for _, parent := range summary.Parents {
		turn, ok := verified[parent.Invocation]
		if !ok || len(parent.Messages) != 2 {
			return nil, platform.ErrConflict
		}
		if parent.Messages[0].Seq < after.TurnSeq {
			continue
		}
		for _, item := range catalogTurnItems(g, parent, turn) {
			if item.TurnSeq == after.TurnSeq && item.Ordinal <= after.Ordinal {
				continue
			}
			if int64(len(out.Items)) == limit {
				out.Next = &out.Items[len(out.Items)-1].HistoryCatalogCursor
				break nextPage
			}
			out.Items = append(out.Items, item)
		}
	}
	if err = catalogApplicability(ctx, tx, p, out.Items); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func catalogTurnItems(g HistoryGrant, parent historyParent, turn verifiedHistoryTurn) []historyCatalogItem {
	origin := handoffLocator{g.ID, g.Source, g.Version, g.Digest, parent.Invocation, parent.InputSHA}
	base := historyCatalogItem{
		HistoryCatalogCursor: HistoryCatalogCursor{TurnSeq: parent.Messages[0].Seq},
		Origin:               origin, Applicability: "historical", RecordedAt: turn.created,
	}
	if turn.research != nil && turn.research.Goal != nil {
		base.Goal = &turn.research.Goal.Record
	}
	items := make([]historyCatalogItem, 0, len(turn.citations)+1)
	add := func(item historyCatalogItem) {
		item.Ordinal = int64(len(items) + 1)
		items = append(items, item)
	}
	for _, c := range turn.citations {
		item := base
		source := handoffSourceItem(c)
		item.Source, item.Prior, item.Review = &source, c.Historical, c.Review
		item.RecordType, item.Body = c.Kind, "verified_range"
		if c.Representation == "metadata" || c.Range == nil || c.Content == "" {
			item.Body = "locator_only"
		}
		switch c.Kind {
		case "material":
			item.Applicability, item.CurrentVersion = "current", 1
		case "observation":
			item.RecordType = "recorded_observation"
		case "review":
			item.RecordType = "named_review"
		}
		if turn.research != nil {
			for _, obs := range turn.research.Observations {
				if obs.Citation == c.Citation {
					item.Observations = append(item.Observations, historyCatalogObservation{obs.Record, obs.Relation, obs.Execution})
				}
			}
		}
		add(item)
	}
	draft := base
	draft.RecordType, draft.Body, draft.Message = "model_draft", "retained_message", &parent.Messages[1]
	add(draft)
	if turn.research != nil {
		for _, note := range turn.research.Open {
			item := base
			item.RecordType, item.Body, item.Record = "unresolved_condition", "metadata_only", &note.Record
			add(item)
		}
		for _, experiment := range turn.research.Experiments {
			if experiment.State == "unknown" {
				item := base
				item.RecordType, item.Body, item.Record = "unknown_outcome", "metadata_only", &experiment.Record
				add(item)
			}
		}
	}
	return items
}

func catalogApplicability(ctx context.Context, tx *sql.Tx, project int64, items []historyCatalogItem) error {
	type ref struct {
		Index   int    `json:"idx"`
		Kind    string `json:"kind"`
		ID      int64  `json:"id"`
		Version int64  `json:"version"`
	}
	var refs []ref
	for i, item := range items {
		if item.Source != nil && item.Source.Kind != "material" {
			src := item.Source
			refs = append(refs, ref{i, src.Kind, src.ID, src.Version})
		}
	}
	if len(refs) == 0 {
		return nil
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	// Read only lifecycle metadata for this page. The verified source's own
	// version and review status stay fixed even if the current head changes.
	rows, err := tx.QueryContext(ctx, `WITH refs AS (
		SELECT * FROM jsonb_to_recordset($2::jsonb) AS r(idx integer,kind text,id bigint,version bigint)
	)
	SELECT r.idx, coalesce(a.latest_version,gv.version,f.revision,0),
	       coalesce(n.archived_at IS NOT NULL OR f.archived,false),
	       coalesce(av.created_at,greatest(gv.created_at,n.archived_at),rv.recorded_at)
	FROM refs r
	LEFT JOIN artifacts a ON r.kind IN ('artifact','execution_output') AND (a.project_id,a.id)=($1,r.id)
	LEFT JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(a.project_id,a.id,a.latest_version)
	LEFT JOIN graph_nodes n ON r.kind IN ('observation','fact') AND (n.project_id,n.id,n.kind)=($1,r.id,r.kind)
	LEFT JOIN LATERAL (
		SELECT v.version,v.created_at FROM graph_node_versions v
		WHERE (v.project_id,v.node_id)=(n.project_id,n.id) ORDER BY v.version DESC LIMIT 1
	) gv ON true
	LEFT JOIN finding_reviews fr ON r.kind='review' AND (fr.project_id,fr.id,fr.revision)=($1,r.id,r.version)
	LEFT JOIN findings f ON (f.project_id,f.id)=(fr.project_id,fr.finding_id)
	LEFT JOIN LATERAL (
		SELECT q.recorded_at FROM finding_reviews q
		WHERE (q.project_id,q.finding_id)=(f.project_id,f.id) ORDER BY q.revision DESC LIMIT 1
	) rv ON true`, project, string(raw))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		var version int64
		var archived bool
		var updated *time.Time
		if err = rows.Scan(&i, &version, &archived, &updated); err != nil {
			return err
		}
		item := &items[i]
		item.CurrentVersion, item.ObjectUpdated = version, updated
		switch {
		case archived:
			item.Applicability = "archived"
		case version > item.Source.Version:
			item.Applicability = "superseded"
		case version == item.Source.Version:
			item.Applicability = "current"
		default:
			item.Applicability = "unknown"
		}
	}
	return rows.Err()
}
