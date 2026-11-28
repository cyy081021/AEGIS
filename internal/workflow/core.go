package workflow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type Core struct {
	DB        *sql.DB
	Artifacts artifact.ArtifactStore
}

func NewCore(db *sql.DB, blobs artifact.ArtifactStore) *Core { return &Core{DB: db, Artifacts: blobs} }

type StepSpec struct {
	Key     string      `json:"key"`
	Kind    string      `json:"kind"`
	Needs   []InputPort `json:"needs"`
	Outputs []string    `json:"outputs"`
}
type InputPort struct {
	Step string `json:"step"`
	Port string `json:"port"`
}
type DefinitionRequest struct {
	ContractVersion int        `json:"contract_version"`
	Key             string     `json:"key"`
	Steps           []StepSpec `json:"steps"`
	RequestKey      string     `json:"request_key,omitempty"`
}
type DefinitionReceipt struct {
	ID       int64  `json:"id,string"`
	Version  int64  `json:"version"`
	Revision int64  `json:"revision"`
	Digest   string `json:"digest"`
}
type RunReceipt struct {
	ContractVersion   int    `json:"contract_version"`
	ID                int64  `json:"id,string"`
	State             string `json:"state"`
	Revision          int64  `json:"revision"`
	DefinitionVersion int64  `json:"definition_version"`
}

var portTypes = map[string]map[string]string{
	"material.import_ref@1":   {"material_ref": "material_ref"},
	"document.checksum@1":     {"verified_material": "verified_material"},
	"context.extract@1":       {"cited_excerpt": "cited_excerpt"},
	"evidence.propose_link@1": {"evidence_proposal": "evidence_proposal"},
	"human.review_gate@1":     {"gate_decision": "gate_decision"},
}

var requiredInputs = map[string]map[string]string{
	"material.import_ref@1":   {},
	"document.checksum@1":     {"material_ref": "material_ref"},
	"context.extract@1":       {"material_ref": "material_ref"},
	"evidence.propose_link@1": {"verified_material": "verified_material", "cited_excerpt": "cited_excerpt"},
	"human.review_gate@1":     {"evidence_proposal": "evidence_proposal"},
}

func keyOK(s string) bool {
	if len(s) < 1 || len(s) > 64 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func IsStepKey(s string) bool { return keyOK(s) }
func validateSteps(steps []StepSpec) ([]StepSpec, error) {
	if len(steps) < 1 || len(steps) > 32 {
		return nil, platform.ErrInvalid
	}
	byKey := make(map[string]StepSpec, len(steps))
	for _, s := range steps {
		if !keyOK(s.Key) || len(s.Needs) > 8 || len(s.Outputs) < 1 || len(s.Outputs) > 8 || len(portTypes[s.Kind]) == 0 {
			return nil, fmt.Errorf("invalid step %q: %w", s.Key, platform.ErrInvalid)
		}
		if _, ok := byKey[s.Key]; ok {
			return nil, platform.ErrInvalid
		}
		seen := map[string]bool{}
		for _, p := range s.Outputs {
			if !keyOK(p) || seen[p] || portTypes[s.Kind][p] == "" {
				return nil, fmt.Errorf("invalid output %q for %s: %w", p, s.Key, platform.ErrInvalid)
			}
			seen[p] = true
		}
		byKey[s.Key] = s
	}
	indeg := map[string]int{}
	children := map[string][]string{}
	for _, s := range steps {
		indeg[s.Key] = 0
	}
	for _, s := range steps {
		seen := map[string]bool{}
		for _, n := range s.Needs {
			if !keyOK(n.Step) || !keyOK(n.Port) || seen[n.Port] {
				return nil, fmt.Errorf("invalid need %s.%s for %s: %w", n.Step, n.Port, s.Key, platform.ErrInvalid)
			}
			seen[n.Port] = true
			parent, ok := byKey[n.Step]
			if !ok || n.Step == s.Key {
				return nil, platform.ErrInvalid
			}
			found := false
			for _, o := range parent.Outputs {
				if o == n.Port {
					found = true
				}
			}
			if !found || portTypes[parent.Kind][n.Port] != requiredInputs[s.Kind][n.Port] {
				return nil, fmt.Errorf("port type mismatch %s.%s -> %s: %w", n.Step, n.Port, s.Key, platform.ErrInvalid)
			}
			indeg[s.Key]++
			children[n.Step] = append(children[n.Step], s.Key)
		}
		if len(seen) != len(requiredInputs[s.Kind]) {
			return nil, fmt.Errorf("input count mismatch for %s: %w", s.Key, platform.ErrInvalid)
		}
	}
	ready := []string{}
	for k, n := range indeg {
		if n == 0 {
			ready = append(ready, k)
		}
	}
	sort.Strings(ready)
	depth := map[string]int{}
	seen := 0
	for len(ready) > 0 {
		k := ready[0]
		ready = ready[1:]
		seen++
		if depth[k] == 0 {
			depth[k] = 1
		}
		if depth[k] > 16 {
			return nil, platform.ErrInvalid
		}
		for _, c := range children[k] {
			if depth[c] < depth[k]+1 {
				depth[c] = depth[k] + 1
			}
			indeg[c]--
			if indeg[c] == 0 {
				ready = append(ready, c)
				sort.Strings(ready)
			}
		}
	}
	if seen != len(steps) {
		return nil, platform.ErrInvalid
	}
	out := append([]StepSpec(nil), steps...)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	for i := range out {
		sort.Slice(out[i].Needs, func(a, b int) bool {
			if out[i].Needs[a].Step == out[i].Needs[b].Step {
				return out[i].Needs[a].Port < out[i].Needs[b].Port
			}
			return out[i].Needs[a].Step < out[i].Needs[b].Step
		})
		sort.Strings(out[i].Outputs)
	}
	return out, nil
}
func canonical(v any) ([]byte, string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, "", e
	}
	h := sha256.Sum256(b)
	return b, hex.EncodeToString(h[:]), nil
}

