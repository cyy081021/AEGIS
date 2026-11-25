package workflow

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const MaxWorkers = 8

type dispatcher interface {
	ClaimNext(context.Context) (Lease, error)
	Complete(context.Context, int64, int64, int64, Executor) error
}

// Each slot holds at most one lease at a time. Shutdown joins all slots;
// work interrupted before the terminal commit can be reclaimed after expiry.
func Dispatch(ctx context.Context, store dispatcher, slots int, exec Executor, onError func(error)) error {
	if slots < 0 || slots > MaxWorkers {
		return platform.ErrInvalid
	}
	ctx = platform.WithActor(ctx, SchedulerActor)
	var wg sync.WaitGroup
	for i := 0; i < slots; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				lease, err := store.ClaimNext(ctx)
				if err == nil {
					err = store.Complete(ctx, lease.ProjectID, lease.JobID, lease.Attempt, exec)
				}
				if ctx.Err() != nil {
					return
				}
				if err == nil {
					continue
				}
				if !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, platform.ErrConflict) {
					onError(err)
				}
				timer := time.NewTimer(100 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}()
	}
	wg.Wait()
	return nil
}
