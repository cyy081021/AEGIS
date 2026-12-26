package exportcheck

import (
	"archive/zip"
	"context"
	"debug/elf"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/workflow"
)

const (
	elfFunctionsPageLimit = 60
	elfPLTXrefsPageLimit  = 60
)

var reReadelfFDE = regexp.MustCompile(`\bFDE\b.*?\bpc=([0-9a-fA-F]+)\.\.([0-9a-fA-F]+)`)

type elfFuncRange struct {
	Name    string `json:"name"`
	Start   uint64 `json:"-"`
	End     uint64 `json:"-"`
	Range   string `json:"range"`
	Size    uint64 `json:"size"`
	Section string `json:"section"`
	Source  string `json:"source"`
}

func writeReadOnlyELFTemp(raw []byte) (string, func(), error) {
	tmpFile, err := os.CreateTemp("", "aegis-elf-ro-*")
	if err != nil {
		return "", nil, err
	}
	tmpPath := tmpFile.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return "", nil, err
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	_ = os.Chmod(tmpPath, 0o400)
	return tmpPath, cleanup, nil
}

func elfSectionForAddr(ef *elf.File, addr uint64) string {
	for _, sec := range ef.Sections {
		if sec.Addr > 0 && addr >= sec.Addr && addr < sec.Addr+sec.Size {
			return sec.Name
		}
	}
	return ""
}

// discoverELFFunctions recovers function ranges from .symtab/.dynsym AND
// .eh_frame FDE entries (via readelf -wF), enabling full function discovery on
// stripped ELF binaries.
func discoverELFFunctions(ctx context.Context, ef *elf.File, tmpPath string) []elfFuncRange {
	byStart := map[uint64]elfFuncRange{}
	addSym := func(syms []elf.Symbol, src string) {
		for _, s := range syms {
			if s.Name == "" || s.Value == 0 || elf.ST_TYPE(s.Info) != elf.STT_FUNC {
				continue
			}
			sec := elfSectionForAddr(ef, s.Value)
			if sec == "" {
				continue
			}
			end := s.Value + s.Size
			if _, exists := byStart[s.Value]; !exists {
				byStart[s.Value] = elfFuncRange{
					Name: s.Name, Start: s.Value, End: end,
					Range:   fmt.Sprintf("0x%x-0x%x", s.Value, end),
					Size:    s.Size,
					Section: sec,
					Source:  src,
				}
			}
		}
	}
	if syms, _ := ef.Symbols(); len(syms) > 0 {
		addSym(syms, "symtab")
	}
	if dyns, _ := ef.DynamicSymbols(); len(dyns) > 0 {
		addSym(dyns, "dynsym")
	}
	if readelfPath, err := exec.LookPath("readelf"); err == nil {
		tctx, cancel := context.WithTimeout(ctx, elfDisasmTimeout)
		defer cancel()
		cmd := exec.CommandContext(tctx, readelfPath, "-wF", "--", tmpPath)
		var stdout, stderr limitedBuffer
		stdout.limit = elfDisasmMaxStdout
		stderr.limit = 4096
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if cmd.Run() == nil {
			for _, line := range strings.Split(stdout.buf.String(), "\n") {
				m := reReadelfFDE.FindStringSubmatch(line)
				if len(m) != 3 {
					continue
				}
				start, e1 := strconv.ParseUint(m[1], 16, 64)
				end, e2 := strconv.ParseUint(m[2], 16, 64)
				if e1 != nil || e2 != nil || end <= start {
					continue
				}
				sec := elfSectionForAddr(ef, start)
				if sec == "" {
					continue
				}
				if existing, ok := byStart[start]; ok {
					if existing.Size == 0 {
						existing.End = end
						existing.Size = end - start
						existing.Range = fmt.Sprintf("0x%x-0x%x", start, end)
						byStart[start] = existing
					}
					continue
				}
				byStart[start] = elfFuncRange{
					Name:    fmt.Sprintf("sub_%x", start),
					Start:   start,
					End:     end,
					Range:   fmt.Sprintf("0x%x-0x%x", start, end),
					Size:    end - start,
					Section: sec,
					Source:  "eh_frame_fde",
				}
			}
		}
	}
	out := make([]elfFuncRange, 0, len(byStart))
	for _, fn := range byStart {
		out = append(out, fn)
	}
	sort.Slice(out, func(i, j int) bool {
		pi, pj := 1, 1
		if out[i].Section == ".text" {
			pi = 0
		}
		if out[j].Section == ".text" {
			pj = 0
		}
		if pi != pj {
			return pi < pj
		}
		return out[i].Start < out[j].Start
	})
	return out
}

