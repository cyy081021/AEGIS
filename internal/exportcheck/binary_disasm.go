package exportcheck

import (
	"archive/zip"
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/workflow"
)

const (
	elfDisasmMaxRangeBytes = 4096
	elfDisasmDefaultWindow = 256
	elfDisasmPageLimit     = 80
	elfDisasmTimeout       = 5 * time.Second
	elfDisasmMaxStdout     = 512 << 10
)

var (
	reValidELFSym   = regexp.MustCompile(`^[A-Za-z_.$][A-Za-z0-9_.$@]{0,127}$`)
	reValidHexRange = regexp.MustCompile(`^0[xX]([0-9a-fA-F]{1,16})(?:-0[xX]([0-9a-fA-F]{1,16}))?$`)
	reObjdumpInsn   = regexp.MustCompile(`^\s*([0-9a-fA-F]+):\s+(.+)$`)
	reObjdumpCall   = regexp.MustCompile(`\b(?:call[a-z]*|bl|blr)\s+[0-9a-fA-F]+\s+<([^>]+)>`)
	reObjdumpRef    = regexp.MustCompile(`#\s*0?x?([0-9a-fA-F]{3,16})\b`)
)

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.limit - l.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			l.buf.Write(p[:rem])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

// evalELFDisasm performs sandboxed read-only disassembly of a single ELF symbol
// or bounded virtual address range using GNU objdump on a 0400 temp copy.
// The target binary is never executed.
func evalELFDisasm(ctx context.Context, files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs, inBatch bool, batchCount int) (map[string]any, error) {
	raw, ef, err := openArchivedELF(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	target := strings.TrimSpace(q.Query)
	if target == "" {
		return nil, queryError("query")
	}

	var startAddr, stopAddr uint64
	var useSymFlag string
	resolvedLabel := target

	if m := reValidHexRange.FindStringSubmatch(target); len(m) == 3 {
		startAddr, err = strconv.ParseUint(m[1], 16, 64)
		if err != nil {
			return nil, queryError("query")
		}
		if m[2] != "" {
			stopAddr, err = strconv.ParseUint(m[2], 16, 64)
			if err != nil {
				return nil, queryError("query")
			}
		} else {
			stopAddr = startAddr + elfDisasmDefaultWindow
		}
		if stopAddr <= startAddr || stopAddr-startAddr > elfDisasmMaxRangeBytes {
			return nil, queryError("bounds")
		}
		if !elfAddrInReadableSection(ef, startAddr) {
			return nil, queryError("bounds")
		}
		resolvedLabel = fmt.Sprintf("0x%x-0x%x", startAddr, stopAddr)
	} else if reValidELFSym.MatchString(target) {
		sym, ok := findELFSymbol(ef, target)
		if !ok {
			return nil, queryError("symbol_not_found")
		}
		if sym.Value > 0 && sym.Size > 0 {
			startAddr = sym.Value
			sz := sym.Size
			if sz > elfDisasmMaxRangeBytes {
				sz = elfDisasmMaxRangeBytes
			}
			stopAddr = startAddr + sz
			resolvedLabel = fmt.Sprintf("%s@0x%x+%d", sym.Name, sym.Value, sz)
		} else {
			useSymFlag = sym.Name
			resolvedLabel = sym.Name
		}
	} else {
		return nil, queryError("query")
	}

	objdumpPath, err := exec.LookPath("objdump")
	if err != nil {
		return nil, queryError("disasm_tool_unavailable")
	}

	tmpFile, err := os.CreateTemp("", "aegis-elf-ro-*")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return nil, err
	}
	if err := tmpFile.Close(); err != nil {
		return nil, err
	}
	_ = os.Chmod(tmpPath, 0o400)

	args := []string{"-d", "--no-show-raw-insn"}
	if ef.Machine == elf.EM_X86_64 || ef.Machine == elf.EM_386 {
		args = append(args, "-M", "intel")
	}
	if useSymFlag != "" {
		args = append(args, "--disassemble="+useSymFlag)
	} else {
		args = append(args,
			fmt.Sprintf("--start-address=0x%x", startAddr),
			fmt.Sprintf("--stop-address=0x%x", stopAddr),
		)
	}
	args = append(args, "--", tmpPath)

	tctx, cancel := context.WithTimeout(ctx, elfDisasmTimeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, objdumpPath, args...)
	var stdout, stderr limitedBuffer
	stdout.limit = elfDisasmMaxStdout
	stderr.limit = 4096
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, queryError("disasm_failed")
	}

	type insnRow struct {
		Addr string `json:"addr"`
		Insn string `json:"insn"`
	}
	type calleeRow struct {
		Name string `json:"name"`
		Base string `json:"base"`
		Tag  string `json:"tag,omitempty"`
	}
	type xrefRow struct {
		VAddr   string `json:"vaddr"`
		Section string `json:"section"`
		Value   string `json:"value"`
	}

	var insns []insnRow
	calleeSeen := map[string]bool{}
	var callees []calleeRow
	xrefSeen := map[string]bool{}
	var xrefs []xrefRow

	for _, line := range strings.Split(stdout.buf.String(), "\n") {
		m := reObjdumpInsn.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		addrHex := strings.ToLower(strings.TrimSpace(m[1]))
		insnText := strings.Join(strings.Fields(strings.TrimSpace(m[2])), " ")
		if insnText == "" {
			continue
		}
		insns = append(insns, insnRow{Addr: "0x" + addrHex, Insn: insnText})

		if cm := reObjdumpCall.FindStringSubmatch(insnText); len(cm) == 2 {
			rawName := strings.TrimSpace(cm[1])
			base := normalizeCalleeName(rawName)
			if rawName != "" && !calleeSeen[rawName] && len(callees) < 32 {
				calleeSeen[rawName] = true
				tag := ""
				if sink, ok := dangerousELFSinks[base]; ok {
					tag = "sink:" + sink
				} else if ctrl, ok := hardenedELFControls[base]; ok {
					tag = "guard:" + ctrl
				}
				callees = append(callees, calleeRow{Name: rawName, Base: base, Tag: tag})
			}
		}
		if rm := reObjdumpRef.FindStringSubmatch(insnText); len(rm) == 2 && len(xrefs) < 24 {
			if refAddr, pErr := strconv.ParseUint(rm[1], 16, 64); pErr == nil && refAddr > 0 {
				if secName, val, ok := resolveELFDataString(ef, refAddr); ok {
					key := fmt.Sprintf("0x%x:%s", refAddr, val)
					if !xrefSeen[key] {
						xrefSeen[key] = true
						xrefs = append(xrefs, xrefRow{
							VAddr:   fmt.Sprintf("0x%x", refAddr),
							Section: secName,
							Value:   val,
						})
					}
				}
			}
		}
	}

	sort.SliceStable(callees, func(i, j int) bool {
		pi, pj := 2, 2
		if strings.HasPrefix(callees[i].Tag, "sink:") {
			pi = 0
		} else if strings.HasPrefix(callees[i].Tag, "guard:") {
			pi = 1
		}
		if strings.HasPrefix(callees[j].Tag, "sink:") {
			pj = 0
		} else if strings.HasPrefix(callees[j].Tag, "guard:") {
			pj = 1
		}
		if pi != pj {
			return pi < pj
		}
		return callees[i].Name < callees[j].Name
	})

	limit := elfDisasmPageLimit
	if inBatch && batchCount > 1 {
		limit = max(24, limit/batchCount)
	}
	start := min(q.Offset, len(insns))
	end := min(start+limit, len(insns))

	res := map[string]any{
		"operation":          "elf_disasm",
		"path":               q.Path,
		"sha256":             workflow.SHA256(string(raw)),
		"machine":            ef.Machine.String(),
		"target":             target,
		"resolved":           resolvedLabel,
		"total_instructions": len(insns),
		"offset":             start,
		"instructions":       insns[start:end],
		"callees":            callees,
		"xref_strings":       xrefs,
		"limitations": []string{
			"static linear disassembly via objdump; indirect calls, function pointers, and runtime inputs require dynamic evidence",
			"xref_strings resolves direct .rodata/.data addresses and single-level pointer indirection only",
		},
	}
	if end < len(insns) {
		res["next_offset"] = end
	}
	return res, nil
}

