package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
	_ "github.com/lib/pq"
)

// Driven by the disposable HTTP/PG fixture. Time the production selection
// function after fixed-source verification, before any invocation INSERT.
func TestNativeBudgetSelectionBenchmark(t *testing.T) {
	path := os.Getenv("AEGIS_C1_SELECTION_BENCH")
	if path == "" {
		t.Skip("requires isolated PostgreSQL and pinned native tokenizer")
	}
	var plan struct {
		DSN, Config, Endpoint, Output   string
		Project, Manifest, Conversation int64
		Cases                           []struct {
			Name          string
			Snapshot      int64
			ExpectedState string
		}
		Blocks, Repetitions int
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &plan); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", plan.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Store{DB: db}
	s.Capacity, err = modelcapacity.Load(plan.Config, plan.Endpoint, "aegis-synthetic")
	if err != nil {
		t.Fatal(err)
	}
	ctx := platform.WithActor(context.Background(), "editor")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	m, err := readManifest(ctx, tx, plan.Project, plan.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	for block := 0; block < plan.Blocks; block++ {
		for trial := 0; trial < plan.Repetitions; trial++ {
			for offset := range plan.Cases {
				c := plan.Cases[(offset+trial+block)%len(plan.Cases)]
				bound, err := s.bindTurn(ctx, tx, plan.Project, m, nil, c.Snapshot)
				if err != nil {
					t.Fatal(err)
				}
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				start := time.Now()
				prepared, err := s.prepareTurn(ctx, tx, plan.Project, plan.Conversation, 1, m, bound)
				elapsed := time.Since(start)
				runtime.ReadMemStats(&after)
				if err != nil || prepared.state != c.ExpectedState {
					t.Fatalf("case %s: state=%s err=%v", c.Name, prepared.state, err)
				}
				var report modelcapacity.Report
				if err = json.Unmarshal([]byte(prepared.capacity.(string)), &report); err != nil {
					t.Fatal(err)
				}
				var choices []sourceChoice
				if err = json.Unmarshal([]byte(prepared.plan.(string)), &choices); err != nil {
					t.Fatal(err)
				}
				if len(choices) == 0 || !choices[0].Required || choices[0].RetainedBytes != choices[0].OriginalBytes {
					t.Fatal(choices)
				}
				if c.Name == "optional_overflow" && (len(choices) != 2 || choices[1].Required || choices[1].RetainedBytes <= 0 || choices[1].RetainedBytes >= choices[1].OriginalBytes) {
					t.Fatal(choices)
				}
				if c.Name == "optional_metadata_omitted" && (len(choices) != 2 || choices[1].Status != "omitted_optional_budget" || choices[1].Citation != 0) {
					t.Fatalf("unexpected metadata selection: %#v", choices)
				}
				if prepared.inputHash != report.MessagesSHA256 || (prepared.state == "accepted") != (report.RemainingTokens >= 0) {
					t.Fatal(report)
				}
				rows = append(rows, map[string]any{"block": block + 1, "trial": trial + 1, "case": c.Name, "duration_us": float64(elapsed.Nanoseconds()) / 1000,
					"allocated_bytes": after.TotalAlloc - before.TotalAlloc, "heap_live_bytes_at_return": after.HeapAlloc,
					"state": prepared.state, "capacity_status": prepared.status, "input_tokens": report.InputTokens,
					"available_tokens": report.AvailableInputTokens, "input_sha256": prepared.inputHash, "budget_plan": choices})
			}
		}
	}
	out, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(plan.Output, out, 0600); err != nil {
		t.Fatal(err)
	}
}
