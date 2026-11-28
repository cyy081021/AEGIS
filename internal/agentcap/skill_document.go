package agentcap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"time"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type SkillRelease struct {
	ID              int64     `json:"id"`
	ProjectID       int64     `json:"project_id"`
	LogicalID       string    `json:"logical_id"`
	Version         string    `json:"version"`
	MediaType       string    `json:"media_type"`
	ArtifactID      int64     `json:"artifact_id"`
	ArtifactVersion int64     `json:"artifact_version"`
	SHA256          string    `json:"sha256"`
	ByteLength      int64     `json:"byte_length"`
	KeyID           string    `json:"key_id"`
	State           string    `json:"state"`
	ImportedBy      string    `json:"imported_by"`
	ImportedAt      time.Time `json:"imported_at"`
	Revision        int64     `json:"revision"`
}

type VerifiedSkillDocument struct {
	Release      SkillRelease
	Content      []byte
	ArtifactName string
	Signature    []byte
	PublicKey    []byte
	state        string
	expires      *time.Time
}

func CurrentSkillKeyState(state string, expiry *time.Time) string {
	return skillKeyStateAt(state, expiry, time.Now())
}

func skillKeyStateAt(state string, expiry *time.Time, at time.Time) string {
	if state != "revoked" && expiry != nil && !expiry.After(at) {
		return "expired"
	}
	return state
}

func (d VerifiedSkillDocument) KeyState() string {
	return CurrentSkillKeyState(d.state, d.expires)
}

func (d VerifiedSkillDocument) KeyStateAt(at time.Time) string {
	return skillKeyStateAt(d.state, d.expires, at)
}

func (d VerifiedSkillDocument) Available(state string) bool {
	return d.Release.State == "active" && (state == "active" || state == "retired")
}

// LockSkillDocument reads the authoritative release and trust rows without
// opening the original bytes. The caller authorizes the subject.
func LockSkillDocument(ctx context.Context, tx *sql.Tx, p, id int64) (VerifiedSkillDocument, error) {
	var document VerifiedSkillDocument
	v := &document.Release
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.project_id,r.logical_id,r.version,r.media_type,r.artifact_id,r.artifact_version,
		encode(r.sha256,'hex'),r.byte_length,r.key_id,r.state,r.imported_by,r.imported_at,r.revision,r.signature,k.public_key,k.state,k.expires_at
		FROM skill_releases r JOIN skill_trust_keys k USING(project_id,key_id)
		WHERE r.project_id=$1 AND r.id=$2 FOR SHARE OF r,k`, p, id).
		Scan(&v.ID, &v.ProjectID, &v.LogicalID, &v.Version, &v.MediaType, &v.ArtifactID, &v.ArtifactVersion, &v.SHA256, &v.ByteLength,
			&v.KeyID, &v.State, &v.ImportedBy, &v.ImportedAt, &v.Revision, &document.Signature, &document.PublicKey, &document.state, &document.expires)
	return document, err
}

// ReadSkillDocument verifies the original bytes and signature under the caller's transaction.
func ReadSkillDocument(ctx context.Context, tx *sql.Tx, blobs artifact.Store, p, id int64, historical bool) (VerifiedSkillDocument, error) {
	document, err := LockSkillDocument(ctx, tx, p, id)
	if err != nil {
		return document, err
	}
	v := &document.Release
	unavailable := platform.Reason(platform.ErrConflict, "skill_release_unavailable")
	if !historical && !document.Available(document.KeyState()) {
		return document, unavailable
	}
	meta, body, err := ReadSkillArtifact(ctx, tx, blobs, p, v.ArtifactID, v.ArtifactVersion)
	if err != nil {
		return document, err
	}
	sum := sha256.Sum256(body)
	if meta.ByteLength != int(v.ByteLength) || hex.EncodeToString(sum[:]) != v.SHA256 {
		return document, artifact.ErrIntegrity
	}
	payload := SkillReleasePayload{ProjectID: p, LogicalID: v.LogicalID, Version: v.Version, MediaType: v.MediaType,
		ArtifactID: v.ArtifactID, ArtifactVersion: v.ArtifactVersion, SHA256: v.SHA256, ByteLength: v.ByteLength, KeyID: v.KeyID}
	if VerifySkillSignature(payload, ed25519.PublicKey(document.PublicKey), document.Signature) != nil ||
		ValidateSkillDocument(v.MediaType, body) != nil {
		return document, artifact.ErrIntegrity
	}
	if !historical && !document.Available(document.KeyState()) {
		return document, unavailable
	}
	document.Content = body
	document.ArtifactName = meta.Name
	return document, nil
}

func ReadSkillArtifact(ctx context.Context, tx *sql.Tx, blobs artifact.Store, p, id, version int64) (artifact.Metadata, []byte, error) {
	var body limitedSkillBuffer
	meta, err := blobs.StreamToTx(ctx, tx, p, id, version, &body)
	return meta, body.Bytes(), err
}

type limitedSkillBuffer struct {
	bytes.Buffer
}

func (b *limitedSkillBuffer) Write(p []byte) (int, error) {
	if int64(b.Len()+len(p)) > MaxSkillBytes {
		return 0, platform.ErrInvalid
	}
	return b.Buffer.Write(p)
}
