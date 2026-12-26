package exportcheck

import (
	"archive/zip"
	"bytes"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/workflow"
)

const (
	peDllCharHighEntropyVA = 0x0020
	peDllCharDynamicBase   = 0x0040
	peDllCharForceInteg    = 0x0080
	peDllCharNXCompat      = 0x0100
	peDllCharNoSEH         = 0x0400
	peDllCharGuardCF       = 0x4000

	peSecMemExecute = 0x20000000
	peSecMemWrite   = 0x80000000

	machoLoadCmdCodeSignature = macho.LoadCmd(0x1d)
	machoFlagAllowStackExec   = 0x00020000
	machoFlagNoHeapExec       = 0x01000000
	machoFlagPIE              = 0x00200000
)

var dangerousPESinks = map[string]string{
	"strcpy": "unbounded_copy", "strcat": "unbounded_copy", "gets": "unbounded_read",
	"sprintf": "unbounded_format", "vsprintf": "unbounded_format", "scanf": "unbounded_input",
	"sscanf": "unbounded_input", "memcpy": "raw_memory_copy", "memmove": "raw_memory_copy",
	"system": "command_exec", "popen": "command_exec", "_popen": "command_exec",
	"lstrcpya": "unbounded_copy", "lstrcpyw": "unbounded_copy", "lstrcata": "unbounded_copy", "lstrcatw": "unbounded_copy",
	"wsprintfa": "unbounded_format", "wsprintfw": "unbounded_format",
	"winexec": "command_exec", "createprocessa": "process_exec", "createprocessw": "process_exec",
	"shellexecutea": "command_exec", "shellexecutew": "command_exec",
	"loadlibrarya": "dynamic_load", "loadlibraryw": "dynamic_load",
	"loadlibraryexa": "dynamic_load", "loadlibraryexw": "dynamic_load",
	"virtualalloc": "raw_memory_alloc", "virtualprotect": "memory_prot_change",
	"writeprocessmemory": "cross_process_write", "createremotethread": "remote_thread_exec",
}

var hardenedPEControls = map[string]string{
	"__security_check_cookie": "stack_cookie_gs", "strcpy_s": "bounded_copy", "strcat_s": "bounded_copy",
	"strncpy_s": "bounded_copy", "sprintf_s": "bounded_format", "vsprintf_s": "bounded_format",
	"snprintf": "bounded_format", "_snprintf_s": "bounded_format", "memcpy_s": "bounded_copy",
}

type binaryStringRow struct {
	Section string `json:"section"`
	VAddr   string `json:"vaddr"`
	Offset  uint64 `json:"offset"`
	Value   string `json:"value"`
}

func scanPrintableASCII(section string, baseAddr, fileOff uint64, data []byte, re *regexp.Regexp, maxTotal int, out *[]binaryStringRow) {
	i := 0
	for i < len(data) && len(*out) < maxTotal {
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
				*out = append(*out, binaryStringRow{
					Section: section,
					VAddr:   fmt.Sprintf("0x%x", baseAddr+uint64(i)),
					Offset:  fileOff + uint64(i),
					Value:   val,
				})
			}
		}
		i = j + 1
	}
}

func openArchivedBytes(files map[string]*zip.File, read func(*zip.File) ([]byte, error), relPath string) ([]byte, error) {
	f, ok := files[relPath]
	if !ok {
		return nil, queryError("path_not_in_snapshot")
	}
	raw, err := read(f)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > elfInspectMaxBytes {
		return nil, queryError("file_size")
	}
	return raw, nil
}

