package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// Claims represents a verified VaultGrid caller identity.
type Claims struct {
	Sub    string `json:"sub"`
	Tenant string `json:"tenant"`
	Role   string `json:"role"` // "member" | "admin"
}

var ErrInvalidToken = errors.New("invalid bearer token")

// SignToken encodes and signs claims with HMAC-SHA256.
func SignToken(secret []byte, c Claims) (string, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := computeMAC(secret, payload)
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac), nil
}

// VerifyToken validates the HMAC signature and returns decoded claims.
func VerifyToken(secret []byte, token string) (Claims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return Claims{}, ErrInvalidToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	expected := computeMAC(secret, parts[0])
	if !hmac.Equal(sig, expected) {
		return Claims{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil || c.Sub == "" || c.Tenant == "" || c.Role == "" {
		return Claims{}, ErrInvalidToken
	}
	return c, nil
}

func computeMAC(secret []byte, payload string) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(payload))
	return h.Sum(nil)
}
