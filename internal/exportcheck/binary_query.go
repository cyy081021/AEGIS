package exportcheck

import (
	"archive/zip"
	"bytes"
	"debug/elf"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/workflow"
)

const (
	elfInspectMaxBytes  = 16 << 20
	elfHexdumpMaxBytes  = 512
	elfStringsMinLen    = 4
	elfStringsPageLimit = 60
	elfSymbolsPageLimit = 80
)

var dangerousELFSinks = map[string]string{
	"strcpy": "unbounded_copy", "strcat": "unbounded_copy", "gets": "unbounded_read",
	"sprintf": "unbounded_format", "vsprintf": "unbounded_format", "scanf": "unbounded_input",
	"sscanf": "unbounded_input", "fscanf": "unbounded_input", "memcpy": "raw_memory_copy",
	"memmove": "raw_memory_copy", "system": "command_exec", "popen": "command_exec",
	"execve": "process_exec", "execl": "process_exec", "execvp": "process_exec",
	"dlopen": "dynamic_load", "setuid": "privilege_change", "setgid": "privilege_change",
	"mktemp": "insecure_temp", "tmpnam": "insecure_temp", "realpath": "path_buffer",
}

var hardenedELFControls = map[string]string{
	"__stack_chk_fail": "stack_canary", "__fortify_fail": "fortify_source",
	"snprintf": "bounded_format", "vsnprintf": "bounded_format",
	"strncpy": "bounded_copy", "strlcpy": "bounded_copy", "fgets": "bounded_read",
}

func openArchivedELF(files map[string]*zip.File, read func(*zip.File) ([]byte, error), relPath string) ([]byte, *elf.File, error) {
	f, ok := files[relPath]
	if !ok {
		return nil, nil, queryError("path_not_in_snapshot")
	}
	raw, err := read(f)
	if err != nil {
		return nil, nil, err
	}
	if len(raw) == 0 || len(raw) > elfInspectMaxBytes {
		return nil, nil, queryError("file_size")
	}
	ef, err := elf.NewFile(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, queryError("not_elf")
	}
	return raw, ef, nil
}

