package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/yank0vy3rdna/orchestra/internal/docker"
	"github.com/yank0vy3rdna/orchestra/internal/gh"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

const (
	orchestraDir = docker.AgentHome + "/.orchestra"
	contextFile  = orchestraDir + "/context.md"
	mcpFile      = orchestraDir + "/mcp.json"
	secretsDir   = orchestraDir + "/secrets"
	pidFile      = "/tmp/orchestra-turn.pid"
)

// sessionEnv is everything a session needs, loaded fresh before each turn so
// changes made in the UI apply to running sessions.
type sessionEnv struct {
	Session *store.Session
	Project *store.Project
	Repo    gh.Repo
	Servers []*store.Server
	MCP     []*store.MCPServer
	Secrets []*store.Secret
	Claude  string // oauth token
	GHToken string
	SSHKey  string
	GHLogin string
	Author  string
	Email   string
	Model   string
	Effort  string

	AgentToken    string
	AgentAPI      string
	PreviewDomain string
}

func (m *Manager) loadEnv(s *store.Session) (*sessionEnv, error) {
	p, err := m.store.GetProject(s.ProjectID)
	if err != nil {
		return nil, err
	}
	servers, err := m.store.ProjectServers(p.ID)
	if err != nil {
		return nil, err
	}
	mcp, err := m.store.ProjectMCP(p.ID)
	if err != nil {
		return nil, err
	}
	secrets, err := m.store.ProjectSecrets(p.ID)
	if err != nil {
		return nil, err
	}
	e := &sessionEnv{
		Session: s, Project: p, Servers: servers, MCP: mcp, Secrets: secrets,
		Claude:  m.store.Get(store.KeyClaudeToken),
		GHToken: m.store.Get(store.KeyGitHubToken),
		SSHKey:  m.store.Get(store.KeyGitHubSSHPriv),
		GHLogin: m.store.Get(store.KeyGitHubLogin),
		Author:  m.store.Get(store.KeyGitAuthorName),
		Email:   m.store.Get(store.KeyGitAuthorEmail),
	}
	e.AgentToken, _ = m.store.AgentToken(s.ID)
	e.AgentAPI = m.agentAPI
	e.PreviewDomain = m.PreviewDomain()
	// session overrides project, project overrides the global default
	e.Model = firstNonEmpty(s.Model, p.Model, m.store.Get(store.KeyDefaultModel))
	e.Effort = firstNonEmpty(s.Effort, p.Effort, m.store.Get(store.KeyDefaultEffort))
	if p.RepoURL != "" {
		if e.Repo, err = gh.ParseRepo(p.RepoURL); err != nil {
			return nil, err
		}
	}
	if e.Author == "" {
		e.Author = "Orchestra Agent"
	}
	if e.Email == "" {
		e.Email = "agent@orchestra.local"
	}
	return e, nil
}

// execEnv is the environment for claude / terminal processes.
func (e *sessionEnv) execEnv() []string {
	env := []string{
		"HOME=" + docker.AgentHome,
		"USER=" + docker.AgentUser,
		"TERM=xterm-256color",
		"LANG=C.UTF-8",
		"IS_SANDBOX=1",
		"DISABLE_AUTOUPDATER=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
	}
	if e.Claude != "" {
		env = append(env, "CLAUDE_CODE_OAUTH_TOKEN="+e.Claude)
	}
	if e.GHToken != "" {
		env = append(env, "GH_TOKEN="+e.GHToken, "GITHUB_TOKEN="+e.GHToken)
	}
	if e.Project.DockerEnabled {
		env = append(env, "DOCKER_HOST=unix:///var/run/docker.sock")
	}
	if e.AgentToken != "" {
		env = append(env, "ORCHESTRA_URL="+e.AgentAPI, "ORCHESTRA_TOKEN="+e.AgentToken, "NODE_PATH=/usr/lib/node_modules")
	}
	return env
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = nonSlug.ReplaceAllString(strings.ToLower(s), "-")
	s = strings.Trim(s, "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		s = "server"
	}
	return s
}

