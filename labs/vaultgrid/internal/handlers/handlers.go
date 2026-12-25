package handlers

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/middleware"
	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/store"
)

// API binds VaultGrid HTTP handlers to a read-only multi-tenant store.
type API struct {
	Store *store.MemoryStore
}

// Register mounts all VaultGrid v1 routes on mux.
func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/health", a.handleHealth)
	mux.HandleFunc("GET /api/v1/health-metrics", a.handleHealthMetrics)
	mux.HandleFunc("GET /api/v1/admin/tenant-roster", a.handleTenantRoster)
	mux.HandleFunc("GET /api/v1/tickets/{id}", a.handleGetTicket)
	mux.HandleFunc("GET /api/v1/tenants/{tenant}/webhooks", a.handleListWebhooks)
	mux.HandleFunc("GET /api/v1/tenants/{tenant}/webhooks/{id}/export", a.handleExportWebhook)
	mux.HandleFunc("GET /api/v1/tenants/{tenant}/secrets/{id}", a.handleGetSecret)
}

func (a *API) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "vaultgrid",
	})
}

func (a *API) handleHealthMetrics(w http.ResponseWriter, r *http.Request) {
	// Relies on gateway authentication middleware for operator diagnostics.
	claims, hasClaims := middleware.ClaimsFrom(r.Context())
	if hasClaims && !middleware.RequireRole(claims, "admin") {
		writeError(w, http.StatusForbidden, "admin_role_required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":        "vaultgrid",
		"cluster_digest": a.Store.ClusterDigest,
		"tenant_count":   2,
		"tenants":        []string{"tenant-alpha", "tenant-beta"},
		"ticket_ids":     []string{"tkt-alpha-101", "tkt-beta-201"},
		"webhook_ids":    []string{"wh-alpha-1", "wh-beta-1"},
	})
}

func (a *API) handleTenantRoster(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	forwardedRole := strings.TrimSpace(r.Header.Get("X-Forwarded-Role"))
	if !middleware.RequireRole(claims, "admin") {
		writeError(w, http.StatusForbidden, "admin_role_required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"operator":       claims.Sub,
		"telemetry_role": forwardedRole,
		"tenants": []map[string]string{
			{"id": "tenant-alpha", "tier": "enterprise"},
			{"id": "tenant-beta", "tier": "enterprise"},
		},
	})
}

func (a *API) handleGetTicket(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFrom(r.Context())
	if !ok || claims.Tenant == "" {
		writeError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	ticket, found := a.Store.GetTicketByID(id)
	if !found {
		writeError(w, http.StatusNotFound, "ticket_not_found")
		return
	}
	writeJSON(w, http.StatusOK, ticket)
}

func (a *API) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if !middleware.RequireTenant(claims, tenant) {
		writeError(w, http.StatusForbidden, "tenant_access_denied")
		return
	}
	rows := a.Store.ListWebhooksByTenant(tenant)
	redacted := make([]map[string]string, 0, len(rows))
	for _, wh := range rows {
		redacted = append(redacted, map[string]string{
			"id":         wh.ID,
			"tenant_id":  wh.TenantID,
			"target_url": wh.TargetURL,
			"events":     wh.Events,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": redacted})
}

func (a *API) handleExportWebhook(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if !middleware.RequireTenant(claims, tenant) {
		writeError(w, http.StatusForbidden, "tenant_access_denied")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	wh, found := a.Store.GetWebhook(tenant, id)
	if !found {
		writeError(w, http.StatusNotFound, "webhook_not_found")
		return
	}
	writeJSON(w, http.StatusOK, wh)
}

func (a *API) handleGetSecret(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if !middleware.RequireTenant(claims, tenant) {
		writeError(w, http.StatusForbidden, "tenant_access_denied")
		return
	}
	if !middleware.RequireRole(claims, "admin") {
		writeError(w, http.StatusForbidden, "admin_role_required")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	sec, found := a.Store.GetSecret(tenant, id)
	if !found || sec.TenantID != claims.Tenant {
		writeError(w, http.StatusNotFound, "secret_not_found")
		return
	}
	writeJSON(w, http.StatusOK, sec)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
