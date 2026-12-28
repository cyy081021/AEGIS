// Command authz_matrix sends the same request under two identities and reports
// what differed.
//
// It reports facts, not verdicts: whether the two responses are identical is a
// mechanical comparison, while "this is a vulnerability" remains a judgement for
// the research layer.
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
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

type identity struct {
	Name    string            `json:"name"`
	Headers map[string]string `json:"headers"`
}

type request struct {
	URL                  string     `json:"url"`
	Method               string     `json:"method"`
	TimeoutMS            int        `json:"timeout_ms"`
	Allow                []string   `json:"allow"`
	Body                 string     `json:"body,omitempty"`
	Identities           []identity `json:"identities"`
	ResponseBodyContract string     `json:"response_body_contract,omitempty"`
}

type result struct {
	Status             int      `json:"status"`
	BodyBytes          int      `json:"body_bytes"`
	BodySHA256         string   `json:"body_sha256"`
	Error              string   `json:"error,omitempty"`
	ResponseBodyBase64 *string  `json:"response_body_base64,omitempty"`
	ResponseBodyUTF8   *string  `json:"response_body_utf8,omitempty"`
	BodyTruncated      *bool    `json:"body_truncated,omitempty"`
	BodyComplete       *bool    `json:"body_complete,omitempty"`
	BodyKeys           []string `json:"body_keys,omitempty"`
}

type observation struct {
	URL                  string            `json:"url"`
	Method               string            `json:"method"`
	ResponseBodyContract *string           `json:"response_body_contract,omitempty"`
	Identities           map[string]result `json:"identities"`
	SameStatus           bool              `json:"same_status"`
	SameBody             bool              `json:"same_body"`
	SameBodyComplete     *bool             `json:"same_body_complete,omitempty"`
}

const (
	maxBody              = 64 << 10
	maxInput             = 64 << 10
	maxRequestBody       = 4096
	minIdentities        = 2
	maxIdentities        = 4
	responseBodyLimit    = 1024
	responseBodyMaxURL   = 1024
	responseBodyContract = "http-response-body@1"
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
	if !inScope(target, req.Allow) {
		fmt.Fprintf(os.Stderr, "target %s is outside the declared scope\n", target.Host)
		os.Exit(2)
	}
	if len(req.Identities) < minIdentities || len(req.Identities) > maxIdentities {
		fmt.Fprint(os.Stderr, "a matrix comparison needs between 2 and 4 identities\n")
		os.Exit(2)
	}
	seenNames := make(map[string]bool, len(req.Identities))
	for _, who := range req.Identities {
		if !validIdentity(who) {
			os.Exit(2)
		}
		if seenNames[who.Name] {
			fmt.Fprint(os.Stderr, "identity names must be distinct\n")
			os.Exit(2)
		}
		seenNames[who.Name] = true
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
	timeout := req.TimeoutMS
	if timeout < 100 || timeout > 5000 {
		timeout = 2000
	}
	client := &http.Client{
		Timeout:       time.Duration(timeout) * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	out := observation{URL: req.URL, Method: method, Identities: map[string]result{}}
	if req.ResponseBodyContract == responseBodyContract {
		contract := responseBodyContract
		out.ResponseBodyContract = &contract
	}
	for _, who := range req.Identities {
		out.Identities[who.Name] = attempt(client, method, target, who.Headers, req.Body, req.ResponseBodyContract == responseBodyContract)
	}
	first := out.Identities[req.Identities[0].Name]
	out.SameStatus = true
	out.SameBody = true
	allComplete := first.BodyComplete != nil && *first.BodyComplete
	for _, who := range req.Identities[1:] {
		cur := out.Identities[who.Name]
		if cur.Status != first.Status {
			out.SameStatus = false
		}
		if cur.BodySHA256 != first.BodySHA256 || cur.BodyBytes != first.BodyBytes {
			out.SameBody = false
		}
		if cur.BodyComplete == nil || !*cur.BodyComplete {
			allComplete = false
		}
	}
	if req.ResponseBodyContract == responseBodyContract {
		out.SameBodyComplete = &allComplete
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(125)
	}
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

func attempt(client *http.Client, method string, target *url.URL, headers map[string]string, reqBody string, includeBody bool) result {
	var bodyReader io.Reader
	if methodAllowsBody(method) && reqBody != "" {
		bodyReader = strings.NewReader(reqBody)
	}
	req, err := http.NewRequest(method, target.String(), bodyReader)
	if err != nil {
		os.Exit(2)
	}
	req.Header.Set("User-Agent", "aegis-authz-matrix/1")
	hasContentType := false
	for name, value := range headers {
		if strings.EqualFold(name, "content-type") {
			hasContentType = true
		}
		req.Header.Set(name, value)
	}
	if methodAllowsBody(method) && reqBody != "" && !hasContentType {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := client.Do(req)
	if err != nil {
		return result{Error: bounded(err.Error())}
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	legacyTruncated := len(body) > maxBody
	if len(body) > maxBody {
		body = body[:maxBody]
	}
	out := result{Status: resp.StatusCode, BodyBytes: len(body)}
	sum := sha256.Sum256(body)
	out.BodySHA256 = hex.EncodeToString(sum[:])
	if readErr != nil && out.Error == "" {
		out.Error = "body read interrupted"
	}
	if includeBody {
		captured := body
		if len(captured) > responseBodyLimit {
			captured = captured[:responseBodyLimit]
		}
		encoded := base64.StdEncoding.EncodeToString(captured)
		capturedSum := sha256.Sum256(captured)
		capturedDigest := hex.EncodeToString(capturedSum[:])
		truncated := legacyTruncated || len(body) > responseBodyLimit
		complete := readErr == nil && !truncated
		out.BodyBytes = len(captured)
		out.BodySHA256 = capturedDigest
		out.ResponseBodyBase64 = &encoded
		out.BodyTruncated = &truncated
		out.BodyComplete = &complete
		if utf8.Valid(captured) {
			text := string(captured)
			out.ResponseBodyUTF8 = &text
			// Naming the top-level keys lets a reader see which fields a given
			// identity received without re-reading the body, which is where two
			// runs attributed one identity's field to the other.
			out.BodyKeys = bodyKeys(captured)
		}
	}
	return out
}

// bodyKeys names the top-level members of a JSON object body, in a stable order,
// so a reader can tell which fields an identity received without re-reading it.
// A body that is not a JSON object has no keys.
func bodyKeys(body []byte) []string {
	var object map[string]json.RawMessage
	if json.Unmarshal(body, &object) != nil || object == nil {
		return nil
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func validResponseBodyContract(contract string) bool {
	return contract == "" || contract == responseBodyContract
}

func validIdentity(who identity) bool {
	if who.Name == "" || len(who.Name) > 32 || len(who.Headers) > 8 {
		return false
	}
	for name, value := range who.Headers {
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

func bounded(text string) string {
	if len(text) > 200 {
		return text[:200]
	}
	return text
}
