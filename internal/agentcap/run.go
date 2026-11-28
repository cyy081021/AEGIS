package agentcap

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("archive capability service unavailable")

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Run executes a fixed capability over the same trusted local session used for
// management checks. Only the selected tool and plain text reach the child.
func Run(ctx context.Context, key, data string) (json.RawMessage, error) {
	if err := validateText(data); err != nil {
		return nil, err
	}
	if _, ok := toolForKey(key); !ok {
		return nil, ErrUnknown
	}
	var output json.RawMessage
	err := localMCP(ctx, func(session *mcpSession) error {
		tool, err := session.selectTool(key)
		if err != nil {
			return err
		}
		if key == DigestKey {
			if _, err := session.readDigestSkill(); err != nil {
				return err
			}
		}
		output, err = session.invoke(tool, key, data)
		return err
	})
	if err != nil {
		return nil, ErrUnavailable
	}
	return output, nil
}

var errMCPDisconnected = errors.New("archive MCP disconnected")
var errMCPHandshake = errors.New("archive MCP identity not verified")
var errSkillIntegrity = errors.New("archive digest skill integrity mismatch")

type mcpSession struct {
	reader            *bufio.Reader
	writer            *json.Encoder
	nextID            int
	supportsResources bool
}

func (s *mcpSession) call(method string, params, dst any) error {
	s.nextID++
	if err := s.writer.Encode(rpcRequest{JSONRPC: "2.0", ID: s.nextID, Method: method, Params: marshalParams(params)}); err != nil {
		return errMCPDisconnected
	}
	var response rpcResponse
	if err := readResponseFrame(s.reader, &response); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, os.ErrClosed) {
			return errMCPDisconnected
		}
		return ErrUnavailable
	}
	if response.JSONRPC != "2.0" || string(response.ID) != fmt.Sprint(s.nextID) || response.Error != nil {
		return ErrUnavailable
	}
	if dst != nil && json.Unmarshal(response.Result, dst) != nil {
		return ErrUnavailable
	}
	return nil
}

func (s *mcpSession) initialize(ownDigest string) error {
	var reply struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Tools     json.RawMessage `json:"tools"`
			Resources json.RawMessage `json:"resources"`
		} `json:"capabilities"`
		ServerInfo struct {
			Name         string `json:"name"`
			BinarySHA256 string `json:"binary_sha256"`
		} `json:"serverInfo"`
	}
	params := map[string]any{"protocolVersion": ProtocolVersion, "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "aegis-agentcap", "version": "0.4.0"}}
	if err := s.call("initialize", params, &reply); err != nil {
		if errors.Is(err, errMCPDisconnected) {
			return err
		}
		return errMCPHandshake
	}
	if reply.ProtocolVersion != ProtocolVersion || reply.ServerInfo.Name != "aegis-archive-mcp" ||
		reply.ServerInfo.BinarySHA256 != ownDigest || !supportsListChangedFalse(reply.Capabilities.Tools) {
		return errMCPHandshake
	}
	s.supportsResources = supportsListChangedFalse(reply.Capabilities.Resources)
	if err := s.writer.Encode(rpcRequest{JSONRPC: "2.0", Method: "notifications/initialized"}); err != nil {
		return errMCPDisconnected
	}
	return nil
}

func (s *mcpSession) selectTool(key string) (string, error) {
	tool, ok := toolForKey(key)
	if !ok {
		return "", ErrUnknown
	}
	var listed struct {
		Tools []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
			Capability  string          `json:"capability"`
			SkillSHA256 string          `json:"skill_sha256"`
		} `json:"tools"`
	}
	if err := s.call("tools/list", map[string]any{}, &listed); err != nil {
		return "", err
	}
	if !listedTool(listed.Tools, tool, key) {
		return "", ErrUnavailable
	}
	return tool, nil
}

type SkillResource struct {
	URI      string `json:"uri"`
	MIMEType string `json:"mime_type"`
	Text     string `json:"text"`
	SHA256   string `json:"sha256"`
	Protocol string `json:"protocol"`
}

func (s *mcpSession) readDigestSkill() (SkillResource, error) {
	if !s.supportsResources {
		return SkillResource{}, ErrUnavailable
	}
	var result struct {
		Contents []struct {
			URI      string `json:"uri"`
			MIMEType string `json:"mimeType"`
			Text     string `json:"text"`
			SHA256   string `json:"sha256"`
		} `json:"contents"`
	}
	if err := s.call("resources/read", map[string]any{"uri": DigestSkillURI}, &result); err != nil {
		return SkillResource{}, err
	}
	if len(result.Contents) != 1 {
		return SkillResource{}, errSkillIntegrity
	}
	entry := result.Contents[0]
	if entry.URI != DigestSkillURI || entry.MIMEType != "text/markdown" ||
		entry.SHA256 != DigestSkillSHA256 || skillHash(entry.Text) != DigestSkillSHA256 {
		return SkillResource{}, errSkillIntegrity
	}
	return SkillResource{entry.URI, entry.MIMEType, entry.Text, entry.SHA256, ProtocolVersion}, nil
}

