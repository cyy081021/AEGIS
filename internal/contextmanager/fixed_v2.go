package contextmanager

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// FixedSourceV2 is the ADR 0013 source identity supplied by the caller.
// Optionality and resolved provenance belong to the snapshot, outside this object.
type FixedSourceV2 struct {
	Kind            string           `json:"kind"`
	ID              int64            `json:"id,string"`
	Version         int64            `json:"version"`
	Origin          string           `json:"origin"`
	Role            string           `json:"role"`
	Representation  string           `json:"representation"`
	OriginalSHA256  string           `json:"original_sha256"`
	Range           *ByteRange       `json:"range,omitempty"`
	ExcerptSHA256   string           `json:"excerpt_sha256,omitempty"`
	SignedReference *SignedReference `json:"signed_reference,omitempty"`
}
type FixedSourceParent struct {
	Kind     string `json:"kind"`
	ID       int64  `json:"id,string"`
	Version  int64  `json:"version"`
	SHA256   string `json:"sha256"`
	Relation string `json:"relation"`
	Role     string `json:"role,omitempty"`
	Ordinal  int    `json:"ordinal"`
	Recipe   string `json:"recipe,omitempty"`
}
type FixedOutputRef struct {
	ExecutionID int64  `json:"execution_id,string"`
	Role        string `json:"role"`
	Ordinal     int    `json:"ordinal"`
}
type ResolvedFixedSource struct {
	FixedSourceV2
	Name                 string              `json:"name"`
	ByteLength           int64               `json:"original_byte_length"`
	Content              string              `json:"content,omitempty"`
	Optional             bool                `json:"optional,omitempty"`
	Lineage              []FixedSourceParent `json:"lineage,omitempty"`
	Review               *FixedReview        `json:"review,omitempty"`
	Output               *FixedOutputRef     `json:"output,omitempty"`
	SignedReferenceKeyID string              `json:"signed_reference_key_id,omitempty"`
}
type PinRequestV2 struct {
	ContractVersion int             `json:"contract_version"`
	Search          int64           `json:"search_id,omitempty"`
	Sources         []FixedSourceV2 `json:"sources"`
	NoSources       bool            `json:"no_sources,omitempty"`
	OptionalRoles   []string        `json:"optional_source_roles,omitempty"`
}

// Reject omitted coordinates (zero is a valid start), noncanonical decimal IDs,
// JSON null, and client-supplied provenance. Valid stored records are decoded
// into their separate resolved type.
func (q *PinRequestV2) UnmarshalJSON(data []byte) error {
	type plain PinRequestV2
	var v plain
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	fields, err := pinFields(data, []string{"contract_version", "sources"}, "optional_source_roles", "search_id", "no_sources")
	if err != nil {
		return err
	}
	var pins []json.RawMessage
	if err = json.Unmarshal(fields["sources"], &pins); err != nil {
		return err
	}
	for i, raw := range pins {
		f, err := pinFields(raw, []string{"kind", "id", "version", "origin", "role", "representation", "original_sha256"}, "range", "excerpt_sha256", "signed_reference")
		if err != nil {
			return err
		}
		s := v.Sources[i]
		if string(f["id"]) != strconv.Quote(strconv.FormatInt(s.ID, 10)) {
			return platform.ErrInvalid
		}
		if interval := f["range"]; interval != nil {
			if _, err = pinFields(interval, []string{"start", "end"}); err != nil {
				return err
			}
		}
		if s.Representation == "metadata" && f["excerpt_sha256"] != nil {
			return platform.ErrInvalid
		}
		if relation := f["signed_reference"]; relation != nil {
			fields, err := pinFields(relation, []string{"contract_version", "release_id", "version", "revision"})
			if err != nil || s.SignedReference == nil ||
				string(fields["release_id"]) != strconv.Quote(strconv.FormatInt(s.SignedReference.ReleaseID, 10)) {
				return platform.ErrInvalid
			}
		}
	}
	*q = PinRequestV2(v)
	return nil
}

