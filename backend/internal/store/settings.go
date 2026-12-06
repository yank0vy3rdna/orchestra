package store

import (
	"database/sql"
	"errors"
	"strconv"
)

// Setting keys. Keys ending in secretSuffix are stored encrypted.
const (
	KeyAdminPassword   = "admin_password_hash"
	KeyLocale          = "locale"
	KeyOnboardingDone  = "onboarding_done"
	KeyClaudeToken     = "claude_token.secret"
	KeyGitHubSSHPriv   = "github_ssh_private.secret"
	KeyGitHubSSHPub    = "github_ssh_public"
	KeyGitHubToken     = "github_token.secret"
	KeyGitHubLogin     = "github_login"
	KeyGitAuthorName   = "git_author_name"
	KeyGitAuthorEmail  = "git_author_email"
	KeyTGBotToken      = "tg_bot_token.secret"
	KeyTGBotUsername   = "tg_bot_username"
	KeyTGChatID        = "tg_chat_id"
	KeyTGChatTitle     = "tg_chat_title"
	KeyTGOwnerID       = "tg_owner_id"
	KeyTGBindCode      = "tg_bind_code"
	KeyMaxRunning      = "max_running"
	KeyIdleMinutes     = "idle_minutes"
	KeyContainerMemMB  = "container_memory_mb"
	KeyContainerCPUs   = "container_cpus"
	KeyDefaultModel    = "default_model"
	KeyDefaultEffort   = "default_effort"
	KeyPublicURL       = "public_url"
	KeyLimitedUntil    = "limited_until"     // unix ms: subscription limit hit, no turns until then
	KeyPreviewDomain   = "preview_domain"    // previews are served at <slug>.<preview_domain>
	KeyPreviewTTLHours = "preview_ttl_hours" // default lifetime of a preview
	secretSuffix       = ".secret"
	DefaultMaxRunning  = 2
	DefaultIdleMinutes = 20
	DefaultMemMB       = 1536
	DefaultCPUs        = 2.0
)

func isSecretKey(k string) bool {
	return len(k) > len(secretSuffix) && k[len(k)-len(secretSuffix):] == secretSuffix
}

func (s *Store) Get(key string) string {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if isSecretKey(key) {
		return s.dec(v)
	}
	return v
}

func (s *Store) Set(key, value string) error {
	if value == "" {
		_, err := s.db.Exec(`DELETE FROM settings WHERE key = ?`, key)
		return err
	}
	if isSecretKey(key) {
		var err error
		if value, err = s.enc(value); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) Has(key string) bool { return s.Get(key) != "" }

func (s *Store) GetInt(key string, def int) int {
	if n, err := strconv.Atoi(s.Get(key)); err == nil && n > 0 {
		return n
	}
	return def
}

func (s *Store) GetInt64(key string) int64 {
	n, _ := strconv.ParseInt(s.Get(key), 10, 64)
	return n
}

func (s *Store) GetFloat(key string, def float64) float64 {
	if n, err := strconv.ParseFloat(s.Get(key), 64); err == nil && n > 0 {
		return n
	}
	return def
}

// Limits are the resource settings for session containers.
type Limits struct {
	MaxRunning  int     `json:"max_running"`
	IdleMinutes int     `json:"idle_minutes"`
	MemoryMB    int     `json:"memory_mb"`
	CPUs        float64 `json:"cpus"`
}

func (s *Store) Limits() Limits {
	return Limits{
		MaxRunning:  s.GetInt(KeyMaxRunning, DefaultMaxRunning),
		IdleMinutes: s.GetInt(KeyIdleMinutes, DefaultIdleMinutes),
		MemoryMB:    s.GetInt(KeyContainerMemMB, DefaultMemMB),
		CPUs:        s.GetFloat(KeyContainerCPUs, DefaultCPUs),
	}
}

func (s *Store) SetLimits(l Limits) error {
	for k, v := range map[string]string{
		KeyMaxRunning:     strconv.Itoa(l.MaxRunning),
		KeyIdleMinutes:    strconv.Itoa(l.IdleMinutes),
		KeyContainerMemMB: strconv.Itoa(l.MemoryMB),
		KeyContainerCPUs:  strconv.FormatFloat(l.CPUs, 'f', -1, 64),
	} {
		if err := s.Set(k, v); err != nil {
			return err
		}
	}
	return nil
}
