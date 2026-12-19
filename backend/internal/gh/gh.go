// Package gh contains GitHub helpers: repo URL parsing, SSH key generation
// and connectivity checks.
package gh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Repo is a parsed GitHub repository reference.
type Repo struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

func (r Repo) Valid() bool      { return r.Owner != "" && r.Name != "" }
func (r Repo) SSHURL() string   { return fmt.Sprintf("git@github.com:%s/%s.git", r.Owner, r.Name) }
func (r Repo) WebURL() string   { return fmt.Sprintf("https://github.com/%s/%s", r.Owner, r.Name) }
func (r Repo) FullName() string { return r.Owner + "/" + r.Name }

var repoRe = regexp.MustCompile(`^(?:(?:https?://|ssh://)?(?:git@)?github\.com[:/])?([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// ParseRepo accepts owner/name, https URLs and ssh URLs.
func ParseRepo(s string) (Repo, error) {
	m := repoRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Repo{}, fmt.Errorf("cannot parse GitHub repository %q (expected owner/name or a github.com URL)", s)
	}
	return Repo{Owner: m[1], Name: m[2]}, nil
}

// GenerateKey creates an ed25519 key pair; returns OpenSSH private key PEM and
// authorized_keys formatted public key.
func GenerateKey(comment string) (priv, pub string, err error) {
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(sk, comment)
	if err != nil {
		return "", "", err
	}
	sp, err := ssh.NewPublicKey(pk)
	if err != nil {
		return "", "", err
	}
	pubLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))) + " " + comment
	return string(pem.EncodeToMemory(block)), pubLine, nil
}

// PublicKeyFor derives the authorized_keys line of a private key.
func PublicKeyFor(privPEM string) (string, error) {
	signer, err := ssh.ParsePrivateKey([]byte(privPEM))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}

// TestSSH authenticates against github.com:22 and returns the GitHub login
// reported in the greeting ("Hi <login>! You've successfully authenticated").
func TestSSH(ctx context.Context, privPEM string) (string, error) {
	signer, err := ssh.ParsePrivateKey([]byte(privPEM))
	if err != nil {
		return "", fmt.Errorf("parse key: %w", err)
	}
	cfg := &ssh.ClientConfig{
		User:            "git",
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // connectivity check only, no secrets sent
		Timeout:         10 * time.Second,
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", "github.com:22")
	if err != nil {
		return "", err
	}
	defer conn.Close()
	c, chans, reqs, err := ssh.NewClientConn(conn, "github.com:22", cfg)
	if err != nil {
		return "", fmt.Errorf("ssh auth failed (is the public key added to GitHub?): %w", err)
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
	// like `ssh -T git@github.com`: request a shell (an empty exec is rejected
	// with "Invalid command"); GitHub prints the greeting and exits 1
	if err := sess.Shell(); err != nil {
		return "", err
	}
	done := make(chan struct{})
	go func() { _ = sess.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	case <-ctx.Done():
	}
	m := regexp.MustCompile(`Hi ([^!]+)!`).FindStringSubmatch(out.String())
	if m == nil {
		return "", fmt.Errorf("unexpected response: %s", strings.TrimSpace(out.String()))
	}
	return m[1], nil
}

type User struct {
	Login string `json:"login"`
	Name  string `json:"name"`
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

// TestToken validates a token and returns its user.
func TestToken(ctx context.Context, token string) (*User, error) {
	var u User
	if err := api(ctx, token, "GET", "/user", &u); err != nil {
		return nil, err
	}
	if u.Email == "" {
		u.Email = fmt.Sprintf("%d+%s@users.noreply.github.com", u.ID, u.Login)
	}
	return &u, nil
}

type RepoInfo struct {
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	Description   string `json:"description"`
	Permissions   struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

func GetRepo(ctx context.Context, token string, r Repo) (*RepoInfo, error) {
	var info RepoInfo
	if err := api(ctx, token, "GET", "/repos/"+r.FullName(), &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// ListRepos returns repositories the token can access (first 100, recently pushed).
func ListRepos(ctx context.Context, token string) ([]RepoInfo, error) {
	var out []RepoInfo
	err := api(ctx, token, "GET", "/user/repos?per_page=100&sort=pushed", &out)
	return out, err
}

// CreateRepo creates a new repository for the authenticated user, or inside
// the organisation when owner differs from the token's login.
func CreateRepo(ctx context.Context, token, owner, name, description string, private bool) (*RepoInfo, error) {
	path := "/user/repos"
	if owner != "" {
		u, err := TestToken(ctx, token)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(u.Login, owner) {
			path = "/orgs/" + owner + "/repos"
		}
	}
	var info RepoInfo
	err := apiBody(ctx, token, "POST", path, map[string]any{"name": name, "description": description, "private": private}, &info)
	return &info, err
}

func api(ctx context.Context, token, method, path string, out any) error {
	return apiBody(ctx, token, method, path, nil, out)
}

func apiBody(ctx context.Context, token, method, path string, body, out any) error {
	if token == "" {
		return errors.New("GitHub token is not configured")
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com"+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("GitHub API %s: %d %s", path, resp.StatusCode, e.Message)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
