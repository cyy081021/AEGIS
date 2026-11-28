package coreb

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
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
type boundTurn struct {
	HistorySummaryVersion int64
	HistoryGrantID        int64
	HistorySources        *HistorySourceRequest
	agentconfig.Snapshot
	Fixed                []contextmanager.ResolvedFixedSource
	Document             bool
	FeedbackTokenBudget  int
	ProgressiveFeedback  bool
	SignedReferenceGrant int64
	ResearchState        *contextmanager.ResearchState
}

func (s Store) bindTurn(ctx context.Context, tx *sql.Tx, p int64, m Manifest, refs []agentconfig.Ref, fixedID int64) (boundTurn, error) {
	if err := agentconfig.CheckAssembly(ctx, tx, p, m.Snapshot.Assembly); err != nil {
		return boundTurn{}, err
	}
	sel := agentconfig.Selector{Profile: m.Profile, Version: m.Version}
	base, err := agentconfig.BuildPinned(ctx, tx, p, sel, refs, m.Snapshot.Assembly)
	if err != nil {
		return boundTurn{}, err
	}
	if !sameConfig(base.Config, m.Snapshot.Config) {
		return boundTurn{}, platform.ErrConflict
	}
	if fixedID == 0 {
		if m.ContractVersion == 2 {
			return boundTurn{}, platform.ErrInvalid
		}
		return boundTurn{Snapshot: base}, nil
	}
	fixed, err := contextmanager.LoadFixed(ctx, tx, p, fixedID, s.Blobs)
	if err != nil {
		return boundTurn{}, err
	}
	if m.ContractVersion == 2 {
		if fixed.ContractVersion != 2 || m.Contracts == nil {
			return boundTurn{}, platform.ErrInvalid
		}
		pins, system, err := v2ProfileAtVersion(base, m.Contracts.Result.Key, m.Contracts.Protocol, m.Contracts.Policy.Version, m.Contracts.Profile.Version)
		if err != nil || pins != *m.Contracts || system != m.Snapshot.System {
			return boundTurn{}, platform.ErrConflict
		}
		document := m.Contracts.Result.Key == agentruntime.DocumentReview || m.Contracts.Result.Key == agentruntime.DocumentFeedback
		hasSigned := contextmanager.HasSignedReferences(fixed.TypedSources)
		if hasSigned != (m.Contracts.SignedReferenceGrant == agentcap.SkillReferenceModelUseKey &&
			m.Contracts.Protocol == signedReferenceProtocol()) {
			return boundTurn{}, platform.Reason(platform.ErrConflict, "signed_reference_manifest_mismatch")
		}
		var signedGrant int64
		if hasSigned {
			signedGrant, err = agentcap.GrantEpoch(ctx, tx, p, agentcap.SkillReferenceModelUseKey)
			if err != nil {
				return boundTurn{}, err
			}
		}
		if !document && !agentruntime.IsContextSelection(m.Contracts.Result.Key) && m.Contracts.Result.Key != agentruntime.ExportFieldCheck && fixed.NoSources {
			return boundTurn{}, platform.ErrInvalid
		}
		if document {
			for _, source := range fixed.TypedSources {
				if source.Representation == "metadata" || source.Content == "" {
					return boundTurn{}, platform.Reason(platform.ErrInvalid, "document_source_requires_content")
				}
			}
		}
		base.System = system
		base.Digest = fixed.Digest
		research, err := s.bindResearchState(ctx, tx, p, m, fixed)
		if err != nil {
			return boundTurn{}, err
		}
		return boundTurn{Snapshot: base, Fixed: fixed.TypedSources, Document: document,
			SignedReferenceGrant: signedGrant, ResearchState: research}, nil
	}
	if fixed.ContractVersion == 2 {
		return boundTurn{}, platform.ErrInvalid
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
	snap, err := agentconfig.Compile(base.Config, sel.Profile, sel.Version, refs, sources)
	snap.Assembly = base.Assembly
	return boundTurn{Snapshot: snap}, err
}

func recordBinding(ctx context.Context, tx *sql.Tx, project, invocation, snapshot int64) error {
	if snapshot == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO fixed_context_invocations(project_id,invocation_id,snapshot_id) VALUES ($1,$2,$3)`, project, invocation, snapshot)
	return err
}
