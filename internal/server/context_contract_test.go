package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHistoricalSourceProjection(t *testing.T) {
	const record = `{"profile":"example","version":2,"layer":"user","sources":[{"ref":{"kind":"finding","id":9007199254740993,"version":3},"provenance":{"evidence_items":[{"link_id":9007199254740995,"edge_id":1,"private":"should-not-leak"}]}}]}`
	sources, ok := archivedSources(record, "example", "2")
	if !ok {
		t.Fatal("expected a recognized archive")
	}
	data, err := json.Marshal(sourceMetadata(sources[0]))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"9007199254740993", "9007199254740995", "metadata_only"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %s in %s", want, data)
		}
	}
	if strings.Contains(string(data), "should-not-leak") {
		t.Fatal("unexpected nested provenance field")
	}
	for _, invalid := range []string{"{}", "null", strings.Replace(record, "9007199254740993", "0", 1),
		strings.Replace(record, "finding", "unrecognized", 1), strings.Replace(record, "example", "other", 1),
		strings.Replace(record, `"version":2`, `"version":1`, 1), strings.Replace(record, "user", "system", 1)} {
		if _, recognized := archivedSources(invalid, "example", "2"); recognized {
			t.Errorf("incomplete or inconsistent archive recognized: %s", invalid)
		}
	}
}
