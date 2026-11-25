// Package checktool runs only the pinned AEGIS checksum helper.
package checktool

import (
	"context"
	"os"
	"sync"
	"time"
)

// Version identifies the fixed checksum protocol and resource policy.
const Version = "aegis-checksum/v0.3.0"

const outputLimit = 64 * 1024

// Result contains bounded output and process accounting. ExitCode is -1 when
// the process could not be started or did not exit normally.
type Result struct {
	Stdout, Stderr                                  string
	ExitCode                                        int
	WallMicros, StartupMicros, CPUMicros, MaxRSSKiB int64
	Err                                             error
}

// Runner holds the verified executable open. Callers cannot supply its path or
// arbitrary command arguments to Run.
type Runner struct {
	path   string
	digest string
	tool   *os.File
	mu     sync.Mutex
}

// Run executes the fixed checksum protocol over input.
func (r *Runner) Run(ctx context.Context, input *os.File, expected string, paceMS int) Result {
	started := time.Now()
	res := r.run(ctx, input, expected, paceMS)
	res.WallMicros = time.Since(started).Microseconds()
	return res
}
