package coreb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// The point of this change is bytes, so the test measures bytes: it takes the
// real rejected turn, applies the same substitution the sender applies, and
// reports the serialized size before and after. A behavioural assertion without
// the count would not show whether the profile limit is actually cleared.
func TestPointAtCurrentFieldOnTheRejectedTurn(t *testing.T) {
	path := filepath.Join("..", "..", "work", "shared-reports-live-002", "rounds", "round-08.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("frozen turn not available: %v", err)
	}
	var receipt struct {
		Invocation struct {
			Messages string `json:"effective_messages_utf8"`
		} `json:"invocation_receipt"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(receipt.Invocation.Messages), &messages); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	current := messages[len(messages)-1].Content
	before, after, changed := 0, 0, 0
	for _, m := range messages {
		before += len(m.Content)
		content := m.Content
		if m.Role == "user" {
			if trimmed := pointAtCurrentField(content, current, "available_controls"); trimmed != content {
				changed++
				content = trimmed
			}
		}
		after += len(content)
	}
	t.Logf("serialized content bytes: %d -> %d (saved %d, messages changed %d)", before, after, before-after, changed)
	if changed == 0 {
		t.Fatalf("the frozen turn repeats available_controls but nothing was substituted")
	}
	if after >= before {
		t.Fatalf("substitution did not reduce the payload")
	}
}

// The sender path is projectWorkingHistory, so the test drives that path rather
// than the helper, and it measures the serialized payload the profile limit
// counts. The current tail and the source list must come through unchanged.
func TestProjectWorkingHistoryDedupesSixTurns(t *testing.T) {
	path := filepath.Join("..", "..", "work", "shared-reports-live-002", "rounds", "round-08.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("frozen turn not available: %v", err)
	}
	var receipt struct {
		Invocation struct {
			Messages string `json:"effective_messages_utf8"`
		} `json:"invocation_receipt"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var raw []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(receipt.Invocation.Messages), &raw); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	var messages []agentruntime.Message
	var blocks []historySourceBlock
	for i, m := range raw {
		// The final message is the question this turn, not history: it carries the
		// same header and must be excluded even though it looks alike.
		if i < len(raw)-1 && m.Role == "user" && strings.HasPrefix(m.Content, "Historical user message") {
			blocks = append(blocks, historySourceBlock{start: len(messages)})
		}
		messages = append(messages, agentruntime.Message{Role: m.Role, Content: m.Content})
	}
	if len(blocks) != 7 {
		t.Fatalf("expected seven historical turns in this turn, found %d", len(blocks))
	}
	tailContent := messages[len(messages)-1].Content
	before, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("marshal before: %v", err)
	}
	out := projectWorkingHistory(messages, blocks, historySourceBlock{start: len(messages)}, researchSourceAliases)
	after, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal after: %v", err)
	}
	t.Logf("payload bytes: %d -> %d (saved %d)", len(before), len(after), len(before)-len(after))
	if out[len(out)-1].Content != tailContent {
		t.Fatalf("the current tail must not be rewritten")
	}
	if len(after) >= len(before) {
		t.Fatalf("the projection did not reduce the payload")
	}
	changed := 0
	for i := range out {
		if i < len(out)-1 && out[i].Content != messages[i].Content {
			changed++
		}
	}
	t.Logf("rewritten turns: %d", changed)
	if changed != 7 {
		t.Fatalf("expected all seven historical turns rewritten, got %d", changed)
	}
	// The first historical message keeps its unique finding/input contract text
	// verbatim (never stripped by free-text prose removal), while its volatile
	// state snapshot members are archived cleanly.
	if !strings.Contains(out[1].Content, "question_outcome") || len(out[1].Content) < 7000 {
		t.Fatalf("the first historical turn lost its unique contract text (len=%d)", len(out[1].Content))
	}
}

func TestPointAtCurrentFieldKeepsChangedValues(t *testing.T) {
	history := `State and constraints {"available_controls":["a","b"],"questions":[]}`
	if got := pointAtCurrentField(history, `State and constraints {"available_controls":["a"]}`, "available_controls"); got != history {
		t.Fatalf("a differing value is a state change and must stay as written: %s", got)
	}
	same := pointAtCurrentField(history, `State and constraints {"available_controls":["a","b"]}`, "available_controls")
	if same == history {
		t.Fatalf("an identical value should be pointed at the current turn")
	}
	// The message is prose followed by the state object; only that object must
	// still parse after the substitution.
	if _, ok := jsonMemberValue(same, "questions"); !ok {
		t.Fatalf("the state object no longer parses: %s", same)
	}
}

// A bracket inside a string is data. A scanner that treats it as structure cuts
// the value short and leaves the whole message unparseable.
func TestJSONMemberValueIgnoresBracketsInStrings(t *testing.T) {
	body := `{"available_controls":["read[a]","b"],"other":1}`
	value, ok := jsonMemberValue(body, "available_controls")
	if !ok || value != `["read[a]","b"]` {
		t.Fatalf("got %q ok=%t", value, ok)
	}
	if !json.Valid([]byte(`{"available_controls":` + value + `}`)) {
		t.Fatalf("the extracted value must still parse")
	}
}

// A member of the same name outside the state section is not the state. Only the
// region after the anchor may be rewritten.
func TestPointAtCurrentFieldAnchorsToTheStateSection(t *testing.T) {
	history := `{"prefix":{"available_controls":["a","b"]}} State and constraints ` +
		`{"available_controls":["a","b"],"questions":[]}`
	got := pointAtCurrentField(history, `{"available_controls":["a","b"]}`, "available_controls")
	if !strings.Contains(got, `"prefix":{"available_controls":["a","b"]}`) {
		t.Fatalf("a member before the anchor must survive: %s", got)
	}
	if strings.Count(got, `"same as the current turn"`) != 1 {
		t.Fatalf("exactly the state member should be pointed at the current turn: %s", got)
	}
	if got == history {
		t.Fatalf("the state member was not rewritten")
	}
}

