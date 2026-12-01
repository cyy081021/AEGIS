// Command http_probe performs one bounded HTTP request and reports facts.
//
// It is the first probe that is not one of the historical fixtures: the runner
// learns about it only from its declaration, so adding it required no change to
// the sandbox dispatcher.
package main

import (
	"crypto/sha256"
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

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

type request struct {
	URL       string   `json:"url"`
	Method    string   `json:"method"`
	TimeoutMS int      `json:"timeout_ms"`
	Allow     []string `json:"allow"`
}

type observation struct {
	URL        string            `json:"url"`
	Method     string            `json:"method"`
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	BodyBytes  int               `json:"body_bytes"`
	BodySHA256 string            `json:"body_sha256"`
	Truncated  bool              `json:"body_truncated"`
	Location   string            `json:"location,omitempty"`
	Error      string            `json:"error,omitempty"`
}

const (
	maxBody   = 64 << 10
	maxInput  = 8 << 10
	headerCap = 12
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
	if method != http.MethodGet && method != http.MethodHead {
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
	request, err := buildRequest(method, target)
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
	for _, name := range []string{"content-type", "location", "www-authenticate", "set-cookie", "x-frame-options", "content-security-policy"} {
		if len(out.Headers) >= headerCap {
			break
		}
		if value := resp.Header.Get(name); value != "" {
			out.Headers[name] = value
		}
	}
	if resp.Header.Get("location") != "" {
		out.Location = resp.Header.Get("location")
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
	if readErr != nil && out.Error == "" {
		out.Error = "body read interrupted"
	}
	emit(out)
}

func buildRequest(method string, target *url.URL) (*http.Request, error) {
	req, err := http.NewRequest(method, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "aegis-http-probe/1")
	return req, nil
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

func emit(out observation) {
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(125)
	}
}
