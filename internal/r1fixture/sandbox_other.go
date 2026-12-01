//go:build !linux || !amd64

package r1fixture

import "errors"

// Unsupported hosts fail closed; deployment fixtures are Linux amd64 only.
func HardenSelf() error { return errors.New("R.1 fixture sandbox requires Linux amd64") }

// HardenSelfNetwork fails closed on the same hosts as HardenSelf.
func HardenSelfNetwork() error { return errors.New("R.1 fixture sandbox requires Linux amd64") }
