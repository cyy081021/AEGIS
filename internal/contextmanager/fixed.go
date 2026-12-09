package contextmanager

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Pin specifies a half-open UTF-8 byte interval in an immutable material body.
type Pin struct {
	Material int64  `json:"material_id"`
	SHA      string `json:"sha256"`
	Start    int    `json:"range_start"`
	End      int    `json:"range_end"`
}

type PinRequest struct {
	Search  int64 `json:"search_id"`
	Sources []Pin `json:"sources"`
}

type FixedExcerpt struct {
	Pin
	Name       string `json:"name"`
	Family     string `json:"family"`
	Edition    string `json:"edition"`
	Language   string `json:"language"`
	Model      string `json:"model"`
	Policy     string `json:"policy"`
	Content    string `json:"content"`
	ExcerptSHA string `json:"excerpt_sha256"`
}

type FixedSnapshot struct {
	ContractVersion int                   `json:"contract_version,omitempty"`
	NoSources       bool                  `json:"no_sources,omitempty"`
	TypedSources    []ResolvedFixedSource `json:"fixed_sources,omitempty"`
	ID              int64                 `json:"id"`
	Search          int64                 `json:"search_id,omitempty"`
	Digest          string                `json:"digest"`
	Sources         []FixedExcerpt        `json:"sources,omitempty"`
}

// A projection of the stored retrieval receipt. Ranking remains independently versioned.
type selectedPassage struct {
	Pin
	Name     string `json:"name"`
	Family   string `json:"family"`
	Edition  string `json:"edition"`
	Language string `json:"language"`
	Content  string `json:"content"`
	Selected bool   `json:"selected"`
}

func extractPin(pin Pin, hit selectedPassage, body, model, policy string) (FixedExcerpt, error) {
	if !hit.Selected || pin.Material != hit.Material || !validDigest(pin.SHA) || pin.SHA != hit.SHA ||
		hit.Start < 0 || hit.End > len(body) || pin.Start < hit.Start || pin.End > hit.End || pin.Start >= pin.End {
		return FixedExcerpt{}, platform.ErrInvalid
	}
	if hit.Content != body[hit.Start:hit.End] || sumHex([]byte(body)) != pin.SHA {
		return FixedExcerpt{}, platform.ErrConflict
	}
	content := body[pin.Start:pin.End]
	if !utf8.ValidString(content) {
		return FixedExcerpt{}, platform.ErrInvalid
	}
	return FixedExcerpt{Pin: pin, Name: hit.Name, Family: hit.Family, Edition: hit.Edition, Language: hit.Language,
		Model: model, Policy: policy, Content: content, ExcerptSHA: sumHex([]byte(content))}, nil
}

func fixedDigest(project, generation int64, actor string, search int64, sources []FixedExcerpt) (string, error) {
	envelope := struct {
		Format              string
		Project, Generation int64
		Actor               string
		Search              int64
		Sources             []FixedExcerpt
	}{"fixed-excerpt@1", project, generation, actor, search, sources}
	bytes, err := json.Marshal(envelope)
	if err != nil {
		return "", err
	}
	return sumHex(bytes), nil
}

