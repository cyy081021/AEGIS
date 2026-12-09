// Package contextmanager builds immutable, permission-scoped context snapshots
// from archived project material. It deliberately has no provider integration.
package contextmanager

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	ProfileKey      = "mock-doc"
	ProfileVersion  = 1
	TokenizerRef    = "fixture-codepoint@1"
	WindowTokens    = 8192
	OutputReserve   = 1024
	SafetyMargin    = 256
	MaxExtractBytes = 4 << 20
	MaxItemBytes    = 32 << 10

	// MaxFixedSources is how many passages one fixed snapshot may pin. It was 16,
	// which capped a run long before its call budget: observe() pins two entries
	// per executed action plus the seed and any derived input, so sixteen filled
	// up after about five actions and the next snapshot was refused with no
	// closing statement. A source-reading run spends one action per file, so the
	// cap has to exceed the number of files a run may read.
	MaxFixedSources = 256
)

type Store struct {
	DB        *sql.DB
	Artifacts artifact.ArtifactStore
}

type ModelProfileRef struct {
	Key     string `json:"key"`
	Version int    `json:"version"`
}
type SourceRef struct {
	Kind    string `json:"kind"`
	ID      int64  `json:"id,string"`
	SHA256  string `json:"sha256,omitempty"`
	Version int64  `json:"version,omitempty"`
}

