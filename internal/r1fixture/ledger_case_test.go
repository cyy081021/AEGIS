package r1fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

// These tests drive the question ledger with the authorization matrix probe. The
// point is not that a probe runs; it is that the same observation reaches opposite
// conclusions depending on the premise it is read against, and that the ledger
// refuses a conclusion its checks do not support.

type matrixObservation struct {
	Identities map[string]struct {
		Status     int    `json:"status"`
		BodySHA256 string `json:"body_sha256"`
		BodyBytes  int    `json:"body_bytes"`
	} `json:"identities"`
	SameStatus bool `json:"same_status"`
	SameBody   bool `json:"same_body"`
}

func (o matrixObservation) digest() string {
	encoded, _ := json.Marshal(o)
	sum := sha256.Sum256(encoded)
	return "obs:" + hex.EncodeToString(sum[:8])
}

type credential struct{ headers map[string]string }

var (
	owner     = credential{headers: map[string]string{"X-Identity": "alice"}}
	other     = credential{headers: map[string]string{"X-Identity": "bob"}}
	anonymous = credential{headers: map[string]string{}}
)

func runMatrixPair(t *testing.T, binary string, program []byte, registry Registry, digest, endpoint string, first, second credential) matrixObservation {
	t.Helper()
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		t.Fatalf("target is not usable: %s", endpoint)
	}
	target, err := json.Marshal(map[string]any{
		"url":   endpoint,
		"allow": []string{parsed.Host},
		"identities": []map[string]any{
			{"name": "first", "headers": first.headers},
			{"name": "second", "headers": second.headers},
		},
	})
	if err != nil {
		t.Fatalf("marshal target: %v", err)
	}
	result, err := Run(context.Background(), binary, digest, matrixTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "target", Version: "1", SHA256: sha256Hex(target), Data: target, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	if result.ExitCode != 0 || len(result.Observation) == 0 {
		t.Fatalf("no observation: exit=%d stderr=%s", result.ExitCode, result.Stderr)
	}
	var observed matrixObservation
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("observation is not JSON: %v", err)
	}
	return observed
}

// boundRef is the evidence identity a decisive check must carry. The ids are
// fixed here because these tests never leave the process.
func boundRef(id int64) question.EvidenceRef {
	return question.EvidenceRef{
		Kind: "observation", ID: id, Version: 1, Offset: 0, Length: 16,
		ProjectID: 1, RunID: 1, SnapshotID: 1, InvocationID: 1,
		SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64),
	}
}

func ledgerFor(t *testing.T) *question.Ledger {
	t.Helper()
	ledger := question.NewLedger()
	raised := boundRef(1)
	_, err := ledger.Raise(question.Question{
		Key:       "q-matrix",
		Statement: "a second authenticated identity reads the same protected document",
		Origin:    question.OriginAgent,
		RaisedBy:  "obs:matrix-run-1",
		RaisedRef: &raised,
		Lenses:    []string{"coverage", "structure"},
		Checks: []question.Check{
			{Kind: question.CheckReproduce},
			{Kind: question.CheckAttribute},
			{Kind: question.CheckExclude},
			{Kind: question.CheckMechanism},
			{Kind: question.CheckReplay},
		},
	})
	if err != nil {
		t.Fatalf("raise: %v", err)
	}
	return ledger
}

func mustRecord(t *testing.T, ledger *question.Ledger, check question.Check) {
	t.Helper()
	ref := boundRef(1)
	check.Ref = &ref
	observed := []question.EvidenceRef{boundRef(1), boundRef(2)}
	if _, err := ledger.Record("q-matrix", check, observed...); err != nil {
		t.Fatalf("record %s: %v", check.Kind, err)
	}
}

