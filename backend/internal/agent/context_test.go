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
		Servers: []*store.Server{{ID: 3, Name: "Prod Web", Host: "10.0.0.5", Port: 2222, Username: "deploy", PrivateKey: "PRIVATE", Description: "nginx + app"}},
		MCP:     []*store.MCPServer{{Name: "sentry", Transport: "http", URL: "https://mcp.sentry.dev/mcp", Headers: map[string]string{"Authorization": "Bearer x"}}},
		SSHKey:  "GHKEY", GHToken: "ghp_x", Claude: "sk-ant-oat01-x", Author: "Me", Email: "me@x",
	}
	prompt := e.contextPrompt()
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
	cfg := byPath["/home/agent/.ssh/config"]
	if !strings.Contains(cfg, "Host prod-web") || !strings.Contains(cfg, "Port 2222") || !strings.Contains(cfg, "IdentityFile ~/.ssh/server_3") {
		t.Errorf("ssh config:\n%s", cfg)
	}
	if byPath["/home/agent/.ssh/server_3"] != "PRIVATE\n" || byPath["/home/agent/.ssh/github"] != "GHKEY\n" {
		t.Error("keys not written")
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