func (ref *SourceRef) UnmarshalJSON(data []byte) error {
	var wire struct {
		Kind    string             `json:"kind"`
		ID      platform.DecimalID `json:"id"`
		Digest  *string            `json:"sha256"`
		Version *int64             `json:"version"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	if wire.ID <= 0 {
		return platform.ErrInvalid
	}
	out := SourceRef{Kind: wire.Kind, ID: int64(wire.ID)}
	switch wire.Kind {
	case "material", "evidence":
		if wire.Digest == nil || !validDigest(*wire.Digest) || wire.Version != nil {
			return platform.ErrInvalid
		}
		out.SHA256 = *wire.Digest
	case "finding", "artifact", "asset", "exploration":
		if wire.Version == nil || *wire.Version <= 0 || wire.Digest != nil {
			return platform.ErrInvalid
		}
		out.Version = *wire.Version
	default:
		return platform.ErrInvalid
	}
	*ref = out
	return nil
}

type PrepareRequest struct {
	ContractVersion        int             `json:"contract_version"`
	RequestKey             string          `json:"request_key"`
	Query                  string          `json:"query"`
	SourceRefs             []SourceRef     `json:"source_refs"`
	Purpose                string          `json:"purpose"`
	RetrievalPolicyVersion int             `json:"retrieval_policy_version"`
	ModelProfileRef        ModelProfileRef `json:"model_profile_ref"`
}
type Budget struct {
	Window        int    `json:"window"`
	InputTokens   int    `json:"input_tokens"`
	OutputReserve int    `json:"output_reserve"`
	SafetyMargin  int    `json:"safety_margin"`
	Measurement   string `json:"measurement"`
}
type SnapshotReceipt struct {
	RetrievalPolicyVersion int    `json:"retrieval_policy_version,omitempty"`
	ContractVersion        int    `json:"contract_version"`
	ID                     int64  `json:"id,string"`
	State                  string `json:"state"`
	IndexWatermark         string `json:"index_watermark"`
	TokenizerRef           string `json:"tokenizer_ref"`
	Budget                 Budget `json:"budget"`
	SelectedCount          int    `json:"selected_count"`
}
type ByteRange struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}
type SnapshotItem struct {
	GroupSize          int        `json:"group_size,omitempty"`
	ContentGroupSHA256 string     `json:"content_group_sha256,omitempty"`
	RankReason         string     `json:"rank_reason,omitempty"`
	SourceRef          SourceRef  `json:"source_ref"`
	OriginalSHA256     string     `json:"original_sha256"`
	Representation     string     `json:"representation"`
	ByteRange          *ByteRange `json:"byte_range,omitempty"`
	DerivedSHA256      string     `json:"derived_sha256,omitempty"`
	Content            string     `json:"content,omitempty"`
	OmissionReason     string     `json:"omission_reason,omitempty"`
	Rank               int        `json:"rank"`
	HitReason          string     `json:"hit_reason"`
}
type Extracted struct {
	SourceRef      SourceRef  `json:"source_ref"`
	OriginalSHA256 string     `json:"original_sha256"`
	Representation string     `json:"representation"`
	ByteRange      *ByteRange `json:"byte_range,omitempty"`
	DerivedSHA256  string     `json:"derived_sha256,omitempty"`
	Content        string     `json:"content,omitempty"`
	OmissionReason string     `json:"omission_reason,omitempty"`
}

type source struct {
	members             []int64
	explanation         string
	ref                 SourceRef
	label, text, digest string
	hit                 string
	rank                int
	startByte           int
	required            bool
	blobID, blobVersion int64
}

func (s Store) Extract(ctx context.Context, project int64, ref SourceRef, limit int64) (Extracted, error) {
	if s.DB == nil || project <= 0 || limit <= 0 || limit > MaxExtractBytes {
		return Extracted{}, platform.ErrInvalid
	}
	item, err := s.loadSource(ctx, project, ref)
	if err != nil {
		return Extracted{}, err
	}
	return extractSource(ctx, project, item, s.Artifacts, limit)
}

func (s Store) Prepare(ctx context.Context, project int64, req PrepareRequest) (SnapshotReceipt, []SnapshotItem, error) {
	if s.DB == nil || project <= 0 || !validRequest(req) {
		return SnapshotReceipt{}, nil, platform.ErrInvalid
	}
	canonical, err := json.Marshal(req)
	if err != nil {
		return SnapshotReceipt{}, nil, platform.ErrInvalid
	}
	fingerprint := sha256.Sum256(canonical)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SnapshotReceipt{}, nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	actor := platform.Actor(ctx)
	var generation int64
	if err = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present=true`, project, actor).Scan(&generation); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	replay := func(tx *sql.Tx) (SnapshotReceipt, []SnapshotItem, bool, error) {
		var priorID, priorGeneration int64
		var priorFingerprint []byte
		err := tx.QueryRowContext(ctx, `SELECT id,fingerprint,actor_generation FROM context_snapshots
			WHERE project_id=$1 AND actor=$2 AND request_key=$3`, project, actor, req.RequestKey).Scan(&priorID, &priorFingerprint, &priorGeneration)
		if errors.Is(err, sql.ErrNoRows) {
			return SnapshotReceipt{}, nil, false, nil
		}
		if err != nil {
			return SnapshotReceipt{}, nil, true, err
		}
		if priorGeneration != generation {
			return SnapshotReceipt{}, nil, true, platform.ErrForbidden
		}
		if !bytes.Equal(priorFingerprint, fingerprint[:]) {
			return SnapshotReceipt{}, nil, true, platform.Reason(platform.ErrConflict, "idempotency_conflict")
		}
		receipt, items, err := readSnapshot(ctx, tx, project, priorID)
		return receipt, items, true, err
	}
	if receipt, items, found, e := replay(tx); found {
		return receipt, items, e
	}
	var watermark int64
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM materials WHERE project_id=$1", project).Scan(&watermark); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	tx.Rollback()

	// Candidate discovery uses a separate authorized transaction. The fixed
	// explicit references are mandatory; FTS hits are optional and disclosed.
	candidates, err := s.discover(ctx, project, req, watermark)
	if err != nil {
		return SnapshotReceipt{}, nil, err
	}
	items := make([]SnapshotItem, 0, len(candidates))
	base := codepoints("AEGIS benign archive context v1\n" + req.Query)
	used := base
	extracted := make([]Extracted, len(candidates))
	fullText := make([]string, len(candidates))
	for i, c := range candidates {
		readLimit := int64(MaxExtractBytes)
		if c.blobID != 0 {
			readLimit = MaxItemBytes
		}
		item, e := extractSource(ctx, project, c, s.Artifacts, readLimit)
		if e != nil {
			return SnapshotReceipt{}, nil, e
		}
		if c.startByte > 0 && c.startByte < len(item.Content) {
			item.Content = item.Content[c.startByte:]
			item.Representation = "transformed_text"
		}
		if len(item.Content) > MaxItemBytes {
			item.Content = utf8Prefix(item.Content, MaxItemBytes)
			if item.Representation == "raw_content" {
				item.Representation = "transformed_text"
			}
		}
		extracted[i] = item
		fullText[i] = item.Content
		if c.required && item.Representation != "raw_content" && item.Representation != "transformed_text" && item.Representation != "summary" {
			return SnapshotReceipt{}, nil, platform.Reason(platform.ErrConflict, "required_source_unreadable")
		}
	}
	available := WindowTokens - base - OutputReserve - SafetyMargin
	requiredFlags := make([]bool, len(candidates))
	for i, c := range candidates {
		requiredFlags[i] = c.required
		if c.required {
			available--
		}
	}
	excerpts, ok := minimumExcerpts(fullText, requiredFlags, available, 128)
	if !ok {
		return SnapshotReceipt{}, nil, platform.Reason(platform.ErrConflict, "budget_exceeded")
	}
	// Reserve a minimum excerpt for every mandatory source before optional hits.
	for i, c := range candidates {
		if !c.required {
			continue
		}
		x := &extracted[i]
		excerpt := excerpts[i]
		if len(excerpt) < len(fullText[i]) && x.Representation != "summary" {
			x.Representation = "transformed_text"
		}
		x.Content = excerpt
		x.ByteRange = &ByteRange{Start: int64(c.startByte), End: int64(c.startByte + len(excerpt))}
		x.DerivedSHA256 = sumHex([]byte(excerpt))
		used += codepoints("\n" + excerpt)
	}
	// Give the remaining mandatory window to mandatory sources before optional
	// ranking results. This preserves source pairs even under tight budgets.
	for i, c := range candidates {
		if !c.required {
			continue
		}
		x := &extracted[i]
		remaining := WindowTokens - used - OutputReserve - SafetyMargin - 1
		if remaining <= 0 {
			continue
		}
		target := codepointPrefix(fullText[i], codepoints(x.Content)+remaining)
		if len(target) > len(x.Content) {
			used += codepoints(target) - codepoints(x.Content)
			x.Content = target
			if len(target) < len(fullText[i]) && x.Representation != "summary" {
				x.Representation = "transformed_text"
			}
			x.ByteRange = &ByteRange{int64(c.startByte), int64(c.startByte + len(target))}
			x.DerivedSHA256 = sumHex([]byte(target))
		}
	}
	for i, c := range candidates {
		if c.required {
			continue
		}
		x := &extracted[i]
		remaining := WindowTokens - used - OutputReserve - SafetyMargin - 1
		text := codepointPrefix(x.Content, remaining)
		if int64(len(text)) > MaxItemBytes {
			text = utf8Prefix(text, MaxItemBytes)
		}
		if text != "" {
			used += codepoints("\n" + text)
			if len(text) < len(x.Content) && x.Representation != "summary" {
				x.Representation = "transformed_text"
			}
			x.Content = text
			x.ByteRange = &ByteRange{int64(c.startByte), int64(c.startByte + len(text))}
			x.DerivedSHA256 = sumHex([]byte(text))
		} else {
			x.Content = ""
			x.Representation = "metadata_only"
			x.ByteRange = nil
			x.DerivedSHA256 = ""
			if x.OmissionReason == "" {
				x.OmissionReason = "budget"
			}
		}
	}
	for i, c := range candidates {
		x := extracted[i]
		if x.Representation != "raw_content" && x.Representation != "transformed_text" && x.Representation != "summary" && x.OmissionReason == "" {
			x.OmissionReason = "unsupported_or_too_large"
		}
		if x.Representation == "summary" {
			x.ByteRange = nil
		}
		item := toItem(x)
		item.Rank, item.HitReason = c.rank, c.hit
		if req.RetrievalPolicyVersion > 1 {
			item.GroupSize = max(1, len(c.members))
			item.ContentGroupSHA256 = c.digest
			item.RankReason = c.explanation
		}
		items = append(items, item)
	}
	inputTokens := used
	if inputTokens+OutputReserve+SafetyMargin > WindowTokens {
		return SnapshotReceipt{}, nil, platform.Reason(platform.ErrConflict, "budget_exceeded")
	}
	queryDigest := sha256.Sum256([]byte(req.Query))
	tx, err = s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SnapshotReceipt{}, nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	var current int64
	if err = tx.QueryRowContext(ctx, `SELECT generation FROM project_member_epochs WHERE project_id=$1 AND actor=$2 AND present=true`, project, actor).Scan(&current); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	if generation != current {
		return SnapshotReceipt{}, nil, platform.Reason(platform.ErrForbidden, "membership_changed")
	}
	// Serialize only the commit window. Waiters never pin an extra pool connection
	// while another request is reading a Blob or checking a source.
	lockKey := fmt.Sprintf("aegis-context:%d:%s:%s", project, actor, req.RequestKey)
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lockKey); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	if receipt, items, found, e := replay(tx); found {
		return receipt, items, e
	}
	for _, c := range candidates {
		current, err := s.loadSourceTx(ctx, tx, project, c.ref)
		if err != nil {
			return SnapshotReceipt{}, nil, err
		}
		if current.digest != c.digest {
			return SnapshotReceipt{}, nil, platform.Reason(platform.ErrConflict, "source_digest_changed")
		}
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO context_snapshots(project_id,actor,actor_generation,request_key,fingerprint,query_digest,query,purpose,policy_version,model_key,model_version,tokenizer_ref,window_tokens,input_tokens,output_reserve,safety_margin,measurement,state,index_watermark) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,'estimate','ready',$17) RETURNING id`,
		project, actor, generation, req.RequestKey, fingerprint[:], queryDigest[:], req.Query, req.Purpose, req.RetrievalPolicyVersion, req.ModelProfileRef.Key, req.ModelProfileRef.Version, TokenizerRef, WindowTokens, inputTokens, OutputReserve, SafetyMargin, watermark).Scan(&id)
	if err != nil {
		return SnapshotReceipt{}, nil, err
	}
	for i, item := range items {
		raw, _ := json.Marshal(item.SourceRef)
		_, err = tx.ExecContext(ctx, `INSERT INTO context_snapshot_items(project_id,snapshot_id,ordinal,source_ref,original_sha256,representation,range_start,range_end,derived_sha256,content,omission_reason,rank,hit_reason,material_members,rank_reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			project, id, i+1, raw, item.OriginalSHA256, item.Representation, nullableRange(item.ByteRange, true), nullableRange(item.ByteRange, false), nullableString(item.DerivedSHA256), nullableString(item.Content), nullableString(item.OmissionReason), item.Rank, item.HitReason, pq.Array(candidates[i].members), nullableString(item.RankReason))
		if err != nil {
			return SnapshotReceipt{}, nil, err
		}
	}
	if err = platform.Audit(ctx, tx, project, "context.snapshot.prepare", id); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	if err = tx.Commit(); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	return SnapshotReceipt{RetrievalPolicyVersion: policyField(req.RetrievalPolicyVersion), ContractVersion: 1, ID: id, State: "ready", IndexWatermark: fmt.Sprint(watermark), TokenizerRef: TokenizerRef, Budget: Budget{Window: WindowTokens, InputTokens: inputTokens, OutputReserve: OutputReserve, SafetyMargin: SafetyMargin, Measurement: "estimate"}, SelectedCount: countSelected(items)}, items, nil
}

