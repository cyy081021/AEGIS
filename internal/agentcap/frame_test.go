package agentcap

import (
	"bufio"
	"strings"
	"testing"
)

func TestLocalFrameCap(t *testing.T) {
	for _, tc := range []struct {
		s     string
		valid bool
	}{
		{"{\"id\":1}\n", true}, {strings.Repeat(" ", 33000) + "{}\n", false}, {"{}", false}, {"{broken}\n", false},
	} {
		var msg rpcResponse
		err := readResponseFrame(bufio.NewReaderSize(strings.NewReader(tc.s), 32<<10), &msg)
		if (err == nil) != tc.valid {
			t.Fatalf("frame %d bytes: %v", len(tc.s), err)
		}
	}
}