func (c *Core) Publish(ctx context.Context, p int64, req DefinitionRequest, expected int64) (DefinitionReceipt, error) {
	if c == nil || c.DB == nil || p <= 0 || req.ContractVersion < 1 || req.ContractVersion > 3 || !keyOK(req.Key) || !validReqKey(req.RequestKey) || expected < 0 {
		return DefinitionReceipt{}, platform.ErrInvalid
	}
	steps, e := validateProfileSteps(req.ContractVersion, req.Steps)
	if e != nil {
		return DefinitionReceipt{}, e
	}
	req.Steps = steps
	_, digest, e := canonical(struct {
		Contract int        `json:"contract_version"`
		Key      string     `json:"key"`
		Steps    []StepSpec `json:"steps"`
	}{req.ContractVersion, req.Key, steps})
	if e != nil {
		return DefinitionReceipt{}, e
	}
	_, requestFingerprint, e := canonical(struct {
		Contract int        `json:"contract_version"`
		Key      string     `json:"key"`
		Steps    []StepSpec `json:"steps"`
		Expected int64      `json:"expected_revision"`
	}{req.ContractVersion, req.Key, steps, expected})
	if e != nil {
		return DefinitionReceipt{}, e
	}
	body, e := json.Marshal(steps)
	if e != nil {
		return DefinitionReceipt{}, e
	}
	return c.publishDefinition(ctx, p, req.Key, req.ContractVersion, req.RequestKey, expected, body, digest, requestFingerprint)
}

func (c *Core) PublishTyped(ctx context.Context, p int64, def TypedDefinition, requestKey string, expected int64) (DefinitionReceipt, error) {
	if c == nil || c.DB == nil || p <= 0 || !validReqKey(requestKey) || expected < 0 {
		return DefinitionReceipt{}, platform.ErrInvalid
	}
	if _, err := CompileTyped(def); err != nil {
		return DefinitionReceipt{}, err
	}
	body, digest, err := canonical(def)
	if err != nil {
		return DefinitionReceipt{}, err
	}
	fp, err := fingerprint([]any{def, expected})
	if err != nil {
		return DefinitionReceipt{}, err
	}
	return c.publishDefinition(ctx, p, def.Key, 4, requestKey, expected, body, digest, fp)
}

