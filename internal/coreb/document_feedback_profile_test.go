package coreb

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestDocumentFeedbackPromptV2OptInAndReadLimits(t *testing.T) {
	snapshot := agentconfig.Snapshot{Profile: "fixture", Version: 3, Config: agentconfig.Config{
		System: "Review the material", Role: "reader", Domain: "records", Goal: "answer from approved documents",
	}}
	protocol := strictProtocol()
	legacy, oldPrompt, err := v2ProfileForProtocol(snapshot, agentruntime.DocumentFeedback, protocol)
	if err != nil || legacy.Profile.Version != 1 {
		t.Fatalf("default prompt changed: %#v %v", legacy, err)
	}
	explicitV1, samePrompt, err := v2ProfileAtVersion(snapshot, agentruntime.DocumentFeedback, protocol, 4, 1)
	if err != nil || explicitV1 != legacy || samePrompt != oldPrompt {
		t.Fatal("explicit v1 changed legacy output")
	}
	v2, newPrompt, err := v2ProfileAtVersion(snapshot, agentruntime.DocumentFeedback, protocol, 4, 2)
	if err != nil || v2.Profile.Version != 2 || v2.Profile.SHA256 == legacy.Profile.SHA256 ||
		v2.Result != legacy.Result || v2.Policy != legacy.Policy || v2.Protocol != legacy.Protocol {
		t.Fatalf("bad v2 pin: %#v %v", v2, err)
	}
	if strings.Replace(newPrompt, feedbackReadGuidanceV2, "", 1) != oldPrompt {
		t.Fatal("v2 prompt must append guidance without changing v1 text")
	}
	for _, kept := range []string{
		`{"action":"search","query":"a catalogue title or topic"}`,
		`{"action":"read","handles":["h1"]}`,
		`Empty citations require insufficient_sources`,
		"A prepared or found title is not evidence.",
	} {
		if !strings.Contains(newPrompt, kept) {
			t.Errorf("v1 prompt content missing from v2: %q", kept)
		}
	}
	resultPin, resultSchema, ok := agentruntime.ResultContract(agentruntime.DocumentFeedback)
	if !ok || resultPin != legacy.Result || len(resultSchema) == 0 {
		t.Fatal("result contract changed or missing")
	}
	if _, _, err = v2ProfileAtVersion(snapshot, agentruntime.DocumentFeedback, protocol, 4, 3); err == nil {
		t.Fatal("accepted unsupported prompt pin")
	}

	for _, tc := range []struct {
		name                    string
		mode                    string
		turns, tools, unread    int
		result                  *feedbackTool
		wantHandles, wantRounds int
	}{
		{"positive", "feedback", 3, 3, 5, nil, 2, 3},
		{"tool bound", "feedback", 3, 1, 5, nil, 1, 1},
		{"unread bound", "feedback", 4, 4, 1, nil, 1, 1},
		{"single", "single", 3, 3, 5, nil, 0, 0},
		{"no turns", "feedback", 0, 3, 5, nil, 0, 0},
		{"no tools", "feedback", 3, 0, 5, nil, 0, 0},
		{"no unread", "feedback", 3, 3, 0, nil, 0, 0},
		{"prior no new information", "feedback", 3, 3, 5, &feedbackTool{Status: "no_new_information"}, 0, 0},
		{"prior failure", "feedback", 3, 3, 5, &feedbackTool{Status: "budget_exceeded"}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := make([]feedbackCandidate, tc.unread)
			for i := range items {
				items[i] = feedbackCandidate{Handle: "h" + string(rune('1'+i))}
			}
			raw, err := feedbackProjectionJSON(nil, nil, 1,
				feedbackConfig{mode: tc.mode, task: "question", expires: time.Now(), profileVersion: 2},
				items, 100, tc.turns, tc.tools, tc.result)
			if err != nil {
				t.Fatal(err)
			}
			var got feedbackProjection
			if err = json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			if got.ReadLimits == nil || got.ReadLimits.MaxHandlesThisRead != tc.wantHandles || got.ReadLimits.RemainingReadRounds != tc.wantRounds {
				t.Fatalf("limits=%#v want handles/rounds=%d/%d", got.ReadLimits, tc.wantHandles, tc.wantRounds)
			}
			readAvailable := false
			for _, action := range got.Available {
				if action == "read" {
					readAvailable = true
				}
			}
			if tc.wantHandles == 0 && readAvailable {
				t.Errorf("read advertised with zero limit: %v", got.Available)
			}
		})
	}

	// Legacy and confirmed-range availability remain governed by their old branches.
	ordinaryV1, err := feedbackProjectionJSON(nil, nil, 1,
		feedbackConfig{mode: "feedback", task: "question", expires: time.Now(), profileVersion: 1},
		[]feedbackCandidate{{Handle: "h1"}}, 100, 1, 1, nil)
	if err != nil || !strings.Contains(ordinaryV1, `"available_actions":["finish","search","read"]`) || strings.Contains(ordinaryV1, `"read_limits"`) {
		t.Fatalf("legacy projection changed: %s (%v)", ordinaryV1, err)
	}
	confirmed, err := feedbackProjectionJSON(nil, nil, 1,
		feedbackConfig{mode: confirmedRangesMode, task: "question", expires: time.Now(), profileVersion: 2},
		[]feedbackCandidate{{Handle: "h1", Availability: "bounded_range"}}, 100, 1, 1, nil)
	if err != nil || !strings.Contains(confirmed, `"available_actions":["finish","search","read"]`) || strings.Contains(confirmed, `"read_limits"`) {
		t.Fatalf("confirmed-range projection changed: %s (%v)", confirmed, err)
	}
}
