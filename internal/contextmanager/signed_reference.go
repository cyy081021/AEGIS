package contextmanager

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type SignedReference struct {
	ContractVersion int    `json:"contract_version"`
	ReleaseID       int64  `json:"release_id,string"`
	Version         string `json:"version"`
	Revision        int64  `json:"revision"`
}

func (r SignedReference) valid() bool {
	return r.ContractVersion == 1 && r.ReleaseID > 0 && r.Revision > 0 && r.Version != "" && len(r.Version) <= 64
}

func checkSignedIdentity(s FixedSourceV2, doc agentcap.VerifiedSkillDocument) error {
	return checkSignedIdentityWithState(s, doc, doc.KeyState())
}

func checkSignedIdentityWithState(s FixedSourceV2, doc agentcap.VerifiedSkillDocument, keyState string) error {
	if doc.Release.ID == 0 {
		return platform.Reason(platform.ErrConflict, "signed_reference_unavailable")
	}
	if doc.Release.State != "active" {
		return platform.Reason(platform.ErrConflict, "signed_reference_withdrawn")
	}
	switch keyState {
	case "expired":
		return platform.Reason(platform.ErrConflict, "signed_reference_expired")
	case "revoked":
		return platform.Reason(platform.ErrConflict, "signed_reference_key_revoked")
	case "active", "retired":
	default:
		return platform.Reason(platform.ErrConflict, "signed_reference_key_unavailable")
	}
	pin := s.SignedReference
	if doc.Release.Version != pin.Version || doc.Release.Revision != pin.Revision {
		return platform.Reason(platform.ErrConflict, "signed_reference_revision_changed")
	}
	if doc.Release.ArtifactID != s.ID || doc.Release.ArtifactVersion != s.Version || doc.Release.SHA256 != s.OriginalSHA256 {
		return platform.Reason(platform.ErrConflict, "signed_reference_artifact_mismatch")
	}
	return nil
}

// CheckSignedResultReferences locks the frozen releases and keys, then samples
// PostgreSQL's clock once after the audit cursor. The caller must acquire
// its other publication locks first and leave the audit cursor to this check.
func CheckSignedResultReferences(ctx context.Context, tx *sql.Tx, project int64, sources []ResolvedFixedSource) (time.Time, error) {
	type lockedReference struct {
		source   ResolvedFixedSource
		document agentcap.VerifiedSkillDocument
	}
	var locked []lockedReference
	for _, source := range sources {
		if source.SignedReference == nil {
			continue
		}
		document, err := agentcap.LockSkillDocument(ctx, tx, project, source.SignedReference.ReleaseID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, err
		}
		locked = append(locked, lockedReference{source, document})
	}
	if len(locked) == 0 {
		return time.Time{}, platform.Reason(platform.ErrConflict, "signed_reference_input_changed")
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", project); err != nil {
		return time.Time{}, err
	}
	var at time.Time
	if err := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&at); err != nil {
		return time.Time{}, err
	}
	for _, ref := range locked {
		if err := checkSignedIdentityWithState(ref.source.FixedSourceV2, ref.document, ref.document.KeyStateAt(at)); err != nil {
			return at, err
		}
		if ref.source.SignedReferenceKeyID != ref.document.Release.KeyID {
			return at, platform.Reason(platform.ErrConflict, "signed_reference_key_unavailable")
		}
	}
	return at, nil
}

// CheckSignedReferencesCurrent refreshes trust and expiry after the operation
// has already verified and pinned the original bytes under these row locks.
func CheckSignedReferencesCurrent(ctx context.Context, tx *sql.Tx, p int64, sources []ResolvedFixedSource) error {
	for _, s := range sources {
		if s.SignedReference == nil {
			continue
		}
		doc, err := agentcap.LockSkillDocument(ctx, tx, p, s.SignedReference.ReleaseID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err = checkSignedIdentity(s.FixedSourceV2, doc); err != nil {
			return err
		}
	}
	return nil
}

func HasSignedReferences(sources []ResolvedFixedSource) bool {
	for _, s := range sources {
		if s.SignedReference != nil {
			return true
		}
	}
	return false
}
