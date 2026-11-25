//go:build !linux

package execution

import (
	"errors"
	"os"
)

func stageFile(dir string) (*os.File, error) {
	return nil, errors.New("anonymous staging requires Linux")
}