// Freeze pins only passages explicitly selected by the caller, in citation order.
func Freeze(ctx context.Context, tx *sql.Tx, p int64, req PinRequest) (FixedSnapshot, error) {
	var result FixedSnapshot
	if req.Search < 1 || len(req.Sources) < 1 || len(req.Sources) > MaxFixedSources {
		return result, platform.ErrInvalid
	}
	if err := platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return result, err
	}
	actor := platform.Actor(ctx)
	var generation int64
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT s.generation,s.receipt FROM semantic_searches s
      JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(s.project_id,s.actor,s.generation) AND e.present
      WHERE s.project_id=$1 AND s.id=$2 AND s.actor=$3`, p, req.Search, actor).Scan(&generation, &raw)
	if err != nil {
		return result, err
	}
	var receipt struct {
		State, Model, Policy string
		Items                []selectedPassage
	}
	if err = json.Unmarshal(raw, &receipt); err != nil {
		return result, err
	}
	if receipt.State != "prepared" {
		return result, platform.ErrConflict
	}
	hits := make(map[int64]selectedPassage)
	for _, hit := range receipt.Items {
		if hit.Selected {
			hits[hit.Material] = hit
		}
	}
	seen := make(map[Pin]bool)
	result.Search = req.Search
	for _, pin := range req.Sources {
		hit, ok := hits[pin.Material]
		if !ok || seen[pin] {
			return FixedSnapshot{}, platform.ErrInvalid
		}
		seen[pin] = true
		var body string
		if err = tx.QueryRowContext(ctx, "SELECT body FROM materials WHERE project_id=$1 AND id=$2", p, pin.Material).Scan(&body); err != nil {
			return FixedSnapshot{}, err
		}
		excerpt, err := extractPin(pin, hit, body, receipt.Model, receipt.Policy)
		if err != nil {
			return FixedSnapshot{}, err
		}
		result.Sources = append(result.Sources, excerpt)
	}
	result.Digest, err = fixedDigest(p, generation, actor, req.Search, result.Sources)
	if err != nil {
		return FixedSnapshot{}, err
	}
	raw, err = json.Marshal(result.Sources)
	if err != nil {
		return FixedSnapshot{}, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO fixed_context_snapshots(project_id,actor,generation,search_id,digest,sources)
        VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT(project_id,actor,generation,search_id,digest) DO NOTHING RETURNING id`,
		p, actor, generation, req.Search, result.Digest, string(raw)).Scan(&result.ID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM fixed_context_snapshots
            WHERE project_id=$1 AND actor=$2 AND generation=$3 AND search_id=$4 AND digest=$5`, p, actor, generation, req.Search, result.Digest).Scan(&result.ID)
	} else if err == nil {
		err = platform.Audit(ctx, tx, p, "context.freeze", result.ID)
	}
	return result, err
}

// LoadFixed revalidates membership and the frozen digest within the caller's transaction.
func LoadFixed(ctx context.Context, tx *sql.Tx, p, id int64, stores ...artifact.Store) (FixedSnapshot, error) {
	var result FixedSnapshot
	if id <= 0 {
		return result, platform.ErrInvalid
	}
	if err := platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return result, err
	}
	actor := platform.Actor(ctx)
	var gen int64
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT s.id,coalesce(s.search_id,0),s.digest,s.sources,s.generation,s.contract_version FROM fixed_context_snapshots s
      JOIN project_member_epochs e ON (e.project_id,e.actor,e.generation)=(s.project_id,s.actor,s.generation) AND e.present
      WHERE s.project_id=$1 AND s.actor=$2 AND s.id=$3`, p, actor, id).Scan(&result.ID, &result.Search, &result.Digest, &raw, &gen, &result.ContractVersion)
	if err != nil {
		return result, err
	}
	if result.ContractVersion == 2 {
		var blobs artifact.Store
		if len(stores) > 0 {
			blobs = stores[0]
		}
		return loadTypedFixed(ctx, tx, p, gen, actor, result, raw, blobs)
	}
	if result.ContractVersion != 1 {
		return FixedSnapshot{}, platform.ErrConflict
	}
	result.ContractVersion = 0 // Preserve the historical response shape.
	if err = json.Unmarshal(raw, &result.Sources); err != nil {
		return result, err
	}
	digest, err := fixedDigest(p, gen, actor, result.Search, result.Sources)
	if err != nil {
		return result, err
	}
	if digest != result.Digest {
		return FixedSnapshot{}, platform.ErrConflict
	}
	// At most 16 pinned passages, from immutable bodies up to the encoder's 32 KiB limit.
	// Labels may have advanced to a new edition; only the original material bytes
	// participate in rebinding a historical snapshot.
	for _, part := range result.Sources {
		var body string
		if err = tx.QueryRowContext(ctx, "SELECT body FROM materials WHERE project_id=$1 AND id=$2", p, part.Material).Scan(&body); err != nil {
			return FixedSnapshot{}, err
		}
		if part.Start < 0 || part.End <= part.Start || part.End > len(body) ||
			sumHex([]byte(body)) != part.SHA || body[part.Start:part.End] != part.Content || sumHex([]byte(part.Content)) != part.ExcerptSHA {
			return FixedSnapshot{}, platform.ErrConflict
		}
	}
	return result, nil
}