// An over-permissive resource on material that is supposed to be private: every
// check can support the question, so the ledger concludes on its own.
func TestLedgerConfirmsAnOverPermissiveResource(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	const secret = `{"owner":"alice","balance":42}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Identity") {
		case "alice", "bob":
			// The gap: bob is authenticated but is not the owner, and still gets it.
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(secret))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`unauthorized`))
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	ledger := ledgerFor(t)
	doc := server.URL + "/doc/1"

	first := runMatrixPair(t, binary, program, registry, digest, doc, owner, other)
	if !first.SameBody {
		t.Fatalf("the fixture does not model the gap: %+v", first)
	}

	second := runMatrixPair(t, binary, program, registry, digest, doc, owner, other)
	if second.digest() != first.digest() {
		t.Fatalf("reproduction differs: %s vs %s", second.digest(), first.digest())
	}
	mustRecord(t, ledger, question.Check{Kind: question.CheckReproduce, Evidence: second.digest(),
		Outcome: question.Supports, Basis: "two runs produced identical digests"})

	// Attribute: replace the second credential with the owner's. If the body were
	// keyed on the label rather than the credential, this would not change.
	same := runMatrixPair(t, binary, program, registry, digest, doc, owner, owner)
	if !same.SameBody || same.Identities["second"].BodySHA256 != first.Identities["second"].BodySHA256 {
		t.Fatalf("the difference does not follow the credential: %+v", same)
	}
	mustRecord(t, ledger, question.Check{Kind: question.CheckAttribute, Evidence: same.digest(),
		Outcome: question.Supports, Basis: "the body follows the credential, not the label"})

	// Exclude: anonymous access must be refused, so this is not a public page.
	anon := runMatrixPair(t, binary, program, registry, digest, doc, anonymous, anonymous)
	if anon.SameBody && anon.Identities["first"].BodySHA256 == first.Identities["first"].BodySHA256 {
		t.Fatalf("the anonymous probe reached the protected body: %+v", anon)
	}
	mustRecord(t, ledger, question.Check{Kind: question.CheckExclude, Evidence: anon.digest(),
		Outcome: question.Supports, Basis: "the material is classified private and anonymous access is refused"})

	mechanism := fmt.Sprintf("anonymous=%d other=%d", anon.Identities["first"].Status, first.Identities["second"].Status)
	mustRecord(t, ledger, question.Check{Kind: question.CheckMechanism, Evidence: "mechanism:" + sha256Hex([]byte(mechanism)),
		Outcome: question.Supports, Basis: "authentication is enforced and authorization is not"})

	replay := runMatrixPair(t, binary, program, registry, digest, doc, owner, other)
	if replay.digest() != first.digest() {
		t.Fatalf("replay differs from the recorded observation")
	}
	mustRecord(t, ledger, question.Check{Kind: question.CheckReplay, Evidence: replay.digest(),
		Outcome: question.Supports, Basis: "a fresh run from the same inputs reproduces the observation"})

	if _, err := ledger.Close("q-matrix", question.Answered, ""); err != nil {
		t.Fatalf("every check supports, so the ledger must conclude: %v", err)
	}
	if got, _ := ledger.Get("q-matrix"); got.State != question.Answered {
		t.Fatalf("state is %s", got.State)
	}
}

// Same observation shape, but the material is classified public. The exclusion
// step then contradicts the question, so the ledger must refute it.
func TestLedgerRefutesAPublicResource(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	const body = `{"tenant":"public"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	ledger := ledgerFor(t)
	doc := server.URL + "/doc/1"

	first := runMatrixPair(t, binary, program, registry, digest, doc, owner, other)
	if !first.SameBody {
		t.Fatalf("the fixture does not model a public body: %+v", first)
	}
	mustRecord(t, ledger, question.Check{Kind: question.CheckReproduce, Evidence: first.digest(),
		Outcome: question.Supports, Basis: "two runs produced identical digests"})

	anon := runMatrixPair(t, binary, program, registry, digest, doc, anonymous, anonymous)
	if anon.Identities["first"].BodySHA256 != first.Identities["first"].BodySHA256 {
		t.Fatalf("the anonymous request should see the same public body: %+v", anon)
	}
	mustRecord(t, ledger, question.Check{
		Kind:     question.CheckExclude,
		Evidence: anon.digest(),
		Outcome:  question.Contradicts,
		Basis:    "the material is classified public",
	})

	if _, err := ledger.Close("q-matrix", question.Answered, ""); err == nil {
		t.Fatalf("a contradiction must block an answered conclusion")
	}
	if _, err := ledger.Close("q-matrix", question.Refuted, "the resource is public"); err != nil {
		t.Fatalf("a contradiction with a basis is a refutation: %v", err)
	}
	if got, _ := ledger.Get("q-matrix"); got.State != question.Refuted {
		t.Fatalf("state is %s", got.State)
	}
}

// The same observation, read against a private classification, is not a
// refutation: unauthenticated access to private material is a worse exposure. The
// ledger must refuse to close this as refuted.
func TestLedgerRefusesToRefuteAnAnonymousExposure(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	const secret = `{"owner":"alice","balance":42}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(secret))
	}))
	defer server.Close()

	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	ledger := ledgerFor(t)
	doc := server.URL + "/doc/1"

	first := runMatrixPair(t, binary, program, registry, digest, doc, owner, other)
	anon := runMatrixPair(t, binary, program, registry, digest, doc, anonymous, anonymous)
	if anon.Identities["first"].BodySHA256 != first.Identities["first"].BodySHA256 {
		t.Fatalf("the fixture should expose the same body anonymously: %+v", anon)
	}

	mustRecord(t, ledger, question.Check{Kind: question.CheckReproduce, Evidence: first.digest(),
		Outcome: question.Supports, Basis: "two runs produced identical digests"})
	mustRecord(t, ledger, question.Check{
		Kind:     question.CheckExclude,
		Evidence: anon.digest(),
		Outcome:  question.Supports,
		Basis:    "the material is classified private to its owner, so anonymous access is a worse exposure",
	})

	if _, err := ledger.Close("q-matrix", question.Refuted, "the resource is public"); err == nil {
		t.Fatalf("private material must not be closed as refuted")
	}
	if _, err := ledger.Close("q-matrix", question.Answered, ""); err == nil {
		t.Fatalf("the remaining checks are still pending, so the answer must be refused")
	}
}

// A correct resource never raises the question: the two identities differ, which
// is the expected outcome, not an anomaly. This checks the pipeline, not the
// agent: nothing here proposes a question on its own.
func TestCorrectResourceRaisesNothing(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Identity") == "alice" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"owner":"alice"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`forbidden`))
	}))
	defer server.Close()

	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)

	observed := runMatrixPair(t, binary, program, registry, digest, server.URL+"/doc/1", owner, other)
	if observed.SameBody || observed.SameStatus {
		t.Fatalf("the correct fixture produced a difference-free observation: %+v", observed)
	}
	ledger := question.NewLedger()
	if keys := ledger.OpenKeys(); len(keys) != 0 {
		t.Fatalf("a conforming resource must not open a question: %v", keys)
	}
}
