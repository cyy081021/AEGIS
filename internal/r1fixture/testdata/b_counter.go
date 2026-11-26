// Build as a deployment-allowlisted B behavior fixture; reads only bounded stdin.
package main

import (
	"bufio"
	"encoding/json"
	"os"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

func main() {
	if r1fixture.HardenSelf() != nil {
		os.Exit(125)
	}
	counts := map[string]int{}
	s := bufio.NewScanner(os.Stdin)
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		switch s.Text() {
		case "red", "blue":
			counts[s.Text()]++
		default:
			_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"invalid_record": s.Text()})
			os.Exit(2)
		}
	}
	if s.Err() != nil {
		os.Exit(2)
	}
	_ = json.NewEncoder(os.Stdout).Encode(counts)
}