func secretPath(sec *store.Secret) string { return secretsDir + "/" + sec.Name }

func serverAlias(sv *store.Server) string { return slug(sv.Name) }

// files returns the config files synced into the container.
func (e *sessionEnv) files() ([]docker.File, error) {
	var files []docker.File
	home := docker.AgentHome

	var sshCfg strings.Builder
	sshCfg.WriteString("# Managed by Orchestra. Changes are overwritten before each agent turn.\n")
	sshCfg.WriteString("Host *\n  StrictHostKeyChecking accept-new\n  ServerAliveInterval 30\n\n")
	if e.SSHKey != "" {
		files = append(files, docker.File{Path: home + "/.ssh/github", Content: []byte(ensureNL(e.SSHKey)), Mode: 0o600})
		sshCfg.WriteString("Host github.com\n  User git\n  IdentityFile ~/.ssh/github\n  IdentitiesOnly yes\n\n")
	}
	written := map[int64]bool{} // a key shared by many servers is written once
	for _, sv := range e.Servers {
		alias := serverAlias(sv)
		fmt.Fprintf(&sshCfg, "Host %s\n  HostName %s\n  Port %d\n  User %s\n", alias, sv.Host, sv.Port, sv.Username)
		if sv.PrivateKey != "" && sv.KeyID != 0 {
			if !written[sv.KeyID] {
				written[sv.KeyID] = true
				files = append(files, docker.File{Path: fmt.Sprintf("%s/.ssh/key_%d", home, sv.KeyID), Content: []byte(ensureNL(sv.PrivateKey)), Mode: 0o600})
			}
			fmt.Fprintf(&sshCfg, "  IdentityFile ~/.ssh/key_%d\n  IdentitiesOnly yes\n", sv.KeyID)
		}
		sshCfg.WriteString("\n")
	}
	files = append(files, docker.File{Path: home + "/.ssh/config", Content: []byte(sshCfg.String()), Mode: 0o600})

	gitCfg := fmt.Sprintf("[user]\n\tname = %s\n\temail = %s\n[init]\n\tdefaultBranch = main\n[push]\n\tautoSetupRemote = true\n[pull]\n\trebase = false\n", e.Author, e.Email)
	if e.GHToken != "" {
		gitCfg += "[credential \"https://github.com\"]\n\thelper = \n\thelper = !gh auth git-credential\n"
	}
	files = append(files, docker.File{Path: home + "/.gitconfig", Content: []byte(gitCfg)})

	mcpJSON, err := e.mcpConfig()
	if err != nil {
		return nil, err
	}
	files = append(files, docker.File{Path: mcpFile, Content: mcpJSON, Mode: 0o600})
	for _, sec := range e.Secrets {
		files = append(files, docker.File{Path: secretPath(sec), Content: []byte(sec.Value), Mode: 0o600})
	}
	files = append(files, docker.File{Path: contextFile, Content: []byte(e.contextPrompt())})
	files = append(files,
		docker.File{Path: home + "/.local/bin/orchestra-preview", Content: []byte(previewScript), Mode: 0o755},
		docker.File{Path: home + "/.local/bin/orchestra-screenshot", Content: []byte(screenshotScript), Mode: 0o755},
	)
	return files, nil
}

