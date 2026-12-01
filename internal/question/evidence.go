package question

import (
	"encoding/hex"
	"math"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// EvidenceRef identifies an immutable source version and the exact delivered
// byte interval that was available to the run.
type EvidenceRef struct {
	Kind          string `json:"kind"`
	ID            int64  `json:"id"`
	Version       int64  `json:"version"`
	Offset        int64  `json:"offset"`
	Length        int64  `json:"length"`
	ProjectID     int64  `json:"project_id"`
	RunID         int64  `json:"run_id"`
	SnapshotID    int64  `json:"snapshot_id"`
	InvocationID  int64  `json:"invocation_id"`
	SHA256        string `json:"sha256"`
	ExcerptSHA256 string `json:"excerpt_sha256"`
}

// Validate rejects incomplete identities, invalid intervals and non-canonical
// SHA-256 encodings. Zero-length intervals are not evidence excerpts.
func (r EvidenceRef) Validate() error {
	return r.validate(true)
}

// ValidateSource checks an exact source before an invocation has been created.
// Admission must still call Validate after binding the real run and invocation.
func (r EvidenceRef) ValidateSource() error {
	return r.validate(false)
}

func (r EvidenceRef) validate(requireScope bool) error {
	switch r.Kind {
	case "material", "artifact", "execution_output", "observation", "evidence":
	default:
		return platform.Reason(platform.ErrInvalid, "evidence_reference_kind_invalid")
	}
	if r.ID <= 0 || r.Version <= 0 ||
		(requireScope && (r.ProjectID <= 0 || r.RunID <= 0 || r.SnapshotID <= 0 || r.InvocationID <= 0)) {
		return platform.Reason(platform.ErrInvalid, "evidence_reference_identity_invalid")
	}
	if r.Offset < 0 || r.Length <= 0 || r.Offset > math.MaxInt64-r.Length {
		return platform.Reason(platform.ErrInvalid, "evidence_reference_range_invalid")
	}
	if !canonicalSHA256(r.SHA256) || !canonicalSHA256(r.ExcerptSHA256) {
		return platform.Reason(platform.ErrInvalid, "evidence_reference_digest_invalid")
	}
	return nil
}

func canonicalSHA256(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func sameBatch(a, b EvidenceRef) bool {
	return a.ProjectID == b.ProjectID && a.RunID == b.RunID && a.SnapshotID == b.SnapshotID
}

// sameRun preserves the lineage of a research question across rounds. The
// question may be raised from one snapshot and checked against a later one, but
// evidence cannot cross project or run boundaries.
func sameRun(a, b EvidenceRef) bool {
	return a.ProjectID == b.ProjectID && a.RunID == b.RunID
}

func inObserved(ref EvidenceRef, observed []EvidenceRef) bool {
	for _, candidate := range observed {
		if ref == candidate {
			return true
		}
	}
	return false
}

func validateObserved(observed []EvidenceRef) error {
	if len(observed) == 0 {
		return platform.Reason(platform.ErrInvalid, "evidence_reference_not_observed")
	}
	for _, ref := range observed {
		if err := ref.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func validateBatch(ref EvidenceRef, observed []EvidenceRef) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	if err := validateObserved(observed); err != nil {
		return err
	}
	for _, candidate := range observed {
		if !sameBatch(ref, candidate) || ref.InvocationID != candidate.InvocationID {
			return platform.Reason(platform.ErrInvalid, "evidence_reference_batch_mismatch")
		}
	}
	if !inObserved(ref, observed) {
		return platform.Reason(platform.ErrInvalid, "evidence_reference_not_observed")
	}
	return nil
}

func cloneRef(ref *EvidenceRef) *EvidenceRef {
	if ref == nil {
		return nil
	}
	out := *ref
	return &out
}

func cloneCheck(check Check) Check {
	check.Ref = cloneRef(check.Ref)
	return check
}

func cloneChecks(checks []Check) []Check {
	if checks == nil {
		return nil
	}
	out := make([]Check, len(checks))
	for i, check := range checks {
		out[i] = cloneCheck(check)
	}
	return out
}
