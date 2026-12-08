// Package r1fixture provides narrowly scoped, local research fixture adapters.
// It accepts no command-line arguments from callers and never invokes a shell.
package r1fixture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	ToolAExportV1  = "a-export-v1"
	ToolAExportV2  = "a-export-v2"
	ToolBCounter   = "b-counter"
	ToolBStructure = "b-elf-structure"
	StructureFlag  = "--inspect-elf-fd3"
	MaxInputBytes  = 1 << 20
	MaxOutputBytes = 1 << 20

	// The widest envelope a tool may declare. A fixture that declares nothing
	// keeps the historic three-second default and ten-second ceiling, so adding
	// this declaration changed no existing tool's behaviour.
	MaxDeclaredTimeout     = 20 * time.Minute
	MaxDeclaredOutputBytes = 32 << 20
)

var ErrRejected = errors.New("fixture request rejected")
var ErrOutputLimit = errors.New("fixture output exceeded capture limit")

// Input binds raw bytes to an independently identified artifact and role.
type Input struct {
	Role       string `json:"role"`
	ArtifactID string `json:"artifact_id"`
	Version    string `json:"version"`
	SHA256     string `json:"sha256"`
	Data       []byte `json:"-"`
}

// ToolConfig is deployment-owned. Callers of Run cannot choose executable or arguments.
type ToolConfig struct {
	Path    string        `json:"path"`
	SHA256  string        `json:"sha256"`
	Timeout time.Duration `json:"-"`

	// Declaration. A new tool states what the recorder needs to know; the four
	// historic fixtures leave these empty and fall back to LegacyDeclaration so
	// their deployed files and recorded evidence keep their exact meaning.
	Protocol string   `json:"protocol,omitempty"`
	Adapter  string   `json:"adapter,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	Roles    []string `json:"roles,omitempty"`
	Format   string   `json:"format,omitempty"`
	Observe  string   `json:"observation,omitempty"`
	Args     []string `json:"args,omitempty"`
	PeerTool string   `json:"peer_tool,omitempty"`

	// A tool that must drive an external analyser states a wider envelope than
	// the historic two seconds and one mebibyte. All three fields are
	// deployment-owned and enter the digest, so a grant for one envelope cannot
	// authorise another. Left unset, a fixture keeps exactly its old limits.
	Env            []string `json:"env,omitempty"`
	TimeoutMS      int      `json:"timeout_ms,omitempty"`
	MaxOutputBytes int      `json:"max_output_bytes,omitempty"`
}

// ToolDeclaration is the part of a registration that is not the executable.
type ToolDeclaration struct {
	Protocol    string   // embedded protocol document name, e.g. "export"
	Adapter     string   // adapter version recorded on the execution environment
	Mode        string   // output semantics: "capture" or "inspect"
	Roles       []string // required input roles in the accepted binding set
	Format      string   // shape of the data input: none, raw or json-records
	Args        []string // fixed child arguments owned by the deployment
	PeerTool    string   // this tool must share its program with the named tool
	Observation string   // how stdout becomes an observation: elf, counts or json

	Env            []string // extra child environment, LANG/LC_ALL excepted
	TimeoutMS      int      // per-call ceiling in milliseconds; 0 keeps the default
	MaxOutputBytes int      // per-stream capture ceiling in bytes; 0 keeps the default
}

// Observation kinds. The kind decides both extraction and the shape check, so a
// new tool never needs a branch in this package.
const (
	ObserveELF    = "elf"
	ObserveCounts = "counts"
	ObserveJSON   = "json"
)

// Input shapes. A declaration states the shape; nothing is inferred from the
// tool's name.
const (
	FormatNone        = "none"
	FormatRaw         = "raw"
	FormatJSONRecords = "json-records"
)

// Output modes. A capture tool reports stdout as its primary product; an
// inspect tool reports the parsed record as primary and derives no separate
// decode step.
const (
	ModeCapture = "capture"
	ModeInspect = "inspect"
)

// Digest is the canonical identity of a declaration. A grant and a recorded
// execution bind this value, so changing any part of the declared behaviour
// cannot reuse an authorisation issued for the old one.
//
// It covers every field the runner acts on, not just the original four: the input
// format decides how bytes are handed to the child, the fixed arguments decide
// what it is asked to do, the peer decides which program it must match, and the
// observation kind decides what result is accepted. A grant that survived a change
// to any of those would authorise behaviour nobody approved.
//
// Roles are sorted first: reordering the same set is not a capability change.
//
// Note for operators: widening the digest invalidates declarations recorded under
// the narrower formula. That is intended — re-issue the grant after the upgrade.
func (d ToolDeclaration) Digest() string {
	roles := append([]string(nil), d.Roles...)
	sort.Strings(roles)
	args := append([]string(nil), d.Args...)
	env := append([]string(nil), d.Env...)
	sort.Strings(env)
	payload, err := json.Marshal(struct {
		Protocol       string   `json:"protocol"`
		Adapter        string   `json:"adapter"`
		Mode           string   `json:"mode"`
		Roles          []string `json:"roles"`
		Format         string   `json:"format"`
		Args           []string `json:"args"`
		PeerTool       string   `json:"peer_tool"`
		Observation    string   `json:"observation"`
		Env            []string `json:"env"`
		TimeoutMS      int      `json:"timeout_ms"`
		MaxOutputBytes int      `json:"max_output_bytes"`
	}{d.Protocol, d.Adapter, d.Mode, roles, d.Format, args, d.PeerTool, d.Observation,
		env, d.TimeoutMS, d.MaxOutputBytes})
	if err != nil {
		// The struct holds only strings and a string slice, so marshalling
		// cannot fail; keep the failure closed if that ever changes.
		return ""
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// LegacyDeclaration is the historic declaration of the four built-in fixtures.
// It exists only so already deployed registrations keep working; a tool with no
// declaration here must declare itself in the deployment file.
func LegacyDeclaration(tool string) (ToolDeclaration, bool) {
	switch tool {
	case ToolAExportV1, ToolAExportV2:
		return ToolDeclaration{Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "test-input"}, Format: FormatJSONRecords, Observation: ObserveJSON}, true
	case ToolBCounter:
		return ToolDeclaration{Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}, Format: FormatRaw, Observation: ObserveCounts}, true
	case ToolBStructure:
		return ToolDeclaration{Protocol: "counter", Adapter: "r1@2", Mode: ModeInspect, Roles: []string{"program", "protocol"}, Format: FormatNone, Args: []string{StructureFlag}, PeerTool: ToolBCounter, Observation: ObserveELF}, true
	}
	return ToolDeclaration{}, false
}

// ResolveDeclaration prefers the deployment's explicit declaration and falls
// back to the historic one. A tool with neither cannot be used, so a malformed
// registration still fails closed instead of running with guessed roles.
func (c ToolConfig) ResolveDeclaration(tool string) (ToolDeclaration, error) {
	legacy, _ := LegacyDeclaration(tool)
	resolved := ToolDeclaration{Protocol: c.Protocol, Adapter: c.Adapter, Mode: c.Mode,
		Roles: append([]string(nil), c.Roles...), Format: c.Format,
		Args: append([]string(nil), c.Args...), PeerTool: c.PeerTool, Observation: c.Observe,
		Env: append([]string(nil), c.Env...), TimeoutMS: c.TimeoutMS, MaxOutputBytes: c.MaxOutputBytes}
	if resolved.Protocol == "" {
		resolved.Protocol = legacy.Protocol
	}
	if resolved.Adapter == "" {
		resolved.Adapter = legacy.Adapter
	}
	if resolved.Mode == "" {
		resolved.Mode = legacy.Mode
	}
	if resolved.Format == "" {
		resolved.Format = legacy.Format
	}
	if len(resolved.Args) == 0 {
		resolved.Args = legacy.Args
	}
	if resolved.PeerTool == "" {
		resolved.PeerTool = legacy.PeerTool
	}
	if resolved.Observation == "" {
		resolved.Observation = legacy.Observation
	}
	if len(resolved.Roles) == 0 {
		resolved.Roles = legacy.Roles
	}
	if tool == "" || resolved.Protocol == "" || resolved.Adapter == "" || len(resolved.Roles) == 0 {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q is not declared", ErrRejected, tool)
	}
	if resolved.Mode != ModeCapture && resolved.Mode != ModeInspect {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an unknown output mode", ErrRejected, tool)
	}
	if resolved.Format != FormatNone && resolved.Format != FormatRaw && resolved.Format != FormatJSONRecords {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an unknown input format", ErrRejected, tool)
	}
	if len(resolved.Args) > 8 {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares too many arguments", ErrRejected, tool)
	}
	for _, arg := range resolved.Args {
		if arg == "" || len(arg) > 64 || strings.ContainsRune(arg, 0) {
			return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an unusable argument", ErrRejected, tool)
		}
	}
	if resolved.Observation != ObserveELF && resolved.Observation != ObserveCounts && resolved.Observation != ObserveJSON {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an unknown observation kind", ErrRejected, tool)
	}
	if resolved.PeerTool != "" && !validToolKey(resolved.PeerTool) {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an invalid peer", ErrRejected, tool)
	}
	seen := map[string]bool{}
	for _, role := range resolved.Roles {
		if role == "" || seen[role] {
			return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares invalid roles", ErrRejected, tool)
		}
		seen[role] = true
	}
	if !seen["program"] || !seen["protocol"] {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q must bind program and protocol roles", ErrRejected, tool)
	}
	if resolved.TimeoutMS < 0 || resolved.TimeoutMS > int(MaxDeclaredTimeout/time.Millisecond) {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an out-of-range timeout", ErrRejected, tool)
	}
	if resolved.MaxOutputBytes < 0 || resolved.MaxOutputBytes > MaxDeclaredOutputBytes {
		return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an out-of-range output cap", ErrRejected, tool)
	}
	for _, entry := range resolved.Env {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || name == "" || len(entry) > 512 || strings.ContainsRune(entry, 0) {
			return ToolDeclaration{}, fmt.Errorf("%w: tool %q declares an unusable environment entry", ErrRejected, tool)
		}
	}
	return resolved, nil
}

type Registry map[string]ToolConfig

// declaredEnv returns the extra environment a declaration names. LANG and LC_ALL
// are already set and cannot be overridden, so an entry that tries is dropped
// rather than silently winning.
func declaredEnv(decl ToolDeclaration) []string {
	out := make([]string, 0, len(decl.Env))
	for _, entry := range decl.Env {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			continue
		}
		if strings.EqualFold(name, "LANG") || strings.EqualFold(name, "LC_ALL") {
			continue
		}
		out = append(out, entry)
	}
	return out
}

type Binding struct{ Role, ArtifactID, Version, SHA256 string }
type Section struct {
	Name   string `json:"name"`
	Offset uint64 `json:"offset"`
	Size   uint64 `json:"size"`
}
type ELFObservation struct {
	Class          string    `json:"class"`
	ByteOrder      string    `json:"byte_order"`
	Machine        string    `json:"machine"`
	Entry          uint64    `json:"entry"`
	Sections       []Section `json:"sections"`
	HasSymbolTable bool      `json:"has_symbol_table"`
}
type Result struct {
	ChildCPUUs, ChildMaxRSSKiB, StartupUs int64
	Tool                                  string          `json:"tool"`
	ProgramSHA256                         string          `json:"program_sha256"`
	Inputs                                []Binding       `json:"inputs"`
	Stdout                                []byte          `json:"stdout"`
	Stderr                                []byte          `json:"stderr"`
	ExitCode                              int             `json:"exit_code"`
	TimedOut                              bool            `json:"timed_out"`
	StdoutTruncated                       bool            `json:"stdout_truncated"`
	StderrTruncated                       bool            `json:"stderr_truncated"`
	Observation                           json.RawMessage `json:"observation,omitempty"`
}

// Run validates deployment-owned tool configuration, binds raw program/input bytes,
// then starts the selected fixed entry in a bounded local child process.
func Run(ctx context.Context, binaryAbsPath, expectedBinarySHA, tool string, inputs []Input, registry Registry) (Result, error) {
	result := Result{Tool: tool, ExitCode: -1}
	if ctx == nil {
		return result, fmt.Errorf("%w: nil context", ErrRejected)
	}
	if !filepath.IsAbs(binaryAbsPath) {
		return result, fmt.Errorf("%w: binary path must be absolute", ErrRejected)
	}
	config, ok := registry[tool]
	if !ok || config.Path == "" || !filepath.IsAbs(config.Path) || !validDigest(config.SHA256) || !strings.EqualFold(config.SHA256, expectedBinarySHA) {
		return result, fmt.Errorf("%w: tool is not deployment-allowlisted", ErrRejected)
	}
	decl, err := config.ResolveDeclaration(tool)
	if err != nil {
		return result, fmt.Errorf("%w: tool %q has no usable declaration", ErrRejected, tool)
	}
	configured, err := filepath.Abs(config.Path)
	if err != nil {
		return result, err
	}
	want, err := filepath.Abs(binaryAbsPath)
	if err != nil {
		return result, err
	}
	if filepath.Clean(configured) != filepath.Clean(want) {
		return result, fmt.Errorf("%w: path does not match registered binary", ErrRejected)
	}
	// The protocol role is documentation handed to the recorder, never bytes for
	// the child, so it is excluded before the declaration is checked.
	expected := make([]string, 0, len(decl.Roles))
	for _, role := range decl.Roles {
		if role != "protocol" {
			expected = append(expected, role)
		}
	}
	if len(inputs) == 0 || len(inputs) > len(expected) {
		return result, fmt.Errorf("%w: wrong input count", ErrRejected)
	}
	byRole := map[string]Input{}
	for _, in := range inputs {
		limit := MaxInputBytes
		if in.Role == "program" {
			limit = 64 << 20
		}
		if in.Role == "" || in.ArtifactID == "" || in.Version == "" || !validDigest(in.SHA256) || len(in.Data) > limit {
			return result, fmt.Errorf("%w: invalid input binding", ErrRejected)
		}
		if _, exists := byRole[in.Role]; exists {
			return result, fmt.Errorf("%w: duplicate input role", ErrRejected)
		}
		actual := sha256.Sum256(in.Data)
		if !strings.EqualFold(hex.EncodeToString(actual[:]), in.SHA256) {
			return result, fmt.Errorf("%w: input digest mismatch for %s", ErrRejected, in.Role)
		}
		byRole[in.Role] = in
		result.Inputs = append(result.Inputs, Binding{in.Role, in.ArtifactID, in.Version, strings.ToLower(in.SHA256)})
	}
	program, ok := byRole["program"]
	if !ok || !strings.EqualFold(program.SHA256, expectedBinarySHA) {
		return result, fmt.Errorf("%w: program input is not the approved binary", ErrRejected)
	}
	pinned, _, err := openVerifiedBinary(want, expectedBinarySHA, program.Data)
	if err != nil {
		return result, err
	}
	defer pinned.Close()
	result.ProgramSHA256 = strings.ToLower(expectedBinarySHA)

	if len(byRole) != len(expected) {
		return result, fmt.Errorf("%w: input roles do not match the declaration", ErrRejected)
	}
	for _, role := range expected {
		if _, present := byRole[role]; !present {
			return result, fmt.Errorf("%w: declared role %q is missing", ErrRejected, role)
		}
	}
	if decl.PeerTool != "" {
		peer, present := registry[decl.PeerTool]
		if !present || !strings.EqualFold(peer.SHA256, config.SHA256) {
			return result, fmt.Errorf("%w: tool %q requires the registered %q deployment", ErrRejected, tool, decl.PeerTool)
		}
	}
	// Only the declared data role reaches the child; nothing is inferred from
	// the tool's name.
	var stdin []byte
	for _, role := range expected {
		if role != "program" {
			stdin = byRole[role].Data
		}
	}
	switch decl.Format {
	case FormatNone:
		if len(stdin) != 0 {
			return result, fmt.Errorf("%w: tool %q takes no data input", ErrRejected, tool)
		}
	case FormatRaw:
	case FormatJSONRecords:
		var records struct {
			Records []json.RawMessage `json:"records"`
		}
		if err := json.Unmarshal(stdin, &records); err != nil || records.Records == nil || len(records.Records) > 10000 {
			return result, fmt.Errorf("%w: the declared input must be a JSON records array", ErrRejected)
		}
	default:
		return result, fmt.Errorf("%w: tool %q has an unknown input format", ErrRejected, tool)
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	if declared := time.Duration(decl.TimeoutMS) * time.Millisecond; declared > 0 {
		// A declared envelope replaces the ten-second ceiling, up to the package
		// maximum. An undeclared tool keeps the historic behaviour exactly.
		if declared > MaxDeclaredTimeout {
			declared = MaxDeclaredTimeout
		}
		timeout = declared
	} else if timeout > 10*time.Second {
		timeout = 3 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	workDir, err := os.MkdirTemp("", "aegis-r1-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(workDir)
	if err := os.Chmod(workDir, 0500); err != nil {
		return result, err
	}
	if runtime.GOOS != "linux" {
		return result, fmt.Errorf("%w: executable fixtures require Linux fd-pinned execution", ErrRejected)
	}
	cmd := exec.CommandContext(runCtx, "/proc/self/fd/3") // Executes the already verified open file, never a re-resolved path.
	cmd.Args = append(cmd.Args, decl.Args...)
	cmd.ExtraFiles = []*os.File{pinned}
	cmd.Dir = workDir
	cmd.Env = append([]string{"LANG=C", "LC_ALL=C"}, declaredEnv(decl)...)
	configureCommand(cmd)
	cmd.Stdin = bytes.NewReader(stdin)
	stdout, stderr := &boundedBuffer{limit: decl.MaxOutputBytes}, &boundedBuffer{limit: decl.MaxOutputBytes}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	started := time.Now()
	err = cmd.Start()
	if err == nil {
		result.StartupUs = time.Since(started).Microseconds()
		err = cmd.Wait()
		result.ChildCPUUs, result.ChildMaxRSSKiB = processUsage(cmd)
	}
	result.Stdout, result.Stderr = stdout.Bytes(), stderr.Bytes()
	result.StdoutTruncated, result.StderrTruncated = stdout.Truncated, stderr.Truncated
	if runCtx.Err() != nil {
		result.TimedOut = errors.Is(runCtx.Err(), context.DeadlineExceeded)
	}
	if err == nil {
		result.ExitCode = 0
	} else {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			result.ExitCode = ee.ExitCode()
		} else if runCtx.Err() == nil {
			return result, err
		}
	}
	if result.StdoutTruncated || result.StderrTruncated {
		return result, ErrOutputLimit
	}
	// The declared kind decides both extraction and shape check, so a new tool
	// never needs a branch here.
	if result.ExitCode == 0 {
		switch decl.Observation {
		case ObserveELF:
			var parsed ELFObservation
			if err := json.Unmarshal(result.Stdout, &parsed); err == nil && parsed.Class == "ELFCLASS64" &&
				(parsed.ByteOrder == "little-endian" || parsed.ByteOrder == "big-endian") &&
				parsed.Machine != "" && len(parsed.Sections) > 0 && len(parsed.Sections) <= 32 {
				result.Observation, _ = json.Marshal(parsed)
			}
		case ObserveCounts:
			if !result.StdoutTruncated {
				var counts map[string]int
				if e := json.Unmarshal(result.Stdout, &counts); e == nil && validCounts(counts) {
					result.Observation, _ = json.Marshal(counts)
				}
			}
		case ObserveJSON:
			if !result.StdoutTruncated && json.Valid(result.Stdout) {
				result.Observation = append(json.RawMessage(nil), result.Stdout...)
			}
		}
	}
	return result, nil
}

func openVerifiedBinary(path, expected string, supplied []byte) (*os.File, []byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%w: allowlisted binary is not a regular file", ErrRejected)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, (64<<20)+1))
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if len(data) > 64<<20 {
		f.Close()
		return nil, nil, fmt.Errorf("%w: installed binary exceeds limit", ErrRejected)
	}
	sum := sha256.Sum256(data)
	if !bytes.Equal(data, supplied) || !strings.EqualFold(hex.EncodeToString(sum[:]), expected) {
		f.Close()
		return nil, nil, fmt.Errorf("%w: installed binary bytes differ from approved input", ErrRejected)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, data, nil
}

// ValidateStructureRegistration prevents a separately registered executable from
// becoming a structure-mode child. Only the fixed B-counter image has that entry.
func (r Registry) ValidateStructureRegistration() error {
	if cfg, enabled := r[ToolBStructure]; enabled && !r.matchesCounter(cfg) {
		return fmt.Errorf("%w: structure mode must use the registered B counter image", ErrRejected)
	}
	return nil
}

func (r Registry) matchesCounter(cfg ToolConfig) bool {
	counter, ok := r[ToolBCounter]
	return ok && counter.Path != "" && filepath.Clean(counter.Path) == filepath.Clean(cfg.Path) &&
		validDigest(counter.SHA256) && strings.EqualFold(counter.SHA256, cfg.SHA256)
}
func validCounts(m map[string]int) bool {
	if m == nil {
		return false
	}
	for k, v := range m {
		if (k != "red" && k != "blue") || v < 0 || v > 10000 {
			return false
		}
	}
	return true
}

// A tool key is deployment-owned and appears in records, so it is held to a
// narrow shape.
func validToolKey(key string) bool {
	if key == "" || len(key) > 64 {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9' && i > 0:
		case (c == '-' || c == '_' || c == '.') && i > 0:
		default:
			return false
		}
	}
	return true
}

func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

type boundedBuffer struct {
	b     bytes.Buffer
	limit int
	// Truncated records that the stream had to be cut, so a partial read is
	// never reported as a complete one.
	Truncated bool
}

// cap is the byte ceiling for this buffer. A fixture that declares no limit
// keeps the historic package maximum; a tool that declares one gets its own.
func (w *boundedBuffer) cap() int {
	if w.limit > 0 {
		return w.limit
	}
	return MaxOutputBytes
}

func (w *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remain := w.cap() - w.b.Len()
	if remain > 0 {
		if remain > len(p) {
			remain = len(p)
		}
		_, _ = w.b.Write(p[:remain])
	}
	if remain < n {
		w.Truncated = true
	}
	return n, nil
}
func (w *boundedBuffer) Bytes() []byte { return w.b.Bytes() }
