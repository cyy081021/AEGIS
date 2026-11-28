package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type skillReleaseDTO struct {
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

func registerSkillReleases(add routeAdder, db *sql.DB, blobs artifact.Store, trustAdmins []string) {
	const root = "/v1/projects/{project}"
	admin := map[string]bool{}
	for _, a := range trustAdmins {
		admin[a] = true
	}
	keyRoot, releaseRoot := root+"/skill-trust-keys", root+"/skill-releases"
	add("POST "+keyRoot, 201, func(r *http.Request) (any, error) {

		var v struct {
			KeyID     string     `json:"key_id"`
			PublicKey string     `json:"public_key_base64"`
			ExpiresAt *time.Time `json:"expires_at"`
		}

		if decode(r, &v) != nil {
			return nil, platform.ErrInvalid
		}
		p, ctx, a := pathID(r, "project"), r.Context(), platform.Actor(r.Context())

		pub, e := base64.StdEncoding.Strict().DecodeString(v.PublicKey)
		if e != nil || len(pub) != ed25519.PublicKeySize || !agentcap.ValidSkillKeyID(v.KeyID) || (v.ExpiresAt != nil && !v.ExpiresAt.After(time.Now())) {
			return nil, platform.ErrInvalid
		}

		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()

		if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
			return nil, e
		}
		if !admin[a] {
			return nil, platform.ErrForbidden
		}

		_, e = tx.ExecContext(ctx, `INSERT INTO skill_trust_keys(project_id,key_id,public_key,state,expires_at,created_by,changed_by) VALUES($1,$2,$3,'active',$4,$5,$5)`, p, v.KeyID, pub, v.ExpiresAt, a)
		if e != nil {
			return nil, e
		}

		if e = platform.Audit(ctx, tx, p, "skill_trust.key_added", 0); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return map[string]any{"key_id": v.KeyID, "state": "active"}, nil
	})
	add("POST "+keyRoot+"/{key}/retire", 204, func(r *http.Request) (any, error) { return changeSkillKey(r, db, admin, "retired") })
	add("POST "+keyRoot+"/{key}/revoke", 204, func(r *http.Request) (any, error) { return changeSkillKey(r, db, admin, "revoked") })
	add("GET "+keyRoot, 200, func(r *http.Request) (any, error) {

		ctx, p := r.Context(), pathID(r, "project")
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
			return nil, e
		}

		rows, e := tx.QueryContext(ctx, `SELECT key_id,state,expires_at,created_by,created_at,changed_by,changed_at,revision FROM skill_trust_keys WHERE project_id=$1 ORDER BY key_id LIMIT 100`, p)
		if e != nil {
			return nil, e
		}
		defer rows.Close()

		type keyView struct {
			KeyID     string     `json:"key_id"`
			State     string     `json:"state"`
			ExpiresAt *time.Time `json:"expires_at,omitempty"`
			CreatedBy string     `json:"created_by"`
			CreatedAt time.Time  `json:"created_at"`
			ChangedBy *string    `json:"changed_by,omitempty"`
			ChangedAt time.Time  `json:"changed_at"`
			Revision  int64      `json:"revision"`
		}
		out := []keyView{}

		for rows.Next() {
			var k keyView
			if e = rows.Scan(&k.KeyID, &k.State, &k.ExpiresAt, &k.CreatedBy, &k.CreatedAt, &k.ChangedBy, &k.ChangedAt, &k.Revision); e != nil {
				return nil, e
			}
			out = append(out, k)
		}
		if e = rows.Err(); e != nil {
			return nil, e
		}
		return out, tx.Commit()
	})
	add("POST "+releaseRoot, 201, func(r *http.Request) (any, error) {

		var v struct {
			agentcap.SkillReleasePayload
			Signature string `json:"signature_base64"`
		}

		if decode(r, &v) != nil {
			return nil, platform.ErrInvalid
		}
		p, ctx, a := pathID(r, "project"), r.Context(), platform.Actor(r.Context())
		if v.ProjectID != p {
			return nil, platform.ErrInvalid
		}

		if e := v.SkillReleasePayload.Validate(); e != nil {
			return nil, platform.ErrInvalid
		}
		sig, e := base64.StdEncoding.Strict().DecodeString(v.Signature)
		if e != nil || len(sig) != ed25519.SignatureSize {
			return nil, platform.ErrInvalid
		}

		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
			return nil, e
		}

		var pub []byte
		var state string
		var exp *time.Time

		e = tx.QueryRowContext(ctx, `SELECT public_key,state,expires_at FROM skill_trust_keys WHERE project_id=$1 AND key_id=$2 FOR SHARE`, p, v.KeyID).Scan(&pub, &state, &exp)
		if e != nil {
			return nil, e
		}
		if currentSkillKeyState(state, exp) != "active" {
			return nil, platform.Reason(platform.ErrConflict, "trust_key_inactive")
		}

		var length int64
		var digest []byte

		e = tx.QueryRowContext(ctx, `SELECT coalesce(b.byte_length,octet_length(av.content))::bigint, av.sha256 FROM artifact_versions av LEFT JOIN artifact_blob_versions b USING(project_id,artifact_id,version) WHERE av.project_id=$1 AND av.artifact_id=$2 AND av.version=$3`, p, v.ArtifactID, v.ArtifactVersion).Scan(&length, &digest)
		if e != nil {
			return nil, e
		}

		if length < 0 || length > agentcap.MaxSkillBytes || length != v.ByteLength || hex.EncodeToString(digest) != v.SHA256 {
			return nil, platform.ErrInvalid
		}

		var buf limitedSkillBuffer
		buf.max = agentcap.MaxSkillBytes
		meta, e := blobs.StreamToTx(ctx, tx, p, v.ArtifactID, v.ArtifactVersion, &buf)
		if e != nil {
			return nil, e
		}
		sum := sha256.Sum256(buf.Bytes())
		if meta.ByteLength != int(length) || hex.EncodeToString(sum[:]) != v.SHA256 {
			return nil, platform.ErrInvalid
		}

		if agentcap.ValidateSkillDocument(v.MediaType, buf.Bytes()) != nil {
			return nil, platform.ErrInvalid
		}
		if agentcap.VerifySkillSignature(v.SkillReleasePayload, ed25519.PublicKey(pub), sig) != nil {
			return nil, platform.Reason(platform.ErrInvalid, "skill_signature_invalid")
		}

		var id int64
		e = tx.QueryRowContext(ctx, `INSERT INTO skill_releases(project_id,logical_id,version,media_type,artifact_id,artifact_version,sha256,byte_length,key_id,signature,imported_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, p, v.LogicalID, v.Version, v.MediaType, v.ArtifactID, v.ArtifactVersion, digest, length, v.KeyID, sig, a).Scan(&id)
		if e != nil {
			return nil, e
		}

		if _, e = tx.ExecContext(ctx, `INSERT INTO skill_release_events(project_id,release_id,key_id,actor,action,reason) VALUES($1,$2,$3,$4,'imported','signature and pinned artifact verified')`, p, id, v.KeyID, a); e != nil {
			return nil, e
		}
		if e = platform.Audit(ctx, tx, p, "skill_release.imported", id); e != nil {
			return nil, e
		}
		// The key row is locked, but its expiry can pass during Blob I/O or audit.
		if currentSkillKeyState(state, exp) != "active" {
			return nil, platform.Reason(platform.ErrConflict, "trust_key_inactive")
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return map[string]any{"id": id, "state": "active"}, nil
	})
	add("GET "+releaseRoot, 200, func(r *http.Request) (any, error) { return listSkillReleases(r, db) })
	add("GET "+releaseRoot+"/events", 200, func(r *http.Request) (any, error) { return listSkillReleaseEvents(r, db) })
	add("POST "+releaseRoot+"/{release}/withdraw", 204, func(r *http.Request) (any, error) { return withdrawSkillRelease(r, db) })
	add("GET "+releaseRoot+"/{release}", 200, func(r *http.Request) (any, error) { return getSkillRelease(r, db, blobs) })
	add("POST "+releaseRoot+"/{release}/analyze-lines", 200, skillLineAnalysis(db, blobs))
}

func listSkillReleaseEvents(r *http.Request, db *sql.DB) (any, error) {
	p, ctx := pathID(r, "project"), r.Context()
	after, limit := int64(0), 50
	if raw := r.URL.Query().Get("after"); raw != "" {
		n, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || n < 0 {
			return nil, platform.ErrInvalid
		}
		after = n
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 100 {
			return nil, platform.ErrInvalid
		}
		limit = n
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,release_id,key_id,actor,action,reason,recorded_at FROM skill_release_events WHERE project_id=$1 AND id>$2 ORDER BY id LIMIT $3`, p, after, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	type event struct {
		ID         int64     `json:"id"`
		ReleaseID  *int64    `json:"release_id,omitempty"`
		KeyID      *string   `json:"key_id,omitempty"`
		Actor      string    `json:"actor"`
		Action     string    `json:"action"`
		Reason     string    `json:"reason"`
		RecordedAt time.Time `json:"recorded_at"`
	}
	out := []event{}
	for rows.Next() {
		var v event
		if e = rows.Scan(&v.ID, &v.ReleaseID, &v.KeyID, &v.Actor, &v.Action, &v.Reason, &v.RecordedAt); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return out, tx.Commit()
}
func changeSkillKey(r *http.Request, db *sql.DB, admins map[string]bool, state string) (any, error) {
	var v struct {
		Revision int64  `json:"revision"`
		Reason   string `json:"reason"`
	}
	if decode(r, &v) != nil || v.Revision <= 0 || len(strings.TrimSpace(v.Reason)) < 1 || len(v.Reason) > 240 {
		return nil, platform.ErrInvalid
	}
	p, ctx, a := pathID(r, "project"), r.Context(), platform.Actor(r.Context())
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
		return nil, e
	}
	if !admins[a] {
		return nil, platform.ErrForbidden
	}
	res, e := tx.ExecContext(ctx, `UPDATE skill_trust_keys SET state=$4,changed_by=$5,changed_at=now(),revision=revision+1 WHERE project_id=$1 AND key_id=$2 AND revision=$3 AND (state='active' OR (state='retired' AND $4='revoked'))`, p, r.PathValue("key"), v.Revision, state, a)
	if e != nil {
		return nil, e
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return nil, platform.ErrConflict
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO skill_release_events(project_id,key_id,actor,action,reason) VALUES($1,$2,$3,$4,$5)`, p, r.PathValue("key"), a, "key_"+state, v.Reason); e != nil {
		return nil, e
	}
	if e = platform.Audit(ctx, tx, p, "skill_trust.key_"+state, 0); e != nil {
		return nil, e
	}
	return nil, tx.Commit()
}
func listSkillReleases(r *http.Request, db *sql.DB) (any, error) {
	p, ctx := pathID(r, "project"), r.Context()
	after := int64(0)
	limit := 50
	if x := r.URL.Query().Get("after"); x != "" {
		n, e := strconv.ParseInt(x, 10, 64)
		if e != nil || n < 0 {
			return nil, platform.ErrInvalid
		}
		after = n
	}
	if x := r.URL.Query().Get("limit"); x != "" {
		n, e := strconv.Atoi(x)
		if e != nil || n < 1 || n > 100 {
			return nil, platform.ErrInvalid
		}
		limit = n
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,project_id,logical_id,version,media_type,artifact_id,artifact_version,encode(sha256,'hex'),byte_length,key_id,state,imported_by,imported_at,revision FROM skill_releases WHERE project_id=$1 AND id>$2 ORDER BY id LIMIT $3`, p, after, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []skillReleaseDTO{}
	for rows.Next() {
		var v skillReleaseDTO
		if e = rows.Scan(&v.ID, &v.ProjectID, &v.LogicalID, &v.Version, &v.MediaType, &v.ArtifactID, &v.ArtifactVersion, &v.SHA256, &v.ByteLength, &v.KeyID, &v.State, &v.ImportedBy, &v.ImportedAt, &v.Revision); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return out, tx.Commit()
}
func withdrawSkillRelease(r *http.Request, db *sql.DB) (any, error) {
	var v struct {
		Revision int64  `json:"revision"`
		Reason   string `json:"reason"`
	}
	if decode(r, &v) != nil || v.Revision <= 0 || len(strings.TrimSpace(v.Reason)) == 0 || len(v.Reason) > 240 {
		return nil, platform.ErrInvalid
	}
	p, ctx, a := pathID(r, "project"), r.Context(), platform.Actor(r.Context())
	id, e := strconv.ParseInt(r.PathValue("release"), 10, 64)
	if e != nil || id <= 0 {
		return nil, platform.ErrInvalid
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
		return nil, e
	}
	res, e := tx.ExecContext(ctx, `UPDATE skill_releases SET state='withdrawn',revision=revision+1 WHERE project_id=$1 AND id=$2 AND revision=$3 AND state='active'`, p, id, v.Revision)
	if e != nil {
		return nil, e
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return nil, platform.ErrConflict
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO skill_release_events(project_id,release_id,actor,action,reason) VALUES($1,$2,$3,'withdrawn',$4)`, p, id, a, v.Reason); e != nil {
		return nil, e
	}
	if e = platform.Audit(ctx, tx, p, "skill_release.withdrawn", id); e != nil {
		return nil, e
	}
	return nil, tx.Commit()
}
func currentSkillKeyState(state string, expiry *time.Time) string {
	if state != "revoked" && expiry != nil && !expiry.After(time.Now()) {
		return "expired"
	}
	return state
}

func getSkillRelease(r *http.Request, db *sql.DB, blobs artifact.Store) (any, error) {
	p, ctx := pathID(r, "project"), r.Context()
	historical := r.URL.RawQuery == "history=1"
	if r.URL.RawQuery != "" && !historical {
		return nil, platform.ErrInvalid
	}
	id, e := strconv.ParseInt(r.PathValue("release"), 10, 64)
	if e != nil || id <= 0 {
		return nil, platform.ErrInvalid
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	document, e := readSkillDocument(ctx, tx, blobs, p, id, historical)
	if e != nil {
		return nil, e
	}
	keyState := document.keyState()
	available := document.available(keyState)
	if !historical && !available {
		return nil, platform.Reason(platform.ErrConflict, "skill_release_unavailable")
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"release": document.release, "content_base64": base64.StdEncoding.EncodeToString(document.content),
		"signature_base64": base64.StdEncoding.EncodeToString(document.signature), "public_key_base64": base64.StdEncoding.EncodeToString(document.publicKey),
		"key_state": keyState, "available_for_use": available, "historical": historical, "verification": "signature_verified", "contract_version": 1}, nil
}

type verifiedSkillDocument struct {
	release   skillReleaseDTO
	content   []byte
	signature []byte
	publicKey []byte
	state     string
	expires   *time.Time
}

func (d verifiedSkillDocument) keyState() string {
	return currentSkillKeyState(d.state, d.expires)
}

func (d verifiedSkillDocument) available(state string) bool {
	return d.release.State == "active" && (state == "active" || state == "retired")
}

// The caller authorizes the subject before opening the document. Release and
// key locks keep these pins valid through the caller's read or consumption.
func readSkillDocument(ctx context.Context, tx *sql.Tx, blobs artifact.Store, p, id int64, historical bool) (verifiedSkillDocument, error) {
	var document verifiedSkillDocument
	v := &document.release
	e := tx.QueryRowContext(ctx, `SELECT r.id,r.project_id,r.logical_id,r.version,r.media_type,r.artifact_id,r.artifact_version,encode(r.sha256,'hex'),r.byte_length,r.key_id,r.state,r.imported_by,r.imported_at,r.revision,r.signature,k.public_key,k.state,k.expires_at FROM skill_releases r JOIN skill_trust_keys k USING(project_id,key_id) WHERE r.project_id=$1 AND r.id=$2 FOR SHARE OF r,k`, p, id).Scan(&v.ID, &v.ProjectID, &v.LogicalID, &v.Version, &v.MediaType, &v.ArtifactID, &v.ArtifactVersion, &v.SHA256, &v.ByteLength, &v.KeyID, &v.State, &v.ImportedBy, &v.ImportedAt, &v.Revision, &document.signature, &document.publicKey, &document.state, &document.expires)
	if e != nil {
		return document, e
	}
	if !historical && !document.available(document.keyState()) {
		return document, platform.Reason(platform.ErrConflict, "skill_release_unavailable")
	}
	var b limitedSkillBuffer
	b.max = agentcap.MaxSkillBytes
	meta, e := blobs.StreamToTx(ctx, tx, p, v.ArtifactID, v.ArtifactVersion, &b)
	if e != nil {
		return document, e
	}
	sum := sha256.Sum256(b.Bytes())
	if meta.ByteLength != int(v.ByteLength) || hex.EncodeToString(sum[:]) != v.SHA256 {
		return document, artifact.ErrIntegrity
	}
	payload := agentcap.SkillReleasePayload{ProjectID: p, LogicalID: v.LogicalID, Version: v.Version, MediaType: v.MediaType, ArtifactID: v.ArtifactID, ArtifactVersion: v.ArtifactVersion, SHA256: v.SHA256, ByteLength: v.ByteLength, KeyID: v.KeyID}
	if agentcap.VerifySkillSignature(payload, ed25519.PublicKey(document.publicKey), document.signature) != nil {
		return document, artifact.ErrIntegrity
	}
	if agentcap.ValidateSkillDocument(v.MediaType, b.Bytes()) != nil {
		return document, artifact.ErrIntegrity
	}
	if !historical && !document.available(document.keyState()) {
		return document, platform.Reason(platform.ErrConflict, "skill_release_unavailable")
	}
	document.content = b.Bytes()
	return document, nil
}

type limitedSkillBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedSkillBuffer) Write(p []byte) (int, error) {
	if int64(b.Len()+len(p)) > int64(b.max) {
		return 0, platform.ErrInvalid
	}
	return b.Buffer.Write(p)
}
