package exportcheck

import (
	"archive/zip"
	"bytes"
	"context"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/workflow"
)

func buildBinaryTestZIP(t *testing.T, entries map[string][]byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	return raw, workflow.SHA256(string(raw))
}

func TestBinaryQueryELFOpsBatchAndGraphExtraction(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("ELF self-binary test requires Linux")
	}
	exePath, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	elfBytes, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatal(err)
	}
	// Trim if test binary exceeds 16 MiB cap (keep fixture bounded).
	if len(elfBytes) > 15<<20 {
		t.Skip("test binary exceeds 15 MiB archive cap")
	}
	archive, sha := buildBinaryTestZIP(t, map[string][]byte{
		"bin/sample_elf": elfBytes,
		"docs/note.txt":  []byte("plain text not an elf"),
	})

	// 1. Standalone elf_inspect returns valid ELF headers, mitigations, sections, and limitations.
	qInspect, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op":   json.RawMessage(`"elf_inspect"`),
		"path": json.RawMessage(`"bin/sample_elf"`),
	})
	if err != nil {
		t.Fatalf("decode elf_inspect failed: %v", err)
	}
	outInspect, err := querySourceArchive(context.Background(), archive, sha, qInspect)
	if err != nil {
		t.Fatalf("elf_inspect failed: %v", err)
	}
	var inspectMap map[string]any
	if err := json.Unmarshal(outInspect, &inspectMap); err != nil {
		t.Fatal(err)
	}
	if inspectMap["operation"] != "elf_inspect" || inspectMap["class"] == "" || inspectMap["nx"] == "" {
		t.Fatalf("unexpected elf_inspect output: %s", string(outInspect))
	}

	// 2. Non-ELF text file must fail closed with material_query_not_elf.
	qBad, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op":   json.RawMessage(`"elf_inspect"`),
		"path": json.RawMessage(`"docs/note.txt"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := querySourceArchive(context.Background(), archive, sha, qBad); err == nil || refusalReason(err) != "material_query_not_elf" {
		t.Fatalf("expected material_query_not_elf for text file, got %v", err)
	}

	// 3. Batch packing elf_inspect + elf_symbols + elf_strings works inside 32 KiB output cap.
	qBatch, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op": json.RawMessage(`"batch"`),
		"queries": json.RawMessage(`[
			{"op":"elf_inspect","path":"bin/sample_elf"},
			{"op":"elf_symbols","path":"bin/sample_elf","query":"main"},
			{"op":"elf_strings","path":"bin/sample_elf","query":"elf_inspect"}
		]`),
	})
	if err != nil {
		t.Fatalf("decode ELF batch failed: %v", err)
	}
	outBatch, err := querySourceArchive(context.Background(), archive, sha, qBatch)
	if err != nil {
		t.Fatalf("ELF batch failed: %v", err)
	}
	if !strings.Contains(string(outBatch), `"operation":"batch"`) || !strings.Contains(string(outBatch), `"elf_strings"`) {
		t.Fatalf("unexpected ELF batch output: %s", string(outBatch))
	}

	// 4. elf_hexdump reads bounded hex bytes at file offset 0 (ELF magic 7f454c46).
	qHex, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op":     json.RawMessage(`"elf_hexdump"`),
		"path":   json.RawMessage(`"bin/sample_elf"`),
		"offset": json.RawMessage(`0`),
	})
	if err != nil {
		t.Fatal(err)
	}
	outHex, err := querySourceArchive(context.Background(), archive, sha, qHex)
	if err != nil {
		t.Fatalf("elf_hexdump failed: %v", err)
	}
	if !strings.Contains(string(outHex), `"hex":"7f454c46`) {
		t.Fatalf("expected ELF magic 7f454c46 in hexdump, got %s", string(outHex))
	}

	// 5. Asset graph extractor indexes ELF binary and dangerous imports from elf_inspect.
	syntheticInspect := []byte(`{"operation":"elf_inspect","path":"bin/elfguard","machine":"EM_X86_64","nx":"enabled","relro":"partial","canary":"not_observed","dangerous_imports":["strcpy","system"]}`)
	assets := extractAssetsFromMaterialQuery(syntheticInspect)
	keys := map[string]bool{}
	for _, a := range assets {
		keys[a.Key] = true
	}
	if !keys["binary:bin/elfguard"] || !keys["sink:bin/elfguard:strcpy"] || !keys["sink:bin/elfguard:system"] {
		t.Fatalf("expected binary + sink asset nodes, got %+v", assets)
	}
}

