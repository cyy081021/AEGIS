package coreb

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func validSourceChoice(snapshot int64, refs []agentconfig.Ref) bool {
	if snapshot != 0 {
		return snapshot > 0 && len(refs) == 0
	}
	if len(refs) < 1 || len(refs) > 16 {
		return false
	}
	for _, r := range refs {
		if r.Kind != "material" || r.ID <= 0 || r.Version != 0 {
			return false
		}
	}
	return true
}

// The legacy path retains the original prompt, source semantics and idempotency hashes.
func bindTurn(ctx context.Context, tx *sql.Tx, p int64, sel agentconfig.Selector, refs []agentconfig.Ref, fixedID int64) (agentconfig.Snapshot, error) {
	base, err := agentconfig.Build(ctx, tx, p, sel, refs)
	if err != nil || fixedID == 0 {
		return base, err
	}
	fixed, err := contextmanager.LoadFixed(ctx, tx, p, fixedID)
	if err != nil {
		return agentconfig.Snapshot{}, err
	}
	sources := make([]agentconfig.Source, 0, len(fixed.Sources))
	for _, part := range fixed.Sources {
		ref := agentconfig.Ref{Kind: "material", ID: part.Material}
		refs = append(refs, ref)
		sources = append(sources, agentconfig.Source{
			Ref: ref, Label: part.Name, Content: part.Content, SHA256: part.ExcerptSHA, ByteLength: int64(len(part.Content)),
			Provenance: map[string]any{"representation": "original_excerpt", "context_snapshot_id": fixed.ID,
				"context_snapshot_digest": fixed.Digest, "search_id": fixed.Search, "material_sha256": part.SHA,
				"excerpt_sha256": part.ExcerptSHA, "range_start": part.Start, "range_end": part.End,
				"family": part.Family, "edition": part.Edition, "language": part.Language, "encoder": part.Model, "retrieval_policy": part.Policy},
		})
	}
	return agentconfig.Compile(base.Config, sel.Profile, sel.Version, refs, sources)
}

func recordBinding(ctx context.Context, tx *sql.Tx, project, invocation, snapshot int64) error {
	if snapshot == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO fixed_context_invocations(project_id,invocation_id,snapshot_id) VALUES ($1,$2,$3)`, project, invocation, snapshot)
	return err
}
