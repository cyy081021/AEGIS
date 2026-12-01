// Command material_read turns one authorised artifact into an observation.
//
// It is the action behind every corpus entry: the model picks which material to
// consult at action time, and this program reports what that material is without
// interpreting it. The digest and the byte range are what make the observation
// replayable; the excerpt is only there so a reader can recognise the content.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

const (
	maxRead    = 64 << 10
	excerptMax = 256
)

type observation struct {
	SHA256    string `json:"sha256"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated"`
	Excerpt   string `json:"excerpt,omitempty"`
	Binary    bool   `json:"binary,omitempty"`
}

func main() {
	// Local profile: this tool reads bytes and reaches nothing.
	if r1fixture.HardenSelf() != nil {
		os.Exit(125)
	}
	body, err := io.ReadAll(io.LimitReader(os.Stdin, maxRead+1))
	if err != nil {
		os.Exit(125)
	}
	out := observation{Bytes: len(body)}
	if len(body) > maxRead {
		out.Truncated = true
		body = body[:maxRead]
		out.Bytes = maxRead
	}
	sum := sha256.Sum256(body)
	out.SHA256 = hex.EncodeToString(sum[:])
	if utf8.Valid(body) && !strings.ContainsRune(string(body), 0) {
		excerpt := string(body)
		if utf8.RuneCountInString(excerpt) > excerptMax {
			runes := []rune(excerpt)
			excerpt = string(runes[:excerptMax])
		}
		out.Excerpt = excerpt
	} else {
		out.Binary = true
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(125)
	}
}
