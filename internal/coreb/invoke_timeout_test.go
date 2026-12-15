package coreb

import (
	"context"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestProviderExchangeDeadline(t *testing.T) {
	owner, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate, closeGate := context.WithTimeout(owner, 120*time.Second)
	defer closeGate()
	original, _ := gate.Deadline()
	for _, cloud := range []*agentruntime.CloudDeployment{nil, {TimeoutSeconds: 100}} {
		ctx, stop := exchangeContext(owner, gate, cloud, time.Time{})
		until, ok := ctx.Deadline()
		stop()
		if !ok || !until.Equal(original) {
			t.Fatal("changed existing dispatch deadline")
		}
	}
	cloud := &agentruntime.CloudDeployment{Reasoning: "max", TimeoutSeconds: 240}
	before := time.Now()
	ctx, stop := exchangeContext(owner, gate, cloud, time.Time{})
	defer stop()
	until, ok := ctx.Deadline()
	if !ok || until.Before(before.Add(240*time.Second)) || until.After(time.Now().Add(240*time.Second)) {
		t.Fatal("wrong explicit response window")
	}
	earlier := before.Add(time.Second)
	short, release := exchangeContext(owner, gate, cloud, earlier)
	defer release()
	if d, ok := short.Deadline(); !ok || !d.Equal(earlier) {
		t.Fatal("lost earlier feedback deadline")
	}
	withLimit, finish := context.WithDeadline(owner, earlier)
	defer finish()
	limited, done := exchangeContext(withLimit, gate, cloud, time.Time{})
	defer done()
	if d, ok := limited.Deadline(); !ok || !d.Equal(earlier) {
		t.Fatal("lost caller deadline")
	}
	closeGate()
	if ctx.Err() != nil {
		t.Fatal("active long exchange cut off by admission timer")
	}
	stale, clear := exchangeContext(owner, gate, cloud, time.Time{})
	defer clear()
	if stale.Err() == nil {
		t.Fatal("expired preflight was revived")
	}
	cancel()
	if ctx.Err() != context.Canceled {
		t.Fatal("lost cancellation after dispatch")
	}
}