func ensureNL(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

func (e *sessionEnv) mcpConfig() ([]byte, error) {
	servers := map[string]any{}
	for _, m := range e.MCP {
		switch m.Transport {
		case "stdio":
			entry := map[string]any{"type": "stdio", "command": m.Command, "args": m.Args}
			if len(m.Env) > 0 {
				entry["env"] = m.Env
			}
			servers[m.Name] = entry
		case "http", "sse":
			entry := map[string]any{"type": m.Transport, "url": m.URL}
			if len(m.Headers) > 0 {
				entry["headers"] = m.Headers
			}
			servers[m.Name] = entry
		}
	}
	return json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
}

// contextPrompt is appended to Claude's system prompt on every turn.
func (e *sessionEnv) contextPrompt() string {
	var b strings.Builder
	p := e.Project
	b.WriteString("# Orchestra session context\n\n")
	b.WriteString("You are an autonomous coding agent running inside an isolated Docker container managed by Orchestra. ")
	b.WriteString("The user talks to you through a web UI or a Telegram bot and usually is NOT watching in real time, ")
	b.WriteString("so work autonomously, make reasonable decisions yourself and only ask questions when truly blocked. ")
	b.WriteString("Reply in the language the user writes in.\n\n")
	b.WriteString("Format every reply as Markdown: **bold**, *italic*, `inline code`, fenced code blocks with a language, `-` bullet lists, `1.` numbered lists, `#`/`##` headings, `>` quotes and [links](https://…). ")
	b.WriteString("The web UI renders it, and Telegram shows it as a rich message (GitHub-flavoured Markdown: tables, task lists and footnotes work). Do not write raw HTML. ")
	b.WriteString("Keep tables narrow (a few short columns). Keep replies concise, put the key result first, and put the PR link on its own line.\n\n")

	b.WriteString("## Project\n")
	fmt.Fprintf(&b, "- Name: %s\n", p.Name)
	if p.Description != "" {
		fmt.Fprintf(&b, "- Description: %s\n", strings.TrimSpace(p.Description))
	}
	fmt.Fprintf(&b, "- Orchestra session: #%d \"%s\"\n", e.Session.ID, e.Session.Title)
	fmt.Fprintf(&b, "- Working directory: %s\n", docker.Workspace)
	if e.Repo.Valid() {
		fmt.Fprintf(&b, "- GitHub repository: %s (%s), cloned into the working directory, remote `origin` = %s\n", e.Repo.FullName(), e.Repo.WebURL(), e.Repo.SSHURL())
		if p.DefaultBranch != "" {
			fmt.Fprintf(&b, "- Base branch: %s\n", p.DefaultBranch)
		}
	} else {
		b.WriteString("- No GitHub repository is configured; the working directory is a local git repository.\n")
	}
	b.WriteString("\n")

	if e.Repo.Valid() {
		base := p.DefaultBranch
		if base == "" {
			base = "the repository's default branch"
		}
		b.WriteString("## Git workflow (mandatory)\n")
		fmt.Fprintf(&b, "When the user asks you to change anything in the code:\n")
		fmt.Fprintf(&b, "1. Never commit directly to %s. Create a dedicated branch from an up-to-date %s, named `agent/s%d-<short-kebab-description>`. ", base, base, e.Session.ID)
		b.WriteString("Follow-up requests in this session that continue the same task go to the same branch; an unrelated new task gets a new branch from the base branch.\n")
		b.WriteString("2. Make focused commits with clear messages.\n")
		b.WriteString("3. Push the branch to `origin`.\n")
		b.WriteString("4. Open a pull request with `gh pr create` (fill in a meaningful title and description) or, if a PR for the branch already exists, just push to update it.\n")
		b.WriteString("5. Finish your final message with the pull request URL on its own line, e.g. `PR: https://github.com/owner/repo/pull/123`.\n")
		b.WriteString("Questions, explanations and investigations that don't change code don't need a branch or PR.\n\n")
		fmt.Fprintf(&b, "If the repository is still empty (no commits yet — `git rev-parse HEAD` fails), a PR is impossible: make the initial commit directly on %s, push it, and tell the user; use the branch + PR workflow for everything after that.\n\n", base)
		b.WriteString("Git and the `gh` CLI are already authenticated (SSH key for github.com and GH_TOKEN). ")
		b.WriteString("You can access other private GitHub repositories of the user the same way.\n\n")
	}

	b.WriteString("## Finishing a turn\n")
	b.WriteString("Your final message is forwarded to the user (possibly to Telegram), so end every turn with a concise summary: what you did, the result, anything that needs the user's attention, and the PR link if there is one.\n\n")

	if e.PreviewDomain != "" {
		b.WriteString("## Showing results: previews and screenshots\n")
		b.WriteString("The user wants to see web apps you build without cloning the repo. Whenever your work produces something viewable (a web app, site, API docs, a dashboard), before finishing the turn:\n")
		b.WriteString("1. Start it in the background so it keeps running after your turn ends (e.g. `docker compose up -d`, or `nohup npm run dev -- --host 0.0.0.0 > /tmp/app.log 2>&1 &`). It must listen on 0.0.0.0:<port> of this container; with docker compose publish the port (\"3000:3000\").\n")
		b.WriteString("2. Run `orchestra-preview publish <port> --name <short name>`. It verifies the port and prints a temporary public HTTPS URL (it lives 24h by default and dies with the session). Requests reach the app with `Host: localhost:<port>`, so dev servers need no allowed-hosts tweaks; the app should use relative URLs or the browser's origin rather than hardcoded localhost URLs.\n")
		b.WriteString("3. Take screenshots of the key screens with `orchestra-screenshot http://localhost:<port>/<path> <name>` (add `--full` for the full page, `--mobile` for a phone viewport). They are sent to the user together with your final message.\n")
		b.WriteString("4. Put the preview URL in your final summary, e.g. `Preview: https://…`.\n\n")
	}

	if len(e.Servers) > 0 {
		b.WriteString("## Servers you can access over SSH\n")
		b.WriteString("SSH keys and ~/.ssh/config are already set up; connect with `ssh <alias>` (also works with scp/rsync). ")
		b.WriteString("These may be production machines: be careful, prefer read-only investigation, and never run destructive commands unless the user explicitly asked for it.\n")
		for _, sv := range e.Servers {
			fmt.Fprintf(&b, "- `ssh %s` → %s@%s:%d", serverAlias(sv), sv.Username, sv.Host, sv.Port)
			if sv.Description != "" {
				fmt.Fprintf(&b, " — %s", strings.TrimSpace(sv.Description))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	if len(e.Secrets) > 0 {
		b.WriteString("## Secrets\n")
		b.WriteString("The user gave this project access to the secrets below (API keys, tokens…). Each one is a file with the value only; read it when you need it, e.g. `KEY=$(cat <path>)`. ")
		b.WriteString("Never print a secret's value, never write it into the repository, logs, commit messages, PR text or your replies, and don't pass it on the command line of shared processes if an env var or stdin works. ")
		b.WriteString("Use a secret only for what its description says.\n")
		for _, sec := range e.Secrets {
			fmt.Fprintf(&b, "- `%s` — file `%s`", sec.Name, secretPath(sec))
			if sec.Description != "" {
				fmt.Fprintf(&b, " — %s", strings.TrimSpace(sec.Description))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	if len(e.MCP) > 0 {
		b.WriteString("## MCP servers\n")
		for _, mc := range e.MCP {
			fmt.Fprintf(&b, "- %s", mc.Name)
			if mc.Description != "" {
				fmt.Fprintf(&b, ": %s", mc.Description)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## Environment\n")
	b.WriteString("- Ubuntu container with git, gh, Node.js, Go, Python, build tools. You have passwordless sudo and may install anything you need.\n")
	if p.DockerEnabled {
		b.WriteString("- A private Docker daemon is available inside the container (docker, docker compose).\n")
	}
	b.WriteString("- The container has limited RAM; avoid running many heavy processes in parallel.\n")
	b.WriteString("- Files the user uploads (web UI or Telegram) are placed in ~/uploads, outside the repository. Read them from there; copy into the repo only if the task needs it.\n\n")

	if strings.TrimSpace(p.Instructions) != "" {
		b.WriteString("## Project-specific instructions from the user\n")
		b.WriteString(strings.TrimSpace(p.Instructions))
		b.WriteString("\n")
	}
	return b.String()
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}
