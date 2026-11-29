package coreb

import (
	"errors"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestSignedCaptureSeparatesObtainedAndRetainedBytes(t *testing.T) {
	for _, tt := range []struct {
		name       string
		status     int
		bodyStatus string
		body       string
		seen       int64
		kind       string
	}{
		{"complete", 200, "complete", `{"plain":"fixture"}`, 19, "complete"},
		{"headers", 503, "not_read", "", 0, "http_status_only"},
		{"interrupted", 200, "transport_incomplete", "part", 4, "transport_incomplete"},
		{"sentinel", 200, "receive_limit", "part", 5, "receive_limit"},
		{"fabricated headers", 0, "not_read", "", 0, ""},
		{"no captured sentinel", 200, "receive_limit", "part", 4, ""},
		{"length conflict", 200, "complete", "part", 5, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte(tt.body)
			receipt := agentruntime.SignedHTTPReceipt{StatusCode: tt.status, BodyStatus: tt.bodyStatus, Body: body,
				BytesSeen: tt.seen, BodyBytes: int64(len(body))}
			if tt.bodyStatus != "not_read" {
				receipt.SHA256 = requestHash(body)
			}
			got, err := signedCaptureKind(receipt)
			if got != tt.kind || (tt.kind == "" && !errors.Is(err, errSignedReceiptIntegrity)) || (tt.kind != "" && err != nil) {
				t.Fatalf("kind=%q, error=%v; want %q", got, err, tt.kind)
			}
		})
	}
}

func TestSignedHTTPDispositionCannotImplyPublication(t *testing.T) {
	for _, tt := range []struct {
		status     int
		bodyStatus string
		errorClass string
		wantState  string
	}{
		{200, "complete", "", ""},
		{200, "complete", "invalid_output", ""},
		{503, "complete", "service_error", "provider_error"},
		{503, "not_read", "service_error", "provider_error"},
		{502, "not_read", "transport_unknown", "unknown"},
		{200, "receive_limit", "invalid_output", "invalid_output"},
		{200, "transport_incomplete", "transport_error", "provider_error"},
		{200, "transport_incomplete", "timed_out", "timed_out"},
	} {
		got := classifySignedResponse(agentruntime.SignedHTTPReceipt{StatusCode: tt.status, BodyStatus: tt.bodyStatus, ErrorClass: tt.errorClass})
		if got.state != tt.wantState || len(got.draft) != 0 || (got.state != "" && got.validation != "not_run") {
			t.Fatalf("%+v: got %+v", tt, got)
		}
	}
}