// evalELFInspect parses ELF headers, program headers, dynamic entries, sections,
// and mitigation indicators purely from bytes in memory. Never runs ldd or target code.
func evalELFInspect(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs) (map[string]any, error) {
	raw, ef, err := openArchivedELF(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	nx, relro, interp := "unknown", "none", ""
	bindNow := false
	for _, p := range ef.Progs {
		switch p.Type {
		case elf.PT_GNU_STACK:
			if p.Flags&elf.PF_X == 0 {
				nx = "enabled"
			} else {
				nx = "disabled"
			}
		case elf.PT_GNU_RELRO:
			relro = "partial"
		case elf.PT_INTERP:
			if p.Filesz > 0 && p.Filesz <= 4096 {
				buf := make([]byte, p.Filesz)
				_, _ = p.ReadAt(buf, 0)
				interp = strings.TrimRight(string(buf), "\x00")
			}
		}
	}
	if v, _ := ef.DynValue(elf.DT_BIND_NOW); len(v) > 0 {
		bindNow = true
	}
	for _, tag := range []elf.DynTag{elf.DT_FLAGS, elf.DT_FLAGS_1} {
		v, _ := ef.DynValue(tag)
		for _, n := range v {
			if (tag == elf.DT_FLAGS && n&8 != 0) || (tag == elf.DT_FLAGS_1 && n&1 != 0) {
				bindNow = true
			}
		}
	}
	if relro == "partial" && bindNow {
		relro = "full"
	}
	rpaths, _ := ef.DynString(elf.DT_RPATH)
	runpaths, _ := ef.DynString(elf.DT_RUNPATH)

	dynSyms, _ := ef.DynamicSymbols()
	canary, fortify := "not_observed", "not_observed"
	var sinkSummary []string
	seenSink := map[string]bool{}
	for _, s := range dynSyms {
		if s.Name == "__stack_chk_fail" {
			canary = "import_observed"
		}
		if strings.HasSuffix(s.Name, "_chk") || s.Name == "__fortify_fail" {
			fortify = "import_observed"
		}
		if _, ok := dangerousELFSinks[s.Name]; ok && !seenSink[s.Name] {
			seenSink[s.Name] = true
			sinkSummary = append(sinkSummary, s.Name)
		}
	}
	sort.Strings(sinkSummary)

	libs, _ := ef.ImportedLibraries()
	if libs == nil {
		libs = []string{}
	}
	secs := make([]map[string]any, 0, len(ef.Sections))
	for _, sec := range ef.Sections {
		if sec.Name == "" || len(secs) >= 40 {
			continue
		}
		secs = append(secs, map[string]any{
			"name": sec.Name, "type": sec.Type.String(),
			"flags": sec.Flags.String(), "addr": fmt.Sprintf("0x%x", sec.Addr),
			"offset": sec.Offset, "size": sec.Size,
		})
	}
	return map[string]any{
		"operation": "elf_inspect", "path": q.Path, "sha256": workflow.SHA256(string(raw)), "bytes": len(raw),
		"class": ef.Class.String(), "endianness": ef.Data.String(), "machine": ef.Machine.String(),
		"elf_type": ef.Type.String(), "entry": fmt.Sprintf("0x%x", ef.Entry),
		"nx": nx, "relro": relro, "pie_candidate": ef.Type == elf.ET_DYN,
		"canary": canary, "fortify": fortify, "stripped": ef.Section(".symtab") == nil,
		"interpreter": interp, "needed": libs, "rpath": rpaths, "runpath": runpaths,
		"dangerous_imports": sinkSummary, "sections": secs,
		"limitations": []string{
			"ET_DYN alone does not distinguish PIE from a shared library",
			"canary/fortify imports are indicators and do not prove every function is protected",
			"runtime ASLR, libc resolution, and exploitability require separate execution evidence",
		},
	}, nil
}

func evalELFSymbols(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs, inBatch bool, batchCount int) (map[string]any, error) {
	raw, ef, err := openArchivedELF(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	filter := strings.ToLower(strings.TrimSpace(q.Query))
	type symRow struct {
		Table string `json:"table"`
		Name  string `json:"name"`
		Addr  string `json:"addr"`
		Size  uint64 `json:"size"`
		Kind  string `json:"kind"`
		Tag   string `json:"tag,omitempty"`
	}
	var all []symRow
	seen := map[string]bool{}
	collect := func(table string, syms []elf.Symbol) {
		for _, s := range syms {
			if s.Name == "" {
				continue
			}
			k := table + ":" + s.Name
			if seen[k] {
				continue
			}
			seen[k] = true
			tag := ""
			if sink, ok := dangerousELFSinks[s.Name]; ok {
				tag = "sink:" + sink
			} else if ctrl, ok := hardenedELFControls[s.Name]; ok {
				tag = "guard:" + ctrl
			}
			symKind := elf.ST_TYPE(s.Info).String()
			if filter != "" && !strings.Contains(strings.ToLower(s.Name), filter) &&
				!strings.Contains(strings.ToLower(tag), filter) && !strings.Contains(strings.ToLower(symKind), filter) {
				continue
			}
			all = append(all, symRow{
				Table: table, Name: s.Name, Addr: fmt.Sprintf("0x%x", s.Value),
				Size: s.Size, Kind: symKind, Tag: tag,
			})
		}
	}
	if dyns, _ := ef.DynamicSymbols(); len(dyns) > 0 {
		collect("dynsym", dyns)
	}
	if syms, _ := ef.Symbols(); len(syms) > 0 {
		collect("symtab", syms)
	}
	sort.SliceStable(all, func(i, j int) bool {
		pi, pj := 2, 2
		if strings.HasPrefix(all[i].Tag, "sink:") {
			pi = 0
		} else if strings.HasPrefix(all[i].Tag, "guard:") {
			pi = 1
		}
		if strings.HasPrefix(all[j].Tag, "sink:") {
			pj = 0
		} else if strings.HasPrefix(all[j].Tag, "guard:") {
			pj = 1
		}
		if pi != pj {
			return pi < pj
		}
		return all[i].Name < all[j].Name
	})

	limit := elfSymbolsPageLimit
	if inBatch && batchCount > 1 {
		limit = max(20, limit/batchCount)
	}
	start := min(q.Offset, len(all))
	end := min(start+limit, len(all))
	res := map[string]any{
		"operation": "elf_symbols", "path": q.Path, "sha256": workflow.SHA256(string(raw)),
		"total": len(all), "offset": start, "entries": all[start:end],
	}
	if end < len(all) {
		res["next_offset"] = end
	}
	return res, nil
}

func evalELFStrings(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs, inBatch bool, batchCount int) (map[string]any, error) {
	raw, ef, err := openArchivedELF(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	var re *regexp.Regexp
	if q.Query != "" {
		re, err = regexp.Compile("(?i)" + q.Query)
		if err != nil {
			return nil, queryError("regex")
		}
	}
	type strRow struct {
		Section string `json:"section"`
		VAddr   string `json:"vaddr"`
		Offset  uint64 `json:"offset"`
		Value   string `json:"value"`
	}
	var all []strRow
	for _, sec := range ef.Sections {
		if sec.Name != ".rodata" && sec.Name != ".data" && sec.Name != ".comment" {
			continue
		}
		if sec.Size == 0 || sec.Size > 2<<20 {
			continue
		}
		data, dErr := sec.Data()
		if dErr != nil {
			continue
		}
		i := 0
		for i < len(data) {
			if data[i] < 0x20 || data[i] > 0x7e {
				i++
				continue
			}
			j := i
			for j < len(data) && data[j] >= 0x20 && data[j] <= 0x7e && j-i < 200 {
				j++
			}
			if j-i >= elfStringsMinLen {
				val := string(data[i:j])
				if re == nil || re.MatchString(val) {
					all = append(all, strRow{
						Section: sec.Name,
						VAddr:   fmt.Sprintf("0x%x", sec.Addr+uint64(i)),
						Offset:  sec.Offset + uint64(i),
						Value:   val,
					})
					if len(all) >= 600 {
						break
					}
				}
			}
			i = j + 1
		}
	}
	limit := elfStringsPageLimit
	if inBatch && batchCount > 1 {
		limit = max(15, limit/batchCount)
	}
	start := min(q.Offset, len(all))
	end := min(start+limit, len(all))
	res := map[string]any{
		"operation": "elf_strings", "path": q.Path, "sha256": workflow.SHA256(string(raw)),
		"total": len(all), "offset": start, "entries": all[start:end],
	}
	if end < len(all) {
		res["next_offset"] = end
	}
	return res, nil
}

func evalELFHexdump(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs) (map[string]any, error) {
	raw, ef, err := openArchivedELF(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	defer ef.Close()

	var fileOff uint64 = uint64(q.Offset)
	var vaddr uint64
	resolved := ""
	target := strings.TrimSpace(q.Query)
	if target != "" {
		if strings.HasPrefix(strings.ToLower(target), "0x") {
			parsed, pErr := strconv.ParseUint(target[2:], 16, 64)
			if pErr != nil {
				return nil, queryError("query")
			}
			vaddr = parsed
			found := false
			for _, sec := range ef.Sections {
				if sec.Addr > 0 && vaddr >= sec.Addr && vaddr < sec.Addr+sec.Size {
					fileOff = sec.Offset + (vaddr - sec.Addr)
					resolved = sec.Name
					found = true
					break
				}
			}
			if !found {
				return nil, queryError("bounds")
			}
		} else {
			found := false
			if syms, _ := ef.Symbols(); len(syms) > 0 {
				for _, s := range syms {
					if s.Name == target && s.Value > 0 {
						vaddr = s.Value
						for _, sec := range ef.Sections {
							if sec.Addr > 0 && vaddr >= sec.Addr && vaddr < sec.Addr+sec.Size {
								fileOff = sec.Offset + (vaddr - sec.Addr)
								resolved = fmt.Sprintf("%s@%s", s.Name, sec.Name)
								found = true
								break
							}
						}
						break
					}
				}
			}
			if !found {
				return nil, queryError("query")
			}
		}
	}
	if fileOff >= uint64(len(raw)) {
		return nil, queryError("bounds")
	}
	end := min(fileOff+elfHexdumpMaxBytes, uint64(len(raw)))
	chunk := raw[fileOff:end]
	return map[string]any{
		"operation": "elf_hexdump", "path": q.Path, "sha256": workflow.SHA256(string(raw)),
		"resolved": resolved, "vaddr": fmt.Sprintf("0x%x", vaddr),
		"file_offset": fileOff, "length": len(chunk),
		"hex": hex.EncodeToString(chunk),
	}, nil
}