// evalELFFunctions enumerates functions from symbol tables and .eh_frame FDEs,
// supporting stripped binaries without symbols.
func evalELFFunctions(ctx context.Context, files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs, inBatch bool, batchCount int) (map[string]any, error) {
	raw, ef, err := openArchivedELF(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	tmpPath, cleanup, err := writeReadOnlyELFTemp(raw)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	all := discoverELFFunctions(ctx, ef, tmpPath)
	filter := strings.ToLower(strings.TrimSpace(q.Query))
	filtered := make([]elfFuncRange, 0, len(all))
	for _, fn := range all {
		if filter != "" &&
			!strings.Contains(strings.ToLower(fn.Name), filter) &&
			!strings.Contains(strings.ToLower(fn.Range), filter) &&
			!strings.Contains(strings.ToLower(fn.Section), filter) &&
			!strings.Contains(strings.ToLower(fn.Source), filter) {
			continue
		}
		filtered = append(filtered, fn)
	}

	limit := elfFunctionsPageLimit
	if inBatch && batchCount > 1 {
		limit = max(20, limit/batchCount)
	}
	start := min(q.Offset, len(filtered))
	end := min(start+limit, len(filtered))
	res := map[string]any{
		"operation": "elf_functions",
		"path":      q.Path,
		"sha256":    workflow.SHA256(string(raw)),
		"stripped":  ef.Section(".symtab") == nil,
		"total":     len(filtered),
		"offset":    start,
		"entries":   filtered[start:end],
		"limitations": []string{
			"stripped function recovery uses .eh_frame FDE entries; hand-written assembly or leaf routines omitted from .eh_frame may not appear",
		},
	}
	if end < len(filtered) {
		res["next_offset"] = end
	}
	return res, nil
}

// evalELFPLTXrefs scans .text disassembly for calls to @plt / imported sinks
// and attributes each call site to its enclosing function (via symtab or
// .eh_frame FDE range), enabling sink call-chain discovery on stripped ELFs.
func evalELFPLTXrefs(ctx context.Context, files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs, inBatch bool, batchCount int) (map[string]any, error) {
	raw, ef, err := openArchivedELF(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	objdumpPath, err := exec.LookPath("objdump")
	if err != nil {
		return nil, queryError("disasm_tool_unavailable")
	}
	tmpPath, cleanup, err := writeReadOnlyELFTemp(raw)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	funcs := discoverELFFunctions(ctx, ef, tmpPath)
	findEnclosing := func(addr uint64) (string, string) {
		for _, fn := range funcs {
			if addr >= fn.Start && addr < fn.End {
				return fn.Name, fn.Range
			}
		}
		return fmt.Sprintf("addr_%x", addr), ""
	}

	args := []string{"-d", "-j", ".text", "--no-show-raw-insn"}
	if ef.Machine == elf.EM_X86_64 || ef.Machine == elf.EM_386 {
		args = append(args, "-M", "intel")
	}
	args = append(args, "--", tmpPath)

	tctx, cancel := context.WithTimeout(ctx, elfDisasmTimeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, objdumpPath, args...)
	var stdout, stderr limitedBuffer
	stdout.limit = 1 << 20
	stderr.limit = 4096
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, queryError("disasm_failed")
	}

	type pltXrefRow struct {
		Caller      string `json:"caller"`
		CallerRange string `json:"caller_range,omitempty"`
		CallAddr    string `json:"call_addr"`
		Callee      string `json:"callee"`
		Base        string `json:"base"`
		Tag         string `json:"tag,omitempty"`
	}
	filter := strings.ToLower(strings.TrimSpace(q.Query))
	var rows []pltXrefRow
	for _, line := range strings.Split(stdout.buf.String(), "\n") {
		m := reObjdumpInsn.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		insnText := strings.Join(strings.Fields(strings.TrimSpace(m[2])), " ")
		cm := reObjdumpCall.FindStringSubmatch(insnText)
		if len(cm) != 2 {
			continue
		}
		rawTarget := strings.TrimSpace(cm[1])
		if !strings.Contains(rawTarget, "@plt") {
			continue
		}
		callAddr, pErr := strconv.ParseUint(strings.TrimSpace(m[1]), 16, 64)
		if pErr != nil {
			continue
		}
		base := normalizeCalleeName(rawTarget)
		tag := ""
		if sink, ok := dangerousELFSinks[base]; ok {
			tag = "sink:" + sink
		} else if ctrl, ok := hardenedELFControls[base]; ok {
			tag = "guard:" + ctrl
		}
		caller, callerRange := findEnclosing(callAddr)
		row := pltXrefRow{
			Caller:      caller,
			CallerRange: callerRange,
			CallAddr:    fmt.Sprintf("0x%x", callAddr),
			Callee:      rawTarget,
			Base:        base,
			Tag:         tag,
		}
		if filter != "" &&
			!strings.Contains(strings.ToLower(row.Caller), filter) &&
			!strings.Contains(strings.ToLower(row.Callee), filter) &&
			!strings.Contains(strings.ToLower(row.Base), filter) &&
			!strings.Contains(strings.ToLower(row.Tag), filter) &&
			!strings.Contains(strings.ToLower(row.CallerRange), filter) {
			continue
		}
		rows = append(rows, row)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		pi, pj := 2, 2
		if strings.HasPrefix(rows[i].Tag, "sink:") {
			pi = 0
		} else if strings.HasPrefix(rows[i].Tag, "guard:") {
			pi = 1
		}
		if strings.HasPrefix(rows[j].Tag, "sink:") {
			pj = 0
		} else if strings.HasPrefix(rows[j].Tag, "guard:") {
			pj = 1
		}
		if pi != pj {
			return pi < pj
		}
		return rows[i].CallAddr < rows[j].CallAddr
	})

	limit := elfPLTXrefsPageLimit
	if inBatch && batchCount > 1 {
		limit = max(20, limit/batchCount)
	}
	start := min(q.Offset, len(rows))
	end := min(start+limit, len(rows))
	res := map[string]any{
		"operation": "elf_plt_xrefs",
		"path":      q.Path,
		"sha256":    workflow.SHA256(string(raw)),
		"stripped":  ef.Section(".symtab") == nil,
		"total":     len(rows),
		"offset":    start,
		"entries":   rows[start:end],
		"limitations": []string{
			"static .text PLT call scan; indirect function pointers, dlsym lookups, and tail-call jumps require separate inspection",
		},
	}
	if end < len(rows) {
		res["next_offset"] = end
	}
	return res, nil
}
