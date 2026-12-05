package store

import (
	"testing"

	"github.com/yank0vy3rdna/orchestra/internal/secret"
)

func newStore(t *testing.T) *Store {
	dir := t.TempDir()
	box, err := secret.LoadOrCreate("", dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSecretsEncryptedAtRest(t *testing.T) {
	s := newStore(t)
	if err := s.Set(KeyClaudeToken, "sk-ant-oat01-secret"); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, KeyClaudeToken).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw == "sk-ant-oat01-secret" {
		t.Fatal("secret stored in plaintext")
	}
	if got := s.Get(KeyClaudeToken); got != "sk-ant-oat01-secret" {
		t.Fatalf("got %q", got)
	}
}

func TestProjectAccessAndQueue(t *testing.T) {
	s := newStore(t)
	sv := &Server{Name: "prod", Host: "1.2.3.4", Username: "root", PrivateKey: "KEY"}
	if err := s.SaveServer(sv); err != nil {
		t.Fatal(err)
	}
	g := &MCPServer{Name: "global", Transport: "http", URL: "https://x", Global: true, Enabled: true, Headers: map[string]string{"Authorization": "Bearer t"}}
	l := &MCPServer{Name: "local", Transport: "stdio", Command: "npx", Enabled: true}
	other := &MCPServer{Name: "other", Transport: "stdio", Command: "npx", Enabled: true}
	for _, m := range []*MCPServer{g, l, other} {
		if err := s.SaveMCP(m); err != nil {
			t.Fatal(err)
		}
	}
	p := &Project{Name: "demo", ServerIDs: []int64{sv.ID}, MCPIDs: []int64{l.ID}}
	if err := s.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	servers, _ := s.ProjectServers(p.ID)
	if len(servers) != 1 || servers[0].PrivateKey != "KEY" {
		t.Fatalf("servers: %+v", servers)
	}
	mcp, _ := s.ProjectMCP(p.ID)
	if len(mcp) != 2 {
		t.Fatalf("expected global+local MCP, got %d", len(mcp))
	}
	if mcp[0].Name != "global" || mcp[0].Headers["Authorization"] != "Bearer t" {
		t.Fatalf("mcp: %+v", mcp[0])
	}

	sess := &Session{ProjectID: p.ID, Title: "t", Status: StatusProvisioning}
	if err := s.CreateSession(sess); err != nil {
		t.Fatal(err)
	}
	for _, txt := range []string{"one", "two"} {
		if err := s.EnqueuePrompt(&Prompt{SessionID: sess.ID, Text: txt, Source: "web"}); err != nil {
			t.Fatal(err)
		}
	}
	if q, _ := s.NextQueuedPrompts(); len(q) != 0 {
		t.Fatal("prompts must wait until session is ready")
	}
	_ = s.UpdateSession(sess.ID, map[string]any{"status": StatusReady})
	q, _ := s.NextQueuedPrompts()
	if len(q) != 1 || q[0].Text != "one" {
		t.Fatalf("queue: %+v", q)
	}
	_ = s.SetPromptStatus(q[0].ID, PromptRunning)
	if q, _ := s.NextQueuedPrompts(); len(q) != 0 {
		t.Fatal("must not run two prompts at once")
	}
	got, _ := s.GetSession(sess.ID)
	if got.QueuedPrompts != 1 || got.ProjectName != "demo" {
		t.Fatalf("session: %+v", got)
	}
}
