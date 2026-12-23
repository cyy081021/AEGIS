package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/checktool"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

//go:embed protocols/*.json
var protocols embed.FS

type FixtureRequest struct {
	Run      platform.DecimalID `json:"run_id"`
	Tool     string             `json:"tool"`
	Key      string             `json:"request_key"`
	Timeout  int                `json:"timeout_ms"`
	Expected *FixtureFence      `json:"-"`
	Scope    *FixtureScope      `json:"-"`
}

// FixtureFence pins the authorizations and deployment used to accept a fixed
// property check. A caller of the existing HTTP execution API cannot set it.
// Declaration is the canonical digest of the tool's declaration, so a
// configuration change invalidates a fence recorded under the old one.
type FixtureFence struct {
	Member, Tool, Execution int64
	Deployment              string
	Declaration             string
}

type FixtureScope struct {
	Check, Revision, Goal, GoalVersion, Conversation, ConversationRevision int64
	ModelEpoch, CapabilityEpoch                                            int64
	ModelCapability                                                        string
}

func checkFixtureScope(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
},
	project int64, actor string, scope *FixtureScope) (bool, error) {
	if scope == nil {
		return true, nil
	}
	var valid bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM export_check_runs r
		JOIN coreb_conversations c ON c.project_id=r.project_id AND c.actor=r.actor AND c.id=$7
		JOIN graph_nodes n ON n.project_id=r.project_id AND n.id=$5
		JOIN agent_capability_grants m ON (m.project_id,m.actor,m.capability_key)=(r.project_id,r.actor,'model.invoke@1')
		JOIN agent_capability_grants t ON (t.project_id,t.actor,t.capability_key)=(r.project_id,r.actor,$11)
		JOIN agent_capabilities k ON k.capability_key=t.capability_key AND k.enabled
		WHERE r.project_id=$1 AND r.actor=$2 AND r.id=$3 AND
		     ((r.state='awaiting_workflow' AND r.revision=$4) OR (r.state='awaiting_execution' AND r.revision=$4+1)
		      OR (r.state='awaiting_model' AND r.revision>=$4 AND jsonb_array_length(coalesce(r.checkpoint->'active_batch_stack','[]'::jsonb))>0))
		     AND r.deadline>clock_timestamp() AND c.state='open' AND c.revision=$8
		     AND n.kind='goal' AND n.archived_at IS NULL
		     AND $6=(SELECT max(v.version) FROM graph_node_versions v WHERE v.project_id=n.project_id AND v.node_id=n.id)
		     AND m.enabled AND m.generation=$9 AND t.enabled AND t.generation=$10)`,
		project, actor, scope.Check, scope.Revision, scope.Goal, scope.GoalVersion, scope.Conversation, scope.ConversationRevision,
		scope.ModelEpoch, scope.CapabilityEpoch, scope.ModelCapability).Scan(&valid)
	return valid, err
}

// FixtureProtocolSHA256 reports the digest of the embedded protocol document a
// registered tool declares. A caller that must bind that document as a fixed
// artifact needs the digest this deployment actually uses; deriving it from the
// source tree instead would drift from the registration.
func (m *Manager) FixtureProtocolSHA256(tool string) (string, error) {
	cfg, ok := m.fixtures[tool]
	if !ok {
		return "", ErrUnavailable
	}
	decl, err := cfg.ResolveDeclaration(tool)
	if err != nil {
		return "", platform.ErrInvalid
	}
	body, err := protocol(decl.Protocol)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func (m *Manager) FixedResearchFence(ctx context.Context, tx *sql.Tx, p int64, tool string) (FixtureFence, error) {
	cfg, ok := m.fixtures[tool]
	if !ok {
		return FixtureFence{}, ErrUnavailable
	}
	decl, err := cfg.ResolveDeclaration(tool)
	if err != nil || decl.Digest() == "" {
		return FixtureFence{}, platform.ErrInvalid
	}
	execution, err := allowed(ctx, tx, p)
	if err != nil {
		return FixtureFence{}, err
	}
	toolEpoch, member, err := m.fixtureEpoch(ctx, tx, p, tool)
	return FixtureFence{Member: member, Tool: toolEpoch, Execution: execution, Deployment: cfg.SHA256, Declaration: decl.Digest()}, err
}

// protocol reads the embedded protocol document a registration names. The set
// of documents stays an embedded allowlist; which tool uses which document is
// deployment data, so adding a tool no longer edits this file.
func protocol(name string) ([]byte, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return nil, platform.ErrInvalid
	}
	body, err := protocols.ReadFile("protocols/" + name + ".json")
	if err != nil {
		return nil, platform.ErrInvalid
	}
	return body, nil
}

// ConfigureFixtures runs once during service startup before HTTP admission.
func (m *Manager) ConfigureFixtures(ctx context.Context, file string) error {
	if file == "" {
		return nil
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("the registered R.1 fixture profile requires Linux amd64")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var reg r1fixture.Registry
	if err = json.Unmarshal(data, &reg); err != nil {
		return err
	}
	if err = reg.ValidateStructureRegistration(); err != nil {
		return err
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	envs := map[string]int64{}
	for tool, cfg := range reg {
		decl, e := cfg.ResolveDeclaration(tool)
		if e != nil {
			return e
		}
		if _, e := protocol(decl.Protocol); e != nil {
			return e
		}
		decoded, e := hex.DecodeString(cfg.SHA256)
		if e != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != cfg.SHA256 || !filepath.IsAbs(cfg.Path) {
			return errors.New("invalid local fixture registration")
		}
		if err = verifyFixtureRegistration(cfg); err != nil {
			return err
		}
		var id int64
		err = tx.QueryRowContext(ctx, `INSERT INTO execution_environments(adapter,tool,tool_version,digest,runtime_os,arch,cpu_count,slots,health,conditions) VALUES('builtin-local-fixture',$1,$7,$2,$3,$4,$5,$6,'ready','{"fixed_binary":true,"separate_tool_grant":true,"explicit_workflow_inputs":true}') RETURNING id`, tool, cfg.SHA256, runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), Slots, decl.Adapter).Scan(&id)
		if err != nil {
			return err
		}
		envs[tool] = id
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	m.fixtures = reg
	m.fixtureEnvs = envs
	return nil
}
func (m *Manager) GrantFixture(ctx context.Context, p int64, actor, tool string, enable bool) error {
	cfg, present := m.fixtures[tool]
	if !present {
		return platform.ErrInvalid
	}
	decl, declErr := cfg.ResolveDeclaration(tool)
	if declErr != nil || decl.Digest() == "" {
		return platform.ErrInvalid
	}
	tx, e := m.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
		return e
	}
	epoch, e := platform.MemberEpoch(ctx, tx, p, actor, "editor")
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO r1_fixture_grants(project_id,actor,tool,member_generation,generation,enabled,deployment_digest,declaration_digest) VALUES($1,$2,$3,$4,1,$5,$6,$7) ON CONFLICT(project_id,actor,tool) DO UPDATE SET member_generation=EXCLUDED.member_generation,deployment_digest=EXCLUDED.deployment_digest,declaration_digest=EXCLUDED.declaration_digest,enabled=EXCLUDED.enabled,generation=r1_fixture_grants.generation+1 WHERE (r1_fixture_grants.enabled,r1_fixture_grants.member_generation,r1_fixture_grants.deployment_digest,r1_fixture_grants.declaration_digest) IS DISTINCT FROM (EXCLUDED.enabled,EXCLUDED.member_generation,EXCLUDED.deployment_digest,EXCLUDED.declaration_digest)`, p, actor, tool, epoch, enable, cfg.SHA256, decl.Digest())
	if e != nil {
		return e
	}
	var event int64
	e = tx.QueryRowContext(ctx, `INSERT INTO r1_fixture_grant_events(project_id,grantee,tool,generation,enabled,changed_by,member_generation,deployment_digest)
 SELECT project_id,actor,tool,generation,enabled,$4,member_generation,deployment_digest FROM r1_fixture_grants WHERE project_id=$1 AND actor=$2 AND tool=$3 RETURNING id`, p, actor, tool, platform.Actor(ctx)).Scan(&event)
	if e != nil {
		return e
	}
	if e = platform.Audit(ctx, tx, p, "research_fixture.grant."+tool, event); e != nil {
		return e
	}
	return tx.Commit()
}
func (m *Manager) fixtureEpoch(ctx context.Context, tx *sql.Tx, p int64, tool string) (int64, int64, error) {
	member, e := platform.MemberEpoch(ctx, tx, p, platform.Actor(ctx), "editor")
	if e != nil {
		return 0, 0, e
	}
	cfg, ok := m.fixtures[tool]
	if !ok {
		return 0, 0, ErrUnavailable
	}
	decl, e := cfg.ResolveDeclaration(tool)
	if e != nil {
		return 0, 0, platform.ErrInvalid
	}
	var g int64
	// A grant issued under a different declaration, or under the historic
	// program-only binding, cannot authorise this execution.
	e = tx.QueryRowContext(ctx, `SELECT generation FROM r1_fixture_grants WHERE project_id=$1 AND actor=$2 AND tool=$3 AND member_generation=$4 AND deployment_digest=$5 AND declaration_digest=$6 AND enabled FOR SHARE`, p, platform.Actor(ctx), tool, member, cfg.SHA256, decl.Digest()).Scan(&g)
	if errors.Is(e, sql.ErrNoRows) {
		e = platform.ErrForbidden
	}
	return g, member, e
}
func (m *Manager) StartFixture(ctx context.Context, p int64, q FixtureRequest) (int64, error) {
	if q.Run <= 0 || !workflow.IsRequestKey(q.Key) || len(q.Key) > 100 || q.Timeout < 1 || q.Timeout > 30000 {
		return 0, platform.ErrInvalid
	}
	if _, ok := m.fixtures[q.Tool]; !ok {
		return 0, ErrUnavailable
	}
	return m.start(ctx, p, Request{Key: q.Key, Timeout: q.Timeout}, &q)
}
func (m *Manager) prepareFixture(ctx context.Context, tx *sql.Tx, a *attempt) error {
	q := a.fixture
	var e error
	a.toolEpoch, a.memberEpoch, e = m.fixtureEpoch(ctx, tx, a.project, q.Tool)
	if e != nil {
		return e
	}
	if q.Expected != nil && (q.Expected.Member != a.memberEpoch || q.Expected.Tool != a.toolEpoch ||
		q.Expected.Execution != a.generation || q.Expected.Deployment != m.fixtures[q.Tool].SHA256) {
		return platform.ErrForbidden
	}
	withinScope, e := checkFixtureScope(ctx, tx, a.project, a.actor, q.Scope)
	if e != nil {
		return e
	}
	if !withinScope {
		return platform.ErrForbidden
	}
	var usable bool
	e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM workflow_runs WHERE project_id=$1 AND id=$2 AND state='succeeded' AND actor=$3 AND actor_generation=$4 AND material_id IS NULL)`, a.project, q.Run, a.actor, a.memberEpoch).Scan(&usable)
	if e != nil {
		return e
	}
	if !usable {
		return platform.ErrConflict
	}
	a.bindings, e = workflow.LoadBindings(ctx, tx, a.project, int64(q.Run))
	if e != nil {
		return e
	}
	config := m.fixtures[q.Tool]
	decl, e := config.ResolveDeclaration(q.Tool)
	if e != nil {
		return platform.ErrInvalid
	}
	a.adapterVersion, a.outputMode, a.declarationDigest = decl.Adapter, decl.Mode, decl.Digest()
	reqRoles := map[string]bool{}
	for _, role := range decl.Roles {
		reqRoles[role] = true
	}
	spec, e := protocol(decl.Protocol)
	if e != nil {
		return e
	}
	for _, b := range a.bindings {
		if !reqRoles[b.Role] {
			return platform.ErrInvalid
		}
		delete(reqRoles, b.Role)
		switch b.Role {
		case "program":
			if b.SHA256 != config.SHA256 {
				return platform.ErrInvalid
			}
			a.ArtifactID, a.Version = b.ID, b.Version
		case "protocol":
			if b.SHA256 != fmt.Sprintf("%x", sha256.Sum256(spec)) {
				return platform.ErrInvalid
			}
		}
	}
	if len(reqRoles) != 0 {
		return platform.ErrInvalid
	}
	a.environment = m.fixtureEnvs[q.Tool]
	return nil
}
func (m *Manager) recordFixture(ctx context.Context, tx *sql.Tx, a *attempt) error {
	q := a.fixture
	_, e := tx.ExecContext(ctx, `INSERT INTO r1_execution_requests(project_id,execution_id,run_id,tool,deployment_digest,declaration_digest,tool_generation,member_generation) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, a.project, a.id, q.Run, q.Tool, m.fixtures[q.Tool].SHA256, a.declarationDigest, a.toolEpoch, a.memberEpoch)
	if e != nil {
		return e
	}
	for i, b := range a.bindings {
		if _, e = tx.ExecContext(ctx, `INSERT INTO execution_input_members(project_id,execution_id,role,ordinal,artifact_id,artifact_version) VALUES($1,$2,$3,$4,$5,$6)`, a.project, a.id, b.Role, i, b.ID, b.Version); e != nil {
			return e
		}
	}
	return nil
}

type limitedFixtureBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedFixtureBuffer) Write(p []byte) (int, error) {
	if len(p) > b.max-b.buf.Len() {
		return 0, errors.New("fixture input quota")
	}
	return b.buf.Write(p)
}
func (m *Manager) runFixture(ctx context.Context, conn *sql.Conn, a attempt) (checktool.Result, *r1fixture.Result, string) {
	r := checktool.Result{ExitCode: -1}
	cfg := m.fixtures[a.fixture.Tool]
	var inputs []r1fixture.Input
	for _, b := range a.bindings {
		limit := r1fixture.MaxInputBytes
		if b.Role == "program" {
			limit = 64 << 20
		}
		buf := limitedFixtureBuffer{max: limit}
		meta, e := m.inputs.StreamTo(ctx, a.project, b.ID, b.Version, &buf)
		if e != nil || meta.SHA256 != b.SHA256 {
			return r, nil, "fixed input verification failed"
		}
		if b.Role != "protocol" {
			inputs = append(inputs, r1fixture.Input{Role: b.Role, ArtifactID: strconv.FormatInt(b.ID, 10), Version: strconv.FormatInt(b.Version, 10), SHA256: b.SHA256, Data: buf.buf.Bytes()})
		}
	}
	if e := m.guard(ctx, conn, a); e != nil {
		return r, nil, "fixture authorization changed"
	}
	start := time.Now()
	result, e := r1fixture.Run(ctx, cfg.Path, cfg.SHA256, a.fixture.Tool, inputs, m.fixtures)
	r.ExitCode = result.ExitCode
	r.CPUMicros, r.MaxRSSKiB, r.StartupMicros = result.ChildCPUUs, result.ChildMaxRSSKiB, result.StartupUs
	r.WallMicros = time.Since(start).Microseconds()
	if result.TimedOut {
		return r, nil, "fixture deadline elapsed"
	}
	if e != nil {
		if result.StdoutTruncated || result.StderrTruncated {
			return r, &result, "fixture output quota exceeded"
		}
		return r, nil, "fixture registration or execution failed"
	}
	if result.ExitCode != 0 {
		return r, &result, "fixture reported nonzero exit"
	}
	if len(result.Observation) == 0 {
		return r, &result, "fixture returned invalid result"
	}
	return r, &result, ""
}

func verifyFixtureRegistration(cfg r1fixture.ToolConfig) error {
	st, e := os.Lstat(cfg.Path)
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 || st.Size() > 64<<20 {
		return errors.New("unusable fixture registration")
	}
	f, e := os.Open(cfg.Path)
	if e != nil {
		return e
	}
	defer f.Close()
	hash := sha256.New()
	n, e := io.Copy(hash, io.LimitReader(f, (64<<20)+1))
	if e != nil {
		return e
	}
	if n != st.Size() || hex.EncodeToString(hash.Sum(nil)) != cfg.SHA256 {
		return errors.New("fixture registration digest mismatch")
	}
	return nil
}
