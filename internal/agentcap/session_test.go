package agentcap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

const lifecycleFixtureDigest = "test-binary-digest"

var mcpFixtureMode = flag.String("mcp-fixture", "", "synthetic MCP subprocess response mode")

// TestMCPSubprocessFixture is re-executed as the MCP child. It can serve the
// fixed production protocol or return controlled frames for the fault tests.
func TestMCPSubprocessFixture(t *testing.T) {
	if !slices.Contains(os.Args, "-test.run=^TestMCPSubprocessFixture$") {
		return
	}
	if *mcpFixtureMode == "benchmark-production" {
		if ServeMCP(os.Stdin, os.Stdout) != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	in := bufio.NewScanner(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	for in.Scan() {
		var req rpcRequest
		if json.Unmarshal(in.Bytes(), &req) != nil {
			os.Exit(2)
		}
		if req.Method == "initialize" {
			version := ProtocolVersion
			if *mcpFixtureMode == "wrong-version" {
				version = "2099-01-01"
			}
			capabilities := `"capabilities":{"tools":{"listChanged":false},"resources":{"listChanged":false}},`
			if *mcpFixtureMode == "missing-tools" {
				capabilities = `"capabilities":{"resources":{"listChanged":false}},`
			}
			if *mcpFixtureMode == "missing-resources" {
				capabilities = `"capabilities":{"tools":{"listChanged":false}},`
			}
			_, _ = fmt.Fprintf(out, "{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{%q:%q,%s\"serverInfo\":{\"name\":\"aegis-archive-mcp\",\"binary_sha256\":\"test-binary-digest\"}}}\n", "protocolVersion", version, capabilities)
			_ = out.Flush()
			continue
		}
		if req.Method == "notifications/initialized" {
			continue
		}
		if req.Method == "tools/list" {
			switch *mcpFixtureMode {
			case "bad-schema":
				_, _ = io.WriteString(out, `{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"archive_words","capability":"words@1","inputSchema":{}}]}}`+"\n")
				_ = out.Flush()
				continue
			case "malformed":
				_, _ = io.WriteString(out, "{broken}\n")
				_ = out.Flush()
				continue
			case "oversized":
				_, _ = io.WriteString(out, strings.Repeat(" ", 33000)+"{}\n")
				_ = out.Flush()
				continue
			case "truncated":
				_, _ = io.WriteString(out, "{\"jsonrpc\":\"2.0\",\"id\":2}")
				_ = out.Flush()
				os.Exit(0)
			}
			// Abrupt disconnect: deliberately emit no JSON-RPC response.
			os.Exit(0)
		}
		if req.Method == "resources/read" {
			_ = json.NewEncoder(out).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"contents": []any{map[string]any{
					"uri": DigestSkillURI, "mimeType": "text/markdown", "text": "Synthetic corrupted body", "sha256": DigestSkillSHA256,
				}}},
			})
			_ = out.Flush()
		}
		if req.Method == "tools/call" {
			os.Exit(3)
		}
	}
	os.Exit(0)
}

func TestWithMCPAbruptDisconnectWaitsForChild(t *testing.T) {
	cmd, err := runMCPFixture(context.Background(), func(session *mcpSession) error {
		return session.call("tools/list", map[string]any{}, nil)
	})
	if !errors.Is(err, errMCPDisconnected) {
		t.Fatalf("expected disconnect failure, got %v", err)
	}
	if cmd.ProcessState == nil {
		t.Fatal("child process was not waited for")
	}
}

func TestWithMCPRejectsSyntheticProtocolFailuresAndReaps(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want error
	}{
		{"wrong-version", errMCPHandshake},
		{"missing-tools", errMCPHandshake},
		{"bad-schema", ErrUnavailable},
		{"malformed", ErrUnavailable},
		{"oversized", ErrUnavailable},
		{"truncated", errMCPDisconnected},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cmd, err := runMCPFixtureMode(context.Background(), tc.mode, func(session *mcpSession) error {
				if tc.mode == "bad-schema" {
					_, err := session.selectTool(WordsKey)
					return err
				}
				return session.call("tools/list", map[string]any{}, nil)
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want wrapped %v", err, tc.want)
			}
			if cmd.ProcessState == nil {
				t.Fatal("child process was not waited for")
			}
		})
	}
}

