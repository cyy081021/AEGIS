package catalog

import (
	"strings"
	"testing"
)

func TestValidTextTrimsAndBoundsUTF8Bytes(t *testing.T) {
	if !validText("  title  ", 5) {
		t.Fatal("trimmed non-empty text within byte limit should be valid")
	}
	if validText("   ", 5) {
		t.Fatal("whitespace-only text should be invalid")
	}
	if validText("éé", 3) {
		t.Fatal("validation must bound persisted UTF-8 bytes, not rune count")
	}
	if validText("abc", 2) {
		t.Fatal("text over the byte limit should be invalid")
	}
}

func TestValidActorCharacterSetAndLength(t *testing.T) {
	for _, actor := range []string{"user@example.org", "用户-01", "service_name:v2"} {
		if !validActor(actor) {
			t.Errorf("validActor(%q) = false", actor)
		}
	}
	for _, actor := range []string{"", "   ", "name with space", "actor/other", strings.Repeat("a", 201)} {
		if validActor(actor) {
			t.Errorf("validActor(%q) = true, want false", actor)
		}
	}
}
