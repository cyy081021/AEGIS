package coreb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

type dispatchTraceKey struct{}

// Dispatch diagnostics contain identifiers and error classes, never error text,
// SQL parameters, source bytes, provider requests or credentials.
type dispatchTrace struct {
	p              pending
	started        time.Time
	stage, outcome string
	err            error
	done           bool
}

func startDispatchTrace(ctx context.Context, p pending) (context.Context, *dispatchTrace) {
	if t, ok := ctx.Value(dispatchTraceKey{}).(*dispatchTrace); ok {
		return ctx, t
	}
	t := &dispatchTrace{p: p, started: time.Now(), stage: "invoke", outcome: "pre_dispatch_exit"}
	return context.WithValue(ctx, dispatchTraceKey{}, t), t
}

func dispatchStage(ctx context.Context, stage string) {
	if t, ok := ctx.Value(dispatchTraceKey{}).(*dispatchTrace); ok && !t.done {
		t.stage = stage
		t.write("enter", nil)
	}
}

func dispatchFailure(ctx context.Context, err error) {
	if t, ok := ctx.Value(dispatchTraceKey{}).(*dispatchTrace); ok && err != nil && !t.done {
		t.err = err
		t.write("failure", err)
	}
}

func dispatchOutcome(ctx context.Context, outcome string) {
	if t, ok := ctx.Value(dispatchTraceKey{}).(*dispatchTrace); ok && !t.done {
		t.outcome = outcome
	}
}

func (t *dispatchTrace) finish(ctx context.Context, err error) {
	if t.done {
		return
	}
	if err != nil {
		t.err = err
	}
	if t.err == nil && ctx.Err() != nil {
		t.err = ctx.Err()
	}
	if t.err != nil {
		t.outcome = "error"
	}
	t.write(t.outcome, t.err)
	t.done = true
}

func (t *dispatchTrace) write(outcome string, err error) {
	class, code := dispatchErrorClass(err)
	log.Printf("coreb_dispatch project=%d conversation=%d invocation=%d stage=%s outcome=%s elapsed_ms=%d error_class=%s sqlstate=%s",
		t.p.project, t.p.conversation, t.p.invocation, t.stage, outcome, time.Since(t.started).Milliseconds(), class, code)
}

func dispatchErrorClass(err error) (string, string) {
	if err == nil {
		return "none", "none"
	}
	class := fmt.Sprintf("%T", err)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		class = "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		class = "cancelled"
	case errors.Is(err, sql.ErrNoRows):
		class = "no_rows"
	case errors.Is(err, platform.ErrForbidden):
		class = "forbidden"
	case errors.Is(err, platform.ErrConflict):
		class = "conflict"
	case errors.Is(err, platform.ErrInvalid):
		class = "invalid"
	}
	code := "none"
	var state interface{ SQLState() string }
	if errors.As(err, &state) {
		candidate := state.SQLState()
		if len(candidate) == 5 {
			valid := true
			for _, c := range candidate {
				if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z') {
					valid = false
				}
			}
			if valid {
				code = candidate
			}
		}
	}
	return class, code
}
