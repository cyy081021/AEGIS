package exportcheck

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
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
