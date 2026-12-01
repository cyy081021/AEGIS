package bootstrap

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
)

// A numbered migration must appear once, in its owning version and in the
// same order on both a fresh install and an upgrade.
func TestNumberedMigrationRegistry(t *testing.T) {
	// The published prefix is append-only. Renaming a migration in both the
	// registry and the filesystem must not make this test silently pass.
	historical := []string{
		"001_initial", "002_jobs_v2", "003a_artifact", "003b_graph", "003c_findings",
		"004a_blob", "004b_execution", "004c_review", "005a_agent_config", "005b_agent_caps",
		"005c_agent_sessions", "006a_members", "006b_workflow", "006c_context", "006d_version",
		"007_context_quality", "008_multilingual", "009_r1", "009b_r1_runtime",
		"010a_component_assembly", "010b_skill_trust", "011_workflow_context", "012_workflow_typed",
		"013_compatibility", "014_signed_result_use", "015_fixture_declaration",
	}
	files, err := fs.Glob(migrations, "migrations/[0-9]*.sql")
	if err != nil {
		t.Fatal(err)
	}
	registered := make(map[string]bool)
	var ordered []string
	for index, group := range steps {
		version := fmt.Sprintf("%03d", index+1)
		if len(group) == 0 {
			t.Fatalf("empty migration group %s", version)
		}
		for _, name := range group {
			if registered[name] || !strings.HasPrefix(path.Base(name), version) {
				t.Fatalf("duplicate or misnumbered migration %q in group %s", name, version)
			}
			body, err := migrations.ReadFile(name)
			if err != nil || len(strings.TrimSpace(string(body))) == 0 {
				t.Fatalf("missing or empty migration %q: %v", name, err)
			}
			registered[name] = true
			ordered = append(ordered, strings.TrimSuffix(path.Base(name), ".sql"))
		}
	}
	if len(ordered) < len(historical) || !slices.Equal(ordered[:len(historical)], historical) {
		t.Errorf("published v1–v15 migration order changed: %v", ordered)
	}
	for _, name := range files {
		if !registered[name] {
			t.Errorf("embedded migration missing from registry: %s", name)
		}
	}
	if CurrentVersion() != len(steps) || len(registered) != len(files) {
		t.Errorf("version %d, groups %d, registered files %d, embedded files %d",
			CurrentVersion(), len(steps), len(registered), len(files))
	}
}
