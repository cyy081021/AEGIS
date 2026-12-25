package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPBoundaryErrorDiagnosticsAndRedaction(t *testing.T) {
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	// 1. Internal error logs sanitized class & request_id without leaking Bearer token.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/projects/42/items", nil)
	req.Header.Set("Authorization", "Bearer TOP_SECRET_BEARER_TOKEN_12345")
	req.Header.Set("X-Request-Id", "req-diag-001")
	reqID := resolveRequestID(req)
	rec.Header().Set("X-Request-Id", reqID)
	failWithDiagnostic(rec, req, "GET /v1/projects/{project}/items", reqID, 12*time.Millisecond, errors.New("pq: password=SECRET_DB_PASS failed"))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["request_id"] != "req-diag-001" || body["code"] != "internal_error" {
		t.Fatalf("unexpected error payload: %+v", body)
	}
	logged := logBuf.String()
	if !strings.Contains(logged, "request_id=req-diag-001") || !strings.Contains(logged, "class=internal") {
		t.Fatalf("missing structured diagnostic log fields: %s", logged)
	}
	if strings.Contains(logged, "TOP_SECRET_BEARER_TOKEN_12345") || strings.Contains(logged, "SECRET_DB_PASS") ||
		strings.Contains(rec.Body.String(), "SECRET_DB_PASS") {
		t.Fatalf("secret leaked in response or diagnostic log: %s / %s", logged, rec.Body.String())
	}

	// 2. Context cancellation is classified as client_canceled, not unknown internal error.
	logBuf.Reset()
	rec2 := httptest.NewRecorder()
	failWithDiagnostic(rec2, req, "GET /v1/projects/{project}/items", "req-cancel-002", 5*time.Millisecond, context.Canceled)
	if !strings.Contains(logBuf.String(), "class=client_canceled") {
		t.Fatalf("expected class=client_canceled, got %s", logBuf.String())
	}

	// 3. DeadlineExceeded is classified as timeout -> 503 unavailable.
	logBuf.Reset()
	rec3 := httptest.NewRecorder()
	failWithDiagnostic(rec3, req, "GET /v1/projects/{project}/items", "req-timeout-003", 50*time.Millisecond, context.DeadlineExceeded)
	if rec3.Code != http.StatusServiceUnavailable || !strings.Contains(logBuf.String(), "class=timeout") {
		t.Fatalf("expected 503 + class=timeout, got code=%d log=%s", rec3.Code, logBuf.String())
	}
}
