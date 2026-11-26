package contextmanager

import (
	"encoding/json"
	"testing"
)

func TestExtractiveHistoryRestoresOrderedTypedOccurrences(t *testing.T) {
	var d HistoryDictionary
	source := "Edition v1: 2026-05-17; 7 kg."
	changed := "Edition v2: 2026-05-17; not 7 kg."
	d.Add(1, []string{source, changed}, "Do not publish.", "7 kg is disputed.", nil)
	d.Add(3, []string{changed, source}, "Do not publish.", "7 kg is disputed.", nil)
	text, digest, repetitions, err := d.Render()
	if err != nil || len(digest) != 64 || repetitions != 4 {
		t.Fatal(digest, repetitions, err)
	}
	var v ExtractiveHistory
	if err = json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Entries) != 4 || len(v.Turns) != 2 || v.Turns[1].UserSeq != 3 {
		t.Fatal(v)
	}
	at := func(id int) string { return v.Entries[id-1] }
	for i, turn := range v.Turns {
		if at(turn.User) != "Do not publish." || at(turn.AssistantDraft) != "7 kg is disputed." {
			t.Fatal(turn)
		}
		if at(turn.Fixed[i]) != source || at(turn.Fixed[1-i]) != changed {
			t.Fatal(turn.Fixed)
		}
	}
	d.Add(5, []string{changed}, "7 kg is disputed.", "Do not publish.", nil)
	if d.view.Turns[2].User != d.view.Turns[0].AssistantDraft {
		t.Fatal("same bytes no longer traceable across roles")
	}
	if d.view.Turns[2].AssistantDraft != d.view.Turns[0].User {
		t.Fatal("draft role lost")
	}
}
