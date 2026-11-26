package workflow

import (
	"encoding/json"
	"testing"
)

func TestCoreDefinitionValidationAndCanonicalOrdering(t *testing.T) {
	steps := []StepSpec{
		{Key: "merge", Kind: "evidence.propose_link@1", Needs: []InputPort{{Step: "verify", Port: "verified_material"}, {Step: "summary", Port: "cited_excerpt"}}, Outputs: []string{"evidence_proposal"}},
		{Key: "summary", Kind: "context.extract@1", Needs: []InputPort{{Step: "import", Port: "material_ref"}}, Outputs: []string{"cited_excerpt"}},
		{Key: "verify", Kind: "document.checksum@1", Needs: []InputPort{{Step: "import", Port: "material_ref"}}, Outputs: []string{"verified_material"}},
		{Key: "import", Kind: "material.import_ref@1", Outputs: []string{"material_ref"}},
	}
	a, err := validateSteps(steps)
	if err != nil {
		t.Fatal(err)
	}
	// Input order and independent branch completion order do not alter the
	// normalized definition digest.
	steps[0], steps[3] = steps[3], steps[0]
	b, err := validateSteps(steps)
	if err != nil {
		t.Fatal(err)
	}
	_, da, err := canonical(a)
	if err != nil {
		t.Fatal(err)
	}
	_, db, err := canonical(b)
	if err != nil {
		t.Fatal(err)
	}
	if da != db {
		t.Fatalf("canonical digests differ: %s != %s", da, db)
	}
}

func TestCoreDefinitionRejectsInvalidGraphs(t *testing.T) {
	tests := map[string][]StepSpec{
		"duplicate key": {
			{Key: "same", Kind: "material.import_ref@1", Outputs: []string{"material_ref"}},
			{Key: "same", Kind: "material.import_ref@1", Outputs: []string{"material_ref"}},
		},
		"cycle": {
			{Key: "first", Kind: "material.import_ref@1", Needs: []InputPort{{Step: "second", Port: "material_ref"}}, Outputs: []string{"material_ref"}},
			{Key: "second", Kind: "material.import_ref@1", Needs: []InputPort{{Step: "first", Port: "material_ref"}}, Outputs: []string{"material_ref"}},
		},
		"unknown type":   {{Key: "unknown", Kind: "arbitrary.command@1", Outputs: []string{"out"}}},
		"dangling input": {{Key: "child", Kind: "document.checksum@1", Needs: []InputPort{{Step: "absent", Port: "material_ref"}}, Outputs: []string{"verified_material"}}},
		"two checks cannot substitute for an excerpt": {
			{Key: "import", Kind: "material.import_ref@1", Outputs: []string{"material_ref"}},
			{Key: "checka", Kind: "document.checksum@1", Needs: []InputPort{{Step: "import", Port: "material_ref"}}, Outputs: []string{"verified_material"}},
			{Key: "checkb", Kind: "document.checksum@1", Needs: []InputPort{{Step: "import", Port: "material_ref"}}, Outputs: []string{"verified_material"}},
			{Key: "proposal", Kind: "evidence.propose_link@1", Needs: []InputPort{{Step: "checka", Port: "verified_material"}, {Step: "checkb", Port: "verified_material"}}, Outputs: []string{"evidence_proposal"}},
		},
		"wrong port type": {
			{Key: "import", Kind: "material.import_ref@1", Outputs: []string{"material_ref"}},
			{Key: "check", Kind: "document.checksum@1", Needs: []InputPort{{Step: "import", Port: "missing"}}, Outputs: []string{"verified_material"}},
		},
	}
	for name, steps := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := validateSteps(steps); err == nil {
				t.Fatal("expected invalid graph to be rejected")
			}
		})
	}
}

func TestCoreCanonicalJSONStable(t *testing.T) {
	left := map[string]any{"key": "ordinary", "steps": []string{"a", "b"}}
	right := map[string]any{}
	raw := []byte(`{"steps":["a","b"],"key":"ordinary"}`)
	if err := json.Unmarshal(raw, &right); err != nil {
		t.Fatal(err)
	}
	_, a, err := canonical(left)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := canonical(right)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("map key order changed digest: %s != %s", a, b)
	}
}

func TestBoundJobResultClassification(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	tests := []struct {
		name, state, attemptState, result, want string
		attempt                                 int64
	}{
		{"valid success", "succeeded", "succeeded", "sha256:" + digest, "", 1},
		{"failed job can be retried", "failed", "failed", "", "job_failed", 1},
		{"checksum mismatch is permanent", "succeeded", "succeeded", "sha256:bad", "integrity_mismatch", 1},
		{"missing attempt number is unknown", "succeeded", "succeeded", "sha256:" + digest, "outcome_unknown", 0},
		{"terminal ledger mismatch is unknown", "succeeded", "running", "sha256:" + digest, "outcome_unknown", 1},
		{"active lease remains pending", "running", "running", "", "", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyJobResult(tc.state, tc.attemptState, tc.result, tc.attempt, digest); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
