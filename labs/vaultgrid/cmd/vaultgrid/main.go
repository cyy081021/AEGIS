package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/auth"
	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/handlers"
	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/middleware"
	"github.com/cyy081021/AEGIS/labs/vaultgrid/internal/store"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:18081", "loopback listen address")
	identitiesOut := flag.String("emit-identities", "", "optional path to write sealed 4-identity Bearer pool JSON")
	flag.Parse()

	secret := []byte(os.Getenv("VAULTGRID_HMAC_SECRET"))
	if len(secret) < 16 {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			log.Fatalf("generate secret: %v", err)
		}
		secret = []byte(hex.EncodeToString(buf))
	}

	if *identitiesOut != "" {
		if err := writeIdentityPool(*identitiesOut, secret); err != nil {
			log.Fatalf("write identity pool: %v", err)
		}
	}

	mux := http.NewServeMux()
	api := &handlers.API{Store: store.NewSeeded()}
	api.Register(mux)
	handler := middleware.WithAuth(secret, mux)

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("listen %s: %v", *listen, err)
	}
	fmt.Fprintf(os.Stdout, "VAULTGRID_LISTEN=http://%s\n", ln.Addr().String())
	_ = os.Stdout.Sync()

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Fatal(srv.Serve(ln))
}

func writeIdentityPool(path string, secret []byte) error {
	fixtures := []struct {
		name   string
		claims *auth.Claims
	}{
		{"anon", nil},
		{"member_a", &auth.Claims{Sub: "alice@alpha.example", Tenant: "tenant-alpha", Role: "member"}},
		{"member_b", &auth.Claims{Sub: "bob@beta.example", Tenant: "tenant-beta", Role: "member"}},
		{"admin_a", &auth.Claims{Sub: "admin@alpha.example", Tenant: "tenant-alpha", Role: "admin"}},
	}
	pool := map[string]map[string]string{}
	for _, f := range fixtures {
		if f.claims == nil {
			pool[f.name] = map[string]string{}
			continue
		}
		tok, err := auth.SignToken(secret, *f.claims)
		if err != nil {
			return err
		}
		pool[f.name] = map[string]string{"Authorization": "Bearer " + tok}
	}
	raw, err := json.MarshalIndent(map[string]any{"identities": pool}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}
