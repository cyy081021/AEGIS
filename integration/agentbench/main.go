// Command agentbench measures actual archive components in disposable databases supplied by the integration driver.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	_ "github.com/lib/pq"
)

type request struct {
	DSN               string
	Fresh             []string
	Project, Material int64
}

func main() {
	if err := measure(); err != nil {
		log.Fatal(err)
	}
}
func measure() error {
	var input request
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		return err
	}
	db, err := sql.Open("postgres", input.DSN)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := platform.WithActor(context.Background(), "editor")
	if err = db.PingContext(ctx); err != nil {
		return err
	}
	ps, err := agentruntime.NewProviders("", "", false)
	if err != nil {
		return err
	}
	samples := map[string][]float64{}
	record := func(name string, t time.Time) { samples[name] = append(samples[name], time.Since(t).Seconds()) }
	refs := []agentconfig.Ref{{Kind: "material", ID: input.Material}}
	selector := agentconfig.Selector{Profile: "material-analysis", Version: 1}
	cfg := agentconfig.Builtins()[selector.Profile]
	for _, dsn := range input.Fresh {
		empty, err := sql.Open("postgres", dsn)
		if err != nil {
			return err
		}
		if err = empty.PingContext(ctx); err != nil {
			empty.Close()
			return err
		}
		var rows int
		if err = empty.QueryRowContext(ctx, "SELECT count(*) FROM agent_capabilities").Scan(&rows); err != nil || rows != 0 {
			empty.Close()
			return errUnexpected("registry must start empty", err)
		}
		t := time.Now()
		err = agentcap.RegisterDefaults(ctx, empty)
		record("fresh_capability_registration", t)
		if err == nil {
			err = empty.QueryRowContext(ctx, "SELECT count(*) FROM agent_capabilities").Scan(&rows)
		}
		empty.Close()
		if err != nil || rows < 4 {
			return errUnexpected("registered catalog incomplete", err)
		}
		t = time.Now()
		manager, err := agentruntime.New(db, ps)
		record("runtime_initialization", t)
		if err != nil {
			return err
		}
		manager.Close()
		t = time.Now()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		snap, err := agentconfig.Build(ctx, tx, input.Project, selector, refs)
		if err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		record("authorized_context_snapshot", t)
		var data struct {
			Sources []agentconfig.Source `json:"sources"`
		}
		if err = json.Unmarshal([]byte(snap.Data), &data); err != nil {
			return err
		}
		t = time.Now()
		again, err := agentconfig.Compile(cfg, selector.Profile, 1, refs, data.Sources)
		record("pure_prompt_compilation", t)
		if err != nil || again.Digest != snap.Digest {
			return errUnexpected("snapshot digest mismatch", err)
		}
	}
	return json.NewEncoder(os.Stdout).Encode(samples)
}

type benchError string

func (e benchError) Error() string { return string(e) }
func errUnexpected(msg string, err error) error {
	if err != nil {
		return err
	}
	return benchError(msg)
}
