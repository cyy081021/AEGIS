package coreb

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

type diagnosticSQLError struct{ code string }

func (e diagnosticSQLError) Error() string    { return "sensitive database detail" }
func (e diagnosticSQLError) SQLState() string { return e.code }

func TestDispatchErrorClassUsesSafeCategoriesAndSQLState(t *testing.T) {
	for _, tc := range []struct {
		err         error
		want, state string
	}{
		{context.DeadlineExceeded, "deadline_exceeded", "none"},
		{context.Canceled, "cancelled", "none"},
		{platform.ErrForbidden, "forbidden", "none"},
		{platform.ErrConflict, "conflict", "none"},
		{platform.ErrInvalid, "invalid", "none"},
		{diagnosticSQLError{"55P03"}, "coreb.diagnosticSQLError", "55P03"},
		{diagnosticSQLError{"secret"}, "coreb.diagnosticSQLError", "none"},
	} {
		got, state := dispatchErrorClass(tc.err)
		if got != tc.want || state != tc.state {
			t.Fatalf("dispatchErrorClass(%T)=(%q,%q), want (%q,%q)", tc.err, got, state, tc.want, tc.state)
		}
	}
}

func TestDispatchTraceRedactsRawErrorAndRequest(t *testing.T) {
	var out bytes.Buffer
	prior := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(prior)
	ctx, trace := startDispatchTrace(context.Background(), pending{project: 7, conversation: 8, invocation: 9})
	dispatchStage(ctx, "preflight")
	trace.finish(ctx, errors.New("credential=private-token body=private-request"))
	got := out.String()
	for _, safe := range []string{"coreb_dispatch", "project=7", "conversation=8", "invocation=9", "stage=preflight", "outcome=error", "error_class=*errors.errorString", "sqlstate=none"} {
		if !strings.Contains(got, safe) {
			t.Fatalf("missing safe diagnostic %q in %q", safe, got)
		}
	}
	for _, secret := range []string{"private-token", "private-request", "credential=", "body="} {
		if strings.Contains(got, secret) {
			t.Fatalf("diagnostic leaked %q", secret)
		}
	}
}