func (c *Core) publishDefinition(ctx context.Context, p int64, key string, contract int, requestKey string, expected int64, body []byte, digest, requestFingerprint string) (DefinitionReceipt, error) {
	tx, e := c.DB.BeginTx(ctx, nil)
	if e != nil {
		return DefinitionReceipt{}, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
		return DefinitionReceipt{}, e
	}
	actor := platform.Actor(ctx)
	ownerGeneration, e := platform.MemberEpoch(ctx, tx, p, actor, "owner")
	if e != nil {
		return DefinitionReceipt{}, e
	}
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", fmt.Sprintf("workflow-definition:%d:%s:%s", p, actor, requestKey)); e != nil {
		return DefinitionReceipt{}, e
	}
	var oldFingerprint string
	var oldGeneration int64
	var receipt DefinitionReceipt
	e = tx.QueryRowContext(ctx, `SELECT definition_id,version,revision,digest,fingerprint,owner_generation FROM workflow_definition_requests WHERE project_id=$1 AND actor=$2 AND request_key=$3`, p, actor, requestKey).Scan(&receipt.ID, &receipt.Version, &receipt.Revision, &receipt.Digest, &oldFingerprint, &oldGeneration)
	if e == nil {
		if oldFingerprint != requestFingerprint || oldGeneration != ownerGeneration {
			return DefinitionReceipt{}, platform.ErrConflict
		}
		if e = tx.Commit(); e != nil {
			return DefinitionReceipt{}, e
		}
		return receipt, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return DefinitionReceipt{}, e
	}
	var id, rev int64
	e = tx.QueryRowContext(ctx, "SELECT id,revision FROM workflow_definitions WHERE project_id=$1 AND key=$2 FOR UPDATE", p, key).Scan(&id, &rev)
	if errors.Is(e, sql.ErrNoRows) {
		if expected != 0 {
			return DefinitionReceipt{}, platform.ErrConflict
		}
		e = tx.QueryRowContext(ctx, "INSERT INTO workflow_definitions(project_id,key,created_by) VALUES($1,$2,$3) RETURNING id,revision", p, key, platform.Actor(ctx)).Scan(&id, &rev)
	} else if e == nil {
		if expected <= 0 || expected != rev {
			return DefinitionReceipt{}, platform.ErrConflict
		}
		if _, e = tx.ExecContext(ctx, "UPDATE workflow_definitions SET revision=revision+1,active=true WHERE project_id=$1 AND id=$2", p, id); e == nil {
			rev++
		}
	}
	if e != nil {
		return DefinitionReceipt{}, e
	}
	var version int64
	e = tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0)+1 FROM workflow_definition_versions WHERE project_id=$1 AND definition_id=$2", p, id).Scan(&version)
	if e != nil {
		return DefinitionReceipt{}, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO workflow_definition_versions(project_id,definition_id,version,contract_version,key,steps,digest,created_by) VALUES($1,$2,$3,$8,$4,$5,$6,$7)", p, id, version, key, string(body), digest, platform.Actor(ctx), contract); e != nil {
		return DefinitionReceipt{}, e
	}
	if e = platform.Audit(ctx, tx, p, "workflow.definition.publish", id); e != nil {
		return DefinitionReceipt{}, e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO workflow_definition_requests(project_id,actor,request_key,fingerprint,owner_generation,definition_id,version,revision,digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, p, actor, requestKey, requestFingerprint, ownerGeneration, id, version, rev, digest); e != nil {
		return DefinitionReceipt{}, e
	}
	if e = tx.Commit(); e != nil {
		return DefinitionReceipt{}, e
	}
	return DefinitionReceipt{ID: id, Version: version, Revision: rev, Digest: digest}, nil
}

func fingerprint(v any) (string, error) { _, d, e := canonical(v); return d, e }
func validReqKey(s string) bool {
	if len(s) < 1 || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}
func IsRequestKey(s string) bool { return validReqKey(s) }
func SHA256(s string) string     { return digestString(s) }
func sumMaterial(ctx context.Context, tx *sql.Tx, p, id int64) (string, error) {
	var body string
	if e := tx.QueryRowContext(ctx, "SELECT body FROM materials WHERE project_id=$1 AND id=$2", p, id).Scan(&body); e != nil {
		return "", e
	}
	h := sha256.Sum256([]byte(body))
	return hex.EncodeToString(h[:]), nil
}

// The scheduler identity is never accepted as the initiating actor.
func initiatingActor(ctx context.Context) string {
	a := platform.Actor(ctx)
	if a == SchedulerActor {
		return ""
	}
	return a
}
func digestString(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func compactError(e error) string {
	if e == nil {
		return ""
	}
	s := strings.ToLower(e.Error())
	if len(s) > 160 {
		s = s[:160]
	}
	return fmt.Sprintf("%s", s)
}
