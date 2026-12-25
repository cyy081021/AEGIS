package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/bootstrap"
	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/checktool"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/exportcheck"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/server"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(platform.Version)
		return nil
	}
	if len(os.Args) == 3 && os.Args[1] == "version" && (os.Args[2] == "--json" || os.Args[2] == "--verbose") {
		raw, err := json.MarshalIndent(platform.CurrentBuildInfo(), "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}
	if len(os.Args) == 2 && os.Args[1] == "archive-mcp" {
		return agentcap.ServeMCP(os.Stdin, os.Stdout)
	}
	isBlobCmd := (len(os.Args) == 2 && (os.Args[1] == "blob-check" || os.Args[1] == "blob-prune")) ||
		(len(os.Args) == 3 && os.Args[1] == "blob-check" && os.Args[2] == "--prune")
	if !isBlobCmd && (len(os.Args) != 2 || (os.Args[1] != "init" && os.Args[1] != "migrate" && os.Args[1] != "serve")) {
		return errors.New("usage: aegis init | migrate | serve | blob-check [--prune] | blob-prune | version [--json]")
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
	startupLimit := 12 * time.Second
	if os.Args[1] != "serve" {
		startupLimit = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), startupLimit)
	defer cancel()
	if os.Args[1] == "init" || os.Args[1] == "migrate" {
		return bootstrap.InitWith(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
			if err := coreb.EnsureContextSelectionTx(ctx, tx); err != nil {
				return err
			}
			if err := coreb.EnsureSignedResultUseTx(ctx, tx); err != nil {
				return err
			}
			if err := coreb.EnsureProviderLedgerTx(ctx, tx); err != nil {
				return err
			}
			if err := workflow.EnsureContextRuns(ctx, tx); err != nil {
				return err
			}
			if err := workflow.EnsureTypedInvocations(ctx, tx); err != nil {
				return err
			}
			return exportcheck.EnsureTx(ctx, tx)
		})
	}
	if err = bootstrap.Check(ctx, db); err != nil {
		return fmt.Errorf("check schema (run migrate): %w", err)
	}
	if err = coreb.CheckContextSelection(ctx, db); err != nil {
		return fmt.Errorf("check conversation extension schema (run migrate): %w", err)
	}
	if err = coreb.CheckSignedResultUse(ctx, db); err != nil {
		return fmt.Errorf("check signed result-use schema (run migrate): %w", err)
	}
	if err = workflow.CheckContextRuns(ctx, db); err != nil {
		return fmt.Errorf("check workflow context schema (run migrate): %w", err)
	}
	if err = workflow.CheckTypedInvocations(ctx, db); err != nil {
		return fmt.Errorf("check typed workflow schema (run migrate): %w", err)
	}
	if os.Args[1] == "serve" && os.Getenv("AEGIS_CLOUD_PROVIDER_FILE") != "" {
		if err = coreb.CheckProviderLedger(ctx, db); err != nil {
			return err
		}
	}
	maxBlob, err := quota("AEGIS_BLOB_MAX_BYTES", 128<<20, 1)
	if err != nil {
		return err
	}
	projectBytes, err := quota("AEGIS_BLOB_PROJECT_BYTES", 2<<30, 0)
	if err != nil {
		return err
	}
	blobs, err := artifact.OpenStore(ctx, db, os.Getenv("AEGIS_BLOB_DIR"), maxBlob, projectBytes)
	if err != nil {
		return err
	}
	if os.Args[1] == "blob-check" || os.Args[1] == "blob-prune" {
		prune := os.Args[1] == "blob-prune" || (len(os.Args) == 3 && os.Args[2] == "--prune")
		var report artifact.ReconcileReport
		if prune {
			report, err = blobs.ReconcileBlobs(ctx)
		} else {
			report, err = blobs.CheckBlobs(ctx)
		}
		if err != nil {
			return err
		}
		if err = json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return err
		}
		if report.Missing+report.Corrupt > 0 {
			return errors.New("blob verification failed")
		}
		return nil
	}
	workers := 0
	if raw := os.Getenv("AEGIS_WORKERS"); raw != "" {
		workers, err = strconv.Atoi(raw)
		if err != nil || workers < 0 || workers > workflow.MaxWorkers {
			return fmt.Errorf("AEGIS_WORKERS must be 0..%d", workflow.MaxWorkers)
		}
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
	var runner execution.Executor
	health := "disabled"
	path, digest := os.Getenv("AEGIS_CHECKSUM_PATH"), os.Getenv("AEGIS_CHECKSUM_SHA256")
	if path != "" || digest != "" {
		tool, pinErr := checktool.New(path, digest)
		if pinErr != nil {
			health = "unavailable"
		} else {
			health = "ready"
			runner = tool
			defer tool.Close()
		}
	}
	dir := os.Getenv("AEGIS_STAGE_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	manager, err := execution.New(ctx, db, runner, blobs, dir, digest, health)
	if err != nil {
		return err
	}
	defer manager.Close()
	if err = manager.ConfigureFixtures(ctx, os.Getenv("AEGIS_R1_FIXTURES")); err != nil {
		return err
	}
	if err = agentcap.RegisterDefaults(ctx, db); err != nil {
		return err
	}
	providers, err := agentruntime.NewProviders(os.Getenv("AEGIS_MODEL_ENDPOINT"), os.Getenv("AEGIS_MODEL_ID"), os.Getenv("AEGIS_AGENT_FIXTURES") == "1")
	if err != nil {
		return err
	}
	if err = agentruntime.ConfigureCloud(providers, os.Getenv("AEGIS_CLOUD_PROVIDER_FILE"), os.Getenv); err != nil {
		return err
	}
	if selectionProtocol := os.Getenv("AEGIS_SELECTOR_PROVIDER_PROTOCOL"); selectionProtocol != "" {
		if os.Getenv("AEGIS_MODEL_CAPACITY_FILE") == "" {
			return fmt.Errorf("AEGIS_SELECTOR_PROVIDER_PROTOCOL requires AEGIS_MODEL_CAPACITY_FILE")
		}
		if err = agentruntime.WithSelectionJSONObject(providers, selectionProtocol); err != nil {
			return err
		}
	}
	coreBStore := coreb.Store{DB: db, Providers: providers, Blobs: blobs}
	if os.Getenv("AEGIS_EXPORT_CHECK") == "1" {
		coreBStore.ResearchStateFence = exportcheck.ContextFence(blobs)
	}
	if path := os.Getenv("AEGIS_MODEL_CAPACITY_FILE"); path != "" {
		coreBStore.Capacity, err = modelcapacity.Load(path, os.Getenv("AEGIS_MODEL_ENDPOINT"), os.Getenv("AEGIS_MODEL_ID"))
		if err != nil {
			return fmt.Errorf("load local model capacity: %w", err)
		}
	}
	agentruntime.WithLocalCapacity(providers, coreBStore.Capacity)
	coreBStore.Init()
	if err = coreBStore.Resume(ctx); err != nil {
		return fmt.Errorf("resume Core-B conversations: %w", err)
	}
	archive, err := agentruntime.New(db, providers)
	if err != nil {
		return err
	}
	defer archive.Close()
	options := server.Deployment{AutomaticJobs: workers > 0, LocalModel: providers["local"] != nil, LocalVerifier: runner != nil, CloudProviders: agentruntime.CloudStatuses(providers),
		SkillTrustAdmins: strings.Fields(os.Getenv("AEGIS_SKILL_TRUST_ADMINS"))}
	coreWorkflow := workflow.NewCore(db, blobs)
	var reconcile []func(context.Context) error
	if os.Getenv("AEGIS_EXPORT_CHECK") == "1" {
		if workers == 0 {
			return errors.New("AEGIS_EXPORT_CHECK requires automatic workflow workers")
		}
		if err = exportcheck.CheckSchema(ctx, db); err != nil {
			return err
		}
		options.ExportChecks = &exportcheck.Service{DB: db, Conversation: coreBStore, Workflow: coreWorkflow, Execution: manager}
		reconcile = append(reconcile, options.ExportChecks.Reconcile)
	}
	api := server.New(catalog.Store{DB: db}, workflow.Store{DB: db}, func(ctx context.Context, p, a int64) ([]platform.Event, error) { return platform.Events(ctx, db, p, a) }, ids, db, manager, blobs, archive, options, coreBStore)
	srv := http.Server{Addr: addr, Handler: api, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("AEGIS listening on %s", listener.Addr())
	stop, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		_ = workflow.Dispatch(stop, workflow.Store{DB: db}, workers, workflow.Mock{}, func(err error) { log.Printf("scheduler: %v", err) })
	}()
	coreJoined := make(chan struct{})
	go func() {
		defer close(coreJoined)
		if workers > 0 {
			coreWorkflow.Dispatch(stop, workers, reconcile...)
		}
	}()
	defer func() { done(); <-joined; <-coreJoined }()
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

func quota(key string, fallback, minimum int64) (int64, error) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < minimum {
		return 0, fmt.Errorf("%s must be a byte count of at least %d", key, minimum)
	}
	return n, nil
}
