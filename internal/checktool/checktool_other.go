//go:build !linux

package checktool

import (
	"context"
	"errors"
	"os"
)

func New(path, digest string) (*Runner, error) {
	return nil, errors.New("checktool: Linux is required for pinned-fd execution")
}
func (r *Runner) Healthy() error { return errors.New("checktool: Linux is required") }
func (r *Runner) Close() error   { return nil }
func (r *Runner) run(ctx context.Context, input *os.File, expected string, paceMS int) Result {
	return Result{ExitCode: -1, Err: errors.New("checktool: Linux is required")}
}
