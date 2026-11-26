package contextmanager

import (
	"context"
	"database/sql"
	"regexp"

	"github.com/cyy081021/AEGIS/internal/platform"
)

var bindingRole = regexp.MustCompile("^[a-z][a-z0-9_-]{0,63}$")

// ArtifactBinding identifies one immutable member of a versioned run input.
type ArtifactBinding struct {
	Kind    string `json:"kind"`
	Role    string `json:"role"`
	ID      int64  `json:"id,string"`
	Version int64  `json:"version"`
	SHA256  string `json:"sha256"`
}

func ValidateArtifactBindings(inputs []ArtifactBinding) error {
	if len(inputs) < 1 || len(inputs) > 16 {
		return platform.ErrInvalid
	}
	roles := map[string]bool{}
	for _, in := range inputs {
		if in.Kind != "artifact" || !bindingRole.MatchString(in.Role) || roles[in.Role] || in.ID <= 0 || in.Version <= 0 || !validDigest(in.SHA256) {
			return platform.ErrInvalid
		}
		roles[in.Role] = true
	}
	return nil
}
func VerifyArtifactBindings(ctx context.Context, tx *sql.Tx, p int64, inputs []ArtifactBinding) error {
	if err := ValidateArtifactBindings(inputs); err != nil {
		return err
	}
	for _, in := range inputs {
		var exists bool
		if e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM artifact_versions WHERE project_id=$1 AND artifact_id=$2 AND version=$3 AND sha256=decode($4,'hex'))`, p, in.ID, in.Version, in.SHA256).Scan(&exists); e != nil {
			return e
		}
		if !exists {
			return platform.ErrInvalid
		}
	}
	return nil
}
