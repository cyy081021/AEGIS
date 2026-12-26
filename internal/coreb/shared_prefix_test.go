package coreb

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func TestSplitSharedResearchSystemCrossRoleIdenticalPrefix(t *testing.T) {
	mkSnap := func(profile, role, sys string) agentconfig.Snapshot {
		return agentconfig.Snapshot{
			Profile: profile, Version: 1,
			Config: agentconfig.Config{
				Role:     role,
				Domain:   "web-api-redteam",
				Goal:     "Audit target service",
				System:   sys,
				Provider: "deepseek",
			},
		}
	}
	proto := cloudProtocol(agentruntime.DeepSeekProtocol)
	_, coordSys, err := v2ProfileAtVersion(mkSnap("coord", "redteam-coordinator", "Coordinate specialists."), agentruntime.ResearchStep, proto, 4, 7)
	if err != nil {
		t.Fatal(err)
	}
	_, workerSys, err := v2ProfileAtVersion(mkSnap("worker", "dynamic-http", "Execute HTTP experiments."), agentruntime.ResearchStep, proto, 4, 7)
	if err != nil {
		t.Fatal(err)
	}
	_, verifierSys, err := v2ProfileAtVersion(mkSnap("verifier", "independent-verifier", "Independently verify findings."), agentruntime.ResearchStep, proto, 4, 7)
	if err != nil {
		t.Fatal(err)
	}

	cShared, cPersona, ok1 := splitSharedResearchSystem(coordSys)
	wShared, wPersona, ok2 := splitSharedResearchSystem(workerSys)
	vShared, vPersona, ok3 := splitSharedResearchSystem(verifierSys)
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("expected all v7 prompts to split cleanly: ok=%v,%v,%v", ok1, ok2, ok3)
	}
	if cShared != wShared || wShared != vShared {
		t.Fatalf("expected byte-identical shared contract prefix across roles")
	}
	if !strings.HasPrefix(cPersona, "Role: redteam-coordinator\n") || !strings.Contains(cPersona, "Coordinate specialists.") {
		t.Fatalf("coordinator persona corrupted: %q", cPersona)
	}
	if !strings.HasPrefix(vPersona, "Role: independent-verifier\n") || !strings.Contains(vPersona, "Independently verify findings.") {
		t.Fatalf("verifier persona corrupted: %q", vPersona)
	}
	if cShared+"\n"+cPersona != coordSys || wShared+"\n"+wPersona != workerSys || vShared+"\n"+vPersona != verifierSys {
		t.Fatalf("lossless round-trip failed between split parts and full system prompt")
	}
}

