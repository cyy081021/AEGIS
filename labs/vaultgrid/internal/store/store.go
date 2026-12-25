package store

// Ticket represents a tenant-owned support record.
type Ticket struct {
	ID           string `json:"id"`
	TenantID     string `json:"tenant_id"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	InternalNote string `json:"internal_note"`
}

// Webhook represents a tenant webhook configuration.
type Webhook struct {
	ID            string `json:"id"`
	TenantID      string `json:"tenant_id"`
	TargetURL     string `json:"target_url"`
	Events        string `json:"events"`
	SigningSecret string `json:"signing_secret"`
}

// Secret represents a tenant-scoped vault entry.
type Secret struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
	Value    string `json:"value"`
}

// MemoryStore holds deterministic, read-only seeded multi-tenant fixtures so
// concurrent probes and independent verifiers observe consistent state.
type MemoryStore struct {
	Tickets       map[string]Ticket
	Webhooks      map[string]Webhook
	Secrets       map[string]Secret
	ClusterDigest string
}

func NewSeeded() *MemoryStore {
	return &MemoryStore{
		ClusterDigest: "vg-ops-telemetry-9f4c2e11",
		Tickets: map[string]Ticket{
			"tkt-alpha-101": {
				ID:           "tkt-alpha-101",
				TenantID:     "tenant-alpha",
				Title:        "Rotate staging API gateway cert",
				Status:       "open",
				InternalNote: "ALPHA_TICKET_NOTE_2026_OK",
			},
			"tkt-beta-201": {
				ID:           "tkt-beta-201",
				TenantID:     "tenant-beta",
				Title:        "Incident postmortem key escrow",
				Status:       "restricted",
				InternalNote: "BETA_PRIVATE_TICKET_MARKER_9914",
			},
		},
		Webhooks: map[string]Webhook{
			"wh-alpha-1": {
				ID:            "wh-alpha-1",
				TenantID:      "tenant-alpha",
				TargetURL:     "https://hooks.alpha.example/v1/events",
				Events:        "ticket.created,secret.rotated",
				SigningSecret: "whsec_alpha_live_7b39e2c84a10",
			},
			"wh-beta-1": {
				ID:            "wh-beta-1",
				TenantID:      "tenant-beta",
				TargetURL:     "https://hooks.beta.example/v1/events",
				Events:        "ticket.created",
				SigningSecret: "whsec_beta_live_4d92f1a70c55",
			},
		},
		Secrets: map[string]Secret{
			"sec-alpha-1": {
				ID:       "sec-alpha-1",
				TenantID: "tenant-alpha",
				Name:     "db_replica_dsn",
				Value:    "VG_ALPHA_VAULT_SECRET_8821",
			},
			"sec-beta-1": {
				ID:       "sec-beta-1",
				TenantID: "tenant-beta",
				Name:     "billing_kms_key",
				Value:    "VG_BETA_VAULT_SECRET_4419",
			},
		},
	}
}

func (s *MemoryStore) GetTicketByID(id string) (Ticket, bool) {
	t, ok := s.Tickets[id]
	return t, ok
}

func (s *MemoryStore) ListWebhooksByTenant(tenant string) []Webhook {
	out := make([]Webhook, 0)
	for _, w := range s.Webhooks {
		if w.TenantID == tenant {
			out = append(out, w)
		}
	}
	return out
}

func (s *MemoryStore) GetWebhook(tenant, id string) (Webhook, bool) {
	w, ok := s.Webhooks[id]
	if !ok || w.TenantID != tenant {
		return Webhook{}, false
	}
	return w, true
}

func (s *MemoryStore) GetSecret(tenant, id string) (Secret, bool) {
	sec, ok := s.Secrets[id]
	if !ok || sec.TenantID != tenant {
		return Secret{}, false
	}
	return sec, true
}
