package agentruntime

import (
	"errors"
	"net/http"
)

// ProviderOutcomeHeader is reserved for the configured loopback relay. A
// response only carries an authoritative outcome when both header and status
// match; provider supplied JSON cannot forge these local transport states.
const ProviderOutcomeHeader = "X-AEGIS-Provider-Outcome"

var errTransportUnknown = errors.New("provider receipt unknown")
var errProviderInputRejected = errors.New("provider input rejected before dispatch")

func IsTransportUnknown(err error) bool      { return errors.Is(err, errTransportUnknown) }
func IsProviderInputRejected(err error) bool { return errors.Is(err, errProviderInputRejected) }

func providerOutcome(status int, header http.Header) string {
	if header == nil {
		return ""
	}
	switch header.Get(ProviderOutcomeHeader) {
	case "transport_unknown":
		if status == http.StatusBadGateway {
			return "transport_unknown"
		}
	case "input_rejected":
		if status == http.StatusBadRequest {
			return "input_rejected"
		}
	}
	return ""
}