func TestCrossRoleSharedPrefixAndAppendOnlyQuestionIndex(t *testing.T) {
	makeSource := func(cit int, id int64, body string) citation {
		sha := requestHash([]byte(body))
		return citation{
			Ordinal: cit, Citation: cit,
			ResolvedFixedSource: contextmanager.ResolvedFixedSource{
				FixedSourceV2: contextmanager.FixedSourceV2{
					Kind: "artifact", ID: id, Version: 1, Origin: "explicit",
					Role:           fmt.Sprintf("obs-%d", cit),
					Representation: "original_excerpt",
					OriginalSHA256: sha, ExcerptSHA256: sha,
					Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
				},
				Name: fmt.Sprintf("obs-%02d.txt", cit), ByteLength: int64(len(body)), Content: body,
			},
		}
	}

	sharedContract := policyV4 + "\n\nShared research-step@1 v7 contract."
	sources := []citation{
		makeSource(1, 101, strings.Repeat("goal & architecture spec line\n", 100)),
		makeSource(2, 102, strings.Repeat("static audit observation block 1\n", 120)),
		makeSource(3, 103, strings.Repeat("static audit observation block 2\n", 120)),
		makeSource(4, 104, strings.Repeat("dynamic probe observation block 3\n", 120)),
	}
	extra := makeSource(5, 105, strings.Repeat("extra dynamic replay evidence\n", 80))

	buildTurn1 := func(srcs []citation, persona, rv, q string) []agentruntime.Message {
		msgs := []agentruntime.Message{{Role: "system", Content: sharedContract}}
		for _, s := range srcs {
			raw, _ := json.Marshal(s)
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: string(raw)})
		}
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: rolePersonaPrefix + persona})
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: rv})
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: q})
		return msgs
	}

	// 1. Cross-role Turn 1 cold start: dynamic_http (4 sources) vs independent_verifier (5 sources).
	// The entire shared system contract + first 4 observations MUST match byte-for-byte from index 0.
	workerT1 := buildTurn1(sources, "Role: dynamic-http\nSystem: Probe routes.", `{"rv":1}`, "Turn 1 worker question")
	verifierT1 := buildTurn1(append(append([]citation(nil), sources...), extra), "Role: independent-verifier\nSystem: Verify findings.", `{"rv":2}`, "Turn 1 verifier question")
	for i := 0; i <= len(sources); i++ {
		if workerT1[i] != verifierT1[i] {
			t.Fatalf("cross-role prefix diverged at msg[%d]: worker=%q verifier=%q", i, workerT1[i].Content[:min(40, len(workerT1[i].Content))], verifierT1[i].Content[:min(40, len(verifierT1[i].Content))])
		}
	}
	stab := MeasureTurnPrefixStability(workerT1, verifierT1)
	if stab.PrefixRetentionOfPrevPct < 90.0 {
		t.Fatalf("expected cross-role Turn 1 shared prefix >= 90%% of prior worker bytes, got %.2f%%", stab.PrefixRetentionOfPrevPct)
	}

	// 2. Intra-conversation Turn 2 projection with [role_persona] placed between blocks[0].sources and Turn 1 question.
	personaMsg := rolePersonaPrefix + "Role: dynamic-http\nSystem: Probe routes."
	q1 := `Turn 1 directive. State and constraints: {"available_controls":["api_http","api_matrix","read_source","extra_padding_to_exceed_64_bytes_threshold"],"questions":[]}`
	a1 := `{"schema_version":1,"kind":"act","thought":"probe","action":{"tool":"api_http","arguments":{}}}`
	q2 := `Turn 2 directive. State and constraints: {"available_controls":["api_http"],"questions":[]}`
	allT2 := append(append([]citation(nil), sources...), extra)

	rawT2 := []agentruntime.Message{{Role: "system", Content: sharedContract}}
	b1 := historySourceBlock{start: len(rawT2), sequence: 1, sources: sources}
	for _, s := range sources {
		raw, _ := json.Marshal(s)
		rawT2 = append(rawT2, agentruntime.Message{Role: "user", Content: string(raw)})
	}
	rawT2 = append(rawT2, agentruntime.Message{Role: "user", Content: personaMsg})
	b1.questionIdx = len(rawT2)
	rawT2 = append(rawT2, agentruntime.Message{Role: "user", Content: q1})
	rawT2 = append(rawT2, agentruntime.Message{Role: "assistant", Content: a1})
	tail := historySourceBlock{start: len(rawT2), sequence: 3, sources: allT2}
	for _, s := range allT2 {
		raw, _ := json.Marshal(s)
		rawT2 = append(rawT2, agentruntime.Message{Role: "user", Content: string(raw)})
	}
	rawT2 = append(rawT2, agentruntime.Message{Role: "user", Content: `{"rv":2}`})
	rawT2 = append(rawT2, agentruntime.Message{Role: "user", Content: q2})

	projT2, _ := projectWorkingHistoryRemap(rawT2, []historySourceBlock{b1}, tail, researchSourceAliases)

	// Verify [role_persona] survived untouched immediately after S1..S4, and q1 was frozen cleanly.
	personaPos := 1 + len(sources)
	if projT2[personaPos].Content != personaMsg {
		t.Fatalf("role_persona was altered or shifted: got %q", projT2[personaPos].Content)
	}
	if !strings.HasPrefix(projT2[personaPos+1].Content, "Historical user message 1.") || !strings.Contains(projT2[personaPos+1].Content, archivedStateMarker) {
		t.Fatalf("expected Turn 1 question at index %d to be frozen, got %q", personaPos+1, projT2[personaPos+1].Content)
	}
	// Verify Turn 1 -> Turn 2 retains exact byte-identical prefix through [role_persona].
	for i := 0; i <= personaPos; i++ {
		if workerT1[i] != projT2[i] {
			t.Fatalf("Turn 1 -> Turn 2 prefix diverged at msg[%d]", i)
		}
	}
	var expectedSrcMsgs []agentruntime.Message
	for _, s := range allT2 {
		raw, _ := json.Marshal(s)
		expectedSrcMsgs = append(expectedSrcMsgs, agentruntime.Message{Role: "user", Content: string(raw)})
	}
	if !verifyAppendOnlyResearchMessages(projT2, expectedSrcMsgs, q2) {
		t.Fatalf("Turn 2 with split role_persona failed cryptographic append-only source verification")
	}
}
