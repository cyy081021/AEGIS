// Package agentcap defines a small, versioned registry of fixed archive
// capabilities. Registry metadata never contains executable code.
package agentcap

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	ModelInvokeKey = "model.invoke@1"
	WordsKey       = "words@1"
	DigestKey      = "digest@1"
	LinesKey       = "lines@1"
	MaxInputBytes  = 32 << 10
	MaxTextBytes   = MaxInputBytes
)

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9.-]{0,63}@[1-9][0-9]{0,2}$`)
var sourcePattern = regexp.MustCompile(`^(builtin|extension):[a-z][a-z0-9.-]{0,63}@[1-9][0-9]{0,2}$`)
var actorPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// Capability is declarative metadata. Runner commands and endpoints are not
// fields in this type and cannot be registered from database or MCP input.
type Capability struct {
	Key             string          `json:"key"`
	Version         int             `json:"version"`
	Description     string          `json:"description"`
	Source          string          `json:"source"`
	Implementation  string          `json:"implementation"`
	Schema          json.RawMessage `json:"schema"`
	OutputSchema    json.RawMessage `json:"output_schema"`
	Dependencies    []string        `json:"dependencies"`
	HealthProbe     json.RawMessage `json:"health_probe"`
	Resources       json.RawMessage `json:"resources"`
	Permissions     []string        `json:"permissions"`
	IntegritySHA256 string          `json:"integrity_sha256"`
	Enabled         bool            `json:"enabled"`
}

var ErrUnknown = errors.New("unknown agent capability")
var ErrInput = errors.New("invalid capability input")

func canonicalJSON(raw json.RawMessage) json.RawMessage {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	b, _ := json.Marshal(value)
	return b
}

func capabilityIntegrity(c Capability) string {
	payload := struct {
		Key, Description, Source, Implementation string
		Version                                  int
		Schema, OutputSchema                     json.RawMessage
		Dependencies                             []string
		HealthProbe, Resources                   json.RawMessage
		Permissions                              []string
	}{c.Key, c.Description, c.Source, c.Implementation, c.Version, canonicalJSON(c.Schema), canonicalJSON(c.OutputSchema), c.Dependencies, canonicalJSON(c.HealthProbe), canonicalJSON(c.Resources), c.Permissions}
	b, _ := json.Marshal(payload)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func sameDefinition(a, b Capability) bool {
	return a.Key == b.Key && a.Version == b.Version && a.Description == b.Description && a.Source == b.Source &&
		a.Implementation == b.Implementation && bytesEqual(canonicalJSON(a.Schema), canonicalJSON(b.Schema)) &&
		bytesEqual(canonicalJSON(a.OutputSchema), canonicalJSON(b.OutputSchema)) && slicesEqual(a.Dependencies, b.Dependencies) &&
		bytesEqual(canonicalJSON(a.HealthProbe), canonicalJSON(b.HealthProbe)) && bytesEqual(canonicalJSON(a.Resources), canonicalJSON(b.Resources)) &&
		slicesEqual(a.Permissions, b.Permissions) && a.IntegritySHA256 == b.IntegritySHA256
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func defaults() []Capability {
	textSchema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string","maxLength":32768}}}`)
	permissions := []string{"project_member:editor_or_owner", "independent_owner_grant"}
	intResult := func(field string) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"type":"object","additionalProperties":false,"required":[%q],"properties":{%q:{"type":"integer","minimum":0}}}`, field, field))
	}
	caps := []Capability{
		{Key: ModelInvokeKey, Version: 1, Description: "Invoke the deployment-configured local archive model on a bounded text snapshot.", Source: "builtin:aegis-agentruntime@1", Implementation: "agentruntime.local-provider@1", Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["system","text"],"properties":{"system":{"type":"string","maxLength":8192},"text":{"type":"string","maxLength":1048576}}}`), OutputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["summary","citations"],"properties":{"summary":{"type":"string","maxLength":2000},"citations":{"type":"array","items":{"type":"integer","minimum":1},"maxItems":16}}}`), Dependencies: []string{"deployment.local_model"}, HealthProbe: json.RawMessage(`{"kind":"configured_loopback_http","path":"/health","timeout_ms":500}`), Resources: json.RawMessage(`{"max_input_bytes":1048576,"max_output_bytes":8192,"max_concurrency":2,"max_timeout_ms":120000}`), Permissions: append([]string(nil), permissions...), Enabled: true},
		{Key: WordsKey, Version: 1, Description: "Count Unicode letter and number runs in the supplied plain text.", Source: "builtin:aegis-agentcap@1", Implementation: "agentcap.compute-words@1", Schema: textSchema, OutputSchema: intResult("words"), Dependencies: []string{"mcp_stdio:archive_words"}, HealthProbe: json.RawMessage(`{"kind":"mcp_stdio","protocol":"2025-06-18","tool":"archive_words","timeout_ms":15000}`), Resources: json.RawMessage(`{"max_input_bytes":32768,"max_output_bytes":256,"max_concurrency":32}`), Permissions: append([]string(nil), permissions...), Enabled: true},
		{Key: DigestKey, Version: 1, Description: "Calculate SHA-256 and byte length for the supplied plain text using the embedded digest skill.", Source: "builtin:aegis-agentcap@1", Implementation: "agentcap.compute-digest@1", Schema: textSchema, OutputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["sha256","bytes"],"properties":{"sha256":{"type":"string","pattern":"^[a-f0-9]{64}$"},"bytes":{"type":"integer","minimum":0}}}`), Dependencies: []string{"mcp_stdio:archive_digest", "skill:archive-digest@1"}, HealthProbe: json.RawMessage(`{"kind":"mcp_stdio","protocol":"2025-06-18","tool":"archive_digest","skill_sha256":"197afa8e109425368aa110d7ae32c174f2c6c09af0e991af8aafa91066287429","timeout_ms":15000}`), Resources: json.RawMessage(`{"max_input_bytes":32768,"max_output_bytes":256,"max_concurrency":32}`), Permissions: append([]string(nil), permissions...), Enabled: true},
		{Key: LinesKey, Version: 1, Description: "Count logical lines in the supplied plain text.", Source: "builtin:aegis-agentcap@1", Implementation: "agentcap.compute-lines@1", Schema: textSchema, OutputSchema: intResult("lines"), Dependencies: []string{"mcp_stdio:archive_lines"}, HealthProbe: json.RawMessage(`{"kind":"mcp_stdio","protocol":"2025-06-18","tool":"archive_lines","timeout_ms":15000}`), Resources: json.RawMessage(`{"max_input_bytes":32768,"max_output_bytes":256,"max_concurrency":32}`), Permissions: append([]string(nil), permissions...), Enabled: true},
	}
	if SignedReferenceFixture {
		caps = append(caps, signedReferencePolicy())
	}
	for i := range caps {
		caps[i].IntegritySHA256 = capabilityIntegrity(caps[i])
	}
	return caps
}

