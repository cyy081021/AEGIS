// Command authz_matrix sends the same request under two identities and reports
// what differed.
//
// It reports facts, not verdicts: whether the two responses are identical is a
// mechanical comparison, while "this is a vulnerability" remains a judgement for
// the research layer.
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

type identity struct {
	Name    string            `json:"name"`
	Headers map[string]string `json:"headers"`
}

type request struct {
	URL        string     `json:"url"`
	Method     string     `json:"method"`
	TimeoutMS  int        `json:"timeout_ms"`
	Allow      []string   `json:"allow"`
	Identities []identity `json:"identities"`
}

type result struct {
	Status     int    `json:"status"`
	BodyBytes  int    `json:"body_bytes"`
	BodySHA256 string `json:"body_sha256"`
	Error      string `json:"error,omitempty"`
}

type observation struct {
	URL        string            `json:"url"`
	Method     string            `json:"method"`
	Identities map[string]result `json:"identities"`
	SameStatus bool              `json:"same_status"`
	SameBody   bool              `json:"same_body"`
}

const (
	maxBody  = 64 << 10
	maxInput = 16 << 10
)

func main() {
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
	if !inScope(target, req.Allow) {
		fmt.Fprintf(os.Stderr, "target %s is outside the declared scope\n", target.Host)
		os.Exit(2)
	}
	if len(req.Identities) != 2 {
		fmt.Fprint(os.Stderr, "a matrix comparison needs exactly two identities\n")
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
		Timeout:       time.Duration(timeout) * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	out := observation{URL: req.URL, Method: method, Identities: map[string]result{}}
	for _, who := range req.Identities {
		if !validIdentity(who) {
			os.Exit(2)
		}
		out.Identities[who.Name] = attempt(client, method, target, who.Headers)
	}
	first := req.Identities[0].Name
	second := req.Identities[1].Name
	a, b := out.Identities[first], out.Identities[second]
	out.SameStatus = a.Status == b.Status
	out.SameBody = a.BodySHA256 == b.BodySHA256 && a.BodyBytes == b.BodyBytes
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(125)
	}
}

func attempt(client *http.Client, method string, target *url.URL, headers map[string]string) result {
	req, err := http.NewRequest(method, target.String(), nil)
	if err != nil {
		os.Exit(2)
	}
	req.Header.Set("User-Agent", "aegis-authz-matrix/1")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return result{Error: bounded(err.Error())}
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if len(body) > maxBody {
		body = body[:maxBody]
	}
	out := result{Status: resp.StatusCode, BodyBytes: len(body)}
	sum := sha256.Sum256(body)
	out.BodySHA256 = hex.EncodeToString(sum[:])
	if readErr != nil && out.Error == "" {
		out.Error = "body read interrupted"
	}
	return out
}

func validIdentity(who identity) bool {
	if who.Name == "" || len(who.Name) > 32 || len(who.Headers) > 8 {
		return false
	}
	for name, value := range who.Headers {
		if name == "" || len(name) > 64 || len(value) > 512 {
			return false
		}
		if strings.ContainsAny(name, " \t\r\n:") || strings.ContainsAny(value, "\r\n") {
			return false
		}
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

func bounded(text string) string {
	if len(text) > 200 {
		return text[:200]
	}
	return text
}