func (s Store) discover(ctx context.Context, project int64, req PrepareRequest, watermark int64) ([]source, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return nil, err
	}
	out := make([]source, 0, 32)
	positions := map[string]int{}
	add := func(c source) {
		k := refKey(c.ref)
		if req.RetrievalPolicyVersion > 1 && c.ref.Kind == "material" {
			k = "material-body:" + c.digest
			if len(c.members) == 0 {
				c.members = []int64{c.ref.ID}
			}
		}
		if i, ok := positions[k]; ok {
			if len(c.members) > 0 {
				out[i].members = mergeIDs(out[i].members, c.members)
			}
			if c.hit == "full_text" && (req.RetrievalPolicyVersion == 1 || !out[i].required) {
				out[i].startByte = c.startByte
			}
			return
		}
		if c.explanation == "" {
			c.explanation = c.hit
		}
		positions[k] = len(out)
		c.rank = len(out) + 1
		out = append(out, c)
	}
	for _, ref := range req.SourceRefs {
		c, e := s.loadSourceTx(ctx, tx, project, ref)
		if e != nil {
			return nil, e
		}
		c.hit = "explicit"
		c.required = true
		c.rank = len(out) + 1
		add(c)
	}
	// The query and GIN index share the v1 tokenizer. Every channel resolves
	// identifiers within the authorized project and has a global candidate cap.
	readMaterials := func(query, reason string) ([]source, error) {
		rows, err := tx.QueryContext(ctx, query, project, req.Query, watermark)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []source
		for rows.Next() {
			var c source
			if err = rows.Scan(&c.ref.ID, &c.label, &c.text, &c.startByte); err != nil {
				return nil, err
			}
			c.ref.Kind = "material"
			c.digest = sumHex([]byte(c.text))
			c.ref.SHA256 = c.digest
			c.hit = reason
			result = append(result, c)
		}
		return result, rows.Err()
	}
	var exact, fulltext []source
	if req.RetrievalPolicyVersion == 1 {
		exact, err = readMaterials(`SELECT id,name,body,0 FROM materials WHERE project_id=$1 AND id<=$3
		AND lower(name COLLATE "C")=lower($2 COLLATE "C") ORDER BY id LIMIT 20`, "exact")
		if err != nil {
			return nil, err
		}
		fulltext, err = readMaterials(`WITH query AS MATERIALIZED (
		SELECT plainto_tsquery('pg_catalog.english'::regconfig,aegis_context_terms_v1($2)) AS terms
	), hits AS (
		SELECT DISTINCT ON(c.material_id) c.material_id,c.start_char,ts_rank_cd(c.terms,q.terms) score
		FROM context_material_chunks c CROSS JOIN query q
		WHERE c.project_id=$1 AND c.material_id<=$3 AND c.terms @@ q.terms
		ORDER BY c.material_id,score DESC,c.start_char
	), top_hits AS (
		SELECT * FROM hits ORDER BY score DESC,material_id LIMIT 20
	)
	SELECT m.id,m.name,m.body,octet_length(left(m.body,h.start_char))
	FROM top_hits h JOIN materials m ON m.id=h.material_id AND m.project_id=$1
	ORDER BY h.score DESC,m.id`, "full_text")
		if err != nil {
			return nil, err
		}
	} else {
		exact, err = groupedMaterials(ctx, tx, project, req, watermark, true)
		if err != nil {
			return nil, err
		}
		fulltext, err = groupedMaterials(ctx, tx, project, req, watermark, false)
		if err != nil {
			return nil, err
		}
	}
	for _, c := range exact {
		add(c)
	}

	type anchor struct {
		ID      int64  `json:"id"`
		Version int64  `json:"version"`
		Kind    string `json:"kind"`
		Ord     int    `json:"ord"`
	}
	anchors := []anchor{}
	for i, ref := range req.SourceRefs {
		if ref.Kind == "asset" || ref.Kind == "exploration" {
			anchors = append(anchors, anchor{ref.ID, ref.Version, ref.Kind, i + 1})
		}
	}
	materialIDs := make([]int64, 0, len(fulltext)+len(exact))
	for _, list := range [][]source{exact, fulltext} {
		for _, c := range list {
			if len(c.members) > 0 {
				materialIDs = append(materialIDs, c.members...)
			} else {
				materialIDs = append(materialIDs, c.ref.ID)
			}
		}
	}
	if req.RetrievalPolicyVersion > 1 {
		for _, ref := range req.SourceRefs {
			if ref.Kind == "material" {
				materialIDs = append(materialIDs, ref.ID)
			}
		}
	}
	pins, err := json.Marshal(anchors)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH anchors AS (
		SELECT id,version,kind,ord FROM jsonb_to_recordset($2::jsonb) AS x(id bigint,version bigint,kind text,ord bigint)
		UNION ALL
		SELECT nv.node_id,nv.version,nv.graph,100+m.ord
		FROM unnest($3::bigint[]) WITH ORDINALITY AS m(id,ord)
		JOIN artifacts a ON a.project_id=$1 AND a.material_id=m.id
		JOIN graph_node_versions nv ON nv.project_id=$1 AND nv.artifact_id=a.id
		JOIN graph_nodes n ON (n.project_id,n.id)=(nv.project_id,nv.node_id)
		WHERE n.archived_at IS NULL AND NOT EXISTS (SELECT FROM graph_node_versions later WHERE later.project_id=n.project_id AND later.node_id=n.id AND later.version>nv.version)
	), neighbors AS (
		SELECT CASE WHEN e.from_node_id=x.id THEN e.to_node_id ELSE e.from_node_id END AS id,
			CASE WHEN e.from_node_id=x.id THEN e.to_version ELSE e.from_version END AS version,
			e.graph,min(x.ord) AS ord
		FROM anchors x JOIN graph_edges e ON e.project_id=$1 AND e.graph=x.kind AND
			((e.from_node_id,e.from_version)=(x.id,x.version) OR (e.to_node_id,e.to_version)=(x.id,x.version))
		WHERE e.kind IN ('documents','contains','depends_on','supports','contradicts','references','addresses','derives_from')
		GROUP BY 1,2,3 ORDER BY ord,id,version,graph LIMIT 20
	)
	SELECT nv.node_id,nv.version,nv.graph,nv.label,encode(av.sha256,'hex'),nv.artifact_id,nv.artifact_version
	FROM neighbors h JOIN graph_node_versions nv ON (nv.project_id,nv.node_id,nv.version,nv.graph)=($1,h.id,h.version,h.graph)
	JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(nv.project_id,nv.artifact_id,nv.artifact_version)
	ORDER BY h.ord,nv.node_id,nv.version,nv.graph`, project, string(pins), pq.Array(materialIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var related []source
	for rows.Next() {
		var c source
		if err = rows.Scan(&c.ref.ID, &c.ref.Version, &c.ref.Kind, &c.label, &c.digest, &c.blobID, &c.blobVersion); err != nil {
			return nil, err
		}
		c.hit = "relationship"
		related = append(related, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// Stable reciprocal-rank fusion uses the frozen Core-0 denominator 60.
	// Explicit pinned sources retain priority; ties break on typed fixed refs.
	for _, c := range FuseRanked(fulltext, related) {
		add(c)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// FuseRanked merges two already-ranked channels with fixed reciprocal-rank
// weights. It is exported to make the frozen ranking rule independently testable.
func FuseRanked(fulltext, relationship []source) []source {
	type scored struct {
		source
		score float64
	}
	byKey := map[string]*scored{}
	add := func(list []source, channel string) {
		for pos, c := range list {
			key := refKey(c.ref)
			entry := byKey[key]
			if entry == nil {
				entry = &scored{source: c}
				byKey[key] = entry
			}
			rank := pos + 1
			entry.score += 1 / float64(60+rank)
			if channel == "full_text" {
				entry.hit = "full_text"
			} else if entry.hit != "full_text" {
				entry.hit = "relationship"
			}
		}
	}
	add(fulltext, "full_text")
	add(relationship, "relationship")
	out := make([]scored, 0, len(byKey))
	for _, v := range byKey {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		a, b := out[i].ref, out[j].ref
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return a.SHA256 < b.SHA256
	})
	result := make([]source, len(out))
	for i, v := range out {
		result[i] = v.source
		result[i].rank = i + 1
	}
	return result
}

func (s Store) loadSource(ctx context.Context, project int64, ref SourceRef) (source, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return source{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return source{}, err
	}
	c, err := s.loadSourceTx(ctx, tx, project, ref)
	if err != nil {
		return source{}, err
	}
	return c, tx.Commit()
}
func (s Store) loadSourceTx(ctx context.Context, tx *sql.Tx, project int64, ref SourceRef) (source, error) {
	if ref.ID <= 0 {
		return source{}, platform.ErrInvalid
	}
	c := source{ref: ref}
	switch ref.Kind {
	case "material":
		if ref.Version != 0 || !validDigest(ref.SHA256) {
			return source{}, platform.ErrInvalid
		}
		err := tx.QueryRowContext(ctx, `SELECT name,body FROM materials WHERE project_id=$1 AND id=$2`, project, ref.ID).Scan(&c.label, &c.text)
		if err != nil {
			return source{}, err
		}
		c.digest = sumHex([]byte(c.text))
		if c.digest != ref.SHA256 {
			return source{}, platform.Reason(platform.ErrConflict, "source_digest_changed")
		}
	case "evidence":
		if ref.Version != 0 || !validDigest(ref.SHA256) {
			return source{}, platform.ErrInvalid
		}
		err := tx.QueryRowContext(ctx, `SELECT e.note FROM evidence e WHERE e.project_id=$1 AND e.id=$2`, project, ref.ID).Scan(&c.text)
		if err != nil {
			return source{}, err
		}
		c.label = "evidence"
		c.digest = sumHex([]byte(c.text))
		if c.digest != ref.SHA256 {
			return source{}, platform.Reason(platform.ErrConflict, "source_digest_changed")
		}
	case "artifact":
		if ref.Version <= 0 || ref.SHA256 != "" {
			return source{}, platform.ErrInvalid
		}
		err := tx.QueryRowContext(ctx, `SELECT a.name,encode(v.sha256,'hex') FROM artifacts a JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id) WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, ref.ID, ref.Version).Scan(&c.label, &c.digest)
		if err != nil {
			return source{}, err
		}
		c.blobID, c.blobVersion = ref.ID, ref.Version
	case "asset", "exploration":
		if ref.Version <= 0 || ref.SHA256 != "" {
			return source{}, platform.ErrInvalid
		}
		err := tx.QueryRowContext(ctx, `SELECT nv.label,encode(av.sha256,'hex'),nv.artifact_id,nv.artifact_version FROM graph_nodes n JOIN graph_node_versions nv ON (nv.project_id,nv.node_id)=(n.project_id,n.id) JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(nv.project_id,nv.artifact_id,nv.artifact_version) WHERE n.project_id=$1 AND n.id=$2 AND n.graph=$3 AND nv.version=$4`, project, ref.ID, ref.Kind, ref.Version).Scan(&c.label, &c.digest, &c.blobID, &c.blobVersion)
		if err != nil {
			return source{}, err
		}
	case "finding":
		if ref.Version <= 0 || ref.SHA256 != "" {
			return source{}, platform.ErrInvalid
		}
		err := tx.QueryRowContext(ctx, `SELECT jsonb_build_object('status',f.status,'revision',f.revision,'goal_id',f.goal_id,'goal_version',f.goal_version,'conclusion_id',f.conclusion_id,'conclusion_version',f.conclusion_version,'review',(SELECT jsonb_build_object('status',r.status,'rationale',r.rationale,'actor',r.actor,'link_id',r.link_id,'edge_id',r.edge_id) FROM finding_reviews r WHERE r.project_id=f.project_id AND r.finding_id=f.id AND r.revision=f.revision))::text FROM findings f WHERE f.project_id=$1 AND f.id=$2 AND f.revision=$3 AND f.archived=false`, project, ref.ID, ref.Version).Scan(&c.text)
		if err != nil {
			return source{}, err
		}
		c.label = "finding"
		c.digest = sumHex([]byte(c.text))
	default:
		return source{}, platform.ErrInvalid
	}
	return c, nil
}

