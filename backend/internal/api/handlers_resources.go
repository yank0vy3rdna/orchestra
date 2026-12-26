package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/gh"
	"github.com/yank0vy3rdna/orchestra/internal/mcptest"
	"github.com/yank0vy3rdna/orchestra/internal/store"
	"golang.org/x/crypto/ssh"
)

// ---------------------------------------------------------------- projects

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	ps, err := s.store.ListProjects()
	if err != nil {
		fail(w, err)
		return
	}
	if ps == nil {
		ps = []*store.Project{}
	}
	ok(w, ps)
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	p, err := s.store.GetProject(id)
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, p)
}

func (s *Server) handleSaveProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		store.Project
		// CreateRepo makes a brand-new GitHub repository named repo_url
		// ("name" or "owner/name"); only honoured when creating a project.
		CreateRepo  bool `json:"create_repo"`
		RepoPrivate bool `json:"repo_private"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	p := req.Project
	p.ID = 0
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			fail(w, err)
			return
		}
		p.ID = id
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		fail(w, badRequest("name is required"))
		return
	}
	p.RepoURL = strings.TrimSpace(p.RepoURL)
	if req.CreateRepo && r.PathValue("id") == "" {
		if p.RepoURL == "" {
			fail(w, badRequest("repository name is required"))
			return
		}
		owner, name := "", p.RepoURL
		if i := strings.Index(name, "/"); i >= 0 {
			owner, name = name[:i], name[i+1:]
		}
		if !s.store.Has(store.KeyGitHubToken) {
			fail(w, badRequest("GitHub token is not configured"))
			return
		}
		ctx, cancel := ctxTimeout(r, 20*time.Second)
		info, err := gh.CreateRepo(ctx, s.store.Get(store.KeyGitHubToken), owner, name, p.Description, req.RepoPrivate)
		cancel()
		if err != nil {
			fail(w, badRequest("create repository: %v", err))
			return
		}
		p.RepoURL = info.FullName
		p.DefaultBranch = info.DefaultBranch
	}
	if p.RepoURL != "" {
		repo, err := gh.ParseRepo(p.RepoURL)
		if err != nil {
			fail(w, badRequest("%v", err))
			return
		}
		p.RepoURL = repo.FullName()
		if p.DefaultBranch == "" && s.store.Has(store.KeyGitHubToken) {
			ctx, cancel := ctxTimeout(r, 10*time.Second)
			if info, err := gh.GetRepo(ctx, s.store.Get(store.KeyGitHubToken), repo); err == nil {
				p.DefaultBranch = info.DefaultBranch
			}
			cancel()
		}
	}
	p.DefaultBranch = strings.TrimSpace(p.DefaultBranch)
	p.Model = strings.TrimSpace(p.Model)
	if err := validModel(p.Model, p.Effort); err != nil {
		fail(w, err)
		return
	}
	if err := s.store.SaveProject(&p); err != nil {
		fail(w, err)
		return
	}
	saved, err := s.store.GetProject(p.ID)
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, saved)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	sessions, err := s.store.ListSessions(id)
	if err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := ctxTimeout(r, 2*time.Minute)
	defer cancel()
	for _, sess := range sessions {
		if err := s.mgr.DeleteSession(ctx, sess.ID); err != nil {
			fail(w, fmt.Errorf("delete session #%d: %w", sess.ID, err))
			return
		}
	}
	if err := s.store.DeleteProject(id); err != nil {
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- servers

func (s *Server) handleListServers(w http.ResponseWriter, r *http.Request) {
	sv, err := s.store.ListServers()
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, sv)
}

var serverNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]*$`)

func (s *Server) handleSaveServer(w http.ResponseWriter, r *http.Request) {
	var sv store.Server
	if err := readJSON(r, &sv); err != nil {
		fail(w, err)
		return
	}
	sv.ID = 0
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			fail(w, err)
			return
		}
		sv.ID = id
	}
	sv.Name, sv.Host, sv.Username = strings.TrimSpace(sv.Name), strings.TrimSpace(sv.Host), strings.TrimSpace(sv.Username)
	if !serverNameRe.MatchString(sv.Name) || sv.Host == "" || sv.Username == "" {
		fail(w, badRequest("name (letters, digits, - _ .), host and username are required"))
		return
	}
	if sv.KeyID == 0 {
		fail(w, badRequest("choose an SSH key"))
		return
	}
	if _, err := s.store.GetSSHKey(sv.KeyID); err != nil {
		fail(w, badRequest("SSH key not found"))
		return
	}
	if err := s.store.SaveServer(&sv); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fail(w, badRequest("a server with this name already exists"))
			return
		}
		fail(w, err)
		return
	}
	saved, _ := s.store.GetServer(sv.ID)
	ok(w, saved)
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.store.DeleteServer(id); err != nil {
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- SSH keys

func (s *Server) handleListSSHKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.ListSSHKeys()
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, keys)
}

