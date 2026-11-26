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

// Run executes a fixed capability by starting the trusted archive-mcp
// subcommand and speaking MCP 2025-06-18 over its stdio. The child receives
// only the selected tool and plain text; it inherits no environment or secrets.
func Run(ctx context.Context, key, data string) (json.RawMessage, error) {
	if err := validateText(data); err != nil {
		return nil, err
	}
	tool, ok := toolForKey(key)
	if !ok {
		return nil, ErrUnknown
	}
	path, err := executablePath()
	ownDigest := selfExecutableSHA256()
	if err != nil || ownDigest == "" {
		return nil, ErrUnavailable
	}
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, path, "archive-mcp")
	cmd.Env = []string{}
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, ErrUnavailable
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, ErrUnavailable
	}
	if err = cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, ErrUnavailable
	}
	reader := bufio.NewReaderSize(stdout, 32<<10)
	encoder := json.NewEncoder(stdin)
	finished := false
	finish := func() error {
		_ = stdin.Close()
		wait := make(chan error, 1)
		go func() { wait <- cmd.Wait() }()
		select {
		case waitErr := <-wait:
			return waitErr
		case <-bounded.Done():
			_ = cmd.Process.Kill()
			<-wait
			return bounded.Err()
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			<-wait
			return ErrUnavailable
		}
	}
	defer func() {
		if !finished {
			_ = finish()
		}
	}()
	call := func(id int, method string, params any, dst any) error {
		if err := encoder.Encode(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: marshalParams(params)}); err != nil {
			return ErrUnavailable
		}
		var response rpcResponse
		if err := readResponseFrame(reader, &response); err != nil || response.JSONRPC != "2.0" || string(response.ID) != fmt.Sprint(id) || response.Error != nil {
			return ErrUnavailable
		}
		if dst != nil {
			if err := json.Unmarshal(response.Result, dst); err != nil {
				return ErrUnavailable
			}
		}
		return nil
	}
	var initialized struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name         string `json:"name"`
			Version      string `json:"version"`
			BinarySHA256 string `json:"binary_sha256"`
		} `json:"serverInfo"`
	}
	if err = call(1, "initialize", map[string]any{"protocolVersion": ProtocolVersion, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "aegis-agentcap", "version": "0.4.0"}}, &initialized); err != nil || initialized.ProtocolVersion != ProtocolVersion || initialized.ServerInfo.Name != "aegis-archive-mcp" || initialized.ServerInfo.BinarySHA256 != ownDigest {
		return nil, ErrUnavailable
	}
	if err = encoder.Encode(rpcRequest{JSONRPC: "2.0", Method: "notifications/initialized"}); err != nil {
		return nil, ErrUnavailable
	}
	var listed struct {
		Tools []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
			Capability  string          `json:"capability"`
			SkillSHA256 string          `json:"skill_sha256"`
		} `json:"tools"`
	}
	if err = call(2, "tools/list", map[string]any{}, &listed); err != nil || !listedTool(listed.Tools, tool, key) {
		return nil, ErrUnavailable
	}
	if key == DigestKey {
		var skill struct {
			Contents []struct {
				URI    string `json:"uri"`
				Text   string `json:"text"`
				SHA256 string `json:"sha256"`
			} `json:"contents"`
		}
		if err = call(3, "resources/read", map[string]any{"uri": DigestSkillURI}, &skill); err != nil || len(skill.Contents) != 1 || skill.Contents[0].URI != DigestSkillURI || skill.Contents[0].SHA256 != DigestSkillSHA256 || skillHash(skill.Contents[0].Text) != DigestSkillSHA256 {
			return nil, ErrUnavailable
		}
	}
	callID := 3
	if key == DigestKey {
		callID = 4
	}
	var result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err = call(callID, "tools/call", map[string]any{"name": tool, "arguments": map[string]string{"text": data}}, &result); err != nil || result.IsError || len(result.Content) != 1 || result.Content[0].Type != "text" {
		return nil, ErrUnavailable
	}
	out := json.RawMessage(result.Content[0].Text)
	if !json.Valid(out) || len(out) > 256 {
		return nil, ErrUnavailable
	}
	if err = validateOutput(key, out); err != nil {
		return nil, ErrUnavailable
	}
	finished = true
	if err = finish(); err != nil {
		return nil, ErrUnavailable
	}
	return out, nil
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
		if t.Name == expected && t.Capability == key && json.Valid(t.InputSchema) &&
			(key != DigestKey || t.SkillSHA256 == DigestSkillSHA256) {
			return true
		}
	}
	return false
}

// The trusted archive protocol emits exactly one newline-terminated JSON object
// per reply. Reject an oversized or partial frame before allocating a JSON tree.
func readResponseFrame(r *bufio.Reader, dst *rpcResponse) error {
	frame, err := r.ReadSlice('\n')
	if err != nil {
		return ErrUnavailable
	}
	return json.Unmarshal(frame, dst)
}