func validateCapability(c Capability) error {
	if !keyPattern.MatchString(c.Key) || c.Version < 1 || c.Version > 999 || !strings.HasSuffix(c.Key, fmt.Sprintf("@%d", c.Version)) ||
		c.Description == "" || len([]rune(c.Description)) > 240 || !safeText(c.Description) ||
		!sourcePattern.MatchString(c.Source) || !keyPattern.MatchString(c.Implementation) ||
		!json.Valid(c.Schema) || !json.Valid(c.OutputSchema) || !json.Valid(c.HealthProbe) || !json.Valid(c.Resources) ||
		c.IntegritySHA256 != capabilityIntegrity(c) {
		return platform.ErrInvalid
	}
	for _, dep := range c.Dependencies {
		if !keyPattern.MatchString(dep) && (len(dep) > 80 || !safeText(dep)) {
			return platform.ErrInvalid
		}
	}
	for _, permission := range c.Permissions {
		if len(permission) > 96 || !safeText(permission) {
			return platform.ErrInvalid
		}
	}
	return nil
}

// Validate checks that a capability descriptor is well-formed and integrity
// protected. It does not imply that the capability is trusted or authorized.
func (c Capability) Validate() error { return validateCapability(c) }

func safeText(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || r == '<' || r == '>' || r == '`' {
			return false
		}
	}
	return strings.TrimSpace(s) == s
}

