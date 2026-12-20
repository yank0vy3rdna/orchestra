// Package mcptest checks that an MCP server configuration actually works by
// performing the MCP handshake (initialize + tools/list) against it.
package mcptest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/docker"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

// Result of a test run.
type Result struct {
	OK         bool     `json:"ok"`
	Error      string   `json:"error,omitempty"`
	ServerName string   `json:"server_name,omitempty"`
	Version    string   `json:"version,omitempty"`
	ToolCount  int      `json:"tool_count"`
	Tools      []string `json:"tools"` // first names, for display
	Stderr     string   `json:"stderr,omitempty"`
	DurationMS int64    `json:"duration_ms"`
}

const maxToolNames = 12

type rpcMsg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func initializeReq() string {
	return `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"orchestra-test","version":"1"}}}`
}

const (
	initializedNote = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	toolsListReq    = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
)

// collector accumulates handshake responses and reports when done.
type collector struct {
	mu   sync.Mutex
	res  Result
	got  int
	err  string
	done chan struct{}
	once sync.Once
}

func newCollector() *collector { return &collector{done: make(chan struct{})} }

func (c *collector) initialized() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.got > 0
}

func (c *collector) snapshot() (Result, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.res, c.err
}

func (c *collector) finish() { c.once.Do(func() { close(c.done) }) }

// feed handles one JSON-RPC message; returns true once the test is complete.
func (c *collector) feed(line []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	var m rpcMsg
	if json.Unmarshal(bytes.TrimSpace(line), &m) != nil || len(m.ID) == 0 {
		return false
	}
	if m.Error != nil {
		c.err = m.Error.Message
		c.finish()
		return true
	}
	switch string(m.ID) {
	case "1":
		var r struct {
			ServerInfo struct{ Name, Version string } `json:"serverInfo"`
		}
		_ = json.Unmarshal(m.Result, &r)
		c.res.ServerName, c.res.Version = r.ServerInfo.Name, r.ServerInfo.Version
		c.got = 1
	case "2":
		var r struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		_ = json.Unmarshal(m.Result, &r)
		c.res.ToolCount = len(r.Tools)
		for i, t := range r.Tools {
			if i >= maxToolNames {
				break
			}
			c.res.Tools = append(c.res.Tools, t.Name)
		}
		c.res.OK = true
		c.finish()
		return true
	}
	return false
}

// RunStdio starts the server in a throwaway agent container and talks MCP over stdin/stdout.
func RunStdio(ctx context.Context, rt *docker.Runtime, image string, m *store.MCPServer) Result {
	start := time.Now()
	res := runStdio(ctx, rt, image, m)
	res.DurationMS = time.Since(start).Milliseconds()
	if res.Tools == nil {
		res.Tools = []string{}
	}
	return res
}

func runStdio(ctx context.Context, rt *docker.Runtime, image string, m *store.MCPServer) Result {
	if !rt.ImageExists(ctx, image) {
		return Result{Error: fmt.Sprintf("agent image %q is not built yet", image)}
	}
	name := fmt.Sprintf("orchestra-mcp-test-%d", time.Now().UnixNano()%1_000_000)
	cid, err := rt.CreateUtility(ctx, image, name)
	if err != nil {
		return Result{Error: err.Error()}
	}
	defer rt.RemoveByName(context.Background(), name)
	for i := 0; i < 30; i++ {
		if _, _, code, err := rt.Run(ctx, cid, docker.ExecOpts{Cmd: []string{"test", "-f", "/tmp/orchestra-ready"}, User: "root"}); err == nil && code == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return Result{Error: ctx.Err().Error()}
		case <-time.After(500 * time.Millisecond):
		}
	}
	env := []string{"HOME=" + docker.AgentHome}
	for k, v := range m.Env {
		env = append(env, k+"="+v)
	}
	pr, pw := io.Pipe()
	p, err := rt.Exec(ctx, cid, docker.ExecOpts{Cmd: append([]string{m.Command}, m.Args...), Env: env, WorkDir: docker.Workspace, Stdin: pr})
	if err != nil {
		return Result{Error: err.Error()}
	}
	var errBuf lockedBuf
	go func() { _, _ = io.Copy(&errBuf, p.Stderr) }()

	c := handshake(ctx, pw, p.Stdout)
	res, cerr := c.snapshot()
	res.Stderr = tail(errBuf.String(), 1500)
	if !res.OK {
		switch {
		case cerr != "":
			res.Error = cerr
		case ctx.Err() != nil:
			res.Error = "timed out waiting for the server to answer (the first start may need to install dependencies — try again)"
		default:
			res.Error = "the server exited without completing the MCP handshake"
		}
	}
	return res
}

