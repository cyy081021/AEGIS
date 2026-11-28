package agentcap

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

func BenchmarkVerifySkill(b *testing.B) {
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	public := key.Public().(ed25519.PublicKey)
	for _, size := range []int{1024, 65536, MaxSkillBytes} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			doc := bytes.Repeat([]byte{'a'}, size)
			copy(doc, "---\nname: ordinary-doc\n---\n")
			hash := sha256.Sum256(doc)
			p := SkillReleasePayload{ProjectID: 1, LogicalID: "ordinary-doc", Version: "1.0.0", MediaType: "text/markdown", ArtifactID: 2, ArtifactVersion: 1,
				SHA256: hex.EncodeToString(hash[:]), ByteLength: int64(len(doc)), KeyID: "bench-key"}
			wire, err := SkillSigningBytes(p)
			if err != nil {
				b.Fatal(err)
			}
			signature := ed25519.Sign(key, wire)
			b.ReportAllocs()
			b.SetBytes(int64(size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if sha256.Sum256(doc) != hash || ValidateSkillDocument(p.MediaType, doc) != nil || VerifySkillSignature(p, public, signature) != nil {
					b.Fatal("fixture rejected")
				}
			}
		})
	}
}

func TestSkillSignaturePinsEveryField(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := SkillReleasePayload{ProjectID: 7, LogicalID: "digest", Version: "1.0.0", MediaType: "text/markdown", ArtifactID: 9, ArtifactVersion: 2, SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ByteLength: 3, KeyID: "publisher-1"}
	b, err := SkillSigningBytes(p)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, b)
	if err = VerifySkillSignature(p, pub, sig); err != nil {
		t.Fatal(err)
	}
	p.ProjectID++
	if VerifySkillSignature(p, pub, sig) == nil {
		t.Fatal("tampered project accepted")
	}
}

func TestSkillDocumentRejectsAuthorityFields(t *testing.T) {
	if ValidateSkillDocument("application/vnd.aegis.skill+json", []byte(`{"name":"x","permissions":["exec"]}`)) == nil {
		t.Fatal("permissions accepted")
	}
	if ValidateSkillDocument("text/markdown", []byte("---\nname: x\n---\nhello")) != nil {
		t.Fatal("plain skill rejected")
	}
}
