package agentcap

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/componentgraph"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const ReleaseKind = "capability-release"

type ReleaseDefinition struct {
	Key         string                       `json:"key"`
	Version     int64                        `json:"version"`
	Description string                       `json:"description"`
	Requires    []componentgraph.Requirement `json:"requires,omitempty"`
	Conflicts   []componentgraph.Requirement `json:"conflicts,omitempty"`
}

func (d ReleaseDefinition) ref() componentgraph.Ref {
	return componentgraph.Ref{Identity: componentgraph.Identity{Kind: ReleaseKind, Key: d.Key}, Version: d.Version}
}

type Release struct {
	ID int64 `json:"id"`
	ReleaseDefinition
	SHA256           string                `json:"sha256"`
	Source           string                `json:"source"`
	State            string                `json:"state"`
	Revision         int64                 `json:"revision"`
	Reason           string                `json:"reason"`
	PublishedBy      string                `json:"published_by"`
	PublishedAt      time.Time             `json:"published_at"`
	Verification     string                `json:"verification"`
	Resolved         []componentgraph.Node `json:"resolved,omitempty"`
	ExecutionBinding string                `json:"execution_binding"`
}

func releaseRuntimeKey(ref componentgraph.Ref) string {
	key := ref.Key + "@" + strconv.FormatInt(ref.Version, 10)
	if _, ok := trustedDefinition(key); ok {
		return key
	}
	return ""
}

func releaseDigest(d ReleaseDefinition) ([]byte, string, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, "", err
	}
	h := sha256.Sum256(raw)
	return raw, hex.EncodeToString(h[:]), nil
}

// The project lifecycle fence serializes publishing/retraction with the existing grant checks.
func LockReleases(ctx context.Context, tx *sql.Tx, project int64, write bool) error {
	lock := "pg_advisory_xact_lock_shared"
	if write {
		lock = "pg_advisory_xact_lock"
	}
	_, err := tx.ExecContext(ctx, "SELECT "+lock+"(hashtextextended('capability-releases:'||$1::text,0))", project)
	return err
}

const releaseSelect = `SELECT r.id,r.definition,r.sha256,e.state,e.revision,e.reason,r.created_by,r.created_at,e.resolved
	FROM agent_capability_releases r
	JOIN LATERAL (SELECT state,revision,reason,resolved FROM agent_capability_release_events
	  WHERE project_id=r.project_id AND release_id=r.id ORDER BY revision DESC LIMIT 1) e ON true`

type releaseScanner interface{ Scan(...any) error }

func scanRelease(row releaseScanner) (Release, error) {
	var r Release
	var raw, resolved []byte
	if err := row.Scan(&r.ID, &raw, &r.SHA256, &r.State, &r.Revision, &r.Reason, &r.PublishedBy, &r.PublishedAt, &resolved); err != nil {
		return r, err
	}
	if err := json.Unmarshal(raw, &r.ReleaseDefinition); err != nil {
		return r, err
	}
	_, digest, err := releaseDigest(r.ReleaseDefinition)
	if err != nil {
		return r, err
	}
	if digest != r.SHA256 {
		return r, platform.Reason(platform.ErrConflict, "capability_release_integrity")
	}
	if err = json.Unmarshal(resolved, &r.Resolved); err != nil {
		return r, err
	}
	r.Source, r.Verification = "project-owner", "metadata_integrity_verified"
	r.ExecutionBinding = releaseRuntimeKey(r.ref())
	return r, nil
}

func ReadReleaseTx(ctx context.Context, tx *sql.Tx, p int64, ref componentgraph.Ref) (Release, error) {
	r, err := scanRelease(tx.QueryRowContext(ctx, releaseSelect+` WHERE r.project_id=$1 AND r.release_key=$2 AND r.version=$3`, p, ref.Key, ref.Version))
	if err == nil && r.ref() != ref {
		return Release{}, platform.Reason(platform.ErrConflict, "component_identity_mismatch")
	}
	return r, err
}