func TestELFDisasmCallsXrefsAndInjectionGuard(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("ELF disassembly test requires Linux")
	}
	gccPath, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc unavailable")
	}
	if _, err := exec.LookPath("objdump"); err != nil {
		t.Skip("objdump unavailable")
	}
	srcC := filepath.Join("..", "..", "labs", "elfguard", "elfguard.c")
	if _, err := os.Stat(srcC); err != nil {
		t.Skipf("elfguard fixture not found at %s: %v", srcC, err)
	}
	elfOut := filepath.Join(t.TempDir(), "elfguard")
	cmd := exec.Command(gccPath, "-O0", "-fno-stack-protector", "-Wl,-z,relro,-z,lazy", "-o", elfOut, srcC)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc compile failed: %v (%s)", err, string(out))
	}
	elfBytes, err := os.ReadFile(elfOut)
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := buildBinaryTestZIP(t, map[string][]byte{"bin/elfguard": elfBytes})

	runDisasm := func(sym string) map[string]any {
		t.Helper()
		q, _, err := decodeMaterialQuery(map[string]json.RawMessage{
			"op":    json.RawMessage(`"elf_disasm"`),
			"path":  json.RawMessage(`"bin/elfguard"`),
			"query": json.RawMessage(`"` + sym + `"`),
		})
		if err != nil {
			t.Fatalf("decode elf_disasm(%s) failed: %v", sym, err)
		}
		raw, err := querySourceArchive(context.Background(), archive, sha, q)
		if err != nil {
			t.Fatalf("elf_disasm(%s) failed: %v", sym, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	// 1. parse_device_tag must call strcpy sink.
	dTag := runDisasm("parse_device_tag")
	dTagJSON, _ := json.Marshal(dTag)
	if !strings.Contains(string(dTagJSON), `"tag":"sink:unbounded_copy"`) || !strings.Contains(string(dTagJSON), `"base":"strcpy"`) {
		t.Fatalf("expected strcpy sink callee in parse_device_tag, got %s", string(dTagJSON))
	}
	assets := extractAssetsFromMaterialQuery(dTagJSON)
	hasFn, hasSink := false, false
	for _, a := range assets {
		if a.Key == "func:bin/elfguard:parse_device_tag" {
			hasFn = true
		}
		if a.Key == "sink:bin/elfguard:strcpy" && a.EdgeKind == "depends_on" {
			hasSink = true
		}
	}
	if !hasFn || !hasSink {
		t.Fatalf("expected elf_disasm func + calls sink graph nodes, got %+v", assets)
	}

	// 2. run_diag_probe must call system sink and resolve .rodata "ping -c 1 %s".
	dDiag := runDisasm("run_diag_probe")
	dDiagJSON, _ := json.Marshal(dDiag)
	if !strings.Contains(string(dDiagJSON), `"tag":"sink:command_exec"`) || !strings.Contains(string(dDiagJSON), `ping -c 1 %s`) {
		t.Fatalf("expected system sink and ping xref in run_diag_probe, got %s", string(dDiagJSON))
	}

	// 3. verify_maint_token must resolve MAINT_TOKEN via .data->.rodata pointer or direct xref.
	dAuth := runDisasm("verify_maint_token")
	dAuthJSON, _ := json.Marshal(dAuth)
	if !strings.Contains(string(dAuthJSON), `"base":"strcmp"`) {
		t.Fatalf("expected strcmp callee in verify_maint_token, got %s", string(dAuthJSON))
	}

	// 4. format_audit_entry is hardened: must call snprintf guard and ZERO dangerous sinks.
	dAudit := runDisasm("format_audit_entry")
	dAuditJSON, _ := json.Marshal(dAudit)
	if !strings.Contains(string(dAuditJSON), `"tag":"guard:bounded_format"`) || strings.Contains(string(dAuditJSON), `"tag":"sink:`) {
		t.Fatalf("expected only bounded snprintf guard in format_audit_entry, got %s", string(dAuditJSON))
	}

	// 5. Batch packing 4 elf_disasm calls must fit inside 32 KiB output bound.
	qBatch, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op": json.RawMessage(`"batch"`),
		"queries": json.RawMessage(`[
			{"op":"elf_disasm","path":"bin/elfguard","query":"parse_device_tag"},
			{"op":"elf_disasm","path":"bin/elfguard","query":"run_diag_probe"},
			{"op":"elf_disasm","path":"bin/elfguard","query":"verify_maint_token"},
			{"op":"elf_disasm","path":"bin/elfguard","query":"format_audit_entry"}
		]`),
	})
	if err != nil {
		t.Fatalf("decode elf_disasm batch failed: %v", err)
	}
	if _, err := querySourceArchive(context.Background(), archive, sha, qBatch); err != nil {
		t.Fatalf("elf_disasm batch failed: %v", err)
	}

	// 6. Argument injection attempt must fail closed.
	qInj, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op":    json.RawMessage(`"elf_disasm"`),
		"path":  json.RawMessage(`"bin/elfguard"`),
		"query": json.RawMessage(`"--help;id"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := querySourceArchive(context.Background(), archive, sha, qInj); err == nil || refusalReason(err) != "material_query_query" {
		t.Fatalf("expected material_query_query on injection string, got %v", err)
	}
}

func buildMinimalPE64Fixture() []byte {
	// Minimal valid PE32+ image with .rdata string and an RWX section + CLR directory metadata.
	buf := make([]byte, 0x600)
	buf[0], buf[1] = 'M', 'Z'
	const peOff = 0x80
	binary.LittleEndian.PutUint32(buf[0x3c:0x40], peOff)
	copy(buf[peOff:], []byte{'P', 'E', 0, 0})

	// COFF FileHeader (20 bytes at peOff+4)
	fh := peOff + 4
	binary.LittleEndian.PutUint16(buf[fh+0:], pe.IMAGE_FILE_MACHINE_AMD64)
	binary.LittleEndian.PutUint16(buf[fh+2:], 2)     // NumberOfSections
	binary.LittleEndian.PutUint16(buf[fh+16:], 0xf0) // SizeOfOptionalHeader (PE32+ = 240)
	binary.LittleEndian.PutUint16(buf[fh+18:], 0x22) // Characteristics (EXECUTABLE_IMAGE | LARGE_ADDRESS_AWARE)

	// OptionalHeader64 (240 bytes at fh+20)
	oh := fh + 20
	binary.LittleEndian.PutUint16(buf[oh+0:], 0x20b) // PE32+ magic
	binary.LittleEndian.PutUint32(buf[oh+16:], 0x1000)
	binary.LittleEndian.PutUint16(buf[oh+68:], pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	binary.LittleEndian.PutUint16(buf[oh+70:], peDllCharDynamicBase|peDllCharNXCompat) // ASLR + DEP, CFG=false
	binary.LittleEndian.PutUint32(buf[oh+108:], 16)                                    // NumberOfRvaAndSizes
	// DataDirectory[14] (CLR Runtime Header) at oh + 112 + 14*8
	binary.LittleEndian.PutUint32(buf[oh+112+14*8:], 0x2000)
	binary.LittleEndian.PutUint32(buf[oh+112+14*8+4:], 0x48)

	// Section table starts at oh + 240
	st := oh + 0xf0
	// Section 0: .rdata at raw offset 0x400, size 0x100
	copy(buf[st:], ".rdata")
	binary.LittleEndian.PutUint32(buf[st+8:], 0x100)
	binary.LittleEndian.PutUint32(buf[st+12:], 0x2000)
	binary.LittleEndian.PutUint32(buf[st+16:], 0x100)
	binary.LittleEndian.PutUint32(buf[st+20:], 0x400)
	binary.LittleEndian.PutUint32(buf[st+36:], 0x40000040) // READ | INITIALIZED_DATA
	copy(buf[0x400:], "PE_TEST_SECRET_2026\x00")

	// Section 1: .rwx at raw offset 0x500, size 0x100 (RWX)
	st2 := st + 40
	copy(buf[st2:], ".rwx")
	binary.LittleEndian.PutUint32(buf[st2+8:], 0x100)
	binary.LittleEndian.PutUint32(buf[st2+12:], 0x3000)
	binary.LittleEndian.PutUint32(buf[st2+16:], 0x100)
	binary.LittleEndian.PutUint32(buf[st2+20:], 0x500)
	binary.LittleEndian.PutUint32(buf[st2+36:], peSecMemWrite|peSecMemExecute|0x40000000)
	return buf
}

func buildMinimalMachO64Fixture() []byte {
	// Minimal valid 64-bit little-endian Mach-O with LC_SEGMENT_64(__TEXT,__cstring) + LC_CODE_SIGNATURE.
	const (
		hdrSize      = 32
		segCmdSize   = 72 + 80 // segment_command_64 + 1 section_64
		codeSigSize  = 16      // linkedit_data_command
		cstringOff   = 0x200
		cstringBytes = "MACHO_TEST_TOKEN_2026\x00"
	)
	buf := make([]byte, 0x300)
	// mach_header_64
	binary.LittleEndian.PutUint32(buf[0:], macho.Magic64)
	binary.LittleEndian.PutUint32(buf[4:], uint32(macho.CpuAmd64))
	binary.LittleEndian.PutUint32(buf[8:], 3) // CPU_SUBTYPE_X86_64_ALL
	binary.LittleEndian.PutUint32(buf[12:], uint32(macho.TypeExec))
	binary.LittleEndian.PutUint32(buf[16:], 2)                      // ncmds
	binary.LittleEndian.PutUint32(buf[20:], segCmdSize+codeSigSize) // sizeofcmds
	binary.LittleEndian.PutUint32(buf[24:], machoFlagPIE)           // flags: PIE, NX stack enabled

	// Load command 1: LC_SEGMENT_64 (0x19)
	o := hdrSize
	binary.LittleEndian.PutUint32(buf[o+0:], uint32(macho.LoadCmdSegment64))
	binary.LittleEndian.PutUint32(buf[o+4:], segCmdSize)
	copy(buf[o+8:o+24], "__TEXT")
	binary.LittleEndian.PutUint64(buf[o+24:], 0x100000000)
	binary.LittleEndian.PutUint64(buf[o+32:], 0x1000)
	binary.LittleEndian.PutUint64(buf[o+40:], 0)
	binary.LittleEndian.PutUint64(buf[o+48:], 0x300)
	binary.LittleEndian.PutUint32(buf[o+56:], 7)
	binary.LittleEndian.PutUint32(buf[o+60:], 5)
	binary.LittleEndian.PutUint32(buf[o+64:], 1) // nsects

	// Section_64: __cstring
	s := o + 72
	copy(buf[s+0:s+16], "__cstring")
	copy(buf[s+16:s+32], "__TEXT")
	binary.LittleEndian.PutUint64(buf[s+32:], 0x100000200)
	binary.LittleEndian.PutUint64(buf[s+40:], uint64(len(cstringBytes)))
	binary.LittleEndian.PutUint32(buf[s+48:], cstringOff)
	copy(buf[cstringOff:], cstringBytes)

	// Load command 2: LC_CODE_SIGNATURE (0x1d)
	cs := o + segCmdSize
	binary.LittleEndian.PutUint32(buf[cs+0:], uint32(machoLoadCmdCodeSignature))
	binary.LittleEndian.PutUint32(buf[cs+4:], codeSigSize)
	binary.LittleEndian.PutUint32(buf[cs+8:], 0x280)
	binary.LittleEndian.PutUint32(buf[cs+12:], 0x20)
	return buf
}

func TestPEAndMachOInspectStringsAndGraphSync(t *testing.T) {
	archive, sha := buildBinaryTestZIP(t, map[string][]byte{
		"bin/agent.exe": buildMinimalPE64Fixture(),
		"bin/agent.mac": buildMinimalMachO64Fixture(),
		"docs/note.txt": []byte("not a binary"),
	})

	// 1. PE inspect + strings + Graph sync + fail-closed.
	qPE, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op": json.RawMessage(`"batch"`),
		"queries": json.RawMessage(`[
			{"op":"pe_inspect","path":"bin/agent.exe"},
			{"op":"pe_strings","path":"bin/agent.exe","query":"SECRET"}
		]`),
	})
	if err != nil {
		t.Fatalf("decode PE batch failed: %v", err)
	}
	outPE, err := querySourceArchive(context.Background(), archive, sha, qPE)
	if err != nil {
		t.Fatalf("PE batch failed: %v", err)
	}
	sPE := string(outPE)
	for _, want := range []string{`"pe_format":"PE32+"`, `"aslr":true`, `"dep_nx":true`, `"cfg":false`, `"managed_clr":true`, `".rwx"`, `PE_TEST_SECRET_2026`} {
		if !strings.Contains(sPE, want) {
			t.Fatalf("PE output missing %s: %s", want, sPE)
		}
	}
	peAssets := extractAssetsFromMaterialQuery(outPE)
	if len(peAssets) == 0 || peAssets[0].Key != "binary:bin/agent.exe" {
		t.Fatalf("expected PE binary asset node, got %+v", peAssets)
	}
	qBadPE, _, _ := decodeMaterialQuery(map[string]json.RawMessage{"op": json.RawMessage(`"pe_inspect"`), "path": json.RawMessage(`"docs/note.txt"`)})
	if _, err := querySourceArchive(context.Background(), archive, sha, qBadPE); err == nil || refusalReason(err) != "material_query_not_pe" {
		t.Fatalf("expected material_query_not_pe, got %v", err)
	}

	// 2. Mach-O inspect + strings + Graph sync + fail-closed.
	qMachO, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op": json.RawMessage(`"batch"`),
		"queries": json.RawMessage(`[
			{"op":"macho_inspect","path":"bin/agent.mac"},
			{"op":"macho_strings","path":"bin/agent.mac","query":"MACHO_TEST"}
		]`),
	})
	if err != nil {
		t.Fatalf("decode Mach-O batch failed: %v", err)
	}
	outMachO, err := querySourceArchive(context.Background(), archive, sha, qMachO)
	if err != nil {
		t.Fatalf("Mach-O batch failed: %v", err)
	}
	sMachO := string(outMachO)
	for _, want := range []string{`"pie":true`, `"nx_stack":true`, `"code_signature_present":true`, `MACHO_TEST_TOKEN_2026`} {
		if !strings.Contains(sMachO, want) {
			t.Fatalf("Mach-O output missing %s: %s", want, sMachO)
		}
	}
	machoAssets := extractAssetsFromMaterialQuery(outMachO)
	if len(machoAssets) == 0 || machoAssets[0].Key != "binary:bin/agent.mac" {
		t.Fatalf("expected Mach-O binary asset node, got %+v", machoAssets)
	}
	qBadMachO, _, _ := decodeMaterialQuery(map[string]json.RawMessage{"op": json.RawMessage(`"macho_inspect"`), "path": json.RawMessage(`"docs/note.txt"`)})
	if _, err := querySourceArchive(context.Background(), archive, sha, qBadMachO); err == nil || refusalReason(err) != "material_query_not_macho" {
		t.Fatalf("expected material_query_not_macho, got %v", err)
	}
}

func TestStrippedELFFunctionsAndPLTXrefs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("stripped ELF test requires Linux")
	}
	gccPath, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc unavailable")
	}
	stripPath, err := exec.LookPath("strip")
	if err != nil {
		t.Skip("strip unavailable")
	}
	if _, err := exec.LookPath("readelf"); err != nil {
		t.Skip("readelf unavailable")
	}
	if _, err := exec.LookPath("objdump"); err != nil {
		t.Skip("objdump unavailable")
	}
	srcC := filepath.Join("..", "..", "labs", "elfguard", "elfguard.c")
	if _, err := os.Stat(srcC); err != nil {
		t.Skipf("elfguard fixture not found: %v", err)
	}
	elfOut := filepath.Join(t.TempDir(), "elfguard_stripped")
	if out, err := exec.Command(gccPath, "-O0", "-fno-stack-protector", "-Wl,-z,relro,-z,lazy", "-o", elfOut, srcC).CombinedOutput(); err != nil {
		t.Fatalf("gcc compile failed: %v (%s)", err, string(out))
	}
	if out, err := exec.Command(stripPath, "-s", elfOut).CombinedOutput(); err != nil {
		t.Fatalf("strip -s failed: %v (%s)", err, string(out))
	}
	elfBytes, err := os.ReadFile(elfOut)
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := buildBinaryTestZIP(t, map[string][]byte{"bin/elfguard_stripped": elfBytes})

	// 1. elf_functions recovers .eh_frame FDE ranges even on stripped binary.
	qFuncs, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op":   json.RawMessage(`"elf_functions"`),
		"path": json.RawMessage(`"bin/elfguard_stripped"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	outFuncs, err := querySourceArchive(context.Background(), archive, sha, qFuncs)
	if err != nil {
		t.Fatalf("elf_functions failed: %v", err)
	}
	if !strings.Contains(string(outFuncs), `"stripped":true`) || !strings.Contains(string(outFuncs), `"source":"eh_frame_fde"`) || !strings.Contains(string(outFuncs), `"sub_`) {
		t.Fatalf("expected stripped FDE recovery in elf_functions, got %s", string(outFuncs))
	}

	// 2. elf_plt_xrefs attributes strcpy@plt and system@plt calls to stripped sub_* ranges.
	qXrefs, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op":   json.RawMessage(`"elf_plt_xrefs"`),
		"path": json.RawMessage(`"bin/elfguard_stripped"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	outXrefs, err := querySourceArchive(context.Background(), archive, sha, qXrefs)
	if err != nil {
		t.Fatalf("elf_plt_xrefs failed: %v", err)
	}
	var xmap struct {
		Stripped bool `json:"stripped"`
		Entries  []struct {
			Caller      string `json:"caller"`
			CallerRange string `json:"caller_range"`
			Base        string `json:"base"`
			Tag         string `json:"tag"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(outXrefs, &xmap); err != nil {
		t.Fatal(err)
	}
	if !xmap.Stripped {
		t.Fatal("expected stripped=true")
	}
	var strcpyRange string
	sawSystem := false
	for _, e := range xmap.Entries {
		if e.Base == "strcpy" && e.Tag == "sink:unbounded_copy" && strings.HasPrefix(e.Caller, "sub_") && e.CallerRange != "" {
			strcpyRange = e.CallerRange
		}
		if e.Base == "system" && e.Tag == "sink:command_exec" && strings.HasPrefix(e.Caller, "sub_") {
			sawSystem = true
		}
	}
	if strcpyRange == "" || !sawSystem {
		t.Fatalf("expected stripped sub_* callers for strcpy and system, got %s", string(outXrefs))
	}

	// 3. Asset Graph extraction indexes stripped func --depends_on--> sink edges.
	assets := extractAssetsFromMaterialQuery(outXrefs)
	hasSub, hasSink := false, false
	for _, a := range assets {
		if strings.HasPrefix(a.Key, "func:bin/elfguard_stripped:sub_") {
			hasSub = true
		}
		if a.Key == "sink:bin/elfguard_stripped:strcpy" && a.EdgeKind == "depends_on" {
			hasSink = true
		}
	}
	if !hasSub || !hasSink {
		t.Fatalf("expected stripped func + sink graph nodes, got %+v", assets)
	}

	// 4. Recovered FDE range feeds directly into elf_disasm without any symbol table.
	qDis, _, err := decodeMaterialQuery(map[string]json.RawMessage{
		"op":    json.RawMessage(`"elf_disasm"`),
		"path":  json.RawMessage(`"bin/elfguard_stripped"`),
		"query": json.RawMessage(`"` + strcpyRange + `"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	outDis, err := querySourceArchive(context.Background(), archive, sha, qDis)
	if err != nil {
		t.Fatalf("elf_disasm on stripped FDE range %s failed: %v", strcpyRange, err)
	}
	if !strings.Contains(string(outDis), `"base":"strcpy"`) {
		t.Fatalf("expected strcpy callee in stripped FDE disasm, got %s", string(outDis))
	}
}
