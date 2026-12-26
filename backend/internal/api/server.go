// Package api exposes the REST + WebSocket API used by the web UI.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/agent"
	"github.com/yank0vy3rdna/orchestra/internal/claudeauth"
	"github.com/yank0vy3rdna/orchestra/internal/config"
	"github.com/yank0vy3rdna/orchestra/internal/secret"
	"github.com/yank0vy3rdna/orchestra/internal/store"
	"github.com/yank0vy3rdna/orchestra/internal/telegram"
)

const cookieName = "orchestra_auth"

type Server struct {
	cfg       config.Config
	store     *store.Store
	mgr       *agent.Manager
	bot       *telegram.Bot
	login     *claudeauth.Flow
	box       *secret.Box
	log       *slog.Logger
	setupCode string // printed to logs; required to set the admin password
	static    http.Handler
}

func New(cfg config.Config, st *store.Store, mgr *agent.Manager, bot *telegram.Bot, box *secret.Box, static http.Handler, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, store: st, mgr: mgr, bot: bot, box: box, log: log, static: static,
		login: claudeauth.New(mgr.Runtime(), mgr.Image())}
	if !st.Has(store.KeyAdminPassword) {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		s.setupCode = strings.ToUpper(hex.EncodeToString(b))
		log.Warn("=================================================================")
		log.Warn("Orchestra is not set up yet. Open the web UI and enter this setup code:", "setup_code", s.setupCode)
		log.Warn("=================================================================")
	}
	return s
}

func (s *Server) SetupCode() string { return s.setupCode }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// public
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("POST /api/setup/admin", s.handleSetupAdmin)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)

	// authenticated
	a := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.auth(h)) }
	a("GET /api/system", s.handleSystem)
	a("POST /api/onboarding/complete", s.handleOnboardingComplete)
	a("GET /api/settings", s.handleGetSettings)
	a("PUT /api/settings", s.handlePutSettings)
	a("POST /api/settings/password", s.handlePassword)

	a("POST /api/claude/login/start", s.handleClaudeLoginStart)
	a("GET /api/claude/login", s.handleClaudeLoginState)
	a("POST /api/claude/login/code", s.handleClaudeLoginCode)
	a("POST /api/claude/login/cancel", s.handleClaudeLoginCancel)
	a("POST /api/claude/token", s.handleClaudeToken)
	a("POST /api/claude/test", s.handleClaudeTest)
	a("DELETE /api/claude/token", s.handleClaudeDelete)

	a("POST /api/github/ssh/generate", s.handleGitHubSSHGenerate)
	a("POST /api/github/ssh", s.handleGitHubSSHImport)
	a("POST /api/github/ssh/test", s.handleGitHubSSHTest)
	a("POST /api/github/token", s.handleGitHubToken)
	a("DELETE /api/github/token", s.handleGitHubTokenDelete)
	a("GET /api/github/repos", s.handleGitHubRepos)

	a("GET /api/telegram", s.handleTelegramStatus)
	a("POST /api/telegram/token", s.handleTelegramToken)
	a("POST /api/telegram/bind-code", s.handleTelegramBindCode)
	a("POST /api/telegram/unbind", s.handleTelegramUnbind)
	a("DELETE /api/telegram", s.handleTelegramDelete)

	a("GET /api/projects", s.handleListProjects)
	a("POST /api/projects", s.handleSaveProject)
	a("GET /api/projects/{id}", s.handleGetProject)
	a("PUT /api/projects/{id}", s.handleSaveProject)
	a("DELETE /api/projects/{id}", s.handleDeleteProject)

	a("GET /api/servers", s.handleListServers)
	a("POST /api/servers", s.handleSaveServer)
	a("PUT /api/servers/{id}", s.handleSaveServer)
	a("DELETE /api/servers/{id}", s.handleDeleteServer)
	a("POST /api/servers/{id}/test", s.handleTestServer)

	a("GET /api/ssh-keys", s.handleListSSHKeys)
	a("POST /api/ssh-keys", s.handleSaveSSHKey)
	a("PUT /api/ssh-keys/{id}", s.handleSaveSSHKey)
	a("DELETE /api/ssh-keys/{id}", s.handleDeleteSSHKey)

	a("GET /api/secrets", s.handleListSecrets)
	a("POST /api/secrets", s.handleSaveSecret)
	a("PUT /api/secrets/{id}", s.handleSaveSecret)
	a("DELETE /api/secrets/{id}", s.handleDeleteSecret)
	a("GET /api/mcp", s.handleListMCP)
	a("POST /api/mcp/test", s.handleTestMCP)
	a("POST /api/mcp", s.handleSaveMCP)
	a("PUT /api/mcp/{id}", s.handleSaveMCP)
	a("DELETE /api/mcp/{id}", s.handleDeleteMCP)

	a("GET /api/sessions", s.handleListSessions)
	a("POST /api/sessions", s.handleCreateSession)
	a("GET /api/sessions/{id}", s.handleGetSession)
	a("PATCH /api/sessions/{id}", s.handlePatchSession)
	a("DELETE /api/sessions/{id}", s.handleDeleteSession)
	a("GET /api/sessions/{id}/events", s.handleListEvents)
	a("POST /api/sessions/{id}/prompts", s.handlePrompt)
	a("POST /api/sessions/{id}/interrupt", s.handleInterrupt)
	a("POST /api/sessions/{id}/clear-queue", s.handleClearQueue)
	a("POST /api/sessions/{id}/container/start", s.handleContainerStart)
	a("POST /api/sessions/{id}/container/stop", s.handleContainerStop)
	a("POST /api/sessions/{id}/retry", s.handleRetry)
	a("POST /api/sessions/{id}/files", s.handleUpload)
	a("GET /api/sessions/{id}/files", s.handleListUploads)
	a("GET /api/sessions/{id}/ws", s.handleSessionWS)
	a("GET /api/sessions/{id}/terminal", s.handleTerminalWS)
	a("GET /api/ws", s.handleGlobalWS)
	a("GET /api/sessions/{id}/previews", s.handleListPreviews)
	a("DELETE /api/sessions/{id}/previews/{pid}", s.handleStopPreview)
	a("POST /api/sessions/{id}/previews/{pid}/extend", s.handleExtendPreview)
	a("GET /api/sessions/{id}/images/{iid}", s.handleImage)

	// called from inside session containers with the per-session agent token
	mux.Handle("POST /api/agent/previews", s.agentAuth(s.handleAgentPublish))
	mux.Handle("GET /api/agent/previews", s.agentAuth(s.handleAgentListPreviews))
	mux.Handle("DELETE /api/agent/previews/{port}", s.agentAuth(s.handleAgentStopPreview))
	mux.HandleFunc("GET /internal/tls-ask", s.handleTLSAsk)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { errJSON(w, 404, "not found") })
	if s.static != nil {
		mux.Handle("/", s.static)
	}
	return s.withCommon(mux)
}

