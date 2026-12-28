package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func testHTTPExperimentContract() HTTPExperimentContract {
	return HTTPExperimentContract{
		Contract:       HTTPExperimentContractName,
		BaseURL:        "http://127.0.0.1:18080",
		Allow:          []string{"127.0.0.1:18080"},
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE"},
		IdentityPool: &workflow.ArtifactBinding{
			Kind: "artifact", Role: "identity_pool", ID: 9, Version: 1, SHA256: strings.Repeat("a", 64),
		},
		IdentityNames: []string{"anon", "subscriber", "editor", "admin"},
		TimeoutMS:     5000,
	}
}

func TestHTTPExperimentValidationAndBoundary(t *testing.T) {
	c := testHTTPExperimentContract()
	p := Plan{
		ResultProfile:         agentruntime.ResearchStep,
		ControlInputsContract: FixedControlInputsContract,
		Tools: []ToolPlan{{
			Control:        "wp_matrix",
			Tool:           "authz-matrix",
			Version:        "probe@1",
			HTTPExperiment: &c,
			Inputs: []workflow.ArtifactBinding{
				{Kind: "artifact", Role: "program", ID: 1, Version: 1, SHA256: strings.Repeat("1", 64)},
				{Kind: "artifact", Role: "protocol", ID: 2, Version: 1, SHA256: strings.Repeat("2", 64)},
				{Kind: "artifact", Role: "target", ID: 3, Version: 1, SHA256: strings.Repeat("3", 64)},
			},
		}},
	}
	if err := p.validateHTTPExperiments(); err != nil {
		t.Fatalf("valid http-experiment plan rejected: %v", err)
	}

	// BaseURL not covered by allow list must fail closed.
	badScope := c
	badScope.Allow = []string{"example.com:80"}
	p.Tools[0].HTTPExperiment = &badScope
	if err := p.validateHTTPExperiments(); err == nil {
		t.Fatal("accepted BaseURL outside allow list")
	}

	// Unknown method in contract must fail closed.
	badMethod := c
	badMethod.AllowedMethods = []string{"GET", "TRACE"}
	p.Tools[0].HTTPExperiment = &badMethod
	if err := p.validateHTTPExperiments(); err == nil {
		t.Fatal("accepted TRACE method in contract")
	}
}