func supportsListChangedFalse(raw json.RawMessage) bool {
	var declaration struct {
		ListChanged *bool `json:"listChanged"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &declaration) != nil || declaration.ListChanged == nil {
		return false
	}
	return !*declaration.ListChanged
}

func (s *mcpSession) invoke(tool, key, text string) (json.RawMessage, error) {
	var result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	args := map[string]any{"name": tool, "arguments": map[string]string{"text": text}}
	if err := s.call("tools/call", args, &result); err != nil {
		return nil, err
	}
	if result.IsError || len(result.Content) != 1 || result.Content[0].Type != "text" {
		return nil, ErrUnavailable
	}
	raw := json.RawMessage(result.Content[0].Text)
	if !json.Valid(raw) || len(raw) > 256 || validateOutput(key, raw) != nil {
		return nil, ErrUnavailable
	}
	return raw, nil
}

func localMCP(ctx context.Context, visit func(*mcpSession) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := executablePath()
	digest := selfExecutableSHA256()
	if err != nil || digest == "" {
		return errMCPHandshake
	}
	return withMCP(ctx, func(c context.Context) *exec.Cmd {
		return exec.CommandContext(c, path, "archive-mcp")
	}, digest, visit)
}

// withMCP owns the pipes and always waits for the child. The command factory
// is private so production callers can only start the fixed local adapter.
func withMCP(ctx context.Context, command func(context.Context) *exec.Cmd, digest string, visit func(*mcpSession) error) error {
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := command(bounded)
	cmd.Env = []string{}
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return errMCPDisconnected
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errMCPDisconnected
	}
	defer stdout.Close()
	if err = cmd.Start(); err != nil {
		if bounded.Err() != nil {
			return bounded.Err()
		}
		return errMCPDisconnected
	}
	session := &mcpSession{reader: bufio.NewReaderSize(stdout, 32<<10), writer: json.NewEncoder(stdin)}
	err = session.initialize(digest)
	if err == nil {
		err = visit(session)
	}
	_ = stdin.Close()
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case waitErr := <-wait:
		if waitErr != nil && err == nil {
			err = errMCPDisconnected
		}
	case <-bounded.Done():
		_ = cmd.Process.Kill()
		<-wait
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-wait
		if err == nil {
			err = errMCPDisconnected
		}
	}
	if bounded.Err() != nil {
		return bounded.Err()
	}
	return err
}

func executablePath() (string, error) {
	if runtime.GOOS == "linux" {
		return "/proc/self/exe", nil
	}
	return os.Executable()
}

func validateOutput(key string, raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return ErrUnavailable
	}
	readCount := func(name string) (int64, bool) {
		if len(fields) != 1 || fields[name] == nil {
			return 0, false
		}
		var n int64
		if json.Unmarshal(fields[name], &n) != nil || n < 0 {
			return 0, false
		}
		return n, true
	}
	switch key {
	case WordsKey:
		_, ok := readCount("words")
		if !ok {
			return ErrUnavailable
		}
	case LinesKey:
		_, ok := readCount("lines")
		if !ok {
			return ErrUnavailable
		}
	case DigestKey:
		if len(fields) != 2 || fields["sha256"] == nil || fields["bytes"] == nil {
			return ErrUnavailable
		}
		var digest string
		var size int64
		if json.Unmarshal(fields["sha256"], &digest) != nil || json.Unmarshal(fields["bytes"], &size) != nil || size < 0 || len(digest) != 64 || strings.Trim(digest, "0123456789abcdef") != "" {
			return ErrUnavailable
		}
	default:
		return ErrUnknown
	}
	return nil
}

func selfExecutableSHA256() string {
	path, err := executablePath()
	if err != nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func marshalParams(value any) json.RawMessage {
	b, _ := json.Marshal(value)
	return b
}

func listedTool(tools []struct {
	Name        string          `json:"name"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Capability  string          `json:"capability"`
	SkillSHA256 string          `json:"skill_sha256"`
}, expected, key string) bool {
	for _, t := range tools {
		if t.Name == expected && t.Capability == key && compatibleTextSchema(t.InputSchema) &&
			(key != DigestKey || t.SkillSHA256 == DigestSkillSHA256) {
			return true
		}
	}
	return false
}

// compatibleTextSchema admits only the fixed caller-supplied plain-text
// contract. A valid but unrelated JSON schema is not evidence that the fixed
// tool accepts the argument shape this client is about to send.
func compatibleTextSchema(raw json.RawMessage) bool {
	const expected = `{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string","maxLength":32768}}}`
	return bytesEqual(canonicalJSON(raw), canonicalJSON(json.RawMessage(expected)))
}

// The trusted archive protocol emits exactly one newline-terminated JSON object
// per reply. Reject an oversized or partial frame before allocating a JSON tree.
func readResponseFrame(r *bufio.Reader, dst *rpcResponse) error {
	frame, err := r.ReadSlice('\n')
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if err := json.Unmarshal(frame, dst); err != nil {
		return fmt.Errorf("%w: malformed JSON-RPC frame", ErrUnavailable)
	}
	return nil
}