// evalPEInspect parses Windows PE32/PE32+ headers, DLL characteristics mitigations,
// .NET CLR header presence, Authenticode directory presence, sections (including RWX),
// and imported symbols purely from bytes in memory. Never executes target binaries.
func evalPEInspect(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs) (map[string]any, error) {
	raw, err := openArchivedBytes(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	pf, err := pe.NewFile(bytes.NewReader(raw))
	if err != nil {
		return nil, queryError("not_pe")
	}
	defer pf.Close()

	peFormat := "unknown"
	var entryPoint uint64
	var subsystem uint16
	var dllChars uint16
	managedCLR := false
	authenticodePresent := false

	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		peFormat = "PE32"
		entryPoint = uint64(oh.AddressOfEntryPoint)
		subsystem = oh.Subsystem
		dllChars = oh.DllCharacteristics
		managedCLR = oh.NumberOfRvaAndSizes > 14 && oh.DataDirectory[14].VirtualAddress != 0
		authenticodePresent = oh.NumberOfRvaAndSizes > 4 && oh.DataDirectory[4].Size != 0
	case *pe.OptionalHeader64:
		peFormat = "PE32+"
		entryPoint = uint64(oh.AddressOfEntryPoint)
		subsystem = oh.Subsystem
		dllChars = oh.DllCharacteristics
		managedCLR = oh.NumberOfRvaAndSizes > 14 && oh.DataDirectory[14].VirtualAddress != 0
		authenticodePresent = oh.NumberOfRvaAndSizes > 4 && oh.DataDirectory[4].Size != 0
	}

	secs := make([]map[string]any, 0, len(pf.Sections))
	var rwxSections []string
	for _, s := range pf.Sections {
		if len(secs) >= 40 {
			break
		}
		rwx := (s.Characteristics&peSecMemWrite) != 0 && (s.Characteristics&peSecMemExecute) != 0
		if rwx {
			rwxSections = append(rwxSections, s.Name)
		}
		secs = append(secs, map[string]any{
			"name": s.Name, "vaddr": fmt.Sprintf("0x%x", s.VirtualAddress),
			"vsize": s.VirtualSize, "raw_offset": s.Offset, "raw_size": s.Size, "rwx": rwx,
		})
	}

	libs, _ := pf.ImportedLibraries()
	if libs == nil {
		libs = []string{}
	}
	impSyms, _ := pf.ImportedSymbols()
	var sinks, guards []string
	seenSink, seenGuard := map[string]bool{}, map[string]bool{}
	for _, entry := range impSyms {
		symName := entry
		if idx := strings.IndexByte(entry, ':'); idx > 0 {
			symName = entry[:idx]
		}
		low := strings.ToLower(strings.TrimSpace(symName))
		if _, ok := dangerousPESinks[low]; ok && !seenSink[entry] {
			seenSink[entry] = true
			sinks = append(sinks, entry)
		}
		if _, ok := hardenedPEControls[low]; ok && !seenGuard[entry] {
			seenGuard[entry] = true
			guards = append(guards, entry)
		}
	}
	sort.Strings(sinks)
	sort.Strings(guards)

	return map[string]any{
		"operation":                  "pe_inspect",
		"path":                       q.Path,
		"sha256":                     workflow.SHA256(string(raw)),
		"bytes":                      len(raw),
		"pe_format":                  peFormat,
		"machine":                    peMachineName(pf.Machine),
		"subsystem":                  peSubsystemName(subsystem),
		"entry_rva":                  fmt.Sprintf("0x%x", entryPoint),
		"aslr":                       (dllChars & peDllCharDynamicBase) != 0,
		"high_entropy_va":            (dllChars & peDllCharHighEntropyVA) != 0,
		"dep_nx":                     (dllChars & peDllCharNXCompat) != 0,
		"cfg":                        (dllChars & peDllCharGuardCF) != 0,
		"no_seh":                     (dllChars & peDllCharNoSEH) != 0,
		"force_integrity":            (dllChars & peDllCharForceInteg) != 0,
		"managed_clr":                managedCLR,
		"authenticode_table_present": authenticodePresent,
		"rwx_sections":               rwxSections,
		"imported_libraries":         libs,
		"import_count":               len(impSyms),
		"dangerous_imports":          sinks,
		"hardened_imports":           guards,
		"sections":                   secs,
		"limitations": []string{
			"authenticode_table_present checks directory metadata only and does not validate certificate trust chain",
			"dynamic GetProcAddress resolution, packed/obfuscated payloads, and runtime exploitability require separate evidence",
		},
	}, nil
}