func extractSource(ctx context.Context, project int64, c source, blobs artifact.ArtifactStore, limit int64) (Extracted, error) {
	out := Extracted{SourceRef: c.ref, OriginalSHA256: c.digest}
	switch c.ref.Kind {
	case "material", "evidence", "finding":
		if int64(len(c.text)) > limit {
			out.Representation = "metadata_only"
			out.OmissionReason = "source_too_large"
			return out, nil
		}
		out.Content = c.text
		out.Representation = "raw_content"
		if c.ref.Kind == "finding" {
			out.Representation = "summary"
		}
		out.ByteRange = &ByteRange{0, int64(len(c.text))}
		out.DerivedSHA256 = sumHex([]byte(c.text))
	case "artifact", "asset", "exploration":
		if blobs == nil {
			out.Representation = "metadata_only"
			out.OmissionReason = "artifact_store_unavailable"
			return out, nil
		}
		var b cappedBuffer
		b.limit = limit
		blobID, blobVersion := c.blobID, c.blobVersion
		if blobID == 0 {
			blobID, blobVersion = c.ref.ID, c.ref.Version
		}
		meta, err := blobs.StreamTo(ctx, project, blobID, blobVersion, &b)
		if err != nil {
			return Extracted{}, err
		}
		if meta.SHA256 != c.digest || b.total != int64(meta.ByteLength) {
			return Extracted{}, errors.New("contextmanager: artifact verification mismatch")
		}
		// A verified file may exceed the retained prefix. A prefix can end inside
		// a code point; trim just the trailing incomplete encoding.
		if b.overflow {
			data := b.Bytes()
			for i := 0; i < utf8.UTFMax-1 && len(data) > 0 && !utf8.Valid(data); i++ {
				data = data[:len(data)-1]
			}
			b.buf.Truncate(len(data))
		}
		if b.binary || b.pendingLen != 0 {
			out.Representation = "metadata_only"
			out.OmissionReason = "binary_or_invalid_utf8"
			return out, nil
		}
		out.ByteRange = &ByteRange{0, int64(b.Len())}
		out.Content = string(b.Bytes())
		out.Representation = "raw_content"
		if b.overflow {
			out.Representation = "transformed_text"
		}
		out.DerivedSHA256 = sumHex(b.Bytes())
	default:
		return Extracted{}, platform.ErrInvalid
	}
	return out, nil
}

