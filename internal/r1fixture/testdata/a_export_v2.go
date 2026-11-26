// Build as a separate deployment-allowlisted A2 fixed revision; no args or file access.
package main

import (
	"encoding/json"
	"io"
	"os"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

type inputRecord struct {
	PublicID string `json:"public_id"`
	Count    int    `json:"count"`
}
type request struct {
	Records []json.RawMessage `json:"records"`
}
type publicRecord struct {
	PublicID string `json:"public_id"`
	Count    int    `json:"count"`
}

func main() {
	if r1fixture.HardenSelf() != nil {
		os.Exit(125)
	}
	var in request
	if json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&in) != nil {
		os.Exit(2)
	}
	out := make([]publicRecord, 0, len(in.Records))
	for _, raw := range in.Records {
		var r inputRecord
		if json.Unmarshal(raw, &r) != nil {
			os.Exit(2)
		}
		out = append(out, publicRecord{r.PublicID, r.Count})
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
