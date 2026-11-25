//go:build integration

package integration

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

type executorFunc func(context.Context, string) (string, error)

func (f executorFunc) Execute(ctx context.Context, body string) (string, error) { return f(ctx, body) }

// Hold execution open while operator and membership changes commit. The
// terminal write must recheck both fences after returning from the executor.
func TestMidExecutionChanges(t *testing.T) {
	db, err := sql.Open("postgres", os.Getenv("AEGIS_FIXTURE_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	owner := platform.WithActor(ctx, "fixture-owner")
	ed := platform.WithActor(ctx, "fixture-ed")
	c := catalog.Store{DB: db}
	s := workflow.Store{DB: db}
	p, err := c.CreateProject(owner, "execution interleave")
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.AddMaterial(owner, p, "seed", "body")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"cancel", "downgrade", "failure", "shutdown"} {
		t.Run(mode, func(t *testing.T) {
			if err := c.Grant(owner, p, "fixture-ed", "editor"); err != nil {
				t.Fatal(err)
			}
			j, err := s.Enqueue(owner, p, m)
			if err != nil {
				t.Fatal(err)
			}
			lease, err := s.Claim(ed, p, j)
			if err != nil {
				t.Fatal(err)
			}
			entered := make(chan struct{})
			release := make(chan struct{})
			done := make(chan error, 1)
			execCtx, stop := context.WithCancel(ed)
			defer stop()
			failure := errors.New("fixture failure")
			go func() {
				done <- s.Complete(execCtx, p, j, lease.Attempt, executorFunc(func(ctx context.Context, _ string) (string, error) {
					close(entered)
					select {
					case <-ctx.Done():
						return "", ctx.Err()
					case <-release:
					}
					if mode == "failure" {
						return "", failure
					}
					return "fixture", nil
				}))
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			var wantErr error
			var state string
			switch mode {
			case "cancel":
				err = s.Transition(owner, p, j, 1, "cancel")
				wantErr = platform.ErrConflict
				state = "cancelled"
			case "downgrade":
				err = c.Grant(owner, p, "fixture-ed", "viewer")
				wantErr = platform.ErrForbidden
				state = "running"
			case "failure":
				wantErr = failure
				state = "failed"
			case "shutdown":
				stop()
				wantErr = context.Canceled
				state = "running"
			}
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			if got := <-done; !errors.Is(got, wantErr) {
				t.Fatalf("completion = %v, want %v", got, wantErr)
			}
			got, err := s.Get(owner, p, j)
			if err != nil || got.State != state || got.Result != "" {
				t.Fatalf("job %+v err %v", got, err)
			}
		})
	}
}