func TestHTTPExperimentDecodeAndSealedIdentityInjection(t *testing.T) {
	c := testHTTPExperimentContract()
	pool := sealedIdentityPool{Identities: map[string]map[string]string{
		"anon":       {},
		"subscriber": {"Cookie": "wordpress_logged_in=SECRET_SUB", "X-WP-Nonce": "old-nonce"},
		"admin":      {"Cookie": "wordpress_logged_in=SECRET_ADMIN", "X-WP-Nonce": "admin-nonce"},
	}}

	// Valid multi-identity POST with safe model headers overriding X-WP-Nonce.
	var args map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{
		"method": "POST",
		"path": "/wp-json/wp/v2/posts",
		"query": "context=edit",
		"headers": {"Content-Type": "application/json", "X-WP-Nonce": "fresh-nonce"},
		"body": "{\"title\":\"probe\"}",
		"identities": ["anon", "subscriber", "admin"]
	}`), &args)
	req, canonical, err := decodeHTTPExperiment("authz-matrix", c, args)
	if err != nil {
		t.Fatalf("valid authz-matrix experiment rejected: %v", err)
	}
	if strings.Contains(string(canonical), "SECRET_") {
		t.Fatalf("canonical request unexpectedly contains secret: %s", canonical)
	}
	targetBytes, err := buildHTTPExperimentTarget("authz-matrix", c, req, pool)
	if err != nil {
		t.Fatalf("build target failed: %v", err)
	}
	var target struct {
		URL        string `json:"url"`
		Method     string `json:"method"`
		Body       string `json:"body"`
		Identities []struct {
			Name    string            `json:"name"`
			Headers map[string]string `json:"headers"`
		} `json:"identities"`
	}
	if err := json.Unmarshal(targetBytes, &target); err != nil {
		t.Fatal(err)
	}
	if target.URL != "http://127.0.0.1:18080/wp-json/wp/v2/posts?context=edit" || target.Method != "POST" || len(target.Identities) != 3 {
		t.Fatalf("unexpected target: %s", targetBytes)
	}
	if target.Identities[1].Headers["Cookie"] != "wordpress_logged_in=SECRET_SUB" || target.Identities[1].Headers["X-WP-Nonce"] != "fresh-nonce" {
		t.Fatalf("sealed cookie or merged nonce wrong: %+v", target.Identities[1].Headers)
	}

	// Reject smuggling, traversal, unknown identity, body on GET, forged Cookie/Host/Authorization.
	for _, badJSON := range []string{
		`{"path":"http://evil.com/steal","identities":["anon","admin"]}`,
		`{"path":"/wp-json/../secret","identities":["anon","admin"]}`,
		`{"path":"/wp-json/wp/v2/posts","method":"GET","body":"x=1","identities":["anon","admin"]}`,
		`{"path":"/wp-json/wp/v2/posts","headers":{"Cookie":"forged=1"},"identities":["anon","admin"]}`,
		`{"path":"/wp-json/wp/v2/posts","headers":{"Host":"evil.com"},"identities":["anon","admin"]}`,
		`{"path":"/wp-json/wp/v2/posts","headers":{"Authorization":"Bearer leak"},"identities":["anon","admin"]}`,
		`{"path":"/wp-json/wp/v2/posts","identities":["anon","ghost"]}`,
		`{"path":"/wp-json/wp/v2/posts","identities":["anon"]}`,
		`{"path":"/wp-json/wp/v2/posts","method":"PATCH","identities":["anon","admin"]}`,
	} {
		var bad map[string]json.RawMessage
		_ = json.Unmarshal([]byte(badJSON), &bad)
		if _, _, err := decodeHTTPExperiment("authz-matrix", c, bad); err == nil {
			t.Fatalf("invalid experiment accepted: %s", badJSON)
		}
	}

	// Natural inline query in path and leading "?" in query normalize cleanly.
	var inlineArgs map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"method":"GET","path":"/wp-admin/admin-ajax.php?action=rest-nonce","identity":"subscriber"}`), &inlineArgs)
	inlineReq, _, err := decodeHTTPExperiment("http-probe", c, inlineArgs)
	if err != nil || inlineReq.Path != "/wp-admin/admin-ajax.php" || inlineReq.Query != "action=rest-nonce" {
		t.Fatalf("inline query normalization failed: %+v %v", inlineReq, err)
	}
	var leadingQ map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"method":"GET","path":"/wp-json/wp/v2/posts","query":"?context=edit","identities":["anon","admin"]}`), &leadingQ)
	qReq, _, err := decodeHTTPExperiment("authz-matrix", c, leadingQ)
	if err != nil || qReq.Query != "context=edit" {
		t.Fatalf("leading ? normalization failed: %+v %v", qReq, err)
	}

	// Realistic sealed JWT > 512 bytes (e.g. 700 bytes) must be accepted for sealed identities.
	longJWT := "eyJhbGciOiJIUzI1NiJ9." + strings.Repeat("a", 650) + ".sig1234567890"
	jwtPool := sealedIdentityPool{Identities: map[string]map[string]string{
		"anon":       {},
		"subscriber": {"X-Auth": longJWT},
	}}
	var jwtArgs map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"method":"GET","path":"/api/settings","identities":["anon","subscriber"]}`), &jwtArgs)
	jwtReq, _, err := decodeHTTPExperiment("authz-matrix", c, jwtArgs)
	if err != nil {
		t.Fatalf("valid jwt authz-matrix decode failed: %v", err)
	}
	jwtTarget, err := buildHTTPExperimentTarget("authz-matrix", c, jwtReq, jwtPool)
	if err != nil {
		t.Fatalf("sealed 700-byte JWT was rejected: %v", err)
	}
	if !strings.Contains(string(jwtTarget), longJWT) {
		t.Fatalf("sealed JWT missing from derived target")
	}
}
