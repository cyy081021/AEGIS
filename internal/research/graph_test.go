package research

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestGraphSchemaValidationMatches003bConstraints(t *testing.T) {
	if !ValidGraphKind(GraphAsset, "component") || !ValidGraphKind(GraphAsset, "document") {
		t.Fatal("asset kinds must include component and document")
	}
	if ValidGraphKind(GraphAsset, "hypothesis") || ValidGraphKind(GraphExploration, "component") {
		t.Fatal("cross-namespace kinds must be rejected")
	}
	for _, k := range []string{"goal", "observation", "fact", "hypothesis", "conclusion"} {
		if !ValidGraphKind(GraphExploration, k) {
			t.Fatalf("exploration kind %q should be valid", k)
		}
	}
	for _, k := range []string{"depends_on", "contains", "documents"} {
		if !ValidGraphEdgeKind(GraphAsset, k) {
			t.Fatalf("asset edge kind %q should be valid", k)
		}
	}
	for _, k := range []string{"supports", "contradicts", "derives_from", "references", "addresses"} {
		if !ValidGraphEdgeKind(GraphExploration, k) {
			t.Fatalf("exploration edge kind %q should be valid", k)
		}
	}
	if ValidGraphEdgeKind(GraphAsset, "supports") || ValidGraphEdgeKind(GraphExploration, "contains") {
		t.Fatal("cross-namespace edge kinds must be rejected")
	}
}

func TestNormalizeGraphKeyAndLabelEnforceByteBoundsAndDeterminism(t *testing.T) {
	if NormalizeGraphKey("   \n\t  ") != "" {
		t.Fatal("blank key must normalize to empty")
	}
	longA := "endpoint:POST /wp-admin/admin-ajax.php?" + strings.Repeat("a", 250) + "-one"
	longB := "endpoint:POST /wp-admin/admin-ajax.php?" + strings.Repeat("a", 250) + "-two"
	normA := NormalizeGraphKey(longA)
	normB := NormalizeGraphKey(longB)
	if len(normA) > maxGraphKeyBytes || !utf8.ValidString(normA) {
		t.Fatalf("normalized key exceeds bound or invalid utf8: len=%d", len(normA))
	}
	if normA == normB {
		t.Fatalf("distinct overlong keys must not collide: %q", normA)
	}
	if normA != NormalizeGraphKey(longA) {
		t.Fatal("NormalizeGraphKey must be deterministic")
	}

	// Multi-byte UTF-8 label truncation must stay valid UTF-8 and <= 1000 bytes.
	longLabel := strings.Repeat("中", 400) // 1200 bytes
	normLabel := NormalizeGraphLabel(longLabel)
	if len(normLabel) > maxGraphLabelBytes || !utf8.ValidString(normLabel) || len(normLabel) == 0 {
		t.Fatalf("normalized label invalid: len=%d valid=%v", len(normLabel), utf8.ValidString(normLabel))
	}
}

func TestUpsertGraphNodeTxRejectsInvalidInputsBeforeDB(t *testing.T) {
	_, err := UpsertGraphNodeTx(context.Background(), nil, 1, GraphAsset, "component", "k", "l", 1, 1)
	if !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("expected ErrInvalid on nil tx, got %v", err)
	}
	_, err = UpsertGraphNodeTx(context.Background(), nil, 1, GraphAsset, "hypothesis", "k", "l", 1, 1)
	if !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("expected ErrInvalid on bad kind, got %v", err)
	}
}
