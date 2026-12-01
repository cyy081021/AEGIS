package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// Validation rejects ambiguous request identities, malformed digests and
// out-of-range resource settings before the request can be scheduled.
func TestChecksumRequestBoundaries(t *testing.T) {
	base := Request{ArtifactID: 1, Version: 1, Key: "id-1", Timeout: 1}
	hash := strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name string
		edit func(*Request)
		want bool
	}{
		{"minimum", func(*Request) {}, true},
		{"inclusive maximum", func(r *Request) { r.Key, r.Timeout, r.Pace, r.Expected = strings.Repeat("x", 100), 30000, 25, hash }, true},
		{"no key", func(r *Request) { r.Key = "" }, false},
		{"overlong key", func(r *Request) { r.Key = strings.Repeat("x", 101) }, false},
		{"embedded space", func(r *Request) { r.Key = "a b" }, false},
		{"control byte", func(r *Request) { r.Key = "a\x7fb" }, false},
		{"unpinned object", func(r *Request) { r.ArtifactID = 0 }, false},
		{"unpinned version", func(r *Request) { r.Version = 0 }, false},
		{"zero deadline", func(r *Request) { r.Timeout = 0 }, false},
		{"long deadline", func(r *Request) { r.Timeout = 30001 }, false},
		{"negative pace", func(r *Request) { r.Pace = -1 }, false},
		{"high pace", func(r *Request) { r.Pace = 26 }, false},
		{"uppercase digest", func(r *Request) { r.Expected = strings.ToUpper(hash) }, false},
		{"short digest", func(r *Request) { r.Expected = hash[:62] }, false},
		{"nonhex digest", func(r *Request) { r.Expected = strings.Repeat("zz", 32) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			tc.edit(&r)
			if got := valid(r); got != tc.want {
				t.Errorf("valid = %v, want %v", got, tc.want)
			}
		})
	}
}

// Protocol names resolve only to embedded resources. No path can select a
// similarly named file outside that namespace.
func TestEmbeddedFixtureProtocol(t *testing.T) {
	body, err := protocol("counter")
	var spec struct{ Contract string }
	if err != nil || json.Unmarshal(body, &spec) != nil || spec.Contract != "color-count@1" {
		t.Fatalf("counter protocol has wrong identity: %q, %v", body, err)
	}
	for _, name := range []string{"", "../counter", `child\counter`, "child/counter", "counter..", "missing", "counter.json"} {
		if value, err := protocol(name); !errors.Is(err, platform.ErrInvalid) || value != nil {
			t.Errorf("protocol(%q) returned %q, %v", name, value, err)
		}
	}
}

// An over-quota write is atomic; it cannot leave a partial extra byte in
// the verified input that is later forwarded to the fixture.
func TestFixtureInputQuotaIsAtomic(t *testing.T) {
	buf := limitedFixtureBuffer{max: 4}
	if n, err := buf.Write([]byte("ab")); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := buf.Write([]byte("cde")); n != 0 || err == nil || buf.buf.String() != "ab" {
		t.Fatalf("over-quota write changed the prefix: %d %v %q", n, err, buf.buf.String())
	}
	if n, err := buf.Write([]byte("cd")); n != 2 || err != nil || buf.buf.String() != "abcd" {
		t.Fatalf("exact fit: %d %v %q", n, err, buf.buf.String())
	}
}

// HTTP clients cannot supply the server's authority fence or research scope.
func TestFixtureRequestKeepsAuthorityPrivate(t *testing.T) {
	var req FixtureRequest
	if err := json.Unmarshal([]byte(`{"run_id":"1","tool":"b-counter","expected":{"Member":1},"scope":{"Check":9}}`), &req); err != nil {
		t.Fatal(err)
	}
	if req.Run != 1 || req.Expected != nil || req.Scope != nil {
		t.Fatalf("unexpected bound request: %+v", req)
	}
	id, err := (&Manager{}).StartFixture(context.Background(), 1, FixtureRequest{Run: 1, Key: "valid", Timeout: 1, Tool: "unregistered"})
	if id != 0 || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unregistered tool: id=%d err=%v", id, err)
	}
}

// Only disk capacity errors are reported as capacity failures; other staging
// failures retain their own public classification even when wrapped.
func TestStagingFailureClassification(t *testing.T) {
	for _, err := range []error{syscall.ENOSPC, syscall.EDQUOT} {
		if got := stageReason(fmt.Errorf("stage: %w", err)); got != "staging capacity exhausted" {
			t.Errorf("%v -> %s", err, got)
		}
	}
	if got := stageReason(errors.New("digest mismatch")); got != "input verification or staging failed" {
		t.Errorf("unexpected reason %q", got)
	}
}
