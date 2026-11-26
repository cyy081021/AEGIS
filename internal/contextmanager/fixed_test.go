package contextmanager

import (
	"errors"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestExplicitExcerptMustMatchSelectedUTF8Bytes(t *testing.T) {
	body := "甲 / note"
	hit := selectedPassage{Pin: Pin{Material: 9, SHA: sumHex([]byte(body)), Start: 0, End: len(body)}, Selected: true, Content: body, Edition: "1"}
	pin := hit.Pin
	pin.End = 3
	part, err := extractPin(pin, hit, body, "encoder@1", "g8")
	if err != nil || part.Content != "甲" || part.ExcerptSHA != sumHex([]byte("甲")) {
		t.Fatalf("excerpt: %#v, %v", part, err)
	}
	bad := pin
	bad.Start = 1
	if _, err = extractPin(bad, hit, body, "m", "p"); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("split UTF-8: %v", err)
	}
	if _, err = extractPin(pin, hit, body+"!", "m", "p"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("changed material: %v", err)
	}
	hit.Selected = false
	if _, err = extractPin(pin, hit, body, "m", "p"); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("candidate: %v", err)
	}
}
