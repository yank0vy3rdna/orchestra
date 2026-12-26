package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yank0vy3rdna/orchestra/internal/gh"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

func TestContextAndFiles(t *testing.T) {
	repo, _ := gh.ParseRepo("acme/shop")
	e := &sessionEnv{
		Session: &store.Session{ID: 7, Title: "Fix checkout"},
		Project: &store.Project{Name: "Shop", Description: "E-commerce", DefaultBranch: "main", DockerEnabled: true, Instructions: "Use pnpm."},
		Repo:    repo,
		Servers: []*store.Server{
			{ID: 3, Name: "Prod Web", Host: "10.0.0.5", Port: 2222, Username: "deploy", KeyID: 9, PrivateKey: "PRIVATE", Description: "nginx + app"},
			{ID: 4, Name: "Prod DB", Host: "10.0.0.6", Port: 22, Username: "root", KeyID: 9, PrivateKey: "PRIVATE"},
		},
		MCP:     []*store.MCPServer{{Name: "sentry", Transport: "http", URL: "https://mcp.sentry.dev/mcp", Headers: map[string]string{"Authorization": "Bearer x"}}},
		Secrets: []*store.Secret{{Name: "STRIPE_KEY", Description: "Stripe API, read-only", Value: "sk_live_SECRETVALUE"}},
		SSHKey:  "GHKEY", GHToken: "ghp_x", Claude: "sk-ant-oat01-x", Author: "Me", Email: "me@x",
	}
	prompt := e.contextPrompt()
	if !strings.Contains(prompt, "`STRIPE_KEY`") || !strings.Contains(prompt, "/home/agent/.orchestra/secrets/STRIPE_KEY") || !strings.Contains(prompt, "Stripe API, read-only") {
		t.Errorf("prompt must list the secret with its description and path:\n%s", prompt)
	}
	if strings.Contains(prompt, "SECRETVALUE") {
		t.Error("secret value leaked into the prompt")
	}
	for _, want := range []string{"acme/shop", "agent/s7-", "gh pr create", "ssh prod-web", "deploy@10.0.0.5:2222", "Use pnpm.", "sentry", "Docker daemon"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("context prompt missing %q", want)
		}
	}
	files, err := e.files()
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]string{}
	for _, f := range files {
		byPath[f.Path] = string(f.Content)
	}
	if byPath["/home/agent/.orchestra/secrets/STRIPE_KEY"] != "sk_live_SECRETVALUE" {
		t.Error("secret file not written")
	}
	cfg := byPath["/home/agent/.ssh/config"]
	if !strings.Contains(cfg, "Host prod-web") || !strings.Contains(cfg, "Port 2222") || strings.Count(cfg, "IdentityFile ~/.ssh/key_9") != 2 {
		t.Errorf("ssh config:\n%s", cfg)
	}
	if byPath["/home/agent/.ssh/key_9"] != "PRIVATE\n" || byPath["/home/agent/.ssh/github"] != "GHKEY\n" {
		t.Error("keys not written")
	}
	keyFiles := 0
	for _, f := range files {
		if strings.Contains(f.Path, "/.ssh/key_") {
			keyFiles++
		}
	}
	if keyFiles != 1 {
		t.Errorf("shared key must be written once, got %d", keyFiles)
	}
	var mcp struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(byPath[mcpFile]), &mcp); err != nil {
		t.Fatal(err)
	}
	if mcp.MCPServers["sentry"]["type"] != "http" {
		t.Errorf("mcp: %s", byPath[mcpFile])
	}
	env := strings.Join(e.execEnv(), "\n")
	if !strings.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-x") || !strings.Contains(env, "GH_TOKEN=ghp_x") {
		t.Errorf("env: %s", env)
	}
}

func TestFirstNonEmpty(t *testing.T) {
	if firstNonEmpty("", "opus", "sonnet") != "opus" || firstNonEmpty("", "", "") != "" || firstNonEmpty("fable", "opus") != "fable" {
		t.Fatal("precedence broken")
	}
}

func TestClaudeArgs(t *testing.T) {
	a := strings.Join(claudeArgs(&sessionEnv{Model: "opus", Effort: "high"}, "abc", true), " ")
	for _, want := range []string{"--model opus", "--effort high", "--resume abc", "--dangerously-skip-permissions"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %q in %s", want, a)
		}
	}
	b := strings.Join(claudeArgs(&sessionEnv{}, "id1", false), " ")
	if strings.Contains(b, "--model") || strings.Contains(b, "--effort") || !strings.Contains(b, "--session-id id1") {
		t.Errorf("defaults: %s", b)
	}
}
