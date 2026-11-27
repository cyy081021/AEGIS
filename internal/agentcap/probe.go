package agentcap

import (
	"context"
	"errors"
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

// MCPCheck reports an observed stage of a short-lived process. A verified
// handshake does not by itself make a capability healthy.
type MCPCheck struct {
	Connection string
	Stage      string
	Resource   string
	Healthy    bool
}

func ProbeMCPKey(ctx context.Context, key string) bool {
	return InspectMCP(ctx, key).Healthy
}

// InspectMCP uses the production transport and validates a fixed no-side-effect
// result. It sends neither project data nor a caller-supplied tool argument.
func InspectMCP(ctx context.Context, key string) MCPCheck {
	check := MCPCheck{Connection: "not_probed", Stage: "admission", Resource: "not_applicable"}
	if _, ok := toolForKey(key); !ok {
		return check
	}
	if key == DigestKey {
		check.Resource = "unchecked"
	}
	if err := takeProbeSlot(ctx); err != nil {
		check.Connection = connectionFailure(err, check.Connection)
		return check
	}
	defer func() { <-mcpProbeSlots }()
	check.Stage = "handshake"
	err := localMCP(ctx, func(session *mcpSession) error {
		check.Connection, check.Stage = "verified", "tool_catalog"
		tool, err := session.selectTool(key)
		if err != nil {
			return err
		}
		if key == DigestKey {
			check.Stage = "resource"
			if _, err := session.readDigestSkill(); err != nil {
				check.Resource = "unavailable"
				if errors.Is(err, errSkillIntegrity) {
					check.Resource = "integrity_failed"
				}
				return err
			}
			check.Resource = "verified"
		}
		check.Stage = "fixture"
		const fixture = "alpha beta"
		data, err := session.invoke(tool, key, fixture)
		if err != nil {
			return err
		}
		expected := map[string]string{
			WordsKey:  `{"words":2}`,
			LinesKey:  `{"lines":1}`,
			DigestKey: `{"sha256":"1a989ea86150171c687b0727f218eedbb94c4665a7da9b0add1bf5de607f2bf1","bytes":10}`,
		}
		if string(data) != expected[key] {
			return ErrUnavailable
		}
		check.Stage = "cleanup"
		return nil
	})
	if err != nil {
		check.Connection = connectionFailure(err, check.Connection)
		return check
	}
	check.Stage, check.Healthy = "complete", true
	return check
}

// ReadDigestSkill admits exactly one embedded, hash-pinned resource. No
// tools/call request is generated on this path.
func ReadDigestSkill(ctx context.Context) (SkillResource, error) {
	if err := takeProbeSlot(ctx); err != nil {
		return SkillResource{}, err
	}
	defer func() { <-mcpProbeSlots }()
	var resource SkillResource
	err := localMCP(ctx, func(session *mcpSession) error {
		if _, err := session.selectTool(DigestKey); err != nil {
			return err
		}
		var err error
		resource, err = session.readDigestSkill()
		return err
	})
	if err != nil {
		return SkillResource{}, err
	}
	return resource, nil
}

func takeProbeSlot(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case mcpProbeSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func connectionFailure(err error, prior string) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errMCPDisconnected):
		return "disconnected"
	case errors.Is(err, errMCPHandshake):
		return "handshake_failed"
	default:
		return prior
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
