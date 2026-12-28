// Command http_probe performs one bounded HTTP request and reports facts.
//
// It is the first probe that is not one of the historical fixtures: the runner
// learns about it only from its declaration, so adding it required no change to
// the sandbox dispatcher.
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

type request struct {
	URL                  string            `json:"url"`
	Method               string            `json:"method"`
	TimeoutMS            int               `json:"timeout_ms"`
	Allow                []string          `json:"allow"`
	Headers              map[string]string `json:"headers,omitempty"`
	Body                 string            `json:"body,omitempty"`
	ResponseBodyContract string            `json:"response_body_contract,omitempty"`
}

type observation struct {
	URL                  string            `json:"url"`
	Method               string            `json:"method"`
	Status               int               `json:"status"`
	Headers              map[string]string `json:"headers"`
	BodyBytes            int               `json:"body_bytes"`
	BodySHA256           string            `json:"body_sha256"`
	Truncated            bool              `json:"body_truncated"`
	Location             string            `json:"location,omitempty"`
	Error                string            `json:"error,omitempty"`
	ResponseBodyContract *string           `json:"response_body_contract,omitempty"`
	ResponseBodyBase64   *string           `json:"response_body_base64,omitempty"`
	ResponseBodyUTF8     *string           `json:"response_body_utf8,omitempty"`
	BodyComplete         *bool             `json:"body_complete,omitempty"`
}

const (
	maxBody              = 64 << 10
	responseBodyLimit    = 1024
	responseBodyMaxURL   = 1024
	responseBodyContract = "http-response-body@1"
	maxInput             = 64 << 10
	maxRequestBody       = 4096
	maxRequestHeaders    = 8
	headerCap            = 12
)

