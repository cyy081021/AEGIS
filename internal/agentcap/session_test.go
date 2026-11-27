package agentcap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

const lifecycleFixtureDigest = "test-binary-digest"

// TestMCPSubprocessFixture is re-executed as the MCP child. It speaks enough
// stdio JSON-RPC for withMCP to complete initialization, then exits without a
// response to tools/list. When left idle it waits for stdin to close so the
// parent cancellation path has a live child to reap.
func TestMCPSubprocessFixture(t *testing.T) {
	if !slices.Contains(os.Args, "-test.run=^TestMCPSubprocessFixture$") {
		return
	}
	in := bufio.NewScanner(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	for in.Scan() {
		var req rpcRequest
		if json.Unmarshal(in.Bytes(), &req) != nil {
			os.Exit(2)
		}
		if req.Method == "initialize" {
			_, _ = io.WriteString(out, "{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"protocolVersion\":\"2025-06-18\",\"serverInfo\":{\"name\":\"aegis-archive-mcp\",\"binary_sha256\":\"test-binary-digest\"}}}\n")
			_ = out.Flush()
			continue
		}
		if req.Method == "notifications/initialized" {
			continue
		}
		if req.Method == "tools/list" {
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
	var child *exec.Cmd
	err := withMCP(ctx, func(c context.Context) *exec.Cmd {
		child = exec.CommandContext(c, os.Args[0], "-test.run=^TestMCPSubprocessFixture$")
		return child
	}, lifecycleFixtureDigest, visit)
	return child, err
}
