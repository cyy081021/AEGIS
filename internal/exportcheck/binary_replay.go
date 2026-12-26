package exportcheck

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

const (
	BinaryReplayContractName = "binary-replay@1"

	binaryReplayMaxArgs      = 8
	binaryReplayMaxArgBytes  = 2048
	binaryReplayMaxStdin     = 4096
	binaryReplayMaxStdout    = 8192
	binaryReplayMaxStderr    = 4096
	binaryReplayDefaultMS    = 3000
	binaryReplayMinTimeoutMS = 200
	binaryReplayMaxTimeoutMS = 5000
	binaryReplayFullWindow   = 8
)

var reBinaryReplayImage = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,127}$`)

// BinaryReplayContract explicitly authorizes controlled dynamic execution of
// pinned ELF artifacts from the verified source archive inside an isolated
// hardened Docker container (--network=none, --read-only, --cap-drop=ALL,
// non-root UID 65534, strict PID/memory/CPU/timeout bounds).
type BinaryReplayContract struct {
	Contract         string                   `json:"contract"`
	Archive          workflow.ArtifactBinding `json:"archive"`
	AllowedPaths     []string                 `json:"allowed_paths"`
	MountDirs        []string                 `json:"mount_dirs,omitempty"`
	Image            string                   `json:"image"`
	TimeoutMS        int                      `json:"timeout_ms,omitempty"`
	AllowCrashTriage bool                     `json:"allow_crash_triage,omitempty"`
}

// BinaryReplayProvenance records the canonical model-selected replay arguments
// and derived evidence artifact SHA-256.
type BinaryReplayProvenance struct {
	Contract     string                   `json:"contract"`
	Archive      workflow.ArtifactBinding `json:"archive"`
	Request      json.RawMessage          `json:"request"`
	ResultSHA256 string                   `json:"result_sha256"`
}

type binaryReplayArgs struct {
	Path        string   `json:"path"`
	Argv        []string `json:"argv,omitempty"`
	ArgvHex     []string `json:"argv_hex,omitempty"`
	Stdin       string   `json:"stdin,omitempty"`
	StdinHex    string   `json:"stdin_hex,omitempty"`
	CrashTriage bool     `json:"crash_triage,omitempty"`
}

func binaryReplayError(code string) error {
	return platform.Reason(platform.ErrInvalid, "binary_replay_"+code)
}

func (p Plan) binaryReplay(name string) *BinaryReplayContract {
	for _, t := range p.Tools {
		if t.Control == name {
			return t.BinaryReplay
		}
	}
	return nil
}

func (c BinaryReplayContract) effectiveTimeout() time.Duration {
	if c.TimeoutMS >= binaryReplayMinTimeoutMS && c.TimeoutMS <= binaryReplayMaxTimeoutMS {
		return time.Duration(c.TimeoutMS) * time.Millisecond
	}
	return binaryReplayDefaultMS * time.Millisecond
}

func (p Plan) validateBinaryReplays() error {
	for _, t := range p.Tools {
		c := t.BinaryReplay
		if c == nil {
			continue
		}
		if c.Contract != BinaryReplayContractName ||
			t.Tool != MaterialReadTool ||
			t.MaterialQuery != nil || t.HTTPExperiment != nil || t.ResponseInput != nil ||
			p.resultProfile() != agentruntime.ResearchStep ||
			p.ControlInputsContract != FixedControlInputsContract ||
			c.Archive.Role != "source_archive" {
			return binaryReplayError("contract")
		}
		if err := contextmanager.ValidateArtifactBindings([]workflow.ArtifactBinding{c.Archive}); err != nil {
			return err
		}
		if !reBinaryReplayImage.MatchString(strings.TrimSpace(c.Image)) {
			return binaryReplayError("image")
		}
		if len(c.AllowedPaths) == 0 || len(c.AllowedPaths) > 8 {
			return binaryReplayError("allowed_paths")
		}
		seen := map[string]bool{}
		for _, ap := range c.AllowedPaths {
			if ap == "" || len(ap) > 512 || path.Clean(ap) != ap ||
				strings.HasPrefix(ap, "/") || strings.HasPrefix(ap, "../") ||
				strings.ContainsAny(ap, "\\\x00:") || seen[ap] {
				return binaryReplayError("allowed_paths")
			}
			seen[ap] = true
		}
		if len(c.MountDirs) > 4 {
			return binaryReplayError("mount_dirs")
		}
		seenMount := map[string]bool{}
		for _, md := range c.MountDirs {
			clean := strings.TrimSuffix(md, "/")
			if clean == "" || len(clean) > 256 || path.Clean(clean) != clean ||
				strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") ||
				strings.ContainsAny(clean, "\\\x00:") || seenMount[clean] {
				return binaryReplayError("mount_dirs")
			}
			seenMount[clean] = true
		}
		if c.TimeoutMS != 0 && (c.TimeoutMS < binaryReplayMinTimeoutMS || c.TimeoutMS > binaryReplayMaxTimeoutMS) {
			return binaryReplayError("timeout")
		}
		target := 0
		for _, in := range t.Inputs {
			if in.Role == "target" {
				target++
			}
		}
		if target != 1 {
			return binaryReplayError("target")
		}
	}
	return nil
}

func (p Plan) binaryReplayBrief(name string) string {
	c := p.binaryReplay(name)
	if c == nil {
		return ""
	}
	allowed := strings.Join(c.AllowedPaths, ", ")
	triageNote := ""
	if c.AllowCrashTriage {
		triageNote = ` Optional "crash_triage":true runs gdb -batch inside the isolated container to capture fault signal, RIP/RBP/RSP/RDI/RSI registers, and bt 8.`
	}
	return `Authorized Docker-isolated dynamic ELF replay (--network=none, --read-only, --cap-drop=ALL, non-root; allowed paths: [` + allowed + `]). action.arguments: {"path":"exact allowed ELF path","argv":["--flag","value"],"stdin":"optional stdin"} (or hex raw bytes via "argv_hex":["2d2d746167",...] / "stdin_hex":"41414141"). Up to 8 args (<=2048 bytes each), stdin <=4096 bytes, hard timeout ` + fmt.Sprintf("%dms", c.effectiveTimeout().Milliseconds()) + `.` + triageNote + ` Returns authority="controlled-replay", target_state (exit|crashed|timeout), exit_code, signal (e.g. SIGSEGV), bounded stdout/stderr, and container cleanup verification. Use to dynamically prove crashes, command execution, credential checks, or safe bounded handling; do not repeat identical requests.`
}

func binaryReplayGuidance(p Plan) string {
	var out string
	for _, t := range p.Tools {
		if t.BinaryReplay != nil {
			out += " For control " + t.Control + ": " + p.binaryReplayBrief(t.Control) + " This explicitly declared binary-replay@1 contract executes only allowlisted pinned ELF binaries inside an isolated container, and overrides fixed-empty-arguments and single-use guidance for this control only. "
		}
	}
	return out
}

func decodeBinaryReplay(contract BinaryReplayContract, args map[string]json.RawMessage) (binaryReplayArgs, json.RawMessage, error) {
	raw, err := json.Marshal(args)
	if err != nil || len(raw) > 36864 {
		return binaryReplayArgs{}, nil, binaryReplayError("arguments")
	}
	var req binaryReplayArgs
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return binaryReplayArgs{}, nil, binaryReplayError("arguments")
	}
	if !slices.Contains(contract.AllowedPaths, req.Path) {
		return binaryReplayArgs{}, nil, binaryReplayError("path_not_allowed")
	}
	if len(req.Argv) > 0 && len(req.ArgvHex) > 0 {
		return binaryReplayArgs{}, nil, binaryReplayError("argv_bounds")
	}
	if len(req.Argv) > binaryReplayMaxArgs || len(req.ArgvHex) > binaryReplayMaxArgs {
		return binaryReplayArgs{}, nil, binaryReplayError("argv_bounds")
	}
	for _, a := range req.Argv {
		if len(a) > binaryReplayMaxArgBytes || strings.ContainsRune(a, 0) {
			return binaryReplayArgs{}, nil, binaryReplayError("argv_bounds")
		}
	}
	for _, h := range req.ArgvHex {
		if len(h) > binaryReplayMaxArgBytes*2 {
			return binaryReplayArgs{}, nil, binaryReplayError("argv_bounds")
		}
		b, hErr := hex.DecodeString(strings.TrimSpace(h))
		if hErr != nil || len(b) > binaryReplayMaxArgBytes || bytes.IndexByte(b, 0) >= 0 {
			return binaryReplayArgs{}, nil, binaryReplayError("argv_bounds")
		}
	}
	if req.Stdin != "" && req.StdinHex != "" {
		return binaryReplayArgs{}, nil, binaryReplayError("stdin_bounds")
	}
	if len(req.Stdin) > binaryReplayMaxStdin {
		return binaryReplayArgs{}, nil, binaryReplayError("stdin_bounds")
	}
	if req.StdinHex != "" {
		if len(req.StdinHex) > binaryReplayMaxStdin*2 {
			return binaryReplayArgs{}, nil, binaryReplayError("stdin_bounds")
		}
		if b, hErr := hex.DecodeString(strings.TrimSpace(req.StdinHex)); hErr != nil || len(b) > binaryReplayMaxStdin {
			return binaryReplayArgs{}, nil, binaryReplayError("stdin_bounds")
		}
	}
	if req.CrashTriage && !contract.AllowCrashTriage {
		return binaryReplayArgs{}, nil, binaryReplayError("crash_triage_not_allowed")
	}
	canonical, err := json.Marshal(req)
	if err != nil {
		return binaryReplayArgs{}, nil, err
	}
	return req, canonical, nil
}

func extractELFForReplay(archiveRaw []byte, relPath string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archiveRaw), int64(len(archiveRaw)))
	if err != nil {
		return nil, binaryReplayError("archive")
	}
	for _, f := range zr.File {
		if f.Name != relPath {
			continue
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > elfInspectMaxBytes {
			return nil, binaryReplayError("file_size")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, elfInspectMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if uint64(len(b)) != f.UncompressedSize64 {
			return nil, binaryReplayError("entry_size")
		}
		ef, err := elf.NewFile(bytes.NewReader(b))
		if err != nil {
			return nil, binaryReplayError("not_elf")
		}
		_ = ef.Close()
		return b, nil
	}
	return nil, binaryReplayError("path_not_in_snapshot")
}

func randomReplayContainerName() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "aegis-replay-" + hex.EncodeToString(b[:])
}

func linuxSignalName(sig int) (string, bool) {
	switch sig {
	case 4:
		return "SIGILL", true
	case 6:
		return "SIGABRT", true
	case 7:
		return "SIGBUS", true
	case 8:
		return "SIGFPE", true
	case 9:
		return "SIGKILL", false
	case 11:
		return "SIGSEGV", true
	case 13:
		return "SIGPIPE", false
	case 15:
		return "SIGTERM", false
	case 31:
		return "SIGSYS", true
	default:
		return fmt.Sprintf("SIG%d", sig), false
	}
}

type replayCaptureBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *replayCaptureBuffer) Write(p []byte) (int, error) {
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		if len(p) > 0 {
			b.truncated = true
		}
		return len(p), nil
	}
	if len(p) > rem {
		b.buf.Write(p[:rem])
		b.truncated = true
	} else {
		b.buf.Write(p)
	}
	return len(p), nil
}

// executeBinaryReplay extracts one allowlisted ELF binary from the verified ZIP
// archive and runs it inside an isolated hardened Docker container.
func executeBinaryReplay(ctx context.Context, archiveRaw []byte, archiveSHA string, contract BinaryReplayContract, req binaryReplayArgs) ([]byte, error) {
	elfBytes, err := extractELFForReplay(archiveRaw, req.Path)
	if err != nil {
		return nil, err
	}
	dockerPath, err := exec.LookPath("docker")
	if err != nil {
		return nil, binaryReplayError("docker_unavailable")
	}

	stageDir, err := os.MkdirTemp("", "aegis-replay-*")
	if err != nil {
		return nil, err
	}
	// Stage directory is mounted read-only; 0755/0555 lets UID 65534 traverse and execute without write access.
	_ = os.Chmod(stageDir, 0o755)
	targetFile := filepath.Join(stageDir, "target.elf")
	if err := os.WriteFile(targetFile, elfBytes, 0o555); err != nil {
		_ = os.RemoveAll(stageDir)
		return nil, err
	}
	mountedFiles, mountErr := stageAuxiliaryMountDirs(archiveRaw, stageDir, contract.MountDirs)
	if mountErr != nil {
		_ = os.RemoveAll(stageDir)
		return nil, mountErr
	}

	resolvedArgv, resolvedStdin, resolveErr := resolveReplayPayload(req)
	if resolveErr != nil {
		_ = os.RemoveAll(stageDir)
		return nil, resolveErr
	}

	cname := randomReplayContainerName()
	timeout := contract.effectiveTimeout()
	dockerArgs := []string{
		"run", "--rm", "--name", cname,
		"--network=none",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges:true",
		"--pids-limit=32",
		"--memory=128m",
		"--cpus=0.5",
		"--user=65534:65534",
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=16m",
		"-i",
		"-v", stageDir + ":/target:ro",
	}
	if req.CrashTriage {
		dockerArgs = append(dockerArgs, "--entrypoint", "/usr/bin/gdb", strings.TrimSpace(contract.Image),
			"-batch", "-ex", "set pagination off", "-ex", "run",
			"-ex", "info registers rip rbp rsp rdi rsi rax rdx", "-ex", "bt 8",
			"--args", "/target/target.elf")
	} else {
		dockerArgs = append(dockerArgs, "--entrypoint", "/target/target.elf", strings.TrimSpace(contract.Image))
	}
	dockerArgs = append(dockerArgs, resolvedArgv...)

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, dockerPath, dockerArgs...)
	cmd.Stdin = bytes.NewReader(resolvedStdin)
	var stdout, stderr replayCaptureBuffer
	stdout.limit = binaryReplayMaxStdout
	stderr.limit = binaryReplayMaxStderr
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	started := time.Now()
	runErr := cmd.Run()
	durationMS := time.Since(started).Milliseconds()
	timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)

	// Force-remove container if still present (especially after timeout) and verify cleanup.
	cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cleanCancel()
	if timedOut || runErr != nil {
		_ = exec.CommandContext(cleanCtx, dockerPath, "rm", "-f", cname).Run()
	}
	inspectErr := exec.CommandContext(cleanCtx, dockerPath, "inspect", cname).Run()
	containerRemoved := inspectErr != nil

	_ = os.RemoveAll(stageDir)
	_, statErr := os.Stat(stageDir)
	stagingRemoved := os.IsNotExist(statErr)

	exitCode := 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		} else if !timedOut {
			return nil, binaryReplayError("exec_failed")
		} else {
			exitCode = -1
		}
	}
	// Docker returns 125/127 for daemon/image/entrypoint errors (e.g. missing image or missing /usr/bin/gdb).
	if !timedOut && req.CrashTriage && (exitCode == 127 || (exitCode == 125 && strings.Contains(strings.ToLower(stderr.buf.String()), "/usr/bin/gdb"))) {
		return nil, binaryReplayError("gdb_unavailable")
	}
	if !timedOut && exitCode == 125 && strings.Contains(strings.ToLower(stderr.buf.String()), "docker:") {
		return nil, binaryReplayError("container_init_failed")
	}

	targetState := "exit"
	sigName := ""
	crashed := false
	var triageInfo map[string]any
	if req.CrashTriage {
		triageInfo, sigName, crashed = parseGDBCrashTriage(stdout.buf.String())
		if timedOut {
			targetState = "timeout"
		} else if crashed {
			targetState = "crashed"
		}
	} else if timedOut {
		targetState = "timeout"
	} else if exitCode > 128 && exitCode <= 192 {
		sigName, crashed = linuxSignalName(exitCode - 128)
		if crashed {
			targetState = "crashed"
		} else {
			targetState = "signaled"
		}
	}

	argvOut := req.Argv
	if argvOut == nil {
		argvOut = []string{}
	}
	manifestObj := map[string]any{
		"engine":          "docker-binary-replay",
		"image":           strings.TrimSpace(contract.Image),
		"archive_sha256":  archiveSHA,
		"artifact_path":   req.Path,
		"artifact_sha256": workflow.SHA256(string(elfBytes)),
		"isolation":       []string{"network=none", "read-only", "cap-drop=ALL", "no-new-privileges", "user=65534:65534", "pids-limit=32", "memory=128m"},
	}
	if mountedFiles > 0 {
		manifestObj["mounted_aux_files"] = mountedFiles
	}
	payload := map[string]any{
		"operation": "binary_replay",
		"authority": "controlled-replay",
		"manifest":  manifestObj,
		"request": map[string]any{
			"path":         req.Path,
			"argv":         argvOut,
			"argv_hex":     req.ArgvHex,
			"stdin_bytes":  len(resolvedStdin),
			"stdin_sha256": workflow.SHA256(string(resolvedStdin)),
			"crash_triage": req.CrashTriage,
		},
		"target_state":     targetState,
		"exit_code":        exitCode,
		"signal":           sigName,
		"crashed":          crashed,
		"timed_out":        timedOut,
		"duration_ms":      durationMS,
		"stdout":           stdout.buf.String(),
		"stderr":           stderr.buf.String(),
		"stdout_truncated": stdout.truncated,
		"stderr_truncated": stderr.truncated,
		"cleanup": map[string]any{
			"container_removed": containerRemoved,
			"staging_removed":   stagingRemoved,
		},
		"limitations": []string{
			"controlled replay proves behavior or crash under isolated container conditions (--network=none, fixed image libc), not arbitrary remote code execution or target host libc offsets",
		},
	}
	if triageInfo != nil {
		payload["crash_triage"] = triageInfo
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(out) > 32768 {
		return nil, binaryReplayError("output_bound")
	}
	return out, nil
}

func (s *Service) admitBinaryReplay(ctx context.Context, r *run, action Action, args map[string]json.RawMessage) error {
	contract := r.plan.binaryReplay(action.Control)
	if contract == nil {
		return binaryReplayError("undeclared")
	}
	req, canonical, err := decodeBinaryReplay(*contract, args)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return err
	}
	if current.revision != r.revision || current.state != "awaiting_model" || len(current.Invocations) == 0 || len(current.Invocations) != len(r.Invocations) {
		return platform.ErrConflict
	}
	if err = s.fenceTx(ctx, tx, current); err != nil {
		return err
	}
	turn := current.Invocations[len(current.Invocations)-1]
	conversation := turn.conversation(current.ConversationID)
	if turn.ID != action.InvocationID || turn.Snapshot != current.CurrentSnapshot {
		return platform.ErrConflict
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT m.content FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id) JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant') WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND i.state='succeeded' AND c.actor=$4 AND c.actor_generation=$5 AND i.actor_generation=$5 AND c.state='open' AND c.revision=$6 AND c.next_seq=i.user_seq+2 AND clock_timestamp()<$7 FOR SHARE OF c,i`,
		current.project, turn.ID, conversation, current.actor, current.epoch, r.ConversationRevision, current.deadline).Scan(&raw)
	if err != nil {
		return err
	}
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil || step.Kind != agentruntime.StepAct || step.Action == nil || step.Action.Tool != action.Control {
		return binaryReplayError("receipt")
	}
	_, actual, err := decodeBinaryReplay(*contract, step.Action.Arguments)
	if err != nil || !bytes.Equal(actual, canonical) {
		return binaryReplayError("receipt")
	}
	for _, previous := range current.Actions {
		if previous.Control == action.Control && previous.BinaryReplay != nil && bytes.Equal(previous.BinaryReplay.Request, canonical) {
			return binaryReplayError("duplicate_request")
		}
	}
	if err = contextmanager.VerifyArtifactBindings(ctx, tx, current.project, append(append([]workflow.ArtifactBinding{}, action.Inputs...), contract.Archive)); err != nil {
		return err
	}
	buf := httpBoundedBuffer{limit: materialQueryArchiveLimit}
	meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, current.project, contract.Archive.ID, contract.Archive.Version, &buf)
	if err != nil {
		return err
	}
	if meta.SHA256 != contract.Archive.SHA256 || workflow.SHA256(buf.String()) != contract.Archive.SHA256 {
		return binaryReplayError("archive_changed")
	}
	result, err := executeBinaryReplay(ctx, buf.Bytes(), meta.SHA256, *contract, req)
	if err != nil {
		return err
	}
	derived, err := artifact.RecordOutputTx(ctx, tx, current.project, meta.MaterialID, "binary-replay-result", result)
	if err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, current.project, "artifact.derive_binary_replay", derived.ID); err != nil {
		return err
	}
	action.Inputs = append([]workflow.ArtifactBinding(nil), action.Inputs...)
	for i := range action.Inputs {
		if action.Inputs[i].Role == "target" {
			action.Inputs[i] = workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: derived.ID, Version: derived.Version, SHA256: derived.SHA256}
		}
	}
	action.BinaryReplay = &BinaryReplayProvenance{
		Contract:     BinaryReplayContractName,
		Archive:      contract.Archive,
		Request:      canonical,
		ResultSHA256: derived.SHA256,
	}
	updated := *r
	updated.Actions = append(append([]Action(nil), r.Actions...), action)
	if err = s.save(ctx, tx, &updated, "pending_work", ""); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	*r = updated
	return nil
}

