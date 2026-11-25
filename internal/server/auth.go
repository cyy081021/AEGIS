package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
)

var actorPattern = regexp.MustCompile("^[A-Za-z0-9_.-]{1,64}$")

// The configuration maps stable actor IDs to SHA-256 digests of random bearer tokens.
type Identities map[[32]byte]string

func LoadIdentities(data []byte) (Identities, error) {
	var config map[string]string
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	if len(config) == 0 {
		return nil, errors.New("empty identity configuration")
	}
	result := make(Identities, len(config))
	for actor, h := range config {
		b, err := hex.DecodeString(h)
		if !actorPattern.MatchString(actor) || err != nil || len(b) != sha256.Size {
			return nil, errors.New("invalid actor or token digest")
		}
		key := [32]byte(b)
		if _, used := result[key]; used {
			return nil, errors.New("token digest reused")
		}
		result[key] = actor
	}
	return result, nil
}