func (s *Server) withCommon(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// <slug>.<preview domain> is a published app, not the orchestra UI
		if slug, ok := s.previewSlug(r); ok {
			s.servePreview(w, r, slug)
			return
		}
		if s.cfg.DevMode {
			if o := r.Header.Get("Origin"); o != "" {
				w.Header().Set("Access-Control-Allow-Origin", o)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(204)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- auth

func (s *Server) cookieKey() []byte {
	// include the password hash so changing the password logs out other browsers
	k := s.box.DeriveKey("cookie")
	h := hmac.New(sha256.New, k)
	h.Write([]byte(s.store.Get(store.KeyAdminPassword)))
	return h.Sum(nil)
}

func (s *Server) issueCookie(w http.ResponseWriter, r *http.Request) {
	exp := time.Now().Add(30 * 24 * time.Hour).Unix()
	payload := strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, s.cookieKey())
	mac.Write([]byte(payload))
	val := payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: val, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", Expires: time.Unix(exp, 0),
	})
}

func (s *Server) authenticated(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	payload, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	mac := hmac.New(sha256.New, s.cookieKey())
	mac.Write([]byte(payload))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(want)) != 1 {
		return false
	}
	exp, err := strconv.ParseInt(payload, 10, 64)
	return err == nil && time.Now().Unix() < exp
}

func (s *Server) auth(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.store.Has(store.KeyAdminPassword) {
			errJSON(w, 401, "setup_required")
			return
		}
		if !s.authenticated(r) {
			errJSON(w, 401, "unauthorized")
			return
		}
		// basic CSRF protection for state-changing requests
		if r.Method != http.MethodGet && !s.cfg.DevMode {
			if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r) {
				errJSON(w, 403, "cross-origin request rejected")
				return
			}
		}
		h(w, r)
	})
}

func sameOrigin(origin string, r *http.Request) bool {
	host := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		host = fh
	}
	o := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	return o == host
}

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, v any) { writeJSON(w, 200, v) }

func errJSON(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		errJSON(w, 404, "not found")
	case errors.Is(err, errBadRequest):
		errJSON(w, 400, strings.TrimPrefix(err.Error(), errBadRequest.Error()+": "))
	default:
		errJSON(w, 500, err.Error())
	}
}

var errBadRequest = errors.New("bad request")

func badRequest(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errBadRequest, fmt.Sprintf(format, args...))
}

func readJSON(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 4<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return badRequest("invalid JSON: %v", err)
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest("invalid id")
	}
	return id, nil
}

func ctxTimeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}
