// Build as one deployment-allowlisted A1 fixture binary; no args or file access.
package main

import (
	"encoding/json"
	"io"
	"os"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

type record struct {
	PublicID     string `json:"public_id"`
	Count        int    `json:"count"`
	InternalNote string `json:"internal_note,omitempty"`
}
type request struct {
	Records []record `json:"records"`
}

func main() {
	if r1fixture.HardenSelf() != nil {
		os.Exit(125)
	}
	var in request
	if json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&in) != nil {
		os.Exit(2)
	}
	_ = json.NewEncoder(os.Stdout).Encode(in.Records)
}
