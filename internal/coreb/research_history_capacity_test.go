package coreb

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// Replay only the historical source-map labels in an already sealed rejected
// request. This is a capacity diagnostic, not another provider call or a claim
// that an entire future research task fits the same budget.
func TestResearchHistorySealedProfileLimit(t *testing.T) {
	raw, err := os.ReadFile("testdata/identity-research-profile-limit.json")
	if err != nil {
		t.Fatal(err)
	}
	var archive struct {
		Source    string `json:"source"`
		SourceSHA string `json:"source_sha256"`
		Effective string `json:"effective_messages_utf8"`
		InputSHA  string `json:"input_sha256"`
	}
	if err := json.Unmarshal(raw, &archive); err != nil {
		t.Fatal(err)
	}
	if len(archive.Effective) != 64136 || requestHash([]byte(archive.Effective)) != archive.InputSHA {
		t.Fatal("sealed rejected request changed")
	}
	var messages []agentruntime.Message
	if err := json.Unmarshal([]byte(archive.Effective), &messages); err != nil {
		t.Fatal(err)
	}
	original := append([]agentruntime.Message(nil), messages...)
	before, err := json.Marshal(messages)
	if err != nil || !bytes.Equal(before, []byte(archive.Effective)) {
		t.Fatal("wire representation changed before replay")
	}
	head := regexp.MustCompile(`^Historical user message ([0-9]+)\. Source numbers in this turn are historical\.`)
	link := regexp.MustCompile(` Historical source #([0-9]+) is the same fixed source as current source #([0-9]+)\.`)
	changed, pairs := 0, 0
	for i := range messages {
		m := &messages[i]
		line, rest, found := strings.Cut(m.Content, "\n")
		match := head.FindStringSubmatch(line)
		if m.Role != "user" || len(match) == 0 {
			continue
		}
		if !found {
			t.Fatal("historical label is not followed by its original message")
		}
		seq, _ := strconv.ParseInt(match[1], 10, 64)
		mapping := make(map[string]int)
		reconstructed := match[0]
		for _, pair := range link.FindAllStringSubmatch(line, -1) {
			if _, exists := mapping[pair[1]]; exists {
				t.Fatal("duplicate historical index")
			}
			mapping[pair[1]], _ = strconv.Atoi(pair[2])
			reconstructed += pair[0]
		}
		if reconstructed != line {
			t.Fatal("unrecognized historical label would be discarded")
		}
		m.Content = describeResearchHistory(seq, mapping) + "\n" + rest
		if !strings.HasSuffix(m.Content, "\n"+strings.SplitN(original[i].Content, "\n", 2)[1]) {
			t.Fatal("historical instruction or decision content changed")
		}
		changed++
		pairs += len(mapping)
	}
	if changed != 5 || pairs == 0 {
		t.Fatalf("unexpected source-map coverage: %d messages, %d pairs", changed, pairs)
	}
	// All other messages, including system, current state/citations, final user
	// instruction and every assistant output, must remain byte-for-byte equal.
	for i, old := range original {
		if !head.MatchString(strings.SplitN(old.Content, "\n", 2)[0]) && messages[i] != old {
			t.Fatalf("non-label message %d changed", i)
		}
	}
	after, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) >= len(before) || len(after) > 64000 {
		t.Fatalf("pinned cap still exceeded: %d -> %d", len(before), len(after))
	}
	t.Logf("sealed identity request: %d -> %d bytes; %d historical messages / %d mappings; original cap 64000", len(before), len(after), changed, pairs)
	if path := os.Getenv("AEGIS_RESEARCH_HISTORY_REPLAY_REPORT"); path != "" {
		report := map[string]any{"source": archive.Source, "source_sha256": archive.SourceSHA,
			"original_input_sha256": archive.InputSHA, "original_bytes": len(before), "projected_bytes": len(after),
			"projected_input_sha256": requestHash(after), "profile_limit": 64000, "deployment_limit": 65536,
			"historical_messages": changed, "mapping_pairs": pairs, "model_calls": 0, "tool_executions": 0,
			"effective_messages_utf8": string(after), "scope": "only historical source-map wording; no live retry"}
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(encoded, '\n'), 0600); err != nil {
			t.Fatal(fmt.Errorf("write diagnostic: %w", err))
		}
	}
}
