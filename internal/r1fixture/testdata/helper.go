package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// This self-contained process exists only for local adapter boundary tests.
func main() {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		time.Sleep(30 * time.Second)
		return
	}
	b, _ := io.ReadAll(os.Stdin)
	switch string(b) {
	case "SLEEP":
		time.Sleep(30 * time.Second)
	case "BIG":
		for i := 0; i < 2<<20; i++ {
			fmt.Print("x")
		}
	case "FORK":
		path, _ := os.Executable()
		child := exec.Command(path, "child")
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		fmt.Fprintln(os.Stderr, strconv.Itoa(child.Process.Pid))
		time.Sleep(30 * time.Second)
	default:
		counts := map[string]int{}
		for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
			if line == "red" || line == "blue" {
				counts[line]++
			}
		}
		_ = json.NewEncoder(os.Stdout).Encode(counts)
	}
}