func main() {
	// Fail closed: this tool reaches the network, so it must run under the
	// outbound-only sandbox before it reads anything.
	if r1fixture.HardenSelfNetwork() != nil {
		os.Exit(125)
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, maxInput+1))
	if err != nil || len(raw) > maxInput {
		os.Exit(125)
	}
	var req request
	if json.Unmarshal(raw, &req) != nil {
		os.Exit(2)
	}
	if !validResponseBodyContract(req.ResponseBodyContract) {
		os.Exit(2)
	}
	if req.ResponseBodyContract == responseBodyContract && len(req.URL) > responseBodyMaxURL {
		os.Exit(2)
	}
	target, err := url.Parse(req.URL)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") ||
		target.Host == "" || target.User != nil {
		os.Exit(2)
	}
	// Scope is checked before any network call. An empty scope is not a
	// permission, it is a missing authorisation, so it fails closed.
	if !inScope(target, req.Allow) {
		fmt.Fprintf(os.Stderr, "target %s is outside the declared scope\n", target.Host)
		os.Exit(2)
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !allowedHTTPMethod(method) {
		os.Exit(2)
	}
	if req.Body != "" && (!methodAllowsBody(method) || len(req.Body) > maxRequestBody || !utf8.ValidString(req.Body)) {
		os.Exit(2)
	}
	if !validRequestHeaders(req.Headers) {
		os.Exit(2)
	}
	timeout := req.TimeoutMS
	if timeout < 100 || timeout > 5000 {
		timeout = 2000
	}
	client := &http.Client{
		Timeout: time.Duration(timeout) * time.Millisecond,
		// A redirect is a fact, not a reason to follow.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	out := observation{URL: req.URL, Method: method, Headers: map[string]string{}}
	request, err := buildRequest(method, target, req.Headers, req.Body)
	if err != nil {
		os.Exit(2)
	}
	resp, err := client.Do(request)
	if err != nil {
		out.Error = boundedError(err)
		emit(out)
		return
	}
	defer resp.Body.Close()
	out.Status = resp.StatusCode
	for _, name := range []string{
		"content-type", "location", "www-authenticate", "set-cookie",
		"x-frame-options", "content-security-policy",
		"x-wp-nonce", "cache-control", "vary",
		"access-control-allow-origin", "access-control-allow-credentials",
	} {
		if len(out.Headers) >= headerCap {
			break
		}
		if value := resp.Header.Get(name); value != "" {
			if req.ResponseBodyContract == responseBodyContract {
				value = boundedField(value, 128)
			}
			out.Headers[name] = value
		}
	}
	if resp.Header.Get("location") != "" {
		out.Location = resp.Header.Get("location")
		if req.ResponseBodyContract == responseBodyContract {
			out.Location = boundedField(out.Location, 128)
		}
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	out.BodyBytes = len(body)
	if len(body) > maxBody {
		out.Truncated = true
		body = body[:maxBody]
		out.BodyBytes = maxBody
	}
	sum := sha256.Sum256(body)
	out.BodySHA256 = hex.EncodeToString(sum[:])
	if req.ResponseBodyContract == responseBodyContract {
		captured := body
		if len(captured) > responseBodyLimit {
			captured = captured[:responseBodyLimit]
		}
		encoded := base64.StdEncoding.EncodeToString(captured)
		capturedSum := sha256.Sum256(captured)
		capturedDigest := hex.EncodeToString(capturedSum[:])
		complete := readErr == nil && len(body) <= responseBodyLimit
		contract := responseBodyContract
		out.ResponseBodyContract = &contract
		out.BodyBytes = len(captured)
		out.BodySHA256 = capturedDigest
		out.ResponseBodyBase64 = &encoded
		out.BodyComplete = &complete
		if utf8.Valid(captured) {
			text := string(captured)
			out.ResponseBodyUTF8 = &text
		}
		if len(body) > responseBodyLimit {
			truncated := true
			out.Truncated = truncated
		}
	}
	if readErr != nil && out.Error == "" {
		out.Error = "body read interrupted"
	}
	emit(out)
}

func validResponseBodyContract(contract string) bool {
	return contract == "" || contract == responseBodyContract
}

func allowedHTTPMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func methodAllowsBody(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func buildRequest(method string, target *url.URL, headers map[string]string, body string) (*http.Request, error) {
	var bodyReader io.Reader
	if methodAllowsBody(method) && body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, target.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "aegis-http-probe/1")
	hasContentType := false
	for name, value := range headers {
		if strings.EqualFold(name, "content-type") {
			hasContentType = true
		}
		req.Header.Set(name, value)
	}
	if methodAllowsBody(method) && body != "" && !hasContentType {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return req, nil
}

func validRequestHeaders(headers map[string]string) bool {
	if len(headers) > maxRequestHeaders {
		return false
	}
	for name, value := range headers {
		if name == "" || len(name) > 64 || len(value) > 8192 {
			return false
		}
		if strings.EqualFold(name, "host") || strings.EqualFold(name, "content-length") || strings.EqualFold(name, "transfer-encoding") {
			return false
		}
		if !validHeaderFieldName(name) || !validHeaderFieldValue(value) {
			return false
		}
	}
	return true
}

func validHeaderFieldName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		default:
			return false
		}
	}
	return true
}

func validHeaderFieldValue(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\t' || c >= 0x20 && c != 0x7f {
			continue
		}
		return false
	}
	return true
}

// inScope accepts an exact host:port, a bare host (any port) and a leading
// "*." suffix. Anything else is outside the declared scope.
func inScope(target *url.URL, allow []string) bool {
	host := strings.ToLower(target.Hostname())
	port := target.Port()
	if port == "" {
		if target.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	hostPort := net.JoinHostPort(host, port)
	for _, raw := range allow {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "" {
			continue
		}
		if entry == hostPort || entry == host {
			return true
		}
		if strings.HasPrefix(entry, "*.") && strings.HasSuffix(host, entry[1:]) {
			return true
		}
	}
	return false
}

func boundedError(err error) string {
	text := err.Error()
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

func boundedField(value string, limit int) string {
	if len(value) > limit {
		return value[:limit]
	}
	return value
}

func emit(out observation) {
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(125)
	}
}
