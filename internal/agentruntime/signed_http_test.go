package agentruntime

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSignedHTTPReceipt(t *testing.T) {
	pin, _, _ := ResultContract(DocumentReview)
	draft := `{"status":"complete","summary":"The threshold is 48 crates.","citations":[1]}`
	body, err := json.Marshal(map[string]any{
		"model": "fixture", "choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]string{"content": draft},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	oversize := strings.Repeat("x", InlineResponseBytes+32)
	for _, tc := range []struct {
		name, contentType, body, bodyState, errorClass string
		code, seen, captured                           int
		truncated, valid                               bool
	}{
		{"legal 200", "application/json", string(body), "complete", "", 200, len(body), len(body), false, true},
		{"invalid 200", "application/json", "{}", "complete", "invalid_output", 200, 2, 2, false, false},
		{"non-200 with valid-shaped body", "application/json; charset=utf-8", string(body), "complete", "service_error", 503, len(body), len(body), false, false},
		{"non-200 body not read", "text/plain", "not captured", "not_read", "service_error", 503, 0, 0, false, false},
		{"200 truncated", "application/json", "partial", "transport_incomplete", "transport_error", 200, 7, 7, true, false},
		{"200 above limit", "application/json", oversize, "receive_limit", "invalid_output", 200, InlineResponseBytes + 1, InlineResponseBytes, false, false},
		{"non-200 declared above limit", "application/json", oversize, "not_read", "service_error", 503, 0, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("X-AEGIS-Invocation-ID") != "71" {
					t.Errorf("unexpected Invocation header")
				}
				w.Header().Set("Content-Type", tc.contentType)
				declared := len(tc.body)
				if tc.truncated {
					declared += 20
				}
				w.Header().Set("Content-Length", strconv.Itoa(declared))
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			p := &localModel{model: "fixture", endpoint: srv.URL, client: srv.Client()}
			reply, err := p.ExchangeSignedReference(context.Background(), 71, []byte(`{}`), pin, 1)
			if (err == nil) != tc.valid || reply.SignedHTTP == nil {
				t.Fatalf("call error=%v, receipt=%+v", err, reply.SignedHTTP)
			}
			r := reply.SignedHTTP
			if r.StatusCode != tc.code || r.BodyStatus != tc.bodyState || r.ErrorClass != tc.errorClass ||
				r.BytesSeen != int64(tc.seen) || r.BodyBytes != int64(tc.captured) || string(r.Body) != tc.body[:tc.captured] {
				t.Fatalf("status=%d body_state=%s error_class=%s seen=%d captured=%d", r.StatusCode, r.BodyStatus, r.ErrorClass, r.BytesSeen, r.BodyBytes)
			}
			if r.BodyStatus == "not_read" && r.SHA256 != "" || r.BodyStatus != "not_read" && r.SHA256 != hash(r.Body) {
				t.Fatal("unexpected body digest")
			}
			revalidated, err := p.RevalidateSignedResponse(pin, 1, *r)
			if (err == nil) != tc.valid || tc.valid && string(revalidated.Draft) != string(reply.Draft) {
				t.Fatalf("revalidation error=%v, draft=%s", err, revalidated.Draft)
			}
			if tc.valid {
				damaged := *r
				damaged.Body = append([]byte(nil), r.Body...)
				damaged.Body[len(damaged.Body)-1] ^= 1
				if _, err = p.RevalidateSignedResponse(pin, 1, damaged); err == nil {
					t.Fatal("accepted a corrupted response")
				}
			}
			if calls.Load() != 1 {
				t.Fatal("revalidation sent HTTP")
			}
			if tc.code != http.StatusOK {
				old, err := p.Exchange(context.Background(), 71, []byte(`{}`), pin, 1)
				if !IsServiceError(err) || old.SignedHTTP != nil || len(old.Envelope) != 0 || old.BytesSeen != 0 {
					t.Fatalf("ordinary HTTP path changed: %+v %v", old, err)
				}
			}
		})
	}
}

func TestSignedHTTPReceiptWithoutResponse(t *testing.T) {
	pin, _, _ := ResultContract(DocumentReview)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}))
	defer srv.Close()
	p := &localModel{model: "fixture", endpoint: srv.URL, client: srv.Client()}
	reply, err := p.ExchangeSignedReference(context.Background(), 72, []byte(`{}`), pin, 1)
	if err == nil || reply.SignedHTTP == nil || reply.SignedHTTP.BodyStatus != "no_response" ||
		reply.SignedHTTP.ErrorClass != "transport_error" || reply.SignedHTTP.StatusCode != 0 ||
		reply.SignedHTTP.SHA256 != "" || len(reply.SignedHTTP.Body) != 0 {
		t.Fatalf("invented receipt: %+v, %v", reply.SignedHTTP, err)
	}
}