// handleSaveSSHKey creates (generate=true or private_key given) or updates a key.
func (s *Server) handleSaveSSHKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		PrivateKey string `json:"private_key"`
		Generate   bool   `json:"generate"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	k := &store.SSHKey{Name: strings.TrimSpace(req.Name), PrivateKey: strings.TrimSpace(req.PrivateKey)}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			fail(w, err)
			return
		}
		k.ID = id
	}
	if k.Name == "" {
		fail(w, badRequest("name is required"))
		return
	}
	if req.Generate {
		priv, _, err := gh.GenerateKey("orchestra-" + slugName(k.Name))
		if err != nil {
			fail(w, err)
			return
		}
		k.PrivateKey = priv
	} else if k.PrivateKey != "" {
		k.PrivateKey += "\n"
		if _, _, err := store.PublicKeyOf(k.PrivateKey); err != nil {
			fail(w, badRequest("invalid private key (passphrase-protected keys are not supported): %v", err))
			return
		}
	} else if k.ID == 0 {
		fail(w, badRequest("paste a private key or generate a new one"))
		return
	}
	if err := s.store.SaveSSHKey(k); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fail(w, badRequest("a key with this name already exists"))
			return
		}
		fail(w, err)
		return
	}
	saved, err := s.store.GetSSHKey(k.ID)
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, saved)
}

func (s *Server) handleDeleteSSHKey(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.store.DeleteSSHKey(id); err != nil {
		if errors.Is(err, store.ErrKeyInUse) {
			fail(w, badRequest("key_in_use"))
			return
		}
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slugName(s string) string {
	return strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// handleTestServer connects over SSH and runs a harmless command.
func (s *Server) handleTestServer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	sv, err := s.store.GetServer(id)
	if err != nil {
		fail(w, err)
		return
	}
	if sv.PrivateKey == "" {
		errJSON(w, 400, "the server has no SSH key")
		return
	}
	ctx, cancel := ctxTimeout(r, 20*time.Second)
	defer cancel()
	out, err := sshRun(ctx, sv, "echo ok; uname -a")
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ok(w, map[string]string{"output": out})
}

func sshRun(ctx context.Context, sv *store.Server, cmd string) (string, error) {
	signer, err := ssh.ParsePrivateKey([]byte(sv.PrivateKey))
	if err != nil {
		return "", fmt.Errorf("parse key: %w", err)
	}
	addr := net.JoinHostPort(sv.Host, strconv.Itoa(sv.Port))
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, &ssh.ClientConfig{
		User: sv.Username, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second,
	})
	if err != nil {
		return "", fmt.Errorf("ssh: %w", err)
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	var out bytes.Buffer
	sess.Stdout, sess.Stderr = &out, &out
	if err := sess.Run(cmd); err != nil {
		return out.String(), err
	}
	return strings.TrimSpace(out.String()), nil
}

// ---------------------------------------------------------------- MCP

const secretMask = "••••••••"

func maskMap(m map[string]string) map[string]string {
	out := map[string]string{}
	for k := range m {
		out[k] = secretMask
	}
	return out
}

func (s *Server) handleListMCP(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListMCP()
	if err != nil {
		fail(w, err)
		return
	}
	for _, m := range list {
		m.Env, m.Headers = maskMap(m.Env), maskMap(m.Headers)
	}
	ok(w, list)
}

var mcpNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (s *Server) handleSaveMCP(w http.ResponseWriter, r *http.Request) {
	var m store.MCPServer
	if err := readJSON(r, &m); err != nil {
		fail(w, err)
		return
	}
	m.ID = 0
	var old *store.MCPServer
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			fail(w, err)
			return
		}
		m.ID = id
		if old, err = s.store.GetMCP(id); err != nil {
			fail(w, err)
			return
		}
	}
	m.Name = strings.TrimSpace(m.Name)
	if !mcpNameRe.MatchString(m.Name) {
		fail(w, badRequest("name may contain only letters, digits, - and _"))
		return
	}
	switch m.Transport {
	case "stdio":
		if strings.TrimSpace(m.Command) == "" {
			fail(w, badRequest("command is required for stdio servers"))
			return
		}
	case "http", "sse":
		if !strings.HasPrefix(m.URL, "http://") && !strings.HasPrefix(m.URL, "https://") {
			fail(w, badRequest("a valid URL is required"))
			return
		}
	default:
		fail(w, badRequest("transport must be stdio, http or sse"))
		return
	}
	// keep previously stored secret values that were sent back masked
	keep := func(newM, oldM map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range newM {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			if v == secretMask && oldM != nil {
				v = oldM[k]
			}
			out[k] = v
		}
		return out
	}
	var oldEnv, oldHdr map[string]string
	if old != nil {
		oldEnv, oldHdr = old.Env, old.Headers
	}
	m.Env, m.Headers = keep(m.Env, oldEnv), keep(m.Headers, oldHdr)
	if m.Args == nil {
		m.Args = []string{}
	}
	if err := s.store.SaveMCP(&m); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fail(w, badRequest("an MCP server with this name already exists"))
			return
		}
		fail(w, err)
		return
	}
	m.Env, m.Headers = maskMap(m.Env), maskMap(m.Headers)
	ok(w, m)
}

// handleTestMCP checks an MCP configuration (possibly unsaved) by doing the
// MCP handshake. Masked secrets are resolved from the saved server by id.
func (s *Server) handleTestMCP(w http.ResponseWriter, r *http.Request) {
	var m store.MCPServer
	if err := readJSON(r, &m); err != nil {
		fail(w, err)
		return
	}
	var oldEnv, oldHdr map[string]string
	if m.ID > 0 {
		if old, err := s.store.GetMCP(m.ID); err == nil {
			oldEnv, oldHdr = old.Env, old.Headers
		}
	}
	unmask := func(in, old map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range in {
			if k = strings.TrimSpace(k); k == "" {
				continue
			}
			if v == secretMask {
				v = old[k]
			}
			out[k] = v
		}
		return out
	}
	m.Env, m.Headers = unmask(m.Env, oldEnv), unmask(m.Headers, oldHdr)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	switch m.Transport {
	case "stdio":
		if strings.TrimSpace(m.Command) == "" {
			fail(w, badRequest("command is required for stdio servers"))
			return
		}
		ok(w, mcptest.RunStdio(ctx, s.mgr.Runtime(), s.mgr.Image(), &m))
	case "http", "sse":
		if !strings.HasPrefix(m.URL, "http://") && !strings.HasPrefix(m.URL, "https://") {
			fail(w, badRequest("a valid URL is required"))
			return
		}
		ok(w, mcptest.RunHTTP(ctx, &m))
	default:
		fail(w, badRequest("transport must be stdio, http or sse"))
	}
}

func (s *Server) handleDeleteMCP(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.store.DeleteMCP(id); err != nil {
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- secrets

var secretNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

const maxSecretSize = 64 * 1024

func (s *Server) handleListSecrets(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSecrets()
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, list)
}

// handleSaveSecret creates or updates a secret. The value is write-only: an
// empty value on update keeps the stored one. project_ids replaces the links.
func (s *Server) handleSaveSecret(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Value       string  `json:"value"`
		ProjectIDs  []int64 `json:"project_ids"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	x := &store.Secret{Name: strings.TrimSpace(req.Name), Description: strings.TrimSpace(req.Description), Value: req.Value}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			fail(w, err)
			return
		}
		x.ID = id
	}
	if !secretNameRe.MatchString(x.Name) {
		fail(w, badRequest("name must start with a letter and contain only letters, digits, - and _ (max 64)"))
		return
	}
	if x.ID == 0 && x.Value == "" {
		fail(w, badRequest("value is required"))
		return
	}
	if len(x.Value) > maxSecretSize {
		fail(w, badRequest("value is too large (max 64 KB)"))
		return
	}
	if err := s.store.SaveSecret(x, req.ProjectIDs); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fail(w, badRequest("a secret with this name already exists"))
			return
		}
		fail(w, err)
		return
	}
	saved, err := s.store.GetSecret(x.ID)
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, saved)
}

func (s *Server) handleDeleteSecret(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.store.DeleteSecret(id); err != nil {
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}
