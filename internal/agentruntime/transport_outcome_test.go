package agentruntime

import (
	"net/http"
	"testing"
)

func TestProviderOutcomeRequiresReservedHeaderAndMatchingStatus(t *testing.T) {
	for _, tc := range []struct {
		name, outcome string
		status        int
		want          string
	}{
		{"transport unknown", "transport_unknown", http.StatusBadGateway, "transport_unknown"},
		{"input rejected", "input_rejected", http.StatusBadRequest, "input_rejected"},
		{"status mismatch", "transport_unknown", http.StatusOK, ""},
		{"unknown label", "unknown", http.StatusBadGateway, ""},
		{"no header", "", http.StatusBadGateway, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := make(http.Header)
			if tc.outcome != "" {
				h.Set(ProviderOutcomeHeader, tc.outcome)
			}
			if got := providerOutcome(tc.status, h); got != tc.want {
				t.Fatalf("providerOutcome() = %q, want %q", got, tc.want)
			}
		})
	}
}
