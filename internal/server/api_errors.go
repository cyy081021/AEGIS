package server

import (
	"encoding/json"
	"net/http"
)

// Keep the v1 error string for earlier clients. New clients branch on code.
func writeAPIError(w http.ResponseWriter, status int) {
	writeAPIErrorReason(w, status, "")
}

func writeAPIErrorReason(w http.ResponseWriter, status int, reason string) {
	codes := map[int]string{
		400: "invalid_request", 401: "unauthenticated", 403: "forbidden", 404: "not_found",
		405: "method_not_allowed", 409: "conflict", 429: "capacity_exceeded", 503: "unavailable",
	}
	code := codes[status]
	if code == "" {
		code = "internal_error"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error     string `json:"error"`
		Code      string `json:"code"`
		Reason    string `json:"reason,omitempty"`
		RequestID string `json:"request_id,omitempty"`
	}{http.StatusText(status), code, reason, w.Header().Get("X-Request-Id")})
}

// The standard mux owns method matching and the Allow header. Translate its
// default text errors while preserving its ordinary redirects.
type unmatchedRouteWriter struct {
	http.ResponseWriter
	handled bool
}

func (w *unmatchedRouteWriter) WriteHeader(status int) {
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		w.handled = true
		writeAPIError(w.ResponseWriter, status)
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *unmatchedRouteWriter) Write(p []byte) (int, error) {
	if w.handled {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}
