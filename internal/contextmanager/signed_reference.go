package contextmanager

import (
	"context"
	"database/sql"
	"errors"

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
	if doc.Release.ID == 0 {
		return platform.Reason(platform.ErrConflict, "signed_reference_unavailable")
	}
	if doc.Release.State != "active" {
		return platform.Reason(platform.ErrConflict, "signed_reference_withdrawn")
	}
	switch doc.KeyState() {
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
