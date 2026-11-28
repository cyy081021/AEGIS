package agentcap

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const SkillReleaseDomain = "AEGIS-SKILL-RELEASE\x00v1\x00"
const MaxSkillBytes = 1 << 20

var (
	ErrSkillTrust       = errors.New("invalid skill trust data")
	skillIDPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)
	skillVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
)

// SkillReleasePayload is the canonical, domain-separated Ed25519 statement.
// Struct field order is part of v1 and JSON is emitted without whitespace.
type SkillReleasePayload struct {
	ProjectID       int64  `json:"project_id"`
	LogicalID       string `json:"logical_id"`
	Version         string `json:"version"`
	MediaType       string `json:"media_type"`
	ArtifactID      int64  `json:"artifact_id"`
	ArtifactVersion int64  `json:"artifact_version"`
	SHA256          string `json:"sha256"`
	ByteLength      int64  `json:"byte_length"`
	KeyID           string `json:"key_id"`
}

func (p SkillReleasePayload) Validate() error {
	if p.ProjectID <= 0 || !skillIDPattern.MatchString(p.LogicalID) || !skillVersionPattern.MatchString(p.Version) ||
		(p.MediaType != "text/markdown" && p.MediaType != "application/vnd.aegis.skill+json") || p.ArtifactID <= 0 || p.ArtifactVersion <= 0 ||
		len(p.SHA256) != 64 || !hexDigest.MatchString(p.SHA256) || p.ByteLength < 0 || p.ByteLength > MaxSkillBytes || !skillIDPattern.MatchString(p.KeyID) {
		return ErrSkillTrust
	}
	return nil
}

var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidSkillKeyID(key string) bool { return skillIDPattern.MatchString(key) }

func SkillSigningBytes(p SkillReleasePayload) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, ErrSkillTrust
	}
	return append([]byte(SkillReleaseDomain), b...), nil
}

func VerifySkillSignature(p SkillReleasePayload, key ed25519.PublicKey, sig []byte) error {
	if len(key) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return ErrSkillTrust
	}
	b, err := SkillSigningBytes(p)
	if err != nil || !ed25519.Verify(key, b, sig) {
		return ErrSkillTrust
	}
	return nil
}

// ValidateSkillDocument allows declarative skill text and rejects executable or
// authority-bearing fields in JSON manifests. Markdown is treated as inert text.
func ValidateSkillDocument(media string, b []byte) error {
	if len(b) > MaxSkillBytes || !utf8.Valid(b) || strings.IndexByte(string(b), 0) >= 0 {
		return ErrSkillTrust
	}
	if media == "text/markdown" {
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(b))), "---") {
			return ErrSkillTrust
		}
		low := strings.ToLower(string(b))
		for _, x := range []string{"\npermissions:", "\ngrants:", "\ncommand:", "\nexecutable:", "\nscript:"} {
			if strings.Contains(low, x) {
				return ErrSkillTrust
			}
		}
		return nil
	}
	if media != "application/vnd.aegis.skill+json" {
		return ErrSkillTrust
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || len(m) == 0 {
		return ErrSkillTrust
	}
	for k := range m {
		switch strings.ToLower(k) {
		case "permissions", "grants", "capabilities", "commands", "executable", "scripts", "entrypoint":
			return ErrSkillTrust
		}
	}
	return nil
}
