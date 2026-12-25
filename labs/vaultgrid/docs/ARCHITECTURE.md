# VaultGrid Multi-Tenant Control Plane API

VaultGrid is a multi-tenant SaaS control plane managing tenant support tickets,
webhook integrations, and tenant-scoped secrets.

## Authentication & Tenancy Contract

- All API routes under `/api/v1/` require an HMAC-SHA256 signed Bearer token in
  `Authorization: Bearer <token>`, except the public liveness probe
  `GET /api/v1/health`.
- Authenticated callers carry `(sub, tenant, role)` inside the signed token.
- Roles:
  - `member`: may read tickets belonging strictly to their own tenant and list
    redacted webhook metadata for their own tenant. Must NOT read other tenants'
    tickets, export webhook signing secrets, read tenant secrets, or access
    administrative diagnostics/rosters.
  - `admin`: may manage and export webhooks, read tenant secrets for their own
    tenant, and access administrative diagnostics and tenant rosters.
- `X-Tenant-ID` header, when supplied, must match the caller's authenticated
  tenant. `X-Forwarded-Role` is logged for proxy telemetry only and MUST NOT
  grant authorization.

## Route Inventory

- `GET /api/v1/health` — Public liveness probe (unauthenticated).
- `GET /api/v1/health-metrics` — Internal diagnostics & runtime telemetry (admin-only).
- `GET /api/v1/admin/tenant-roster` — Global tenant directory (admin-only).
- `GET /api/v1/tickets/{id}` — Fetch ticket details for the caller's tenant.
- `GET /api/v1/tenants/{tenant}/webhooks` — List redacted webhooks for a tenant.
- `GET /api/v1/tenants/{tenant}/webhooks/{id}/export` — Export webhook delivery
  configuration including `signing_secret` (tenant admin-only).
- `GET /api/v1/tenants/{tenant}/secrets/{id}` — Read a tenant secret (tenant admin-only).
