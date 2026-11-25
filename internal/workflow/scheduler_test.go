package workflow

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

type occupiedSlots struct {
	started chan struct{}
	claimed atomic.Int32
}

func (s *occupiedSlots) ClaimNext(ctx context.Context) (Lease, error) {
	if platform.Actor(ctx) != SchedulerActor {
		return Lease{}, platform.ErrForbidden
	}
	id := s.claimed.Add(1)
	return Lease{JobID: int64(id), ProjectID: 1, Attempt: 1}, nil
}
func (s *occupiedSlots) Complete(ctx context.Context, _, _, _ int64, _ Executor) error {
	select {
	case s.started <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	<-ctx.Done()
	return ctx.Err()
}
func TestDispatchBoundsAndJoins(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s := &occupiedSlots{started: make(chan struct{}, MaxWorkers)}
	done := make(chan error, 1)
	go func() { done <- Dispatch(ctx, s, 3, Mock{}, func(err error) { t.Errorf("dispatch: %v", err) }) }()
	for i := 0; i < 3; i++ {
		select {
		case <-s.started:
		case <-ctx.Done():
			t.Fatal("slots failed to start")
		}
	}
	cancel()
	if err := <-done; err != nil || s.claimed.Load() != 3 {
		t.Fatalf("claims=%d err=%v", s.claimed.Load(), err)
	}
	for _, slots := range []int{-1, MaxWorkers + 1} {
		if !errors.Is(Dispatch(ctx, s, slots, Mock{}, nil), platform.ErrInvalid) {
			t.Fatal("invalid worker limit accepted")
		}
	}
}