// Fixed pin identities are signed. Accept a single spelling of each key and
// reject duplicate keys instead of allowing a JSON parser to pick a winner.
func pinFields(data []byte, required []string, optional ...string) (map[string]json.RawMessage, error) {
	allowed := map[string]bool{}
	for _, k := range required {
		allowed[k] = true
	}
	for _, k := range optional {
		allowed[k] = true
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if first, err := dec.Token(); err != nil || first != json.Delim('{') {
		return nil, platform.ErrInvalid
	}
	fields := map[string]json.RawMessage{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok || !allowed[name] || fields[name] != nil {
			return nil, platform.ErrInvalid
		}
		var raw json.RawMessage
		if err = dec.Decode(&raw); err != nil {
			return nil, err
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil, platform.ErrInvalid
		}
		fields[name] = raw
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	for _, k := range required {
		if fields[k] == nil {
			return nil, platform.ErrInvalid
		}
	}
	return fields, nil
}

func (q PinRequestV2) validate() (map[string]bool, error) {
	if q.ContractVersion != 2 || len(q.Sources) > MaxFixedSources || q.Search < 0 || q.NoSources != (len(q.Sources) == 0) || q.Sources == nil {
		return nil, platform.ErrInvalid
	}
	if q.NoSources && len(q.OptionalRoles) == 0 {
		return nil, nil
	}
	optional := map[string]bool{}
	for _, role := range q.OptionalRoles {
		if optional[role] {
			return nil, platform.ErrInvalid
		}
		optional[role] = true
	}
	seen := map[string]bool{}
	selected := false
	for _, s := range q.Sources {
		if s.ID <= 0 || s.Version <= 0 || !bindingRole.MatchString(s.Role) || seen[s.Role] || !validDigest(s.OriginalSHA256) {
			return nil, platform.ErrInvalid
		}
		seen[s.Role] = true
		if s.SignedReference != nil {
			if !agentcap.SignedReferenceFixture {
				return nil, platform.Reason(platform.ErrConflict, "signed_reference_disabled")
			}
			if !s.SignedReference.valid() || s.Kind != "artifact" || s.Origin != "explicit" ||
				s.Representation != "original_excerpt" || optional[s.Role] {
				return nil, platform.Reason(platform.ErrInvalid, "invalid_signed_reference")
			}
		}
		switch s.Kind {
		case "material":
			if s.Version != 1 {
				return nil, platform.ErrInvalid
			}
		case "artifact", "execution_output", "observation", "fact", "review":
		default:
			return nil, platform.ErrInvalid
		}
		switch s.Origin {
		case "explicit":
		case "selected":
			if s.Kind != "material" || s.Representation != "original_excerpt" {
				return nil, platform.ErrInvalid
			}
			selected = true
		default:
			return nil, platform.ErrInvalid
		}
		switch s.Representation {
		case "metadata":
			if s.Range != nil || s.ExcerptSHA256 != "" {
				return nil, platform.ErrInvalid
			}
		case "original_excerpt", "converted_text":
			if !validDigest(s.ExcerptSHA256) {
				return nil, platform.ErrInvalid
			}
			if s.Range == nil {
				if s.Representation == "original_excerpt" {
					return nil, platform.ErrInvalid
				}
			} else if s.Range.Start < 0 || s.Range.End <= s.Range.Start || s.Range.End-s.Range.Start > MaxItemBytes {
				return nil, platform.Reason(platform.ErrInvalid, "invalid_fixed_range")
			}
		default:
			return nil, platform.Reason(platform.ErrInvalid, "unsupported_fixed_representation")
		}
	}
	if selected != (q.Search > 0) || len(optional) >= len(q.Sources) {
		return nil, platform.ErrInvalid
	}
	for role := range optional {
		if !seen[role] {
			return nil, platform.ErrInvalid
		}
	}
	return optional, nil
}

func typedDigest(p, g int64, actor string, search int64, sources []ResolvedFixedSource) (string, error) {
	b, e := json.Marshal(struct {
		Format              string
		Project, Generation int64
		Actor               string
		Search              int64
		Sources             []ResolvedFixedSource
	}{"fixed-source@2", p, g, actor, search, sources})
	return sumHex(b), e
}

func resolvePins(ctx context.Context, tx *sql.Tx, p, g int64, q PinRequestV2, blobs artifact.Store) ([]ResolvedFixedSource, error) {
	optional, err := q.validate()
	if err != nil {
		return nil, err
	}
	var hits []selectedPassage
	if q.Search != 0 {
		var raw []byte
		if err = tx.QueryRowContext(ctx, `SELECT receipt FROM semantic_searches WHERE (project_id,id,actor,generation)=($1,$2,$3,$4)`, p, q.Search, platform.Actor(ctx), g).Scan(&raw); err != nil {
			return nil, err
		}
		var receipt struct {
			State string
			Scope json.RawMessage
			Items []selectedPassage
		}
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return nil, err
		}
		if q.NoSources {
			if len(receipt.Scope) == 0 || receipt.State != "insufficient_sources" {
				return nil, platform.ErrConflict
			}
			return []ResolvedFixedSource{}, nil
		}
		if receipt.State != "prepared" {
			return nil, platform.ErrConflict
		}
		hits = receipt.Items
	}
	result := make([]ResolvedFixedSource, 0, len(q.Sources))
	for _, s := range q.Sources {
		if s.SignedReference != nil {
			if _, err := agentcap.GrantEpoch(ctx, tx, p, agentcap.SkillReferenceModelUseKey); err != nil {
				return nil, err
			}
			break
		}
	}
	for _, s := range q.Sources {
		part, err := resolveTyped(ctx, tx, p, s, blobs)
		if err != nil {
			return nil, err
		}
		if s.Origin == "selected" && !containsSelected(hits, part) {
			return nil, platform.Reason(platform.ErrInvalid, "outside_selected_passage")
		}
		part.Optional = optional[s.Role]
		result = append(result, part)
	}
	return result, nil
}

func containsSelected(hits []selectedPassage, s ResolvedFixedSource) bool {
	for _, h := range hits {
		if !h.Selected || h.Material != s.ID || h.SHA != s.OriginalSHA256 || h.Start < 0 || h.End < h.Start || len(h.Content) != h.End-h.Start {
			continue
		}
		if s.Range.Start >= int64(h.Start) && s.Range.End <= int64(h.End) && s.Content == h.Content[s.Range.Start-int64(h.Start):s.Range.End-int64(h.Start)] {
			return true
		}
	}
	return false
}

func FreezeV2(ctx context.Context, tx *sql.Tx, p int64, q PinRequestV2, blobs artifact.Store) (FixedSnapshot, error) {
	if err := platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return FixedSnapshot{}, err
	}
	actor := platform.Actor(ctx)
	var g int64
	if err := tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present FOR SHARE`, p, actor).Scan(&g); err != nil {
		return FixedSnapshot{}, err
	}
	sources, err := resolvePins(ctx, tx, p, g, q, blobs)
	if err != nil {
		return FixedSnapshot{}, err
	}
	snap := FixedSnapshot{ContractVersion: 2, Search: q.Search, TypedSources: sources, NoSources: q.NoSources}
	snap.Digest, err = typedDigest(p, g, actor, q.Search, sources)
	if err != nil {
		return FixedSnapshot{}, err
	}
	data, err := json.Marshal(sources)
	if err != nil {
		return FixedSnapshot{}, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO fixed_context_snapshots(project_id,actor,generation,search_id,digest,sources,contract_version)
        VALUES($1,$2,$3,nullif($4::bigint,0),$5,$6,2) ON CONFLICT(project_id,actor,generation,digest) WHERE contract_version=2
        DO NOTHING RETURNING id`, p, actor, g, q.Search, snap.Digest, string(data)).Scan(&snap.ID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM fixed_context_snapshots WHERE project_id=$1 AND actor=$2 AND generation=$3 AND digest=$4 AND contract_version=2`, p, actor, g, snap.Digest).Scan(&snap.ID)
		if err != nil {
			return snap, err
		}
		return snap, CheckSignedReferencesCurrent(ctx, tx, p, sources)
	}
	if err != nil {
		return FixedSnapshot{}, err
	}
	for i, s := range sources {
		var material, artifactID, artifactVersion, obs, obsVersion, fact, factVersion, review, reviewVersion any
		switch s.Kind {
		case "material":
			material = s.ID
		case "observation":
			obs, obsVersion = s.ID, s.Version
		case "fact":
			fact, factVersion = s.ID, s.Version
		case "review":
			review, reviewVersion = s.ID, s.Version
		default:
			artifactID, artifactVersion = s.ID, s.Version
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO fixed_context_source_members(project_id,snapshot_id,ordinal,material_id,artifact_id,artifact_version,observation_id,observation_version,fact_id,fact_version,review_id,review_version)
             VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, p, snap.ID, i+1, material, artifactID, artifactVersion, obs, obsVersion, fact, factVersion, review, reviewVersion)
		if err != nil {
			return FixedSnapshot{}, err
		}
	}
	if err = platform.Audit(ctx, tx, p, "context.freeze", snap.ID); err != nil {
		return snap, err
	}
	return snap, CheckSignedReferencesCurrent(ctx, tx, p, sources)
}

func loadTypedFixed(ctx context.Context, tx *sql.Tx, p, g int64, actor string, snap FixedSnapshot, raw []byte, blobs artifact.Store) (FixedSnapshot, error) {
	if err := json.Unmarshal(raw, &snap.TypedSources); err != nil {
		return FixedSnapshot{}, err
	}
	digest, err := typedDigest(p, g, actor, snap.Search, snap.TypedSources)
	if err != nil {
		return FixedSnapshot{}, err
	}
	if digest != snap.Digest {
		return FixedSnapshot{}, platform.ErrConflict
	}
	snap.NoSources = len(snap.TypedSources) == 0
	q := PinRequestV2{ContractVersion: 2, Search: snap.Search, Sources: []FixedSourceV2{}, NoSources: snap.NoSources}
	for _, s := range snap.TypedSources {
		q.Sources = append(q.Sources, s.FixedSourceV2)
		if s.Optional {
			q.OptionalRoles = append(q.OptionalRoles, s.Role)
		}
	}
	current, err := resolvePins(ctx, tx, p, g, q, blobs)
	if err != nil {
		return FixedSnapshot{}, err
	}
	if !reflect.DeepEqual(current, snap.TypedSources) {
		return FixedSnapshot{}, platform.Reason(platform.ErrConflict, "fixed_source_changed")
	}
	return snap, CheckSignedReferencesCurrent(ctx, tx, p, current)
}