// RegisterDefaults inserts missing definitions and verifies all persisted versions.
// It is idempotent and grants no project or actor permissions.
func RegisterDefaults(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range defaults() {
		if err = validateCapability(c); err != nil {
			return fmt.Errorf("invalid built-in capability %q: %w", c.Key, err)
		}
		deps, _ := json.Marshal(c.Dependencies)
		perms, _ := json.Marshal(c.Permissions)
		_, err = tx.ExecContext(ctx, `INSERT INTO agent_capabilities
 (capability_key,version,description,source,implementation,input_schema,output_schema,dependencies,health_probe,resources,permissions,integrity_sha256,enabled)
 VALUES($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11::jsonb,$12,$13)
 ON CONFLICT(capability_key) DO NOTHING`,
			c.Key, c.Version, c.Description, c.Source, c.Implementation, string(c.Schema), string(c.OutputSchema), string(deps), string(c.HealthProbe), string(c.Resources), string(perms), c.IntegritySHA256, c.Enabled)
		if err != nil {
			return err
		}
		stored, err := readOne(ctx, tx, c.Key)
		if err != nil {
			return fmt.Errorf("verify registered capability %q: %w", c.Key, err)
		}
		if !sameDefinition(stored, c) {
			return fmt.Errorf("registered capability %q conflicts with its trusted implementation", c.Key)
		}
	}
	return tx.Commit()
}

// ReadRegistry returns validated, versioned metadata without granting access.
type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func ReadRegistry(ctx context.Context, db *sql.DB) ([]Capability, error) {
	return readRegistry(ctx, db)
}

// ReadRegistryTx is the transaction-aware readback used by authorized routes.
func ReadRegistryTx(ctx context.Context, tx *sql.Tx) ([]Capability, error) {
	return readRegistry(ctx, tx)
}

