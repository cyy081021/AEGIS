package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cyy081021/AEGIS/internal/bootstrap"
	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/server"
	"github.com/cyy081021/AEGIS/internal/workflow"
	_ "github.com/lib/pq"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	if len(os.Args) != 2 || (os.Args[1] != "init" && os.Args[1] != "serve") {
		return errors.New("usage: aegis init | serve")
	}
	dsn := os.Getenv("AEGIS_DSN")
	if dsn == "" {
		return errors.New("set AEGIS_DSN to a dedicated local PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(12)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if os.Args[1] == "init" {
		return bootstrap.Init(ctx, db)
	}
	var v int
	if err = db.QueryRowContext(ctx, "SELECT version FROM aegis_version").Scan(&v); err != nil {
		return fmt.Errorf("check schema (run init first): %w", err)
	}
	if v != 1 {
		return errors.New("unsupported AEGIS schema version")
	}
	data, err := os.ReadFile(os.Getenv("AEGIS_IDENTITIES"))
	if err != nil {
		return err
	}
	ids, err := server.LoadIdentities(data)
	if err != nil {
		return err
	}
	addr := os.Getenv("AEGIS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8701"
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("AEGIS_ADDR requires a numeric loopback address and port")
	}
	api := server.New(catalog.Store{DB: db}, workflow.Store{DB: db}, func(ctx context.Context, p, a int64) ([]platform.Event, error) { return platform.Events(ctx, db, p, a) }, ids)
	srv := http.Server{Addr: addr, Handler: api, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("AEGIS listening on %s", listener.Addr())
	stop, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	ch := make(chan error, 1)
	go func() { ch <- srv.Serve(listener) }()
	select {
	case err := <-ch:
		return err
	case <-stop.Done():
		shutdown, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		return srv.Shutdown(shutdown)
	}
}
