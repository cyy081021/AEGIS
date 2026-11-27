package coreb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// The same text provider is used on every case. All three fixtures actually
// receive the request; only the HTTP error case has a service response.
func TestMeteredTransportFailureClassification(t *testing.T) {
	for _, tc := range []struct{ mode, state string }{{"http", "provider_error"}, {"typed-unknown", "unknown"}, {"lost", "unknown"}, {"timeout", "timed_out"}} {
		t.Run(tc.mode, func(t *testing.T) {
			var calls atomic.Int32
			entered := make(chan struct{})
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				close(entered)
				switch tc.mode {
				case "http":
					http.Error(w, "offline fixture", 503)
				case "typed-unknown":
					w.Header().Set(agentruntime.ProviderOutcomeHeader, "transport_unknown")
					http.Error(w, `{"error":{"type":"transport_unknown"}}`, http.StatusBadGateway)
				case "lost":
					conn, _, e := w.(http.Hijacker).Hijack()
					if e != nil {
						t.Errorf("hijack: %v", e)
						return
					}
					conn.Close()
				case "timeout":
					<-release
				}
			}))
			defer srv.Close()
			defer close(release)
			ps, e := agentruntime.NewProviders(srv.URL+"/v1/chat/completions", "fixture", false)
			if e != nil {
				t.Fatal(e)
			}
			p := ps["local"].(agentruntime.ContractProvider)
			pin, _, _ := agentruntime.ResultContract("experiment-draft")
			payload, e := p.PrepareContract([]byte(`[{"role":"user","content":"Count records."}]`), pin, 32, 17, 1)
			if e != nil {
				t.Fatal(e)
			}
			callCtx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			defer cancel()
			reply, e := p.Exchange(callCtx, 17, payload, pin, 1)
			select {
			case <-entered:
			default:
				t.Fatal("fixture did not receive the request")
			}
			if e == nil || failedInvocationState(e, true, false) != tc.state || len(reply.Draft) != 0 || calls.Load() != 1 {
				t.Fatalf("err %v state %s calls %d", e, failedInvocationState(e, true, false), calls.Load())
			}
			if tc.mode == "timeout" && !errors.Is(e, context.DeadlineExceeded) {
				t.Fatal(fmt.Sprint(e))
			}
		})
	}
}
