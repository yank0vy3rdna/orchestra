package api

import (
	"crypto/subtle"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/gh"
	"github.com/yank0vy3rdna/orchestra/internal/store"
	"github.com/yank0vy3rdna/orchestra/internal/telegram"
	"golang.org/x/crypto/bcrypt"
)

// ---------------------------------------------------------------- state & auth

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"setup_required":  !s.store.Has(store.KeyAdminPassword),
		"authenticated":   s.store.Has(store.KeyAdminPassword) && s.authenticated(r),
		"onboarding_done": s.store.Get(store.KeyOnboardingDone) == "1",
		"locale":          s.store.Get(store.KeyLocale),
	})
}

func (s *Server) handleSetupAdmin(w http.ResponseWriter, r *http.Request) {
	if s.store.Has(store.KeyAdminPassword) {
		errJSON(w, 409, "already set up")
		return
	}
	var req struct {
		SetupCode string `json:"setup_code"`
		Password  string `json:"password"`
		Locale    string `json:"locale"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(strings.ToUpper(strings.TrimSpace(req.SetupCode))), []byte(s.setupCode)) != 1 {
		time.Sleep(time.Second)
		errJSON(w, 403, "invalid_setup_code")
		return
	}
	if len(req.Password) < 8 {
		errJSON(w, 400, "password_too_short")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		fail(w, err)
		return
	}
	if req.Locale == "ru" || req.Locale == "en" {
		_ = s.store.Set(store.KeyLocale, req.Locale)
	}
	if err := s.store.Set(store.KeyAdminPassword, string(hash)); err != nil {
		fail(w, err)
		return
	}
	s.recordPublicURL(r)
	s.issueCookie(w, r)
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	hash := s.store.Get(store.KeyAdminPassword)
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		time.Sleep(time.Second)
		errJSON(w, 401, "invalid_password")
		return
	}
	s.recordPublicURL(r)
	s.issueCookie(w, r)
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	ok(w, map[string]bool{"ok": true})
}

// recordPublicURL remembers the URL the UI is reached at (for Telegram links).
func (s *Server) recordPublicURL(r *http.Request) {
	if s.store.Has(store.KeyPublicURL) {
		return
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	if host != "" && !strings.HasPrefix(host, "localhost") && !strings.HasPrefix(host, "127.") {
		_ = s.store.Set(store.KeyPublicURL, scheme+"://"+host)
	}
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(s.store.Get(store.KeyAdminPassword)), []byte(req.Current)) != nil {
		errJSON(w, 403, "invalid_password")
		return
	}
	if len(req.New) < 8 {
		errJSON(w, 400, "password_too_short")
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(req.New), bcrypt.DefaultCost)
	_ = s.store.Set(store.KeyAdminPassword, string(hash))
	s.issueCookie(w, r)
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- system

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := ctxTimeout(r, 5*time.Second)
	defer cancel()
	dockerErr := ""
	imageOK := false
	if err := s.mgr.Runtime().Ping(ctx); err != nil {
		dockerErr = err.Error()
	} else {
		imageOK = s.mgr.Runtime().ImageExists(ctx, s.mgr.Image())
	}
	projects, _ := s.store.ListProjects()
	tg := s.bot.Status()
	ok(w, map[string]any{
		"docker_ok":       dockerErr == "",
		"docker_error":    dockerErr,
		"agent_image":     s.mgr.Image(),
		"agent_image_ok":  imageOK,
		"claude_ok":       s.store.Has(store.KeyClaudeToken),
		"github_ssh_ok":   s.store.Has(store.KeyGitHubSSHPriv),
		"github_token_ok": s.store.Has(store.KeyGitHubToken),
		"telegram_ok":     tg.Configured && tg.Bound,
		"projects":        len(projects),
		"onboarding_done": s.store.Get(store.KeyOnboardingDone) == "1",
		"limits":          s.store.Limits(),
	})
}

func (s *Server) handleOnboardingComplete(w http.ResponseWriter, r *http.Request) {
	_ = s.store.Set(store.KeyOnboardingDone, "1")
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- settings

func (s *Server) settingsView() map[string]any {
	return map[string]any{
		"locale":            s.store.Get(store.KeyLocale),
		"git_author_name":   s.store.Get(store.KeyGitAuthorName),
		"git_author_email":  s.store.Get(store.KeyGitAuthorEmail),
		"default_model":     s.store.Get(store.KeyDefaultModel),
		"default_effort":    s.store.Get(store.KeyDefaultEffort),
		"public_url":        s.store.Get(store.KeyPublicURL),
		"preview_domain":    s.mgr.PreviewDomain(),
		"preview_ttl_hours": s.store.GetInt(store.KeyPreviewTTLHours, 24),
		"limits":            s.store.Limits(),
		"claude_ok":         s.store.Has(store.KeyClaudeToken),
		"github_login":      s.store.Get(store.KeyGitHubLogin),
		"github_token_ok":   s.store.Has(store.KeyGitHubToken),
		"github_ssh_ok":     s.store.Has(store.KeyGitHubSSHPriv),
		"github_ssh_public": s.store.Get(store.KeyGitHubSSHPub),
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) { ok(w, s.settingsView()) }

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Locale          *string       `json:"locale"`
		GitAuthorName   *string       `json:"git_author_name"`
		GitAuthorEmail  *string       `json:"git_author_email"`
		DefaultModel    *string       `json:"default_model"`
		DefaultEffort   *string       `json:"default_effort"`
		PublicURL       *string       `json:"public_url"`
		PreviewDomain   *string       `json:"preview_domain"`
		PreviewTTLHours *int          `json:"preview_ttl_hours"`
		Limits          *store.Limits `json:"limits"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	set := func(key string, v *string) {
		if v != nil {
			_ = s.store.Set(key, strings.TrimSpace(*v))
		}
	}
	if req.Locale != nil && *req.Locale != "ru" && *req.Locale != "en" {
		fail(w, badRequest("locale must be en or ru"))
		return
	}
	if err := validModel(deref(req.DefaultModel), deref(req.DefaultEffort)); err != nil {
		fail(w, err)
		return
	}
	set(store.KeyDefaultEffort, req.DefaultEffort)
	set(store.KeyLocale, req.Locale)
	set(store.KeyGitAuthorName, req.GitAuthorName)
	set(store.KeyGitAuthorEmail, req.GitAuthorEmail)
	set(store.KeyDefaultModel, req.DefaultModel)
	if req.PublicURL != nil {
		v := strings.TrimRight(strings.TrimSpace(*req.PublicURL), "/")
		set(store.KeyPublicURL, &v)
	}
	if req.PreviewDomain != nil {
		v := strings.ToLower(strings.Trim(strings.TrimSpace(*req.PreviewDomain), "."))
		set(store.KeyPreviewDomain, &v)
	}
	if req.PreviewTTLHours != nil {
		if *req.PreviewTTLHours < 1 || *req.PreviewTTLHours > 168 {
			fail(w, badRequest("preview lifetime must be 1–168 hours"))
			return
		}
		_ = s.store.Set(store.KeyPreviewTTLHours, strconv.Itoa(*req.PreviewTTLHours))
	}
	if req.Limits != nil {
		l := *req.Limits
		if l.MaxRunning < 1 || l.IdleMinutes < 1 || l.MemoryMB < 256 || l.CPUs <= 0 {
			fail(w, badRequest("invalid limits"))
			return
		}
		_ = s.store.SetLimits(l)
	}
	ok(w, s.settingsView())
}

// ---------------------------------------------------------------- claude

func (s *Server) handleClaudeLoginStart(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := ctxTimeout(r, 2*time.Minute)
	defer cancel()
	st, _ := s.login.Start(ctx)
	ok(w, st)
}

func (s *Server) handleClaudeLoginState(w http.ResponseWriter, r *http.Request) {
	ok(w, s.login.State())
}

func (s *Server) handleClaudeLoginCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	tok, err := s.login.SubmitCode(req.Code)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	if err := s.store.Set(store.KeyClaudeToken, tok); err != nil {
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleClaudeLoginCancel(w http.ResponseWriter, r *http.Request) {
	s.login.Cancel()
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleClaudeToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		SkipTest bool   `json:"skip_test"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	tok := strings.TrimSpace(req.Token)
	if !strings.HasPrefix(tok, "sk-ant-") {
		fail(w, badRequest("token must start with sk-ant- (run `claude setup-token`)"))
		return
	}
	if !req.SkipTest {
		ctx, cancel := ctxTimeout(r, 2*time.Minute)
		defer cancel()
		if err := s.login.Test(ctx, tok); err != nil {
			errJSON(w, 400, err.Error())
			return
		}
	}
	if err := s.store.Set(store.KeyClaudeToken, tok); err != nil {
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleClaudeTest(w http.ResponseWriter, r *http.Request) {
	tok := s.store.Get(store.KeyClaudeToken)
	if tok == "" {
		errJSON(w, 400, "Claude is not configured")
		return
	}
	ctx, cancel := ctxTimeout(r, 2*time.Minute)
	defer cancel()
	if err := s.login.Test(ctx, tok); err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleClaudeDelete(w http.ResponseWriter, r *http.Request) {
	_ = s.store.Set(store.KeyClaudeToken, "")
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- github

func (s *Server) handleGitHubSSHGenerate(w http.ResponseWriter, r *http.Request) {
	priv, pub, err := gh.GenerateKey("orchestra-agent")
	if err != nil {
		fail(w, err)
		return
	}
	_ = s.store.Set(store.KeyGitHubSSHPriv, priv)
	_ = s.store.Set(store.KeyGitHubSSHPub, pub)
	ok(w, map[string]string{"public_key": pub})
}

func (s *Server) handleGitHubSSHImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PrivateKey string `json:"private_key"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	key := strings.TrimSpace(req.PrivateKey) + "\n"
	pub, err := gh.PublicKeyFor(key)
	if err != nil {
		fail(w, badRequest("invalid private key (passphrase-protected keys are not supported): %v", err))
		return
	}
	_ = s.store.Set(store.KeyGitHubSSHPriv, key)
	_ = s.store.Set(store.KeyGitHubSSHPub, pub)
	ok(w, map[string]string{"public_key": pub})
}

func (s *Server) handleGitHubSSHTest(w http.ResponseWriter, r *http.Request) {
	key := s.store.Get(store.KeyGitHubSSHPriv)
	if key == "" {
		errJSON(w, 400, "SSH key is not configured")
		return
	}
	ctx, cancel := ctxTimeout(r, 20*time.Second)
	defer cancel()
	login, err := gh.TestSSH(ctx, key)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ok(w, map[string]string{"login": login})
}

func (s *Server) handleGitHubToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := ctxTimeout(r, 20*time.Second)
	defer cancel()
	tok := strings.TrimSpace(req.Token)
	u, err := gh.TestToken(ctx, tok)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	_ = s.store.Set(store.KeyGitHubToken, tok)
	_ = s.store.Set(store.KeyGitHubLogin, u.Login)
	if !s.store.Has(store.KeyGitAuthorName) {
		name := u.Name
		if name == "" {
			name = u.Login
		}
		_ = s.store.Set(store.KeyGitAuthorName, name)
	}
	if !s.store.Has(store.KeyGitAuthorEmail) {
		_ = s.store.Set(store.KeyGitAuthorEmail, u.Email)
	}
	ok(w, map[string]string{"login": u.Login})
}

func (s *Server) handleGitHubTokenDelete(w http.ResponseWriter, r *http.Request) {
	_ = s.store.Set(store.KeyGitHubToken, "")
	_ = s.store.Set(store.KeyGitHubLogin, "")
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleGitHubRepos(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := ctxTimeout(r, 20*time.Second)
	defer cancel()
	repos, err := gh.ListRepos(ctx, s.store.Get(store.KeyGitHubToken))
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ok(w, repos)
}

// ---------------------------------------------------------------- telegram

func (s *Server) handleTelegramStatus(w http.ResponseWriter, r *http.Request) { ok(w, s.bot.Status()) }

func (s *Server) handleTelegramToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := ctxTimeout(r, 20*time.Second)
	defer cancel()
	tok := strings.TrimSpace(req.Token)
	u, err := telegram.TestToken(ctx, tok)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	_ = s.store.Set(store.KeyTGBotToken, tok)
	_ = s.store.Set(store.KeyTGBotUsername, u.Username)
	if !s.store.Has(store.KeyTGChatID) {
		s.bot.NewBindCode()
	}
	s.bot.Reload()
	ok(w, s.bot.Status())
}

func (s *Server) handleTelegramBindCode(w http.ResponseWriter, r *http.Request) {
	s.bot.NewBindCode()
	ok(w, s.bot.Status())
}

func (s *Server) handleTelegramUnbind(w http.ResponseWriter, r *http.Request) {
	for _, k := range []string{store.KeyTGChatID, store.KeyTGChatTitle, store.KeyTGOwnerID} {
		_ = s.store.Set(k, "")
	}
	s.bot.NewBindCode()
	ok(w, s.bot.Status())
}

func (s *Server) handleTelegramDelete(w http.ResponseWriter, r *http.Request) {
	for _, k := range []string{store.KeyTGBotToken, store.KeyTGBotUsername, store.KeyTGChatID, store.KeyTGChatTitle, store.KeyTGOwnerID, store.KeyTGBindCode} {
		_ = s.store.Set(k, "")
	}
	s.bot.Reload()
	ok(w, s.bot.Status())
}

var modelRe = regexp.MustCompile(`^[A-Za-z0-9._\[\]-]*$`)

var efforts = map[string]bool{"": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

func validModel(model, effort string) error {
	if !modelRe.MatchString(strings.TrimSpace(model)) {
		return badRequest("invalid model name")
	}
	if !efforts[effort] {
		return badRequest("effort must be one of low, medium, high, xhigh, max")
	}
	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