func evalPEStrings(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs, inBatch bool, batchCount int) (map[string]any, error) {
	raw, err := openArchivedBytes(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	pf, err := pe.NewFile(bytes.NewReader(raw))
	if err != nil {
		return nil, queryError("not_pe")
	}
	defer pf.Close()

	var re *regexp.Regexp
	if q.Query != "" {
		re, err = regexp.Compile("(?i)" + q.Query)
		if err != nil {
			return nil, queryError("regex")
		}
	}
	var all []binaryStringRow
	for _, sec := range pf.Sections {
		low := strings.ToLower(strings.TrimSpace(sec.Name))
		if low != ".rdata" && low != ".data" && low != ".rodata" && low != ".rsrc" {
			continue
		}
		if sec.Size == 0 || sec.Size > 2<<20 {
			continue
		}
		data, dErr := sec.Data()
		if dErr != nil {
			continue
		}
		scanPrintableASCII(sec.Name, uint64(sec.VirtualAddress), uint64(sec.Offset), data, re, 600, &all)
	}
	limit := elfStringsPageLimit
	if inBatch && batchCount > 1 {
		limit = max(15, limit/batchCount)
	}
	start := min(q.Offset, len(all))
	end := min(start+limit, len(all))
	res := map[string]any{
		"operation": "pe_strings", "path": q.Path, "sha256": workflow.SHA256(string(raw)),
		"total": len(all), "offset": start, "entries": all[start:end],
	}
	if end < len(all) {
		res["next_offset"] = end
	}
	return res, nil
}

func openArchivedMachO(raw []byte, archHint string) (*macho.File, []string, func(), error) {
	if mf, err := macho.NewFile(bytes.NewReader(raw)); err == nil {
		return mf, nil, func() { _ = mf.Close() }, nil
	}
	ff, err := macho.NewFatFile(bytes.NewReader(raw))
	if err != nil || len(ff.Arches) == 0 {
		return nil, nil, nil, queryError("not_macho")
	}
	arches := make([]string, 0, len(ff.Arches))
	chosen := ff.Arches[0].File
	hint := strings.ToLower(strings.TrimSpace(archHint))
	for _, a := range ff.Arches {
		name := a.Cpu.String()
		arches = append(arches, name)
		if hint != "" && strings.Contains(strings.ToLower(name), hint) {
			chosen = a.File
		}
	}
	return chosen, arches, func() { _ = ff.Close() }, nil
}

// evalMachOInspect parses macOS Mach-O (single-arch or Universal Fat) headers,
// mitigations (PIE, NX stack/heap, LC_CODE_SIGNATURE, canary), dylibs, sections,
// and symbol sinks purely from bytes in memory.
func evalMachOInspect(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs) (map[string]any, error) {
	raw, err := openArchivedBytes(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	mf, fatArches, closeFn, err := openArchivedMachO(raw, q.Query)
	if err != nil {
		return nil, err
	}
	defer closeFn()

	codeSigPresent := false
	for _, l := range mf.Loads {
		b := l.Raw()
		if len(b) >= 4 {
			var cmd uint32
			if mf.ByteOrder == binary.BigEndian {
				cmd = binary.BigEndian.Uint32(b[:4])
			} else {
				cmd = binary.LittleEndian.Uint32(b[:4])
			}
			if macho.LoadCmd(cmd) == machoLoadCmdCodeSignature {
				codeSigPresent = true
				break
			}
		}
	}

	dylibs, _ := mf.ImportedLibraries()
	if dylibs == nil {
		dylibs = []string{}
	}
	canary := "not_observed"
	var sinks, guards []string
	seenSink, seenGuard := map[string]bool{}, map[string]bool{}
	stripped := mf.Symtab == nil || len(mf.Symtab.Syms) == 0
	if mf.Symtab != nil {
		for _, s := range mf.Symtab.Syms {
			norm := strings.TrimPrefix(s.Name, "_")
			if norm == "__stack_chk_fail" || s.Name == "___stack_chk_fail" {
				canary = "import_observed"
			}
			if _, ok := dangerousELFSinks[norm]; ok && !seenSink[norm] {
				seenSink[norm] = true
				sinks = append(sinks, norm)
			}
			if _, ok := hardenedELFControls[norm]; ok && !seenGuard[norm] {
				seenGuard[norm] = true
				guards = append(guards, norm)
			}
		}
	}
	sort.Strings(sinks)
	sort.Strings(guards)

	secs := make([]map[string]any, 0, len(mf.Sections))
	for _, s := range mf.Sections {
		if len(secs) >= 40 {
			break
		}
		secs = append(secs, map[string]any{
			"segment": s.Seg, "name": s.Name,
			"addr": fmt.Sprintf("0x%x", s.Addr), "offset": s.Offset, "size": s.Size,
		})
	}

	return map[string]any{
		"operation":              "macho_inspect",
		"path":                   q.Path,
		"sha256":                 workflow.SHA256(string(raw)),
		"bytes":                  len(raw),
		"cpu":                    mf.Cpu.String(),
		"file_type":              mf.Type.String(),
		"universal_arches":       fatArches,
		"pie":                    (mf.Flags & machoFlagPIE) != 0,
		"nx_stack":               (mf.Flags & machoFlagAllowStackExec) == 0,
		"nx_heap":                (mf.Flags & machoFlagNoHeapExec) != 0,
		"code_signature_present": codeSigPresent,
		"canary":                 canary,
		"stripped":               stripped,
		"dylibs":                 dylibs,
		"dangerous_imports":      sinks,
		"hardened_imports":       guards,
		"sections":               secs,
		"limitations": []string{
			"code_signature_present detects LC_CODE_SIGNATURE load command only and does not validate Apple trust or entitlements",
			"runtime dyld resolution, Hardened Runtime entitlements, and exploitability require separate macOS evidence",
		},
	}, nil
}

func evalMachOStrings(files map[string]*zip.File, read func(*zip.File) ([]byte, error), q materialQueryArgs, inBatch bool, batchCount int) (map[string]any, error) {
	raw, err := openArchivedBytes(files, read, q.Path)
	if err != nil {
		return nil, err
	}
	mf, _, closeFn, err := openArchivedMachO(raw, "")
	if err != nil {
		return nil, err
	}
	defer closeFn()

	var re *regexp.Regexp
	if q.Query != "" {
		re, err = regexp.Compile("(?i)" + q.Query)
		if err != nil {
			return nil, queryError("regex")
		}
	}
	var all []binaryStringRow
	for _, sec := range mf.Sections {
		if sec.Name != "__cstring" && sec.Name != "__const" && sec.Name != "__data" && sec.Name != "__oslogstring" {
			continue
		}
		if sec.Size == 0 || sec.Size > 2<<20 {
			continue
		}
		data, dErr := sec.Data()
		if dErr != nil {
			continue
		}
		scanPrintableASCII(sec.Seg+","+sec.Name, sec.Addr, uint64(sec.Offset), data, re, 600, &all)
	}
	limit := elfStringsPageLimit
	if inBatch && batchCount > 1 {
		limit = max(15, limit/batchCount)
	}
	start := min(q.Offset, len(all))
	end := min(start+limit, len(all))
	res := map[string]any{
		"operation": "macho_strings", "path": q.Path, "sha256": workflow.SHA256(string(raw)),
		"total": len(all), "offset": start, "entries": all[start:end],
	}
	if end < len(all) {
		res["next_offset"] = end
	}
	return res, nil
}

func peMachineName(m uint16) string {
	switch m {
	case pe.IMAGE_FILE_MACHINE_AMD64:
		return "x86_64"
	case pe.IMAGE_FILE_MACHINE_I386:
		return "i386"
	case pe.IMAGE_FILE_MACHINE_ARM64:
		return "arm64"
	case pe.IMAGE_FILE_MACHINE_ARMNT:
		return "arm"
	default:
		return fmt.Sprintf("0x%x", m)
	}
}

func peSubsystemName(sub uint16) string {
	switch sub {
	case pe.IMAGE_SUBSYSTEM_NATIVE:
		return "native"
	case pe.IMAGE_SUBSYSTEM_WINDOWS_GUI:
		return "windows_gui"
	case pe.IMAGE_SUBSYSTEM_WINDOWS_CUI:
		return "windows_cui"
	default:
		return fmt.Sprintf("subsystem_%d", sub)
	}
}
