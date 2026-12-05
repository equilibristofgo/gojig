package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
)

// RPCRequest represents a JSON-RPC 2.0 request
type RPCRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int64       `json:"id,omitempty"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

// RPCResponse represents a JSON-RPC 2.0 response
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// GoplsMCPClient connects to `gopls mcp` via stdio
type GoplsMCPClient struct {
	cmd     *exec.Cmd
	dir     string
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	reader  *bufio.Reader
	nextID  int64
	mu      sync.Mutex
	pending map[int64]chan RPCResponse
}

func StartGoplsMCP(ctx context.Context, dir ...string) (*GoplsMCPClient, error) {
	cmd := exec.CommandContext(ctx, "gopls", "mcp")
	workDir := ""
	if len(dir) > 0 && dir[0] != "" {
		workDir = dir[0]
		cmd.Dir = workDir
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to open stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to open stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start gopls mcp: %w", err)
	}

	client := &GoplsMCPClient{
		cmd:     cmd,
		dir:     workDir,
		stdin:   stdin,
		stdout:  stdout,
		reader:  bufio.NewReader(stdout),
		pending: make(map[int64]chan RPCResponse),
	}

	go client.listenLoop()

	// Initialize MCP protocol handshake
	if err := client.initialize(); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to initialize MCP session: %w", err)
	}

	return client, nil
}

func (c *GoplsMCPClient) listenLoop() {
	for {
		line, err := c.reader.ReadBytes('\n')
		if err != nil {
			return
		}

		var resp RPCResponse
		if err := json.Unmarshal(line, &resp); err == nil && resp.ID != 0 {
			c.mu.Lock()
			ch, ok := c.pending[resp.ID]
			if ok {
				delete(c.pending, resp.ID)
				ch <- resp
			}
			c.mu.Unlock()
		}
	}
}

func (c *GoplsMCPClient) call(method string, params interface{}) (json.RawMessage, error) {
	id := atomic.AddInt64(&c.nextID, 1)
	req := RPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}

	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	respCh := make(chan RPCResponse, 1)
	c.mu.Lock()
	c.pending[id] = respCh
	c.mu.Unlock()

	c.mu.Lock()
	_, err = c.stdin.Write(append(data, '\n'))
	c.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("write error: %w", err)
	}

	resp := <-respCh
	if resp.Error != nil {
		return nil, fmt.Errorf("RPC error %d: %s", resp.Error.Code, resp.Error.Message)
	}

	return resp.Result, nil
}

func (c *GoplsMCPClient) notify(method string, params interface{}) error {
	req := RPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	}
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.stdin.Write(append(data, '\n'))
	return err
}

func (c *GoplsMCPClient) initialize() error {
	initParams := map[string]interface{}{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]interface{}{},
		"clientInfo": map[string]string{
			"name":    "go-clef-poc",
			"version": "1.0",
		},
	}

	_, err := c.call("initialize", initParams)
	if err != nil {
		return err
	}

	return c.notify("notifications/initialized", map[string]interface{}{})
}

// CallTool invokes an MCP tool
func (c *GoplsMCPClient) CallTool(name string, arguments map[string]interface{}) (string, error) {
	params := map[string]interface{}{
		"name":      name,
		"arguments": arguments,
	}

	raw, err := c.call("tools/call", params)
	if err != nil {
		return "", err
	}

	var toolResult struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}

	if err := json.Unmarshal(raw, &toolResult); err != nil {
		return string(raw), nil
	}

	var output string
	for _, item := range toolResult.Content {
		output += item.Text + "\n"
	}

	return output, nil
}

// Search searches for symbols across the Go workspace
func (c *GoplsMCPClient) Search(query string) (string, error) {
	return c.CallTool("go_search", map[string]interface{}{
		"query": query,
	})
}

// FileContext gets dependencies and declarations for a file
func (c *GoplsMCPClient) FileContext(filePath string) (string, error) {
	return c.CallTool("go_file_context", map[string]interface{}{
		"file": filePath,
	})
}

// SymbolReferences finds references to a symbol from a file
func (c *GoplsMCPClient) SymbolReferences(filePath, symbol string) (string, error) {
	return c.CallTool("go_symbol_references", map[string]interface{}{
		"file":   filePath,
		"symbol": symbol,
	})
}

// Diagnostics checks for build and type errors on files
func (c *GoplsMCPClient) Diagnostics(filePaths []string) (string, error) {
	return c.CallTool("go_diagnostics", map[string]interface{}{
		"files": filePaths,
	})
}

func (c *GoplsMCPClient) Restart(ctx context.Context) error {
	_ = c.Close()

	cmd := exec.CommandContext(ctx, "gopls", "mcp")
	if c.dir != "" {
		cmd.Dir = c.dir
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed to open stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to open stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start gopls mcp: %w", err)
	}

	c.cmd = cmd
	c.stdin = stdin
	c.stdout = stdout
	c.reader = bufio.NewReader(stdout)
	c.pending = make(map[int64]chan RPCResponse)
	atomic.StoreInt64(&c.nextID, 0)

	go c.listenLoop()

	return c.initialize()
}

func (c *GoplsMCPClient) Close() error {
	if c.stdin != nil {
		c.stdin.Close()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		return c.cmd.Process.Kill()
	}
	return nil
}
