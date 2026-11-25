package agentcap

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"
)

var mcpProbeSlots = make(chan struct{}, 2)

// ProbeMCP executes one fixed local stdio tool call and waits for the trusted
// archive-mcp child to exit. It sends no project snapshot or identity.
func ProbeMCP(ctx context.Context) bool {
	for _, key := range []string{WordsKey, DigestKey, LinesKey} {
		if !ProbeMCPKey(ctx, key) {
			return false
		}
	}
	return true
}

// ProbeMCPKey runs a deterministic operation-specific fixture through the
// real stdio MCP client and verifies its result before reporting readiness.
func ProbeMCPKey(ctx context.Context, key string) bool {
	select {
	case mcpProbeSlots <- struct{}{}:
		defer func() { <-mcpProbeSlots }()
	case <-ctx.Done():
		return false
	}
	fixture := "alpha beta"
	data, err := Run(ctx, key, fixture)
	if err != nil {
		return false
	}
	switch key {
	case WordsKey:
		var result struct {
			Words int `json:"words"`
		}
		return json.Unmarshal(data, &result) == nil && result.Words == 2
	case LinesKey:
		var result struct {
			Lines int `json:"lines"`
		}
		return json.Unmarshal(data, &result) == nil && result.Lines == 1
	case DigestKey:
		var result struct {
			SHA256 string `json:"sha256"`
			Bytes  int    `json:"bytes"`
		}
		return json.Unmarshal(data, &result) == nil && result.SHA256 == digestText(fixture) && result.Bytes == len(fixture)
	default:
		return false
	}
}

// ProbeModel checks only the deployment-selected numeric loopback endpoint.
// It never follows redirects, honors proxy variables, or accepts a request URL.
func ProbeModel(ctx context.Context) string {
	endpoint := os.Getenv("AEGIS_MODEL_ENDPOINT")
	if endpoint == "" {
		return "disabled"
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path != "/v1/chat/completions" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
		return "unavailable"
	}
	health := *u
	health.Path = "/health"
	health.RawPath = ""
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, ResponseHeaderTimeout: 400 * time.Millisecond,
		DialContext: func(c context.Context, network, address string) (net.Conn, error) {
			if network != "tcp" {
				return nil, context.Canceled
			}
			host, port, splitErr := net.SplitHostPort(address)
			ip := net.ParseIP(host)
			if splitErr != nil || ip == nil || !ip.IsLoopback() || host != u.Hostname() || port != u.Port() {
				return nil, context.Canceled
			}
			return (&net.Dialer{Timeout: 300 * time.Millisecond}).DialContext(c, network, address)
		}}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, health.String(), nil)
	if err != nil {
		return "unavailable"
	}
	resp, err := client.Do(req)
	if err != nil {
		return "unavailable"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return "ready"
	}
	return "unavailable"
}