func (s *Service) prepareBinaryReplayForSlot(ctx context.Context, r *run, slot *Delegation, turn Round, action Action, args map[string]json.RawMessage) (Action, error) {
	contract := r.plan.binaryReplay(action.Control)
	if contract == nil {
		return Action{}, binaryReplayError("undeclared")
	}
	req, canonical, err := decodeBinaryReplay(*contract, args)
	if err != nil {
		return Action{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Action{}, err
	}
	defer tx.Rollback()
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return Action{}, err
	}
	if err = s.fenceTx(ctx, tx, current); err != nil {
		return Action{}, err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT m.content FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id) JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant') WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND i.state='succeeded' AND c.actor=$4 AND c.actor_generation=$5 AND i.actor_generation=$5 AND c.state='open' AND c.revision=$6 AND c.next_seq=i.user_seq+2 AND clock_timestamp()<$7 FOR SHARE OF c,i`,
		current.project, turn.ID, slot.ConversationID, current.actor, current.epoch, slot.SlotConversationRevision, current.deadline).Scan(&raw)
	if err != nil {
		return Action{}, err
	}
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil || step.Kind != agentruntime.StepAct || step.Action == nil || step.Action.Tool != action.Control {
		return Action{}, binaryReplayError("receipt")
	}
	_, actual, err := decodeBinaryReplay(*contract, step.Action.Arguments)
	if err != nil || !bytes.Equal(actual, canonical) {
		return Action{}, binaryReplayError("receipt")
	}
	for _, previous := range r.Actions {
		if previous.Control == action.Control && previous.BinaryReplay != nil && bytes.Equal(previous.BinaryReplay.Request, canonical) {
			return Action{}, binaryReplayError("duplicate_request")
		}
	}
	if err = contextmanager.VerifyArtifactBindings(ctx, tx, current.project, append(append([]workflow.ArtifactBinding{}, action.Inputs...), contract.Archive)); err != nil {
		return Action{}, err
	}
	buf := httpBoundedBuffer{limit: materialQueryArchiveLimit}
	meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, current.project, contract.Archive.ID, contract.Archive.Version, &buf)
	if err != nil {
		return Action{}, err
	}
	if meta.SHA256 != contract.Archive.SHA256 || workflow.SHA256(buf.String()) != contract.Archive.SHA256 {
		return Action{}, binaryReplayError("archive_changed")
	}
	result, err := executeBinaryReplay(ctx, buf.Bytes(), meta.SHA256, *contract, req)
	if err != nil {
		return Action{}, err
	}
	derived, err := artifact.RecordOutputTx(ctx, tx, current.project, meta.MaterialID, "binary-replay-result", result)
	if err != nil {
		return Action{}, err
	}
	if err = platform.Audit(ctx, tx, current.project, "artifact.derive_binary_replay", derived.ID); err != nil {
		return Action{}, err
	}
	if err = tx.Commit(); err != nil {
		return Action{}, err
	}
	action.Inputs = append([]workflow.ArtifactBinding(nil), action.Inputs...)
	for i := range action.Inputs {
		if action.Inputs[i].Role == "target" {
			action.Inputs[i] = workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: derived.ID, Version: derived.Version, SHA256: derived.SHA256}
		}
	}
	action.BinaryReplay = &BinaryReplayProvenance{
		Contract:     BinaryReplayContractName,
		Archive:      contract.Archive,
		Request:      canonical,
		ResultSHA256: derived.SHA256,
	}
	return action, nil
}
