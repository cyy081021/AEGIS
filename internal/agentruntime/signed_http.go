package agentruntime

import (
	"context"
	"errors"
	"mime"
	"net"
	"net/http"
)

// SignedReceiptProvider is used only by the versioned local signed-reference
// path. RevalidateSignedResponse is pure and never opens a provider connection.
type SignedReceiptProvider interface {
	ExchangeSignedReference(context.Context, int64, []byte, ContractPin, int, ...int64) (ContractReply, error)
	RevalidateSignedResponse(ContractPin, int, SignedHTTPReceipt) (ContractReply, error)
}

// SignedHTTPReceipt separates the actual HTTP response from its validation.
// BytesSeen can include the one-byte limit sentinel; SHA256 covers Body only.
// A zero HTTP status means no response headers were observed.
type SignedHTTPReceipt struct {
	StatusCode int    `json:"http_status,omitempty"`
	BodyStatus string `json:"body_status"`
	ErrorClass string `json:"error_class,omitempty"`
	BytesSeen  int64  `json:"bytes_seen"`
	BodyBytes  int64  `json:"body_bytes"`
	SHA256     string `json:"body_sha256,omitempty"`
	Body       []byte `json:"-"`
}

func (p *localModel) ExchangeSignedReference(ctx context.Context, invocation int64, payload []byte, pin ContractPin, count int, configured ...int64) (ContractReply, error) {
	if p.cloud != nil || !validSignedDocumentContract(pin, count) || invocation <= 0 {
		return ContractReply{}, errProviderInputRejected
	}
	return p.exchange(ctx, invocation, payload, pin, count, false, true, configured...)
}

func (p *localModel) RevalidateSignedResponse(pin ContractPin, count int, receipt SignedHTTPReceipt) (ContractReply, error) {
	if p.cloud != nil || !validSignedDocumentContract(pin, count) || receipt.StatusCode != http.StatusOK ||
		receipt.BodyStatus != "complete" || receipt.BodyBytes != int64(len(receipt.Body)) ||
		receipt.BytesSeen != receipt.BodyBytes || receipt.BodyBytes > MaxResponseBytes || hash(receipt.Body) != receipt.SHA256 {
		return ContractReply{}, errOutput
	}
	reply := ContractReply{Receipt: "complete", BytesSeen: receipt.BytesSeen, Envelope: receipt.Body, SignedHTTP: &receipt}
	reply, err := p.decodeContractReply(reply, nil, pin, count, false)
	if signedHTTPErrorClass(err) != receipt.ErrorClass {
		return ContractReply{}, errOutput
	}
	return reply, err
}

func validSignedDocumentContract(pin ContractPin, count int) bool {
	expected, _, ok := ResultContract(DocumentReview)
	return ok && pin == expected && validSourceCount(pin, count) && count > 0
}

// Only a declared, bounded JSON error representation is collected on this
// signed-local path. Relay outcomes, other media, unbounded and absent error
// bodies continue to be handled from the headers alone.
func readableSignedErrorBody(resp *http.Response, limit int64) bool {
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return err == nil && media == "application/json" && resp.ContentLength > 0 && resp.ContentLength <= limit
}

func (r *SignedHTTPReceipt) capture(body []byte, limit int64, readErr error) {
	r.BytesSeen = int64(len(body))
	r.BodyStatus = "complete"
	switch {
	case r.BytesSeen > limit:
		r.BodyStatus = "receive_limit"
		body = body[:limit]
	case readErr != nil:
		r.BodyStatus = "transport_incomplete"
	}
	r.Body, r.BodyBytes, r.SHA256 = body, int64(len(body)), hash(body)
}

func signedHTTPErrorClass(err error) string {
	var timeout net.Error
	switch {
	case err == nil:
		return ""
	case IsTransportUnknown(err):
		return "transport_unknown"
	case IsProviderInputRejected(err):
		return "provider_input_rejected"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout():
		return "timed_out"
	case IsRefused(err):
		return "refused"
	case IsServiceError(err):
		return "service_error"
	case IsInvalidOutput(err):
		return "invalid_output"
	default:
		return "transport_error"
	}
}
