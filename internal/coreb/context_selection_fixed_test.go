package coreb

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestSelectionStartPreservesRankedSearchJSON(t *testing.T) {
	data, err := json.Marshal(SelectionStart{SearchID: 7, TargetManifestID: 9, FinalInputTokens: 80})
	want := `{"search_id":7,"target_manifest_id":9,"final_input_tokens":80}`
	if err != nil || string(data) != want {
		t.Fatalf("selection JSON = %s, %v, want %s", data, err, want)
	}
}

func TestFixedSelectionProjectionPreservesCandidateOrder(t *testing.T) {
	start := SelectionStart{CandidateSnapshotID: 17, TargetManifestID: 9, FinalInputTokens: 80}
	fixed := contextmanager.FixedSnapshot{ID: 17, ContractVersion: 2, Digest: "snapshot-digest", TypedSources: []contextmanager.ResolvedFixedSource{
		fixedSelectionTestSource(1, 81, "first excerpt"),
		fixedSelectionTestSource(2, 81, "second excerpt from the same material"),
		fixedSelectionTestSource(3, 42, "third excerpt"),
	}}
	projection, err := fixedSelectionProjection(start, "question", fixed)
	wantScope := `{"mode":"fixed_snapshot"}`
	if err != nil || projection.CandidateSnapshotID != fixed.ID || projection.Packing != fixedSelectionPacking ||
		projection.Question != "question" || string(projection.Scope) != wantScope || projection.CandidatesSHA != fixed.Digest ||
		len(projection.Spans) != 3 || len(projection.Unread) != 0 {
		t.Fatalf("fixed projection = %#v, %v", projection, err)
	}
	for i, span := range projection.Spans {
		if span.Handle != fixed.TypedSources[i].Role || span.Required {
			t.Errorf("span[%d] = %#v", i, span)
		}
	}
	fixed.NoSources = true
	fixed.TypedSources = nil
	projection, err = fixedSelectionProjection(start, "question", fixed)
	if err != nil || projection.Spans == nil || len(projection.Spans) != 0 {
		t.Fatalf("empty fixed projection = %#v, %v", projection, err)
	}
}

func TestFixedSelectionProjectionRejectsRatherThanTrims(t *testing.T) {
	tests := []struct {
		name string
		edit func(*contextmanager.FixedSnapshot)
		code string
	}{
		{"legacy snapshot", func(f *contextmanager.FixedSnapshot) { f.ContractVersion = 1 }, "invalid_fixed_selection_snapshot"},
		{"search-bound snapshot", func(f *contextmanager.FixedSnapshot) { f.Search = 3 }, "invalid_fixed_selection_snapshot"},
		{"optional material", func(f *contextmanager.FixedSnapshot) { f.TypedSources[0].Optional = true }, "invalid_fixed_selection_source"},
		{"noncanonical role", func(f *contextmanager.FixedSnapshot) { f.TypedSources[0].Role = "span-2" }, "invalid_fixed_selection_source"},
		{"unsupported source kind", func(f *contextmanager.FixedSnapshot) { f.TypedSources[0].Kind = "artifact" }, "invalid_fixed_selection_source"},
		{"oversized excerpts", func(f *contextmanager.FixedSnapshot) {
			f.TypedSources = append(f.TypedSources, fixedSelectionTestSource(2, 18, strings.Repeat("文", selectionMaxBytes/3)))
		}, "fixed_selection_candidate_limit"},
		{"too many spans", func(f *contextmanager.FixedSnapshot) {
			for i := 2; i <= selectionMaxPresented+1; i++ {
				f.TypedSources = append(f.TypedSources, fixedSelectionTestSource(i, int64(i), "text"))
			}
		}, "fixed_selection_candidate_limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixed := contextmanager.FixedSnapshot{ID: 17, ContractVersion: 2, TypedSources: []contextmanager.ResolvedFixedSource{
				fixedSelectionTestSource(1, 81, "first excerpt"),
			}}
			tt.edit(&fixed)
			projection, err := fixedSelectionProjection(SelectionStart{CandidateSnapshotID: fixed.ID}, "question", fixed)
			var reason interface{ SafeReason() string }
			if !errors.Is(err, platform.ErrInvalid) || !errors.As(err, &reason) || reason.SafeReason() != tt.code || len(projection.Spans) != 0 {
				t.Fatalf("projection = %#v, %v, want invalid with %s", projection, err, tt.code)
			}
		})
	}
}

func fixedSelectionTestSource(index int, material int64, content string) contextmanager.ResolvedFixedSource {
	return contextmanager.ResolvedFixedSource{
		FixedSourceV2: contextmanager.FixedSourceV2{Kind: "material", ID: material, Version: 1, Origin: "explicit",
			Role: fmt.Sprintf("span-%d", index), Representation: "original_excerpt", Range: &contextmanager.ByteRange{End: int64(len(content))}},
		Content: content,
	}
}
