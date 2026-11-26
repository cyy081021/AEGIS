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
}

type Registry map[string]ToolConfig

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
	if tool != ToolAExportV1 && tool != ToolAExportV2 && tool != ToolBCounter && tool != ToolBStructure {
		return result, fmt.Errorf("%w: unknown tool", ErrRejected)
	}
	config, ok := registry[tool]
	if !ok || config.Path == "" || !filepath.IsAbs(config.Path) || !validDigest(config.SHA256) || !strings.EqualFold(config.SHA256, expectedBinarySHA) {
		return result, fmt.Errorf("%w: tool is not deployment-allowlisted", ErrRejected)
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
	if len(inputs) == 0 || len(inputs) > 2 {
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

	var stdin []byte
	if tool == ToolBStructure {
		if len(inputs) != 1 || !registry.matchesCounter(config) {
			return result, fmt.Errorf("%w: structure mode requires the registered B counter and its single fixed program input", ErrRejected)
		}
	} else {
		wantRole := "test-input"
		if tool == ToolBCounter {
			wantRole = "fixture-input"
		}
		fixture, ok := byRole[wantRole]
		if !ok || len(inputs) != 2 {
			return result, fmt.Errorf("%w: expected program and %s", ErrRejected, wantRole)
		}
		stdin = fixture.Data
	}
	if tool == ToolAExportV1 || tool == ToolAExportV2 {
		var aInput struct {
			Records []json.RawMessage `json:"records"`
		}
		if err := json.Unmarshal(stdin, &aInput); err != nil || aInput.Records == nil || len(aInput.Records) > 10000 {
			return result, fmt.Errorf("%w: A fixture input must be a JSON records array", ErrRejected)
		}
	}
	timeout := config.Timeout
	if timeout <= 0 || timeout > 10*time.Second {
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
	if tool == ToolBStructure {
		cmd.Args = append(cmd.Args, StructureFlag)
	}
	cmd.ExtraFiles = []*os.File{pinned}
	cmd.Dir = workDir
	cmd.Env = []string{"LANG=C", "LC_ALL=C"}
	configureCommand(cmd)
	cmd.Stdin = bytes.NewReader(stdin)
	stdout, stderr := &boundedBuffer{}, &boundedBuffer{}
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
	if tool == ToolBStructure && result.ExitCode == 0 {
		var parsed ELFObservation
		if err := json.Unmarshal(result.Stdout, &parsed); err == nil && parsed.Class == "ELFCLASS64" &&
			(parsed.ByteOrder == "little-endian" || parsed.ByteOrder == "big-endian") &&
			parsed.Machine != "" && len(parsed.Sections) > 0 && len(parsed.Sections) <= 32 {
			result.Observation, _ = json.Marshal(parsed)
		}
	}
	if tool == ToolBCounter && !result.StdoutTruncated {
		var counts map[string]int
		if e := json.Unmarshal(result.Stdout, &counts); e == nil && validCounts(counts) {
			result.Observation, _ = json.Marshal(counts)
		}
	}
	if (tool == ToolAExportV1 || tool == ToolAExportV2) && !result.StdoutTruncated && json.Valid(result.Stdout) {
		result.Observation = append(json.RawMessage(nil), result.Stdout...)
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
func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

type boundedBuffer struct {
	b         bytes.Buffer
	Truncated bool
}

func (w *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remain := MaxOutputBytes - w.b.Len()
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
