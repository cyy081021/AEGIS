package exportcheck

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func TestBinaryReplayContractValidationAndFailClosed(t *testing.T) {
	validArchive := workflow.ArtifactBinding{
		Kind: "artifact", Role: "source_archive", ID: 1, Version: 1,
		SHA256: strings.Repeat("a", 64),
	}
	target := workflow.ArtifactBinding{
		Kind: "artifact", Role: "target", ID: 1, Version: 1,
		SHA256: strings.Repeat("a", 64),
	}

	makePlan := func(br *BinaryReplayContract) Plan {
		return Plan{
			ResultProfile:         agentruntime.ResearchStep,
			ControlInputsContract: FixedControlInputsContract,
			Tools: []ToolPlan{{
				Control:      "binary_replay",
				Tool:         MaterialReadTool,
				Inputs:       []workflow.ArtifactBinding{target},
				BinaryReplay: br,
			}},
		}
	}

	// Valid contract passes.
	good := &BinaryReplayContract{
		Contract:     BinaryReplayContractName,
		Archive:      validArchive,
		AllowedPaths: []string{"bin/elfguard"},
		Image:        "public.ecr.aws/docker/library/debian:bookworm-slim",
		TimeoutMS:    3000,
	}
	if err := makePlan(good).validateBinaryReplays(); err != nil {
		t.Fatalf("expected valid BinaryReplayContract to pass, got %v", err)
	}

	// Flag-injection image name fails closed.
	badImg := *good
	badImg.Image = "--privileged"
	if err := makePlan(&badImg).validateBinaryReplays(); err == nil || refusalReason(err) != "binary_replay_image" {
		t.Fatalf("expected binary_replay_image, got %v", err)
	}

	// Path traversal in AllowedPaths fails closed.
	badPath := *good
	badPath.AllowedPaths = []string{"../etc/passwd"}
	if err := makePlan(&badPath).validateBinaryReplays(); err == nil || refusalReason(err) != "binary_replay_allowed_paths" {
		t.Fatalf("expected binary_replay_allowed_paths, got %v", err)
	}

	// Decode rejects path outside AllowedPaths.
	if _, _, err := decodeBinaryReplay(*good, map[string]json.RawMessage{
		"path": json.RawMessage(`"bin/other"`),
	}); err == nil || refusalReason(err) != "binary_replay_path_not_allowed" {
		t.Fatalf("expected binary_replay_path_not_allowed, got %v", err)
	}

	// Decode rejects NUL byte in argv.
	if _, _, err := decodeBinaryReplay(*good, map[string]json.RawMessage{
		"path": json.RawMessage(`"bin/elfguard"`),
		"argv": json.RawMessage(`["--tag","abc\u0000def"]`),
	}); err == nil || refusalReason(err) != "binary_replay_argv_bounds" {
		t.Fatalf("expected binary_replay_argv_bounds, got %v", err)
	}

	// Decode accepts larger overflow test payloads up to 2048 bytes and rejects >2048 bytes.
	if _, _, err := decodeBinaryReplay(*good, map[string]json.RawMessage{
		"path": json.RawMessage(`"bin/elfguard"`),
		"argv": json.RawMessage(`["--audit","` + strings.Repeat("B", 1024) + `"]`),
	}); err != nil {
		t.Fatalf("expected 1024-byte argv to pass, got %v", err)
	}
	if _, _, err := decodeBinaryReplay(*good, map[string]json.RawMessage{
		"path": json.RawMessage(`"bin/elfguard"`),
		"argv": json.RawMessage(`["--audit","` + strings.Repeat("B", binaryReplayMaxArgBytes+1) + `"]`),
	}); err == nil || refusalReason(err) != "binary_replay_argv_bounds" {
		t.Fatalf("expected binary_replay_argv_bounds for >2048 bytes, got %v", err)
	}
}

