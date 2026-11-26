package contextmanager

import (
	"bytes"
	"testing"
)

func TestFuseRankedFindsFormatErratumThroughFixedRelation(t *testing.T) {
	main := source{ref: SourceRef{Kind: "asset", ID: 17, Version: 2}, label: "release@2"}
	errata := source{ref: SourceRef{Kind: "asset", ID: 23, Version: 1}, label: "erratum@1"}
	fused := FuseRanked([]source{main}, []source{errata})
	if len(fused) != 2 || fused[0].ref.ID != 17 || fused[1].ref.ID != 23 {
		t.Fatalf("format query did not retain stable main/erratum candidates: %#v", fused)
	}
	if fused[0].hit != "full_text" || fused[1].hit != "relationship" {
		t.Fatalf("unexpected candidate provenance: %#v", fused)
	}
}

func TestFormatErratumRequiredPairGetsExcerptBeforeOptionalHit(t *testing.T) {
	texts := []string{"Format applies to release version 2. " + string(bytes.Repeat([]byte("m"), 400)), "Erratum corrects the format example. " + string(bytes.Repeat([]byte("e"), 400)), "Optional search result."}
	flags := []bool{true, true, false}
	excerpts, ok := minimumExcerpts(texts, flags, 256, 128)
	if !ok {
		t.Fatal("required format and erratum pair did not fit reserved excerpt budget")
	}
	if len([]rune(excerpts[0])) != 128 || len([]rune(excerpts[1])) != 128 || excerpts[2] != "" {
		t.Fatalf("required pair reservation was not isolated: lengths %d,%d optional=%q", len([]rune(excerpts[0])), len([]rune(excerpts[1])), excerpts[2])
	}
	if _, ok = minimumExcerpts(texts, flags, 255, 128); ok {
		t.Fatal("accepted budget one token below two required excerpts")
	}
}

func TestCodepointPrefixKeepsUTF8AndExactBoundary(t *testing.T) {
	input := "a中🙂b"
	for n, want := range map[int]string{0: "", 1: "a", 2: "a中", 3: "a中🙂", 4: input, 5: input} {
		got := codepointPrefix(input, n)
		if got != want {
			t.Fatalf("prefix(%d)=%q, want %q", n, got, want)
		}
	}
}

func TestCappedBufferConsumesWholeVerifiedStream(t *testing.T) {
	var sink cappedBuffer
	sink.limit = 3
	for _, part := range [][]byte{[]byte("abc"), []byte("def")} {
		n, err := sink.Write(part)
		if err != nil || n != len(part) {
			t.Fatalf("Write=(%d,%v)", n, err)
		}
	}
	if string(sink.Bytes()) != "abc" || sink.total != 6 || !sink.overflow {
		t.Fatalf("bounded streaming state: content=%q total=%d overflow=%v", sink.Bytes(), sink.total, sink.overflow)
	}
}

func TestTypedSourceRefsRequireFixedVersionsAndDigests(t *testing.T) {
	base := PrepareRequest{ContractVersion: 1, RequestKey: "req", Query: "format", Purpose: "document_check", RetrievalPolicyVersion: 1, ModelProfileRef: ModelProfileRef{Key: ProfileKey, Version: ProfileVersion}}
	base.SourceRefs = []SourceRef{{Kind: "material", ID: 4, SHA256: string(bytes.Repeat([]byte("a"), 64))}}
	if !validRequest(base) {
		t.Fatal("valid captured material ref rejected")
	}
	base.SourceRefs = []SourceRef{{Kind: "artifact", ID: 4}}
	if validRequest(base) {
		t.Fatal("artifact without a pinned version accepted")
	}
	base.SourceRefs = []SourceRef{{Kind: "material", ID: 4}}
	if validRequest(base) {
		t.Fatal("material without captured digest accepted")
	}
}

func TestArtifactTextClassificationAcrossWritesAndPastExcerpt(t *testing.T) {
	for _, tt := range []struct {
		name  string
		parts []string
		text  bool
	}{
		{"rune crosses writes", []string{"abc\xe4", "\xb8", "\xad"}, true},
		{"truncated final rune", []string{"abc", "\xf0\x9f"}, false},
		{"invalid continuation after valid prefix", []string{"abc", "\xe4", "x"}, false},
		{"nul after excerpt", []string{"abc", "d\x00"}, false},
		{"literal replacement character", []string{"abc", "�"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := cappedBuffer{limit: 2}
			for _, part := range tt.parts {
				_, _ = b.Write([]byte(part))
			}
			if got := !b.binary && b.pendingLen == 0; got != tt.text {
				t.Fatalf("text = %v, want %v", got, tt.text)
			}
			if string(b.Bytes()) != "ab" {
				t.Fatalf("unexpected retained content %q", b.Bytes())
			}
		})
	}
}
