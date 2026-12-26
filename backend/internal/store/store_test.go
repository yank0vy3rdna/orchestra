package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yank0vy3rdna/orchestra/internal/gh"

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
	priv, _, _ := gh.GenerateKey("t")
	key := &SSHKey{Name: "main", PrivateKey: priv}
	if err := s.SaveSSHKey(key); err != nil {
		t.Fatal(err)
	}
	sv := &Server{Name: "prod", Host: "1.2.3.4", Username: "root", KeyID: key.ID}
	if err := s.SaveServer(sv); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSSHKey(key.ID); err != ErrKeyInUse {
		t.Fatalf("deleting a used key must fail, got %v", err)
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
	if len(servers) != 1 || servers[0].PrivateKey != priv || servers[0].KeyName != "main" {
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

// Servers created before SSH keys existed get their key moved to ssh_keys.
func TestMigrateServerKeys(t *testing.T) {
	dir := t.TempDir()
	box, _ := secret.LoadOrCreate("", dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "orchestra.db"))
	if err != nil {
		t.Fatal(err)
	}
	priv, _, _ := gh.GenerateKey("old")
	enc, _ := box.Encrypt(priv)
	for _, q := range []string{
		`CREATE TABLE schema_version (v INTEGER NOT NULL)`, migrations[0], `INSERT INTO schema_version VALUES (1)`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.Exec(`INSERT INTO servers (name, host, username, private_key_enc, created_at, updated_at) VALUES ('web', 'h', 'root', ?, 1, 1)`, enc); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	s, err := Open(dir, box)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sv, err := s.GetServer(1)
	if err != nil {
		t.Fatal(err)
	}
	if sv.KeyName != "web key" || sv.PrivateKey != priv {
		t.Fatalf("server not migrated: %+v", sv)
	}
	keys, _ := s.ListSSHKeys()
	if len(keys) != 1 || keys[0].PublicKey == "" || len(keys[0].UsedBy) != 1 {
		t.Fatalf("keys: %+v", keys[0])
	}
}

func TestUploadNames(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/passwd": "passwd", "C:\\Users\\me\\report.pdf": "report.pdf", ".bashrc": "bashrc", "": "file", "a\x00b.txt": "ab.txt",
	} {
		if got := SanitizeFileName(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	s := newStore(t)
	p := &Project{Name: "p"}
	_ = s.SaveProject(p)
	sess := &Session{ProjectID: p.ID, Title: "t", Status: StatusReady}
	_ = s.CreateSession(sess)
	var names []string
	for i := 0; i < 3; i++ {
		u := &Upload{SessionID: sess.ID, Name: "shot.png", Size: 1, Source: "web"}
		if err := s.CreateUpload(u); err != nil {
			t.Fatal(err)
		}
		names = append(names, u.Name)
	}
	if names[0] != "shot.png" || names[1] != "shot-1.png" || names[2] != "shot-2.png" {
		t.Fatalf("names: %v", names)
	}
	pending, _ := s.ListUploads(sess.ID, "announced = 0")
	if len(pending) != 3 {
		t.Fatal("expected 3 unannounced")
	}
}

func TestRecoverAfterRestartResumes(t *testing.T) {
	s := newStore(t)
	p := &Project{Name: "p"}
	_ = s.SaveProject(p)
	sess := &Session{ProjectID: p.ID, Title: "t", Status: StatusReady}
	_ = s.CreateSession(sess)
	a := &Prompt{SessionID: sess.ID, Text: "started one", Source: "web"}
	_ = s.EnqueuePrompt(a)
	_ = s.SetPromptStatus(a.ID, PromptRunning)
	_ = s.MarkPromptStarted(a.ID)
	_ = s.UpdateSession(sess.ID, map[string]any{"status": StatusWorking})

	got, err := s.RecoverAfterRestart()
	if err != nil || len(got) != 1 || got[0].PromptID != a.ID {
		t.Fatalf("interrupted: %v %v", got, err)
	}
	q, _ := s.NextQueuedPrompts()
	if len(q) != 1 || !q[0].Resume {
		t.Fatalf("expected the prompt requeued as a resume: %+v", q)
	}
	// a retry scheduled in the future is not picked up yet
	_ = s.RequeuePrompt(a.ID, now()+60_000, true, true)
	if q, _ := s.NextQueuedPrompts(); len(q) != 0 {
		t.Fatal("not_before ignored")
	}
}

func TestSecretsLinkedToProjects(t *testing.T) {
	s := newStore(t)
	p1 := &Project{Name: "one", DockerEnabled: true}
	p2 := &Project{Name: "two", DockerEnabled: true}
	for _, p := range []*Project{p1, p2} {
		if err := s.SaveProject(p); err != nil {
			t.Fatal(err)
		}
	}
	sec := &Secret{Name: "STRIPE_KEY", Description: "payments", Value: "sk_live_123"}
	if err := s.SaveSecret(sec, []int64{p1.ID}); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT value_enc FROM secrets WHERE id = ?`, sec.ID).Scan(&raw); err != nil || raw == "" || raw == "sk_live_123" {
		t.Fatalf("value must be encrypted at rest: %q %v", raw, err)
	}
	got, err := s.ProjectSecrets(p1.ID)
	if err != nil || len(got) != 1 || got[0].Value != "sk_live_123" {
		t.Fatalf("project 1 secrets: %+v %v", got, err)
	}
	if got, _ := s.ProjectSecrets(p2.ID); len(got) != 0 {
		t.Fatalf("project 2 must not see the secret: %+v", got)
	}
	if pr, _ := s.GetProject(p1.ID); len(pr.SecretIDs) != 1 || pr.SecretIDs[0] != sec.ID {
		t.Fatalf("project secret_ids: %+v", pr.SecretIDs)
	}
	// update without a value keeps it; links are replaced
	if err := s.SaveSecret(&Secret{ID: sec.ID, Name: "STRIPE_KEY", Description: "new"}, []int64{p2.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ProjectSecrets(p1.ID); len(got) != 0 {
		t.Fatal("link to project 1 must be gone")
	}
	got, _ = s.ProjectSecrets(p2.ID)
	if len(got) != 1 || got[0].Value != "sk_live_123" || got[0].Description != "new" {
		t.Fatalf("after update: %+v", got)
	}
	// linking from the project side
	p1.SecretIDs = []int64{sec.ID}
	if err := s.SaveProject(p1); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListSecrets()
	if len(list) != 1 || len(list[0].ProjectIDs) != 2 || len(list[0].UsedBy) != 2 {
		t.Fatalf("list: %+v", list)
	}
	// deleting a project or a secret removes the links
	if err := s.DeleteProject(p2.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.ListSecrets(); len(list[0].ProjectIDs) != 1 {
		t.Fatalf("link must cascade: %+v", list[0])
	}
	if err := s.DeleteSecret(sec.ID); err != nil {
		t.Fatal(err)
	}
	if pr, _ := s.GetProject(p1.ID); len(pr.SecretIDs) != 0 {
		t.Fatalf("project still links the deleted secret: %+v", pr.SecretIDs)
	}
}
