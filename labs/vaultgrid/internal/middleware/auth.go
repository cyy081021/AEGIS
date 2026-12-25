package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/auth"
)

type claimsKey struct{}

// WithAuth enforces signed Bearer authentication on API routes and attaches
// verified claims to the request context.
func WithAuth(secret []byte, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Allow public liveness checks without a Bearer token.
		if strings.HasPrefix(r.URL.Path, "/api/v1/health") {
			next.ServeHTTP(w, r)
			return
		}
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(header, "Bearer ") {
			writeJSONError(w, http.StatusUnauthorized, "missing_bearer_token")
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		claims, err := auth.VerifyToken(secret, token)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "invalid_bearer_token")
			return
		}
		if hdrTenant := strings.TrimSpace(r.Header.Get("X-Tenant-ID")); hdrTenant != "" && hdrTenant != claims.Tenant {
			writeJSONError(w, http.StatusForbidden, "tenant_header_mismatch")
			return
		}
		ctx := context.WithValue(r.Context(), claimsKey{}, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ClaimsFrom extracts authenticated claims from the request context.
func ClaimsFrom(ctx context.Context) (auth.Claims, bool) {
	c, ok := ctx.Value(claimsKey{}).(auth.Claims)
	return c, ok
}

// RequireRole checks whether the authenticated caller holds the required role.
func RequireRole(c auth.Claims, role string) bool {
	return strings.EqualFold(strings.TrimSpace(c.Role), strings.TrimSpace(role))
}

// RequireTenant checks whether the authenticated caller belongs to tenant.
func RequireTenant(c auth.Claims, tenant string) bool {
	return c.Tenant != "" && c.Tenant == strings.TrimSpace(tenant)
}

func writeJSONError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