func readRegistry(ctx context.Context, q queryer) ([]Capability, error) {
	rows, err := q.QueryContext(ctx, `SELECT capability_key,version,description,source,implementation,input_schema,output_schema,
	dependencies,health_probe,resources,permissions,integrity_sha256,enabled FROM agent_capabilities ORDER BY capability_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Capability, 0, 4)
	for rows.Next() {
		var c Capability
		var schema, outputSchema, deps, probe, resources, permissions []byte
		if err = rows.Scan(&c.Key, &c.Version, &c.Description, &c.Source, &c.Implementation, &schema, &outputSchema, &deps, &probe, &resources, &permissions, &c.IntegritySHA256, &c.Enabled); err != nil {
			return nil, err
		}
		c.Schema, c.OutputSchema, c.HealthProbe, c.Resources = json.RawMessage(schema), json.RawMessage(outputSchema), json.RawMessage(probe), json.RawMessage(resources)
		if err = json.Unmarshal(deps, &c.Dependencies); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(permissions, &c.Permissions); err != nil {
			return nil, err
		}
		if err = validateCapability(c); err != nil {
			return nil, fmt.Errorf("invalid registered capability %q", c.Key)
		}
		if expected, ok := trustedDefinition(c.Key); !ok || !sameDefinition(c, expected) {
			return nil, fmt.Errorf("registered capability %q does not match its trusted implementation", c.Key)
		}
		out = append(out, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func readOne(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string) (Capability, error) {
	var c Capability
	var schema, outputSchema, deps, probe, resources, permissions []byte
	err := q.QueryRowContext(ctx, `SELECT capability_key,version,description,source,implementation,input_schema,output_schema,
 dependencies,health_probe,resources,permissions,integrity_sha256,enabled FROM agent_capabilities WHERE capability_key=$1`, key).
		Scan(&c.Key, &c.Version, &c.Description, &c.Source, &c.Implementation, &schema, &outputSchema, &deps, &probe, &resources, &permissions, &c.IntegritySHA256, &c.Enabled)
	if err != nil {
		return Capability{}, err
	}
	c.Schema, c.OutputSchema, c.HealthProbe, c.Resources = json.RawMessage(schema), json.RawMessage(outputSchema), json.RawMessage(probe), json.RawMessage(resources)
	if err = json.Unmarshal(deps, &c.Dependencies); err != nil {
		return Capability{}, err
	}
	if err = json.Unmarshal(permissions, &c.Permissions); err != nil {
		return Capability{}, err
	}
	if err = validateCapability(c); err != nil {
		return Capability{}, err
	}
	return c, nil
}

func trustedDefinition(key string) (Capability, bool) {
	for _, c := range defaults() {
		if c.Key == key {
			return c, true
		}
	}
	return Capability{}, false
}

// PutGrant records a distinct owner decision for a current project member.
// The caller's transaction also owns the audit and grant-event records.
func PutGrant(ctx context.Context, tx *sql.Tx, project int64, actor, key string, enabled bool) (int64, error) {
	if project <= 0 || !actorPattern.MatchString(actor) || !keyPattern.MatchString(key) {
		return 0, platform.ErrInvalid
	}
	if err := platform.Authorize(ctx, tx, project, "owner"); err != nil {
		return 0, err
	}
	var role string
	if err := tx.QueryRowContext(ctx, "SELECT role FROM members WHERE project_id=$1 AND actor=$2 FOR UPDATE", project, actor).Scan(&role); err != nil {
		return 0, err
	}
	if role != "editor" && role != "owner" {
		return 0, platform.ErrInvalid
	}
	trusted, ok := trustedDefinition(key)
	if !ok {
		return 0, ErrUnknown
	}
	stored, err := readOne(ctx, tx, key)
	if err != nil {
		return 0, err
	}
	if !sameDefinition(stored, trusted) || !stored.Enabled {
		return 0, ErrUnknown
	}
	if enabled {
		if err := requireCurrentRuntimeRelease(ctx, tx, project, key); err != nil {
			return 0, err
		}
	}
	var generation int64
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_capability_grants(project_id,actor,capability_key,enabled,generation,changed_by)
 VALUES($1,$2,$3,$4,1,$5)
 ON CONFLICT(project_id,actor,capability_key) DO UPDATE SET enabled=EXCLUDED.enabled,
 generation=agent_capability_grants.generation+1,changed_by=EXCLUDED.changed_by,changed_at=clock_timestamp()
 WHERE agent_capability_grants.enabled IS DISTINCT FROM EXCLUDED.enabled
 RETURNING generation`, project, actor, key, enabled, platform.Actor(ctx)).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var event int64
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_capability_grant_events(project_id,grantee,capability_key,enabled,generation,changed_by)
	VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, project, actor, key, enabled, generation, platform.Actor(ctx)).Scan(&event)
	if err != nil {
		return 0, err
	}
	return event, nil
}

// GrantEpoch checks the independent owner-issued grant and current membership
// in the caller's transaction. Role changes invalidate the stored generation.
func GrantEpoch(ctx context.Context, tx *sql.Tx, project int64, key string) (int64, error) {
	if project <= 0 || !keyPattern.MatchString(key) {
		return 0, platform.ErrInvalid
	}
	if err := platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return 0, err
	}
	trusted, ok := trustedDefinition(key)
	if !ok {
		return 0, ErrUnknown
	}
	stored, err := readOne(ctx, tx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, platform.ErrForbidden
	}
	if err != nil {
		return 0, err
	}
	if !stored.Enabled || !sameDefinition(stored, trusted) {
		return 0, platform.ErrForbidden
	}
	if err := requireCurrentRuntimeRelease(ctx, tx, project, key); err != nil {
		return 0, err
	}
	var epoch int64
	err = tx.QueryRowContext(ctx, `SELECT g.generation FROM agent_capability_grants g
 JOIN agent_capabilities c ON c.capability_key=g.capability_key
 WHERE g.project_id=$1 AND g.actor=$2 AND g.capability_key=$3 AND g.enabled AND c.enabled FOR SHARE OF g`,
		project, platform.Actor(ctx), key).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, platform.ErrForbidden
	}
	return epoch, err
}