func TestWithMCPRequiresAdvertisedResourceBeforeRead(t *testing.T) {
	cmd, err := runMCPFixtureMode(context.Background(), "missing-resources", func(session *mcpSession) error {
		_, err := session.readDigestSkill()
		return err
	})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing resource declaration was not rejected: %v", err)
	}
	if cmd.ProcessState == nil {
		t.Fatal("child process was not waited for")
	}
}

func TestWithMCPContextCancellationKillsAndReapsChild(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd, err := runMCPFixture(ctx, func(*mcpSession) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	if cmd.ProcessState == nil {
		t.Fatal("canceled child process was not waited for")
	}
}

func TestWithMCPDeadlineKillsAndReapsChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	handshaken := false
	cmd, err := runMCPFixture(ctx, func(*mcpSession) error {
		handshaken = true
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline, got %v", err)
	}
	if !handshaken || cmd.ProcessState == nil {
		t.Fatal("deadline did not reap a verified local session")
	}
}

func TestWithMCPRejectsChangedSkillContents(t *testing.T) {
	cmd, err := runMCPFixture(context.Background(), func(session *mcpSession) error {
		resource, err := session.readDigestSkill()
		if resource.Text != "" {
			t.Fatal("unverified skill body escaped validation")
		}
		return err
	})
	if !errors.Is(err, errSkillIntegrity) || cmd.ProcessState == nil || !cmd.ProcessState.Success() {
		t.Fatalf("expected integrity failure and clean reaping, got %v %v", err, cmd.ProcessState)
	}
}

func runMCPFixture(ctx context.Context, visit func(*mcpSession) error) (*exec.Cmd, error) {
	return runMCPFixtureMode(ctx, "", visit)
}

func runMCPFixtureMode(ctx context.Context, mode string, visit func(*mcpSession) error) (*exec.Cmd, error) {
	var child *exec.Cmd
	digest := lifecycleFixtureDigest
	if mode == "benchmark-production" {
		digest = selfExecutableSHA256()
	}
	err := withMCP(ctx, func(c context.Context) *exec.Cmd {
		child = exec.CommandContext(c, os.Args[0], "-test.run=^TestMCPSubprocessFixture$", "-mcp-fixture="+mode)
		return child
	}, digest, visit)
	return child, err
}

func BenchmarkMCPFixedWords(b *testing.B) {
	const mode = "benchmark-production"
	check := func(s *mcpSession, tool string) error {
		data, err := s.invoke(tool, WordsKey, "alpha beta")
		if err != nil {
			return err
		}
		if string(data) != `{"words":2}` {
			return ErrUnavailable
		}
		return nil
	}
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			child, err := runMCPFixtureMode(context.Background(), mode, func(s *mcpSession) error {
				tool, err := s.selectTool(WordsKey)
				if err != nil {
					return err
				}
				return check(s, tool)
			})
			if err != nil || child.ProcessState == nil {
				b.Fatalf("cold call: %v", err)
			}
		}
	})
	b.Run("warm", func(b *testing.B) {
		b.ReportAllocs()
		b.StopTimer()
		child, err := runMCPFixtureMode(context.Background(), mode, func(s *mcpSession) error {
			tool, err := s.selectTool(WordsKey)
			if err != nil {
				return err
			}
			b.StartTimer()
			defer b.StopTimer()
			for i := 0; i < b.N; i++ {
				if err := check(s, tool); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil || child.ProcessState == nil {
			b.Fatalf("warm call: %v", err)
		}
	})
	b.Run("cancel_and_reap", func(b *testing.B) {
		b.StopTimer()
		for i := 0; i < b.N; i++ {
			ctx, cancel := context.WithCancel(context.Background())
			child, err := runMCPFixtureMode(ctx, mode, func(*mcpSession) error {
				b.StartTimer()
				cancel()
				return nil
			})
			b.StopTimer()
			cancel()
			if !errors.Is(err, context.Canceled) || child.ProcessState == nil {
				b.Fatalf("cleanup: %v", err)
			}
		}
	})
}