func elfAddrInReadableSection(ef *elf.File, addr uint64) bool {
	for _, sec := range ef.Sections {
		if sec.Addr > 0 && addr >= sec.Addr && addr < sec.Addr+sec.Size {
			return true
		}
	}
	return false
}

func findELFSymbol(ef *elf.File, name string) (elf.Symbol, bool) {
	if syms, _ := ef.Symbols(); len(syms) > 0 {
		for _, s := range syms {
			if s.Name == name && s.Value > 0 {
				return s, true
			}
		}
	}
	if dyns, _ := ef.DynamicSymbols(); len(dyns) > 0 {
		for _, s := range dyns {
			if s.Name == name {
				return s, true
			}
		}
	}
	return elf.Symbol{}, false
}

func normalizeCalleeName(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexAny(s, "@+"); idx > 0 {
		s = s[:idx]
	}
	return s
}

func resolveELFDataString(ef *elf.File, vaddr uint64) (string, string, bool) {
	if sec, str, ok := readDirectELFString(ef, vaddr); ok {
		return sec, str, true
	}
	// Single-level pointer dereference (e.g., static const char *PTR in .data -> .rodata).
	for _, sec := range ef.Sections {
		if sec.Name != ".data" && sec.Name != ".data.rel.ro" && sec.Name != ".rodata" {
			continue
		}
		if sec.Addr == 0 || vaddr < sec.Addr || vaddr+8 > sec.Addr+sec.Size || sec.Size > 2<<20 {
			continue
		}
		data, err := sec.Data()
		if err != nil {
			continue
		}
		off := vaddr - sec.Addr
		var ptr uint64
		if ef.Class == elf.ELFCLASS64 && off+8 <= uint64(len(data)) {
			if ef.Data == elf.ELFDATA2MSB {
				ptr = binary.BigEndian.Uint64(data[off : off+8])
			} else {
				ptr = binary.LittleEndian.Uint64(data[off : off+8])
			}
		} else if ef.Class == elf.ELFCLASS32 && off+4 <= uint64(len(data)) {
			if ef.Data == elf.ELFDATA2MSB {
				ptr = uint64(binary.BigEndian.Uint32(data[off : off+4]))
			} else {
				ptr = uint64(binary.LittleEndian.Uint32(data[off : off+4]))
			}
		}
		if ptr > 0 {
			if targetSec, str, ok := readDirectELFString(ef, ptr); ok {
				return sec.Name + "->" + targetSec, str, true
			}
		}
	}
	return "", "", false
}

func readDirectELFString(ef *elf.File, vaddr uint64) (string, string, bool) {
	for _, sec := range ef.Sections {
		if sec.Name != ".rodata" && sec.Name != ".data" {
			continue
		}
		if sec.Addr == 0 || vaddr < sec.Addr || vaddr >= sec.Addr+sec.Size || sec.Size > 2<<20 {
			continue
		}
		data, err := sec.Data()
		if err != nil {
			continue
		}
		off := int(vaddr - sec.Addr)
		if off < 0 || off >= len(data) {
			continue
		}
		end := off
		for end < len(data) && end-off < 160 && data[end] >= 0x20 && data[end] <= 0x7e {
			end++
		}
		if end-off >= 2 && (end == len(data) || data[end] == 0) {
			return sec.Name, string(data[off:end]), true
		}
	}
	return "", "", false
}