func TestBinaryReplayDockerControlledExecution(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Docker binary replay test requires Linux")
	}
	gccPath, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc unavailable")
	}
	dockerPath, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker unavailable")
	}
	const image = "public.ecr.aws/docker/library/debian:bookworm-slim"
	if err := exec.Command(dockerPath, "image", "inspect", image).Run(); err != nil {
		t.Skipf("local Docker image %s unavailable: %v", image, err)
	}

	srcC := filepath.Join("..", "..", "labs", "elfguard", "elfguard.c")
	if _, err := os.Stat(srcC); err != nil {
		t.Skipf("elfguard fixture not found: %v", err)
	}
	elfOut := filepath.Join(t.TempDir(), "elfguard")
	if out, err := exec.Command(gccPath, "-O0", "-fno-stack-protector", "-Wl,-z,relro,-z,lazy", "-o", elfOut, srcC).CombinedOutput(); err != nil {
		t.Fatalf("gcc compile failed: %v (%s)", err, string(out))
	}
	elfBytes, err := os.ReadFile(elfOut)
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := buildBinaryTestZIP(t, map[string][]byte{"bin/elfguard": elfBytes})
	contract := BinaryReplayContract{
		Contract:     BinaryReplayContractName,
		Archive:      workflow.ArtifactBinding{Kind: "artifact", Role: "source_archive", ID: 1, Version: 1, SHA256: sha},
		AllowedPaths: []string{"bin/elfguard"},
		Image:        image,
		TimeoutMS:    4000,
	}

	runCase := func(argv []string) (map[string]any, []byte) {
		t.Helper()
		raw, err := executeBinaryReplay(context.Background(), archive, sha, contract, binaryReplayArgs{
			Path: "bin/elfguard",
			Argv: argv,
		})
		if err != nil {
			t.Fatalf("executeBinaryReplay(%v) failed: %v", argv, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		cleanup, _ := m["cleanup"].(map[string]any)
		if cleanup["container_removed"] != true || cleanup["staging_removed"] != true {
			t.Fatalf("expected verified cleanup, got %v", cleanup)
		}
		if m["authority"] != "controlled-replay" {
			t.Fatalf("expected authority=controlled-replay, got %v", m["authority"])
		}
		return m, raw
	}

	// 1. Hardcoded maintenance token check succeeds dynamically.
	authRes, _ := runCase([]string{"--auth", "ELFGUARD_MAINT_TOKEN_2026_9C4A"})
	if authRes["target_state"] != "exit" || authRes["exit_code"] != float64(0) || !strings.Contains(authRes["stdout"].(string), "auth=ok") {
		t.Fatalf("unexpected --auth replay result: %+v", authRes)
	}

	// 2. Stack buffer overflow in parse_device_tag triggers real SIGSEGV (exit 139) inside hardened container.
	crashRes, crashRaw := runCase([]string{"--tag", strings.Repeat("A", 120)})
	if crashRes["target_state"] != "crashed" || crashRes["crashed"] != true || crashRes["signal"] != "SIGSEGV" {
		t.Fatalf("expected SIGSEGV crash on --tag overflow, got %+v", crashRes)
	}
	assets := extractAssetsFromMaterialQuery(crashRaw)
	if len(assets) == 0 || assets[0].EdgeKind != "documents" || !strings.Contains(assets[0].Label, "SIGSEGV") {
		t.Fatalf("expected Asset Graph documents edge for crash replay, got %+v", assets)
	}

	// 3. Command injection in run_diag_probe executes injected shell marker inside --network=none container.
	injRes, _ := runCase([]string{"--host", "127.0.0.1; echo REPLAY_CMD_INJ_OK"})
	if !strings.Contains(injRes["stdout"].(string), "REPLAY_CMD_INJ_OK") {
		t.Fatalf("expected injected echo marker in stdout, got %+v", injRes)
	}

	// 4. Hardened format_audit_entry safely truncates oversized input without crashing.
	auditRes, _ := runCase([]string{"--audit", strings.Repeat("B", 200)})
	if auditRes["crashed"] != false || auditRes["exit_code"] != float64(0) || !strings.Contains(auditRes["stdout"].(string), "rc=-1") {
		t.Fatalf("expected safe truncation on --audit, got %+v", auditRes)
	}

	// 5. Raw hex argv payload (argv_hex) + auxiliary read-only mount_dirs works end-to-end.
	archiveAux, shaAux := buildBinaryTestZIP(t, map[string][]byte{
		"bin/elfguard":     elfBytes,
		"etc/sample.conf":  []byte("mode=edge\n"),
	})
	contractAux := contract
	contractAux.Archive.SHA256 = shaAux
	contractAux.MountDirs = []string{"etc"}
	rawHexOut, err := executeBinaryReplay(context.Background(), archiveAux, shaAux, contractAux, binaryReplayArgs{
		Path:    "bin/elfguard",
		ArgvHex: []string{"2d2d61757468", "454c4647554152445f4d41494e545f544f4b454e5f323032365f39433441"}, // --auth ELFGUARD_MAINT_TOKEN_2026_9C4A
	})
	if err != nil {
		t.Fatalf("argv_hex replay failed: %v", err)
	}
	if !strings.Contains(string(rawHexOut), `"auth=ok\n"`) || !strings.Contains(string(rawHexOut), `"mounted_aux_files":1`) {
		t.Fatalf("unexpected argv_hex + mount_dirs result: %s", string(rawHexOut))
	}

	// 6. Optional gdb -batch crash_triage captures overwritten RBP=0x4141414141414141 and backtrace in hardened container.
	const gdbImage = "artex-native-lab:verified-local"
	if exec.Command(dockerPath, "image", "inspect", gdbImage).Run() == nil {
		triageContract := contract
		triageContract.Image = gdbImage
		triageContract.AllowCrashTriage = true
		triageRaw, err := executeBinaryReplay(context.Background(), archive, sha, triageContract, binaryReplayArgs{
			Path:        "bin/elfguard",
			Argv:        []string{"--tag", strings.Repeat("A", 120)},
			CrashTriage: true,
		})
		if err != nil {
			t.Fatalf("gdb crash_triage failed: %v", err)
		}
		var tm map[string]any
		if err := json.Unmarshal(triageRaw, &tm); err != nil {
			t.Fatal(err)
		}
		ct, _ := tm["crash_triage"].(map[string]any)
		regs, _ := ct["registers"].(map[string]any)
		if tm["crashed"] != true || tm["signal"] != "SIGSEGV" || regs["rbp"] != "0x4141414141414141" {
			t.Fatalf("expected SIGSEGV + RBP=0x4141414141414141 in crash_triage, got %s", string(triageRaw))
		}
		cleanup, _ := tm["cleanup"].(map[string]any)
		if cleanup["container_removed"] != true || cleanup["staging_removed"] != true {
			t.Fatalf("expected verified cleanup after crash_triage, got %v", cleanup)
		}
	}
}
