package exportcheck

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	binaryReplayMaxAuxFiles = 64
	binaryReplayMaxAuxBytes = 16 << 20
)

var (
	reGDBSignal = regexp.MustCompile(`Program received signal ([A-Z0-9]+),`)
	reGDBFault  = regexp.MustCompile(`^(0x[0-9a-fA-F]+)\s+in\s+`)
	reGDBReg    = regexp.MustCompile(`^(rip|rbp|rsp|rdi|rsi|rax|rdx)\s+(0x[0-9a-fA-F]+)\b`)
	reGDBFrame  = regexp.MustCompile(`^#(\d+)\s+(.+)$`)
)

func resolveReplayPayload(req binaryReplayArgs) ([]string, []byte, error) {
	var argv []string
	if len(req.ArgvHex) > 0 {
		argv = make([]string, 0, len(req.ArgvHex))
		for _, h := range req.ArgvHex {
			b, err := hex.DecodeString(strings.TrimSpace(h))
			if err != nil || bytes.IndexByte(b, 0) >= 0 {
				return nil, nil, binaryReplayError("argv_bounds")
			}
			argv = append(argv, string(b))
		}
	} else {
		argv = req.Argv
	}
	var stdin []byte
	if req.StdinHex != "" {
		b, err := hex.DecodeString(strings.TrimSpace(req.StdinHex))
		if err != nil {
			return nil, nil, binaryReplayError("stdin_bounds")
		}
		stdin = b
	} else {
		stdin = []byte(req.Stdin)
	}
	return argv, stdin, nil
}

// stageAuxiliaryMountDirs extracts allowlisted read-only subdirectories from
// the verified ZIP archive into stageDir (mounted at /target:ro) so multi-file
// binaries with bundled shared libraries or configs can run safely.
func stageAuxiliaryMountDirs(archiveRaw []byte, stageDir string, mountDirs []string) (int, error) {
	if len(mountDirs) == 0 {
		return 0, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(archiveRaw), int64(len(archiveRaw)))
	if err != nil {
		return 0, binaryReplayError("archive")
	}
	prefixes := make([]string, 0, len(mountDirs))
	for _, md := range mountDirs {
		prefixes = append(prefixes, strings.TrimSuffix(md, "/")+"/")
	}
	count := 0
	var totalBytes uint64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
			continue
		}
		if path.Clean(f.Name) != f.Name || strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, "../") || strings.ContainsAny(f.Name, "\\\x00:") {
			continue
		}
		matched := false
		for _, pref := range prefixes {
			if strings.HasPrefix(f.Name, pref) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if count >= binaryReplayMaxAuxFiles || f.UncompressedSize64 > binaryReplayMaxAuxBytes || totalBytes+f.UncompressedSize64 > binaryReplayMaxAuxBytes {
			return 0, binaryReplayError("mount_bounds")
		}
		rc, err := f.Open()
		if err != nil {
			return 0, err
		}
		data, rErr := io.ReadAll(io.LimitReader(rc, binaryReplayMaxAuxBytes+1))
		_ = rc.Close()
		if rErr != nil {
			return 0, rErr
		}
		dest := filepath.Join(stageDir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return 0, err
		}
		mode := os.FileMode(0o444)
		if strings.HasSuffix(f.Name, ".so") || strings.Contains(f.Name, ".so.") {
			mode = 0o555
		}
		if err := os.WriteFile(dest, data, mode); err != nil {
			return 0, err
		}
		count++
		totalBytes += uint64(len(data))
	}
	return count, nil
}

// parseGDBCrashTriage extracts structured signal, fault address, core x86-64
// registers, and bounded backtrace frames from `gdb -batch` stdout.
func parseGDBCrashTriage(gdbOut string) (map[string]any, string, bool) {
	sig := ""
	faultAddr := ""
	regs := map[string]string{}
	var bt []string
	for _, rawLine := range strings.Split(gdbOut, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if sig == "" {
			if m := reGDBSignal.FindStringSubmatch(line); len(m) == 2 {
				sig = m[1]
				continue
			}
		}
		if faultAddr == "" {
			if m := reGDBFault.FindStringSubmatch(line); len(m) == 2 {
				faultAddr = m[1]
				continue
			}
		}
		if m := reGDBReg.FindStringSubmatch(line); len(m) == 3 {
			regs[m[1]] = m[2]
			continue
		}
		if len(bt) < 8 && reGDBFrame.MatchString(line) {
			bt = append(bt, line)
		}
	}
	crashed := sig == "SIGSEGV" || sig == "SIGABRT" || sig == "SIGILL" || sig == "SIGBUS" || sig == "SIGFPE" || sig == "SIGSYS"
	info := map[string]any{
		"signal":     sig,
		"fault_addr": faultAddr,
		"registers":  regs,
		"backtrace":  bt,
	}
	return info, sig, crashed
}
