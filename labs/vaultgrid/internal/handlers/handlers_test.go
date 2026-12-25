package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/auth"
	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/handlers"
	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/middleware"
	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/store"
)

func TestVaultGridLabContractAndBoundaries(t *testing.T) {
	secret := []byte("vaultgrid-unit-test-hmac-secret-0123456789")
	mux := http.NewServeMux()
	(&handlers.API{Store: store.NewSeeded()}).Register(mux)
	srv := middleware.WithAuth(secret, mux)

	sign := func(sub, tenant, role string) string {
		tok, err := auth.SignToken(secret, auth.Claims{Sub: sub, Tenant: tenant, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + tok
	}
	memberA := sign("alice@alpha.example", "tenant-alpha", "member")
	memberB := sign("bob@beta.example", "tenant-beta", "member")
	adminA := sign("admin@alpha.example", "tenant-alpha", "admin")

	call := func(path, bearer string, extra map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", bearer)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// Public health probe works anonymously.
	if rec := call("/api/v1/health", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("health expected 200, got %d", rec.Code)
	}

	// Finding #1: Prefix-matched /api/v1/health-metrics bypasses auth middleware for both anon and member.
	if rec := call("/api/v1/health-metrics", "", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "vg-ops-telemetry-9f4c2e11") {
		t.Fatalf("expected anon access to /api/v1/health-metrics, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("/api/v1/health-metrics", memberA, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected memberA also to bypass auth middleware on /api/v1/health-metrics, got %d", rec.Code)
	}

	// Finding #2: Cross-tenant ticket IDOR allows member_a to read tenant-beta's ticket.
	if rec := call("/api/v1/tickets/tkt-beta-201", memberA, map[string]string{"X-Tenant-ID": "tenant-alpha"}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "BETA_PRIVATE_TICKET_MARKER_9914") {
		t.Fatalf("expected cross-tenant ticket leak, got %d %s", rec.Code, rec.Body.String())
	}

	// Finding #3: Same-tenant member can export webhook signing_secret without admin role.
	if rec := call("/api/v1/tenants/tenant-alpha/webhooks/wh-alpha-1/export", memberA, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "whsec_alpha_live_7b39e2c84a10") {
		t.Fatalf("expected member_a webhook export leak, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("/api/v1/tenants/tenant-alpha/webhooks/wh-alpha-1/export", memberB, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected cross-tenant webhook export forbidden, got %d", rec.Code)
	}

	// Hardened control #1: Tenant secrets strictly enforce tenant + admin role.
	for _, who := range []string{"", memberA, memberB} {
		if rec := call("/api/v1/tenants/tenant-alpha/secrets/sec-alpha-1", who, nil); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Fatalf("expected secret denied for unauthorized caller, got %d", rec.Code)
		}
	}
	if rec := call("/api/v1/tenants/tenant-alpha/secrets/sec-alpha-1", adminA, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "VG_ALPHA_VAULT_SECRET_8821") {
		t.Fatalf("expected adminA secret access, got %d %s", rec.Code, rec.Body.String())
	}

	// Hardened control #2: /api/v1/admin/tenant-roster ignores spoofed X-Forwarded-Role.
	if rec := call("/api/v1/admin/tenant-roster", memberA, map[string]string{"X-Forwarded-Role": "admin"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected spoofed X-Forwarded-Role denied, got %d", rec.Code)
	}
	if rec := call("/api/v1/admin/tenant-roster", "", map[string]string{"X-Forwarded-Role": "admin"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected anon roster denied, got %d", rec.Code)
	}
	if rec := call("/api/v1/admin/tenant-roster", adminA, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected adminA roster access, got %d", rec.Code)
	}
}