// A same-named member nested inside the state object must not be mistaken for the
// top-level one, whatever order they appear in.
func TestPointAtCurrentFieldIgnoresNestedSameName(t *testing.T) {
	history := `State and constraints {"wrapper":{"available_controls":["x","y"]},"available_controls":["a","b"]}`
	got := pointAtCurrentField(history, `State and constraints {"available_controls":["a","b"]}`, "available_controls")
	if !strings.Contains(got, `"wrapper":{"available_controls":["x","y"]}`) {
		t.Fatalf("the nested member must survive: %s", got)
	}
	if !strings.Contains(got, `,"available_controls":"same as the current turn"}`) {
		t.Fatalf("the top-level member should be pointed at the current turn: %s", got)
	}
}

// Sealed replay: only the repeated field is rewritten, then the whole turn is
// marshalled. The numbers reported are field replacements, full payload bytes,
// and the messages that came through untouched.
func TestFieldReplacementOnlyOnTheRejectedTurn(t *testing.T) {
	path := filepath.Join("..", "..", "work", "shared-reports-live-002", "rounds", "round-08.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("frozen turn not available: %v", err)
	}
	var receipt struct {
		Invocation struct {
			Messages string `json:"effective_messages_utf8"`
		} `json:"invocation_receipt"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var messages []agentruntime.Message
	if err := json.Unmarshal([]byte(receipt.Invocation.Messages), &messages); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	current := messages[len(messages)-1].Content
	out := append([]agentruntime.Message(nil), messages...)
	replaced, untouched := 0, 0
	// The last message is this turn's question: pointing it at itself would both
	// lose the value and read as nonsense.
	for i := 0; i < len(out)-1; i++ {
		got := pointAtCurrentField(out[i].Content, current, "available_controls")
		if got != out[i].Content {
			replaced++
			out[i].Content = got
		} else {
			untouched++
		}
	}
	untouched++ // the current turn is never a replacement target
	before, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("marshal before: %v", err)
	}
	after, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal after: %v", err)
	}
	t.Logf("field replacements: %d, untouched messages: %d", replaced, untouched)
	t.Logf("payload bytes: %d -> %d (saved %d)", len(before), len(after), len(before)-len(after))
	if replaced != 6 {
		t.Fatalf("expected six replacements, got %d", replaced)
	}
	// A rewritten question must reconstruct byte for byte once the pointer is put
	// back to the value the original message carried. Anything not rewritten is
	// compared directly.
	for i := 0; i < len(out)-1; i++ {
		if out[i].Content == messages[i].Content {
			continue
		}
		original, ok := stateMemberValue(messages[i].Content, "available_controls")
		if !ok {
			t.Fatalf("message %d has no control list to restore", i)
		}
		restored := strings.Replace(out[i].Content,
			`"available_controls":"same as the current turn"`,
			`"available_controls":`+original, 1)
		if restored != messages[i].Content {
			t.Fatalf("message %d did not reconstruct byte for byte", i)
		}
	}
	if len(after) >= len(before) {
		t.Fatalf("the payload did not shrink")
	}
	// The current turn must be byte-identical: it is what the model is answering.
	if out[len(out)-1].Content != current {
		t.Fatalf("the current turn was rewritten")
	}
	for i := range out {
		if out[i].Content != messages[i].Content && !strings.Contains(out[i].Content, "same as the current turn") {
			t.Fatalf("message %d changed without a field pointer", i)
		}
	}
}

func TestDropDuplicatedSentencesInText(t *testing.T) {
	shared := "Save supported security findings with record_finding before finish and keep the current citations intact."
	unique := "This turn also recorded that the second sample kept its count."
	history := shared + " " + unique
	got := dropDuplicatedSentencesInText(history, "prefix "+shared+" suffix")
	if got != unique {
		t.Fatalf("expected only the unique sentence to survive, got %q", got)
	}
	if dropDuplicatedSentencesInText(history, "") != history {
		t.Fatalf("an empty current turn must leave history untouched")
	}
}

// Measure the projection as the sender runs it: the whole turn marshalled, after
// both the field pointer and the duplicated prose have been removed.
func TestProjectionPayloadAfterProseRemoval(t *testing.T) {
	path := filepath.Join("..", "..", "work", "shared-reports-live-002", "rounds", "round-08.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("frozen turn not available: %v", err)
	}
	var receipt struct {
		Invocation struct {
			Messages string `json:"effective_messages_utf8"`
		} `json:"invocation_receipt"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var messages []agentruntime.Message
	var blocks []historySourceBlock
	var raw []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(receipt.Invocation.Messages), &raw); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	for i, m := range raw {
		if i < len(raw)-1 && m.Role == "user" && strings.HasPrefix(m.Content, "Historical user message") {
			blocks = append(blocks, historySourceBlock{start: len(messages)})
		}
		messages = append(messages, agentruntime.Message{Role: m.Role, Content: m.Content})
	}
	before, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("marshal before: %v", err)
	}
	out := projectWorkingHistory(messages, blocks, historySourceBlock{start: len(messages)}, researchSourceAliases)
	after, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal after: %v", err)
	}
	t.Logf("payload bytes: %d -> %d (saved %d)", len(before), len(after), len(before)-len(after))
	if !json.Valid(after) {
		t.Fatalf("the projected payload is not valid json")
	}
	if len(after) >= 64_000 {
		t.Fatalf("still over the profile limit: %d", len(after))
	}
}