func ListReleases(ctx context.Context, tx *sql.Tx, p, after int64, limit int) ([]Release, error) {
	rows, err := tx.QueryContext(ctx, releaseSelect+` WHERE r.project_id=$1 AND r.id>$2 ORDER BY r.id LIMIT $3`, p, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Release{}
	for rows.Next() {
		item, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func PublishRelease(ctx context.Context, tx *sql.Tx, p int64, d ReleaseDefinition) (Release, error) {
	n := componentgraph.Node{Ref: d.ref(), Requires: d.Requires, Conflicts: d.Conflicts}
	if !safeText(d.Description) || componentgraph.Normalize(&n) != nil {
		return Release{}, platform.ErrInvalid
	}
	for _, group := range [][]componentgraph.Requirement{d.Requires, d.Conflicts} {
		for _, req := range group {
			if req.Kind != ReleaseKind {
				return Release{}, platform.ErrInvalid
			}
		}
	}
	if err := LockReleases(ctx, tx, p, true); err != nil {
		return Release{}, err
	}
	raw, digest, err := releaseDigest(d)
	if err != nil {
		return Release{}, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_capability_releases(project_id, release_key, version, definition, sha256, created_by)
	   VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING RETURNING id`, p, d.Key, d.Version, raw, digest, platform.Actor(ctx)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		existing, readErr := ReadReleaseTx(ctx, tx, p, d.ref())
		if readErr != nil {
			return Release{}, readErr
		}
		if existing.SHA256 != digest {
			return Release{}, platform.Reason(platform.ErrConflict, "capability_release_immutable")
		}
		return existing, nil
	}
	if err != nil {
		return Release{}, err
	}
	if key := releaseRuntimeKey(d.ref()); key != "" {
		if err = invalidateGrants(ctx, tx, p, key); err != nil {
			return Release{}, err
		}
	}
	if err = appendReleaseEvent(ctx, tx, p, id, 1, "published", "release_published", nil); err != nil {
		return Release{}, err
	}
	return ReadReleaseTx(ctx, tx, p, d.ref())
}

func appendReleaseEvent(ctx context.Context, tx *sql.Tx, p, id, revision int64, state, reason string, nodes []componentgraph.Node) error {
	if nodes == nil {
		nodes = []componentgraph.Node{}
	}
	raw, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_capability_release_events(project_id,release_id,revision,state,reason,actor,resolved)
	   VALUES($1,$2,$3,$4,$5,$6,$7)`, p, id, revision, state, reason, platform.Actor(ctx), raw); err != nil {
		return err
	}
	return platform.Audit(ctx, tx, p, "agent_capability.release."+state, id)
}

func resolveRelease(ctx context.Context, tx *sql.Tx, p int64, r Release) ([]componentgraph.Node, error) {
	if len(r.Resolved) > 0 {
		for _, pin := range r.Resolved {
			if pin.Ref != r.ref() {
				if err := CheckPinnedRelease(ctx, tx, p, pin); err != nil {
					return nil, err
				}
			}
		}
		return r.Resolved, nil
	}
	nodes, err := componentgraph.Resolve([]componentgraph.Ref{r.ref()}, func(ref componentgraph.Ref) (componentgraph.Node, error) {
		if ref == r.ref() {
			return r.node(), nil
		}
		return LoadReleaseNode(ctx, tx, p, ref)
	})
	if err != nil {
		return nodes, err
	}
	for _, n := range nodes {
		if n.Ref == r.ref() {
			continue
		}
		version, err := ReadReleaseTx(ctx, tx, p, n.Ref)
		if err != nil {
			return nil, err
		}
		if version.State != "enabled" {
			return nil, platform.Reason(platform.ErrConflict, "capability_dependency_inactive")
		}
	}
	return nodes, nil
}

func (r Release) node() componentgraph.Node {
	return componentgraph.Node{Ref: r.ref(), SHA256: r.SHA256, Source: r.Source, Requires: r.Requires, Conflicts: r.Conflicts}
}

func LoadReleaseNode(ctx context.Context, tx *sql.Tx, p int64, ref componentgraph.Ref) (componentgraph.Node, error) {
	r, err := ReadReleaseTx(ctx, tx, p, ref)
	if errors.Is(err, sql.ErrNoRows) {
		return componentgraph.Node{}, componentgraph.ErrMissing
	}
	return r.node(), err
}

func ChangeRelease(ctx context.Context, tx *sql.Tx, p int64, ref componentgraph.Ref, rev int64, state, reason string) (Release, error) {
	if !ref.Valid() || rev <= 0 || strings.TrimSpace(reason) == "" || len([]rune(reason)) > 240 ||
		(state != "enabled" && state != "disabled" && state != "withdrawn") {
		return Release{}, platform.ErrInvalid
	}
	if err := LockReleases(ctx, tx, p, true); err != nil {
		return Release{}, err
	}
	r, err := ReadReleaseTx(ctx, tx, p, ref)
	if err != nil {
		return r, err
	}
	if r.Revision != rev || r.State == state || r.State == "withdrawn" || (r.State == "published" && state == "disabled") {
		return r, platform.Reason(platform.ErrConflict, "capability_release_transition")
	}
	nodes := r.Resolved
	if state == "enabled" {
		if nodes, err = resolveRelease(ctx, tx, p, r); err != nil {
			return r, err
		}
	} else {
		if err = invalidateAffectedGrants(ctx, tx, p, ref); err != nil {
			return r, err
		}
	}
	if err = appendReleaseEvent(ctx, tx, p, r.ID, rev+1, state, reason, nodes); err != nil {
		return r, err
	}
	return ReadReleaseTx(ctx, tx, p, ref)
}

func lookupRuntimeRelease(ctx context.Context, tx *sql.Tx, p int64, key string) (Release, error) {
	name, ver, _ := strings.Cut(key, "@")
	v, _ := strconv.ParseInt(ver, 10, 64)
	return ReadReleaseTx(ctx, tx, p, componentgraph.Ref{Identity: componentgraph.Identity{Kind: ReleaseKind, Key: name}, Version: v})
}

func requireCurrentRuntimeRelease(ctx context.Context, tx *sql.Tx, p int64, key string) error {
	if err := LockReleases(ctx, tx, p, false); err != nil {
		return err
	}
	r, err := lookupRuntimeRelease(ctx, tx, p, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.State != "enabled" {
		return platform.Reason(platform.ErrForbidden, "capability_release_inactive")
	}
	for _, node := range r.Resolved {
		if node.Ref == r.ref() {
			continue
		}
		if err = CheckPinnedRelease(ctx, tx, p, node); errors.Is(err, platform.ErrConflict) {
			return platform.Reason(platform.ErrForbidden, "capability_dependencies_inactive")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func invalidateAffectedGrants(ctx context.Context, tx *sql.Tx, p int64, target componentgraph.Ref) error {
	for _, c := range defaults() {
		r, err := lookupRuntimeRelease(ctx, tx, p, c.Key)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		affected := r.ref() == target
		if !affected && r.State == "enabled" {
			for _, n := range r.Resolved {
				affected = affected || n.Ref == target
			}
		}
		if !affected {
			continue
		}
		if err = invalidateGrants(ctx, tx, p, c.Key); err != nil {
			return err
		}
	}
	return nil
}

func invalidateGrants(ctx context.Context, tx *sql.Tx, p int64, key string) error {
	_, err := tx.ExecContext(ctx, `WITH changed AS (
		   UPDATE agent_capability_grants SET enabled=false,generation=generation+1,changed_by=$3,changed_at=clock_timestamp()
		   WHERE project_id=$1 AND capability_key=$2 AND enabled RETURNING actor,generation)
		   INSERT INTO agent_capability_grant_events(project_id,capability_key,grantee,enabled,generation,changed_by)
		   SELECT $1,$2,actor,false,generation,$3 FROM changed`, p, key, platform.Actor(ctx))
	return err
}

func CheckPinnedRelease(ctx context.Context, tx *sql.Tx, p int64, node componentgraph.Node) error {
	r, err := ReadReleaseTx(ctx, tx, p, node.Ref)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.Reason(platform.ErrConflict, "capability_release_missing")
	}
	if err != nil {
		return err
	}
	if r.SHA256 != node.SHA256 || r.State != "enabled" {
		return platform.Reason(platform.ErrConflict, "capability_release_inactive")
	}
	// Runtime admission still checks the independent grant separately.
	return nil
}
