package agentcap

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

func TestLocalFrameCap(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    string
		want error
	}{
		{"valid", "{\"id\":1}\n", nil},
		{"oversized", strings.Repeat(" ", 33000) + "{}\n", ErrUnavailable},
		{"truncated", "{\"id\":1}", ErrUnavailable},
		{"malformed", "{broken}\n", ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var msg rpcResponse
			err := readResponseFrame(bufio.NewReaderSize(strings.NewReader(tc.s), 32<<10), &msg)
			if tc.want == nil && err != nil {
				t.Fatalf("valid frame rejected: %v", err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("frame error %v, want wrapped %v", err, tc.want)
			}
		})
	}
}