type cappedBuffer struct {
	buf        bytes.Buffer
	limit      int64
	total      int64
	overflow   bool
	binary     bool
	pending    [utf8.UTFMax]byte
	pendingLen int
}

// Do not embed bytes.Buffer. io.Copy would call its promoted ReadFrom and bypass
// quota accounting and the full-stream byte count.
func (b *cappedBuffer) Bytes() []byte { return b.buf.Bytes() }
func (b *cappedBuffer) Len() int      { return b.buf.Len() }

// Classify the entire verified artifact even when the retained excerpt ends
// earlier. Keep at most one unfinished rune across writes.
func (b *cappedBuffer) inspectText(data []byte) {
	if b.binary || len(data) == 0 {
		return
	}
	if bytes.IndexByte(data, 0) >= 0 {
		b.binary = true
		return
	}
	if b.pendingLen != 0 {
		for len(data) > 0 && !utf8.FullRune(b.pending[:b.pendingLen]) {
			b.pending[b.pendingLen] = data[0]
			b.pendingLen++
			data = data[1:]
		}
		if !utf8.FullRune(b.pending[:b.pendingLen]) {
			return
		}
		if !utf8.Valid(b.pending[:b.pendingLen]) {
			b.binary = true
			return
		}
		b.pendingLen = 0
	}
	end := len(data)
	for i := end - 1; i >= 0 && end-i < utf8.UTFMax; i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				b.pendingLen = copy(b.pending[:], data[i:])
				end = i
			}
			break
		}
	}
	b.binary = !utf8.Valid(data[:end])
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.inspectText(p)
	remaining := b.limit - int64(b.Len())
	if remaining > 0 {
		n := int64(len(p))
		if n > remaining {
			n = remaining
		}
		_, _ = b.buf.Write(p[:n])
	}
	b.total += int64(len(p))
	if b.total > b.limit {
		b.overflow = true
	}
	return len(p), nil
}
func validRequest(r PrepareRequest) bool {
	for _, ch := range r.RequestKey {
		if ch < 33 || ch > 126 {
			return false
		}
	}
	if r.ContractVersion != 1 || len(r.RequestKey) < 1 || len(r.RequestKey) > 128 || strings.TrimSpace(r.Query) == "" || len([]rune(r.Query)) > 2048 || r.Purpose != "document_check" && r.Purpose != "evidence_review" && r.Purpose != "material_qa" || (r.RetrievalPolicyVersion < 1 || r.RetrievalPolicyVersion > 5) || r.ModelProfileRef.Key != ProfileKey || r.ModelProfileRef.Version != ProfileVersion || len(r.SourceRefs) > 100 {
		return false
	}
	for _, ref := range r.SourceRefs {
		if ref.ID <= 0 {
			return false
		}
		if ref.Kind == "material" || ref.Kind == "evidence" {
			if ref.Version != 0 || !validDigest(ref.SHA256) {
				return false
			}
		} else if ref.Kind == "artifact" || ref.Kind == "asset" || ref.Kind == "exploration" || ref.Kind == "finding" {
			if ref.Version <= 0 || ref.SHA256 != "" {
				return false
			}
		} else {
			return false
		}
	}
	return true
}
func validDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == sha256.Size && strings.ToLower(s) == s
}
func sumHex(b []byte) string    { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func refKey(r SourceRef) string { return fmt.Sprintf("%s:%d:%d:%s", r.Kind, r.ID, r.Version, r.SHA256) }
func codepoints(s string) int   { return utf8.RuneCountInString(s) }
func utf8Prefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
func codepointPrefix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}
func minimumExcerpts(texts []string, required []bool, available, minimum int) ([]string, bool) {
	if len(texts) != len(required) || minimum < 1 {
		return nil, false
	}
	out := make([]string, len(texts))
	for i, v := range required {
		if !v {
			continue
		}
		out[i] = codepointPrefix(texts[i], minimum)
		available -= codepoints(out[i])
		if available < 0 || out[i] == "" {
			return nil, false
		}
	}
	return out, true
}
func toItem(x Extracted) SnapshotItem {
	return SnapshotItem{SourceRef: x.SourceRef, OriginalSHA256: x.OriginalSHA256, Representation: x.Representation, ByteRange: x.ByteRange, DerivedSHA256: x.DerivedSHA256, Content: x.Content, OmissionReason: x.OmissionReason}
}
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func nullableRange(r *ByteRange, start bool) any {
	if r == nil {
		return nil
	}
	if start {
		return r.Start
	}
	return r.End
}
func countSelected(v []SnapshotItem) int {
	n := 0
	for _, i := range v {
		if i.Content != "" {
			n++
		}
	}
	return n
}
func readSnapshot(ctx context.Context, tx *sql.Tx, project, id int64) (SnapshotReceipt, []SnapshotItem, error) {
	var out SnapshotReceipt
	out.ContractVersion = 1
	out.ID = id
	out.State = "ready"
	out.TokenizerRef = TokenizerRef
	var window, input, reserve, margin int
	err := tx.QueryRowContext(ctx, `SELECT CASE WHEN policy_version>1 THEN policy_version ELSE 0 END,index_watermark,tokenizer_ref,window_tokens,input_tokens,output_reserve,safety_margin,measurement FROM context_snapshots WHERE project_id=$1 AND id=$2 AND state='ready'`, project, id).Scan(&out.RetrievalPolicyVersion, &out.IndexWatermark, &out.TokenizerRef, &window, &input, &reserve, &margin, &out.Budget.Measurement)
	if err != nil {
		return SnapshotReceipt{}, nil, err
	}
	out.Budget = Budget{Window: window, InputTokens: input, OutputReserve: reserve, SafetyMargin: margin, Measurement: out.Budget.Measurement}
	rows, err := tx.QueryContext(ctx, `SELECT source_ref,original_sha256,representation,range_start,range_end,derived_sha256,content,omission_reason,rank,hit_reason,coalesce(rank_reason,''),CASE WHEN rank_reason IS NULL THEN 0 ELSE coalesce(cardinality(material_members),1) END FROM context_snapshot_items WHERE project_id=$1 AND snapshot_id=$2 ORDER BY ordinal`, project, id)
	if err != nil {
		return SnapshotReceipt{}, nil, err
	}
	defer rows.Close()
	items := []SnapshotItem{}
	for rows.Next() {
		var i SnapshotItem
		var raw []byte
		var start, end sql.NullInt64
		var derived, content, omission sql.NullString
		if err = rows.Scan(&raw, &i.OriginalSHA256, &i.Representation, &start, &end, &derived, &content, &omission, &i.Rank, &i.HitReason, &i.RankReason, &i.GroupSize); err != nil {
			return SnapshotReceipt{}, nil, err
		}
		if err = json.Unmarshal(raw, &i.SourceRef); err != nil {
			return SnapshotReceipt{}, nil, err
		}
		if start.Valid && end.Valid {
			i.ByteRange = &ByteRange{start.Int64, end.Int64}
		}
		if i.GroupSize > 0 {
			i.ContentGroupSHA256 = i.OriginalSHA256
		}
		i.DerivedSHA256 = derived.String
		i.Content = content.String
		i.OmissionReason = omission.String
		items = append(items, i)
	}
	if err = rows.Err(); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	if err = tx.Commit(); err != nil {
		return SnapshotReceipt{}, nil, err
	}
	out.SelectedCount = countSelected(items)
	return out, items, nil
}

var _ io.Writer = (*cappedBuffer)(nil)