// handshake drives the MCP handshake over a stdio pair and waits for the
// result (or ctx). It closes stdin when done.
func handshake(ctx context.Context, stdin io.WriteCloser, stdout io.Reader) *collector {
	c := newCollector()
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			if c.feed(sc.Bytes()) {
				return
			}
		}
		c.finish() // stdout closed: process exited
	}()
	go func() {
		_, _ = io.WriteString(stdin, initializeReq()+"\n")
		for i := 0; i < 600 && !c.initialized(); i++ { // wait for initialize before continuing
			select {
			case <-c.done:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
		_, _ = io.WriteString(stdin, initializedNote+"\n"+toolsListReq+"\n")
	}()

	select {
	case <-c.done:
	case <-ctx.Done():
	}
	stdin.Close()
	return c
}

// RunHTTP checks a remote (streamable HTTP or SSE) MCP server.
func RunHTTP(ctx context.Context, m *store.MCPServer) Result {
	start := time.Now()
	var res Result
	if m.Transport == "sse" {
		res = runSSE(ctx, m)
	} else {
		res = runStreamable(ctx, m)
	}
	res.DurationMS = time.Since(start).Milliseconds()
	if res.Tools == nil {
		res.Tools = []string{}
	}
	return res
}

func setHeaders(req *http.Request, m *store.MCPServer) {
	for k, v := range m.Headers {
		req.Header.Set(k, v)
	}
}

func runSSE(ctx context.Context, m *store.MCPServer) Result {
	req, err := http.NewRequestWithContext(ctx, "GET", m.URL, nil)
	if err != nil {
		return Result{Error: err.Error()}
	}
	req.Header.Set("Accept", "text/event-stream")
	setHeaders(req, m)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return Result{Error: err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return Result{Error: fmt.Sprintf("HTTP %d from the server", resp.StatusCode)}
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "event: endpoint") {
			return Result{OK: true, Tools: []string{}}
		}
	}
	return Result{Error: "connected, but no SSE endpoint event was received"}
}

func runStreamable(ctx context.Context, m *store.MCPServer) Result {
	c := newCollector()
	client := &http.Client{}
	sessionID := ""
	post := func(body string) (int, error) {
		req, err := http.NewRequestWithContext(ctx, "POST", m.URL, strings.NewReader(body))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		setHeaders(req, m)
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if v := resp.Header.Get("Mcp-Session-Id"); v != "" {
			sessionID = v
		}
		if resp.StatusCode >= 300 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
			return resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			line = strings.TrimPrefix(line, "data:")
			if strings.HasPrefix(strings.TrimSpace(line), "{") {
				c.feed([]byte(line))
			}
		}
		return resp.StatusCode, nil
	}
	if _, err := post(initializeReq()); err != nil {
		return Result{Error: err.Error()}
	}
	if _, e := c.snapshot(); e != "" {
		return Result{Error: e}
	}
	if !c.initialized() {
		return Result{Error: "no valid initialize response (is the URL an MCP endpoint?)"}
	}
	_, _ = post(initializedNote)
	if _, err := post(toolsListReq); err != nil {
		return Result{Error: err.Error()}
	}
	r, e := c.snapshot()
	if e != "" {
		return Result{Error: e}
	}
	if !r.OK {
		return Result{Error: "no tools/list response", ServerName: r.ServerName}
	}
	return r
}

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len() > 64*1024 {
		return len(p), nil
	}
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
